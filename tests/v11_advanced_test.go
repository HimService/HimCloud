package tests

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	nodedb "github.com/mycloud/mycloud/internal/node/db"
	nodesvc "github.com/mycloud/mycloud/internal/node/service"
	"github.com/mycloud/mycloud/internal/node/storage"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/automation"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/events"
	httpapi "github.com/mycloud/mycloud/internal/panel/http"
	"github.com/mycloud/mycloud/internal/panel/nodes"
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/panel/scheduler"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestV11AdvancedAPIKeyEditZipWebDAVS3RequestAndScheduler(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tmpDir := t.TempDir()
	logger := logging.New("error", "text")

	cfg := config.Default()
	cfg.Database.PanelDBPath = filepath.Join(tmpDir, "panel.db")
	cfg.Node.DBPath = filepath.Join(tmpDir, "node.db")
	cfg.Node.StoragePath = filepath.Join(tmpDir, "storage")
	cfg.Security.SigningSecret = "0123456789abcdef0123456789abcdef"

	panelStore, err := panelsqlite.Open(ctx, cfg.Database.PanelDBPath, 5000)
	if err != nil {
		t.Fatalf("開啟 Panel DB 失敗: %v", err)
	}
	defer panelStore.Close()

	nodeStore, err := nodedb.Open(ctx, cfg.Node.DBPath, 5000)
	if err != nil {
		t.Fatalf("開啟 Node DB 失敗: %v", err)
	}
	defer nodeStore.Close()

	storageMgr, _ := storage.NewManager(cfg.Node.StoragePath, 10, 1)
	signer, _ := security.NewTokenSigner(cfg.Security.SigningSecret)
	broker := events.NewBroker()
	authSvc := auth.NewService(panelStore, cfg)
	nodeMgr := nodes.NewManager(panelStore, broker, cfg.Security.SigningSecret, logger)
	autoSvc := automation.NewService(panelStore, cfg.Database.PanelDBPath, filepath.Join(tmpDir, "backups"), logger)

	localSvc := nodesvc.New("", "TW-01", "Taiwan", nodeStore, storageMgr, logger)
	localSvc.SetSigner(signer)
	localNode, _ := nodeMgr.RegisterLocalNode(ctx, "TW-01", "Taiwan", "http://localhost:8080", 10, localSvc)
	localSvc.SetNodeID(localNode.ID)

	srv := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, autoSvc, localSvc, localSvc.Router(), logger)
	localSvc.SetCallbacks(srv.HandleNodeUploadCompleted, nil)

	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	// 初始化
	initBody, _ := json.Marshal(map[string]string{
		"site_name": "MyCloud V1.1",
		"username":  "admin",
		"email":     "admin@example.com",
		"password":  "StrongPass123!",
	})
	resp, _ := client.Post(ts.URL+"/api/v1/setup/initialize", "application/json", bytes.NewReader(initBody))
	var initResp struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&initResp)
	resp.Body.Close()

	// 1. 建立個人 API Key 並使用 Bearer mc_... 查詢硬碟
	keyReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/api-keys", strings.NewReader(`{"name":"sync-test"}`))
	keyReq.Header.Set("Content-Type", "application/json")
	keyReq.Header.Set(auth.CSRFHeaderName, initResp.CSRFToken)
	keyResp, err := client.Do(keyReq)
	if err != nil || keyResp.StatusCode != http.StatusCreated {
		t.Fatalf("建立 API Key 失敗: %v", err)
	}
	var keyData struct {
		RawKey string `json:"raw_key"`
	}
	_ = json.NewDecoder(keyResp.Body).Decode(&keyData)
	keyResp.Body.Close()

	// 用獨立無 Cookie 的 HTTP Client 測試 API Key 認證
	apiClient := &http.Client{}
	dReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/drives", nil)
	dReq.Header.Set("Authorization", "Bearer "+keyData.RawKey)
	dResp, err := apiClient.Do(dReq)
	if err != nil || dResp.StatusCode != http.StatusOK {
		t.Fatalf("API Key 驗證失敗: status=%v err=%v", dResp.StatusCode, err)
	}
	var drivesData struct {
		Drives []struct {
			ID string `json:"id"`
		} `json:"drives"`
	}
	_ = json.NewDecoder(dResp.Body).Decode(&drivesData)
	dResp.Body.Close()
	driveID := drivesData.Drives[0].ID

	// 2. 測試 S3 相容介面 PUT 上傳文字檔 + 線上文字編輯自動產生 v2 版本
	s3PutReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/s3/"+driveID+"/server.properties", strings.NewReader("motd=Hello V1\n"))
	s3PutReq.Header.Set("Authorization", "Bearer "+keyData.RawKey)
	s3PutResp, err := apiClient.Do(s3PutReq)
	if err != nil || s3PutResp.StatusCode != http.StatusOK {
		t.Fatalf("S3 PUT 失敗: status=%v err=%v", s3PutResp.StatusCode, err)
	}
	s3PutResp.Body.Close()

	// 取得剛上傳的檔案 ID 並進行線上文字編輯
	listReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/drives/"+driveID+"/files", nil)
	listReq.Header.Set("Authorization", "Bearer "+keyData.RawKey)
	listResp, _ := apiClient.Do(listReq)
	var filesData struct {
		Files []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"files"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&filesData)
	listResp.Body.Close()
	propFileID := filesData.Files[0].ID

	editReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/files/"+propFileID+"/content", strings.NewReader("motd=Hello V2\n"))
	editReq.Header.Set("Authorization", "Bearer "+keyData.RawKey)
	editResp, err := apiClient.Do(editReq)
	if err != nil || editResp.StatusCode != http.StatusOK {
		t.Fatalf("線上文字編輯失敗: status=%v err=%v", editResp.StatusCode, err)
	}
	var edited struct {
		File struct {
			VersionCount int `json:"version_count"`
		} `json:"file"`
	}
	_ = json.NewDecoder(editResp.Body).Decode(&edited)
	editResp.Body.Close()
	if edited.File.VersionCount != 2 {
		t.Fatalf("線上編輯後版本數應為 2，實際=%d", edited.File.VersionCount)
	}

	// 3. 測試 WebDAV PROPFIND (207 Multi-Status)
	davReq, _ := http.NewRequest("PROPFIND", ts.URL+"/webdav/"+driveID+"/", nil)
	davReq.SetBasicAuth("admin", keyData.RawKey)
	davResp, err := apiClient.Do(davReq)
	if err != nil || davResp.StatusCode != http.StatusMultiStatus {
		t.Fatalf("WebDAV PROPFIND 應回傳 207，實際=%v err=%v", davResp.StatusCode, err)
	}
	davResp.Body.Close()
	dav := func(method, source, dest, overwrite string, want int) {
		t.Helper()
		base := ts.URL + "/webdav/" + driveID + "/"
		req, _ := http.NewRequest(method, base+source, nil)
		req.SetBasicAuth("admin", keyData.RawKey)
		if dest != "" {
			req.Header.Set("Destination", base+dest)
		}
		if overwrite != "" {
			req.Header.Set("Overwrite", overwrite)
		}
		resp, e := apiClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s %s -> %s got %d want %d", method, source, dest, resp.StatusCode, want)
		}
	}
	dav("MKCOL", "dav-tree", "", "", 201)
	dav("MKCOL", "dav-tree/child", "", "", 201)
	dav("COPY", "dav-tree", "dav-copy", "", 201)
	dav("PROPFIND", "dav-copy/child", "", "", 207)
	dav("COPY", "dav-tree", "dav-copy", "F", 412)
	dav("MOVE", "dav-copy", "dav-copy/child", "T", 409)
	dav("PROPFIND", "dav-copy/child", "", "", 207)
	dav("COPY", "dav-tree", "dav-copy", "T", 204)
	dav("MOVE", "dav-copy", "dav-moved", "", 201)
	dav("PROPFIND", "dav-moved/child", "", "", 207)

	// 4. 測試 ZIP 壓縮檔線上目錄預覽（無須下載整檔）
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	wf, _ := zw.Create("world/level.dat")
	_, _ = wf.Write([]byte("minecraft-level-data"))
	_ = zw.Close()

	zipPutReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/s3/"+driveID+"/world.zip", bytes.NewReader(zipBuf.Bytes()))
	zipPutReq.Header.Set("Authorization", "Bearer "+keyData.RawKey)
	zipPutResp, _ := apiClient.Do(zipPutReq)
	zipPutResp.Body.Close()

	listReq2, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/drives/"+driveID+"/files", nil)
	listReq2.Header.Set("Authorization", "Bearer "+keyData.RawKey)
	listResp2, _ := apiClient.Do(listReq2)
	var filesData2 struct {
		Files []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"files"`
	}
	_ = json.NewDecoder(listResp2.Body).Decode(&filesData2)
	listResp2.Body.Close()
	var zipFileID string
	for _, f := range filesData2.Files {
		if f.Name == "world.zip" {
			zipFileID = f.ID
		}
	}

	auxReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/files/"+zipFileID+"/aux-tickets", nil)
	auxReq.Header.Set("Authorization", "Bearer "+keyData.RawKey)
	auxResp, _ := apiClient.Do(auxReq)
	var auxData struct {
		ZipListURL string `json:"zip_list_url"`
	}
	_ = json.NewDecoder(auxResp.Body).Decode(&auxData)
	auxResp.Body.Close()

	zListResp, err := http.Get(ts.URL + auxData.ZipListURL)
	if err != nil || zListResp.StatusCode != http.StatusOK {
		t.Fatalf("ZIP 線上列表失敗: status=%v err=%v", zListResp.StatusCode, err)
	}
	var zData struct {
		Entries []struct {
			Name string `json:"name"`
		} `json:"entries"`
	}
	_ = json.NewDecoder(zListResp.Body).Decode(&zData)
	zListResp.Body.Close()
	if len(zData.Entries) != 1 || zData.Entries[0].Name != "world/level.dat" {
		t.Fatalf("ZIP 線上列表內容不符: %+v", zData.Entries)
	}

	// 5. 測試公開檔案收集連結 (/request/{token}) 匿名建立上傳
	reqShareBody, _ := json.Marshal(map[string]any{
		"share_type":   "request",
		"drive_id":     driveID,
		"allow_upload": true,
	})
	shReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/shares", bytes.NewReader(reqShareBody))
	shReq.Header.Set("Authorization", "Bearer "+keyData.RawKey)
	shReq.Header.Set("Content-Type", "application/json")
	shResp, _ := apiClient.Do(shReq)
	var shData struct {
		Share struct {
			Token string `json:"token"`
		} `json:"share"`
	}
	_ = json.NewDecoder(shResp.Body).Decode(&shData)
	shResp.Body.Close()

	anonUpBody, _ := json.Marshal(map[string]any{
		"file_name":   "crash-report.log",
		"total_bytes": 128,
		"chunk_size":  1024,
	})
	anonResp, err := http.Post(ts.URL+"/api/v1/public/requests/"+shData.Share.Token+"/uploads", "application/json", bytes.NewReader(anonUpBody))
	if err != nil || anonResp.StatusCode != http.StatusCreated {
		t.Fatalf("公開檔案收集匿名上傳建立失敗: status=%v err=%v", anonResp.StatusCode, err)
	}
	anonResp.Body.Close()

	// 6. 測試背景排程器自動清理過期上傳並釋放預留容量
	expiredUpload := &domain.UploadSession{
		ID:          "expired-upload-001",
		DriveID:     driveID,
		NodeID:      localNode.ID,
		UserID:      "admin",
		FileName:    "abandoned.bin",
		TotalBytes:  4096,
		ChunkSize:   4096,
		TotalChunks: 1,
		Status:      "uploading",
		ExpiresAt:   time.Now().UTC().Add(-1 * time.Hour),
	}
	if err := panelStore.ReserveQuotaAndCreateUpload(ctx, expiredUpload); err != nil {
		t.Fatalf("建立模擬過期上傳失敗: %v", err)
	}
	sched := scheduler.NewRunner(panelStore, nodeMgr, signer, autoSvc, logger)
	cleaned := sched.CleanupExpiredUploads(ctx)
	if cleaned != 1 {
		t.Fatalf("排程器應回收 1 筆過期上傳，實際=%d", cleaned)
	}
}
