package tests

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	nodedb "github.com/mycloud/mycloud/internal/node/db"
	nodesvc "github.com/mycloud/mycloud/internal/node/service"
	"github.com/mycloud/mycloud/internal/node/storage"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/automation"
	"github.com/mycloud/mycloud/internal/panel/events"
	httpapi "github.com/mycloud/mycloud/internal/panel/http"
	"github.com/mycloud/mycloud/internal/panel/nodes"
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestV10FullChunkUploadRangeDownloadShareTOTPAndBackup(t *testing.T) {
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

	storageMgr, err := storage.NewManager(cfg.Node.StoragePath, 10, 1)
	if err != nil {
		t.Fatalf("建立儲存管理失敗: %v", err)
	}

	signer, _ := security.NewTokenSigner(cfg.Security.SigningSecret)
	broker := events.NewBroker()
	authSvc := auth.NewService(panelStore, cfg)
	nodeMgr := nodes.NewManager(panelStore, broker, cfg.Security.SigningSecret, logger)
	autoSvc := automation.NewService(panelStore, cfg.Database.PanelDBPath, filepath.Join(tmpDir, "backups"), logger)

	localSvc := nodesvc.New("", "TW-01", "Taiwan", nodeStore, storageMgr, logger)
	localSvc.SetSigner(signer)
	localNode, err := nodeMgr.RegisterLocalNode(ctx, "TW-01", "Taiwan", "http://localhost:8080", 10, localSvc)
	if err != nil {
		t.Fatalf("註冊內建節點失敗: %v", err)
	}
	localSvc.SetNodeID(localNode.ID)

	srv := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, autoSvc, localSvc, localSvc.Router(), logger)
	localSvc.SetCallbacks(srv.HandleNodeUploadCompleted, nil)

	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	// 1. 初始化管理員
	initBody, _ := json.Marshal(map[string]string{
		"site_name": "MyCloud V1.0",
		"username":  "admin",
		"email":     "admin@example.com",
		"password":  "StrongPass123!",
	})
	resp, err := client.Post(ts.URL+"/api/v1/setup/initialize", "application/json", bytes.NewReader(initBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("初始化失敗: %v", err)
	}
	var initResp struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&initResp)
	resp.Body.Close()

	doAuthJSON := func(method, path string, body any) *http.Response {
		var rdr io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			rdr = bytes.NewReader(raw)
		}
		req, _ := http.NewRequest(method, ts.URL+path, rdr)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(auth.CSRFHeaderName, initResp.CSRFToken)
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s 失敗: %v", method, path, err)
		}
		return res
	}

	// 取得預設硬碟 ID
	resp = doAuthJSON(http.MethodGet, "/api/v1/drives", nil)
	var drivesResp struct {
		Drives []struct {
			ID string `json:"id"`
		} `json:"drives"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&drivesResp)
	resp.Body.Close()
	driveID := drivesResp.Drives[0].ID

	// 2. 產生 300 KiB 隨機測試檔案並以 128 KiB 切成 3 片，亂序上傳驗證 WriteAt + SHA-256 + 202 背景校驗
	rawFile := make([]byte, 300*1024)
	_, _ = rand.Read(rawFile)
	origSum := sha256.Sum256(rawFile)
	origSHA := hex.EncodeToString(origSum[:])

	chunkSize := 128 * 1024
	resp = doAuthJSON(http.MethodPost, "/api/v1/uploads", map[string]any{
		"drive_id":    driveID,
		"file_name":   "test-archive.bin",
		"mime_type":   "application/octet-stream",
		"total_bytes": len(rawFile),
		"chunk_size":  chunkSize,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("建立上傳工作失敗: %d", resp.StatusCode)
	}
	var upInit struct {
		Upload struct {
			ID string `json:"id"`
		} `json:"upload"`
		NodeBaseURL string `json:"node_base_url"`
		UploadToken string `json:"upload_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&upInit)
	resp.Body.Close()

	// 刻意亂序上傳（片 2 -> 片 0 -> 片 1）驗證 WriteAt 隨機位移寫入
	for _, idx := range []int{2, 0, 1} {
		start := idx * chunkSize
		end := start + chunkSize
		if end > len(rawFile) {
			end = len(rawFile)
		}
		chunk := rawFile[start:end]
		cSum := sha256.Sum256(chunk)
		cHash := hex.EncodeToString(cSum[:])

		req, _ := http.NewRequest(http.MethodPut, fmt.Sprintf("%s%s/uploads/%s/chunks/%d", ts.URL, upInit.NodeBaseURL, upInit.Upload.ID, idx), bytes.NewReader(chunk))
		req.Header.Set("Authorization", "Bearer "+upInit.UploadToken)
		req.Header.Set("X-Chunk-SHA256", cHash)
		cResp, err := client.Do(req)
		if err != nil || cResp.StatusCode != http.StatusOK {
			t.Fatalf("上傳分片 %d 失敗: status=%v err=%v", idx, cResp.StatusCode, err)
		}
		cResp.Body.Close()
	}

	// 呼叫 /complete 應立即回傳 202 Accepted
	compReq, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("%s%s/uploads/%s/complete", ts.URL, upInit.NodeBaseURL, upInit.Upload.ID), nil)
	compReq.Header.Set("Authorization", "Bearer "+upInit.UploadToken)
	compResp, err := client.Do(compReq)
	if err != nil || compResp.StatusCode != http.StatusAccepted {
		t.Fatalf("/complete 應回傳 202 Accepted，實際=%v err=%v", compResp.StatusCode, err)
	}
	compResp.Body.Close()

	// 等待背景整檔校驗完成並取得正式檔案 ID
	var fileID string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r := doAuthJSON(http.MethodGet, "/api/v1/uploads/"+upInit.Upload.ID, nil)
		var st struct {
			Upload struct {
				Status string `json:"status"`
				FileID string `json:"file_id"`
			} `json:"upload"`
		}
		_ = json.NewDecoder(r.Body).Decode(&st)
		r.Body.Close()
		if st.Upload.Status == "completed" {
			fileID = st.Upload.FileID
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if fileID == "" {
		t.Fatal("背景整檔校驗未在時間內完成")
	}

	// 3. 取得 Signed URL 並測試 HTTP Range (206 Partial Content) 與整檔 SHA-256 一致性
	resp = doAuthJSON(http.MethodPost, "/api/v1/files/"+fileID+"/download-ticket", map[string]string{"purpose": "download"})
	var ticket struct {
		URL string `json:"url"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&ticket)
	resp.Body.Close()

	rangeReq, _ := http.NewRequest(http.MethodGet, ts.URL+ticket.URL, nil)
	rangeReq.Header.Set("Range", "bytes=100-199")
	rangeResp, err := client.Do(rangeReq)
	if err != nil || rangeResp.StatusCode != http.StatusPartialContent {
		t.Fatalf("HTTP Range 下載應回傳 206，實際=%v err=%v", rangeResp.StatusCode, err)
	}
	partBytes, _ := io.ReadAll(rangeResp.Body)
	rangeResp.Body.Close()
	if !bytes.Equal(partBytes, rawFile[100:200]) {
		t.Fatal("HTTP Range 下載區段內容與原始檔案不一致")
	}

	fullResp, err := client.Get(ts.URL + ticket.URL)
	if err != nil || fullResp.StatusCode != http.StatusOK {
		t.Fatalf("整檔下載失敗: %v", err)
	}
	dlBytes, _ := io.ReadAll(fullResp.Body)
	fullResp.Body.Close()
	dlSum := sha256.Sum256(dlBytes)
	if hex.EncodeToString(dlSum[:]) != origSHA {
		t.Fatal("整檔下載 SHA-256 與原始上傳檔案不一致")
	}

	// 4. 測試公開分享 + 密碼驗證
	resp = doAuthJSON(http.MethodPost, "/api/v1/shares", map[string]any{
		"share_type":     "file",
		"drive_id":       driveID,
		"file_id":        fileID,
		"password":       "secret99",
		"allow_download": true,
	})
	var shareResp struct {
		Share struct {
			ID    string `json:"id"`
			Token string `json:"token"`
		} `json:"share"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&shareResp)
	resp.Body.Close()

	badPwBody, _ := json.Marshal(map[string]string{"password": "wrong"})
	badResp, _ := http.Post(ts.URL+"/api/v1/public/shares/"+shareResp.Share.Token+"/ticket", "application/json", bytes.NewReader(badPwBody))
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("錯誤分享密碼應回傳 401，實際=%d", badResp.StatusCode)
	}

	okPwBody, _ := json.Marshal(map[string]string{"password": "secret99"})
	okResp, _ := http.Post(ts.URL+"/api/v1/public/shares/"+shareResp.Share.Token+"/ticket", "application/json", bytes.NewReader(okPwBody))
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("正確分享密碼應回傳 200，實際=%d", okResp.StatusCode)
	}

	// 5. 測試 TOTP 2FA 設定、啟用與驗證
	resp = doAuthJSON(http.MethodPost, "/api/v1/auth/totp/setup", nil)
	var totpSetup struct {
		Secret string `json:"secret"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&totpSetup)
	resp.Body.Close()

	code, err := security.GenerateTOTPAt(totpSetup.Secret, time.Now())
	if err != nil {
		t.Fatalf("產生測試 TOTP 失敗: %v", err)
	}
	resp = doAuthJSON(http.MethodPost, "/api/v1/auth/totp/enable", map[string]string{"code": code})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("啟用 TOTP 失敗: %d", resp.StatusCode)
	}

	// 6. 測試資料庫熱備份與還原清單
	resp = doAuthJSON(http.MethodPost, "/api/v1/admin/backups/run", nil)
	var backupResp struct {
		Manifest struct {
			SHA256 string `json:"sha256"`
		} `json:"manifest"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&backupResp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || backupResp.Manifest.SHA256 == "" {
		t.Fatalf("執行資料庫備份失敗: status=%d sha=%s", resp.StatusCode, backupResp.Manifest.SHA256)
	}
}
