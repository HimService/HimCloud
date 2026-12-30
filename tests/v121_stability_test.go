package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/node/control"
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
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/security"
	"github.com/mycloud/mycloud/internal/shared/version"
	"github.com/mycloud/mycloud/internal/syncclient"
)

func TestV121UnifiedVersionAndRemoteInlineEditAndS3(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tmpDir := t.TempDir()
	logger := logging.New("error", "text")

	cfg := config.Default()
	cfg.App.Mode = config.ModeAllInOne
	cfg.App.DataDir = tmpDir
	cfg.Database.PanelDBPath = filepath.Join(tmpDir, "panel.db")

	panelStore, err := panelsqlite.Open(ctx, cfg.Database.PanelDBPath, 5000)
	if err != nil {
		t.Fatalf("開啟 Panel DB 失敗: %v", err)
	}
	defer panelStore.Close()

	signingSecret := "v121-test-signing-secret"
	signer, _ := security.NewTokenSigner(signingSecret)
	broker := events.NewBroker()
	authSvc := auth.NewService(panelStore, cfg)
	nodeMgr := nodes.NewManager(panelStore, broker, signingSecret, logger)
	autoSvc := automation.NewService(panelStore, cfg.Database.PanelDBPath, filepath.Join(tmpDir, "backups"), logger)

	localNodeDB, err := nodedb.Open(ctx, filepath.Join(tmpDir, "local-node.db"), 5000)
	if err != nil {
		t.Fatalf("開啟內建 Node DB 失敗: %v", err)
	}
	defer localNodeDB.Close()

	localStorage, err := storage.NewManager(filepath.Join(tmpDir, "local-storage"), 50, 1)
	if err != nil {
		t.Fatalf("建立內建儲存空間失敗: %v", err)
	}
	localSvc := nodesvc.New("", "Local", "TW", localNodeDB, localStorage, logger)
	localNode, err := nodeMgr.RegisterLocalNode(ctx, "Local", "TW", "", 50, localSvc)
	if err != nil {
		t.Fatalf("註冊內建節點失敗: %v", err)
	}
	localSvc.SetNodeID(localNode.ID)
	localSvc.SetSigner(signer.ForNode(localNode.ID))

	panelSrv := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, autoSvc, localSvc, localSvc.Router(), logger)
	ts := httptest.NewServer(panelSrv.Router())
	defer ts.Close()

	// 1. 驗證全系統版本號統一（Panel、Node、shared/version）
	if httpapi.PanelVersion != version.Version || nodesvc.AppVersion != version.Version {
		t.Fatalf("版本號未統一: Panel=%s Node=%s Shared=%s", httpapi.PanelVersion, nodesvc.AppVersion, version.Version)
	}
	resp, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatalf("查詢 /health 失敗: %v", err)
	}
	var healthResp struct {
		Version string `json:"version"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&healthResp)
	resp.Body.Close()
	if healthResp.Version != version.Version {
		t.Fatalf("/health 版本不符: 預期=%s 實際=%s", version.Version, healthResp.Version)
	}

	// 2. 初始化管理員
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	initBody, _ := json.Marshal(map[string]string{
		"site_name": "MyCloud V121",
		"username":  "admin",
		"email":     "admin@example.com",
		"password":  "AdminPass1234!",
	})
	resp, err = client.Post(ts.URL+"/api/v1/setup/initialize", "application/json", bytes.NewReader(initBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("初始化管理員失敗: status=%v err=%v", resp.StatusCode, err)
	}
	var initOut struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&initOut)
	resp.Body.Close()

	// 3. 建立外部節點並啟動獨立 WSS Node 連線
	createNodeBody, _ := json.Marshal(map[string]any{
		"name":             "JP-Remote-01",
		"region":           "Japan",
		"public_url":       "https://jp01.example.com",
		"storage_limit_gb": 100,
	})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admin/nodes", bytes.NewReader(createNodeBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	resp, err = client.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("建立外部節點失敗: status=%v err=%v", resp.StatusCode, err)
	}
	var nodeOut struct {
		Node struct {
			ID string `json:"id"`
		} `json:"node"`
		EnrollmentToken string `json:"enrollment_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&nodeOut)
	resp.Body.Close()

	remoteDB, err := nodedb.Open(ctx, filepath.Join(tmpDir, "remote-node.db"), 5000)
	if err != nil {
		t.Fatalf("開啟遠端 Node DB 失敗: %v", err)
	}
	defer remoteDB.Close()
	remoteStorage, err := storage.NewManager(filepath.Join(tmpDir, "remote-storage"), 100, 1)
	if err != nil {
		t.Fatalf("建立遠端儲存失敗: %v", err)
	}
	remoteSvc := nodesvc.New("", "JP-Remote-01", "Japan", remoteDB, remoteStorage, logger)
	wsClient := control.NewClient(config.NodeConfig{
		Name:            "JP-Remote-01",
		Region:          "Japan",
		PanelURL:        ts.URL,
		PublicURL:       "https://jp01.example.com",
		EnrollmentToken: nodeOut.EnrollmentToken,
	}, remoteSvc, logger)
	go wsClient.Run(ctx)

	// 等待外部節點上線
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := nodeMgr.ClientForNode(nodeOut.Node.ID); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := nodeMgr.ClientForNode(nodeOut.Node.ID); err != nil {
		t.Fatalf("外部節點未在時間內完成連線: %v", err)
	}

	// 4. 在外部節點建立硬碟與初始文字檔，驗證線上編輯 PUT /api/v1/files/{id}/content 不再回傳 501
	now := time.Now().UTC()
	remoteDrive := &domain.Drive{
		ID:          uuid.NewString(),
		OwnerUserID: initOut.User.ID,
		NodeID:      nodeOut.Node.ID,
		Name:        "日本遠端硬碟",
		QuotaBytes:  10 * 1024 * 1024 * 1024,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := panelStore.CreateDrive(ctx, remoteDrive); err != nil {
		t.Fatalf("建立遠端硬碟失敗: %v", err)
	}
	origObjID, origSHA, err := remoteSvc.SaveInlineObject(ctx, remoteDrive.ID, []byte("v1-content"))
	if err != nil {
		t.Fatalf("建立遠端初始物件失敗: %v", err)
	}
	fileNode := &domain.FileNode{
		ID:        uuid.NewString(),
		DriveID:   remoteDrive.ID,
		Name:      "readme.txt",
		IsDir:     false,
		MimeType:  "text/plain",
		SizeBytes: int64(len("v1-content")),
		ObjectID:  origObjID,
		SHA256:    origSHA,
		CreatedBy: initOut.User.ID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := panelStore.CreateFile(ctx, fileNode); err != nil {
		t.Fatalf("建立遠端檔案中繼資料失敗: %v", err)
	}

	editReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/files/"+fileNode.ID+"/content", strings.NewReader("v2-updated-on-remote-node"))
	editReq.Header.Set("Content-Type", "text/plain")
	editReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	editResp, err := client.Do(editReq)
	if err != nil {
		t.Fatalf("遠端節點線上編輯請求失敗: %v", err)
	}
	bodyBytes, _ := io.ReadAll(editResp.Body)
	editResp.Body.Close()
	if editResp.StatusCode != http.StatusOK {
		t.Fatalf("遠端節點線上編輯應回傳 200 OK（不可再回 501），實際=%d body=%s", editResp.StatusCode, string(bodyBytes))
	}

	updatedFile, err := panelStore.GetFileByID(ctx, fileNode.ID)
	if err != nil {
		t.Fatalf("查詢更新後檔案失敗: %v", err)
	}
	if updatedFile.ObjectID == origObjID || updatedFile.SizeBytes != int64(len("v2-updated-on-remote-node")) {
		t.Fatalf("遠端節點線上編輯未更新物件或大小: obj=%s size=%d", updatedFile.ObjectID, updatedFile.SizeBytes)
	}

	// 5. 建立個人 API Key 並驗證遠端節點 S3 PUT 不再回傳 501
	keyReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/api-keys", strings.NewReader(`{"name":"s3-remote-test"}`))
	keyReq.Header.Set("Content-Type", "application/json")
	keyReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	keyResp, err := client.Do(keyReq)
	if err != nil || keyResp.StatusCode != http.StatusCreated {
		t.Fatalf("建立 API Key 失敗: status=%v err=%v", keyResp.StatusCode, err)
	}
	var keyOut struct {
		RawKey string `json:"raw_key"`
	}
	_ = json.NewDecoder(keyResp.Body).Decode(&keyOut)
	keyResp.Body.Close()

	s3Req, _ := http.NewRequest(http.MethodPut, ts.URL+"/s3/"+remoteDrive.ID+"/backup/db.sql", strings.NewReader("-- remote s3 backup"))
	s3Req.Header.Set("Authorization", "Bearer "+keyOut.RawKey)
	s3Resp, err := client.Do(s3Req)
	if err != nil {
		t.Fatalf("遠端 S3 PUT 請求失敗: %v", err)
	}
	s3Body, _ := io.ReadAll(s3Resp.Body)
	s3Resp.Body.Close()
	if s3Resp.StatusCode != http.StatusOK {
		t.Fatalf("遠端 S3 PUT 應回傳 200 OK（不可再回 501），實際=%d body=%s", s3Resp.StatusCode, string(s3Body))
	}
	if s3Resp.Header.Get("ETag") == "" {
		t.Fatal("遠端 S3 PUT 應回傳 ETag")
	}
}

func TestV121SyncClientSubfoldersAndConflictProtection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tmpDir := t.TempDir()
	logger := logging.New("error", "text")

	cfg := config.Default()
	cfg.App.Mode = config.ModeAllInOne
	cfg.App.DataDir = tmpDir
	cfg.Database.PanelDBPath = filepath.Join(tmpDir, "panel.db")

	panelStore, err := panelsqlite.Open(ctx, cfg.Database.PanelDBPath, 5000)
	if err != nil {
		t.Fatalf("開啟 Panel DB 失敗: %v", err)
	}
	defer panelStore.Close()

	signingSecret := "v121-sync-signing-secret"
	signer, _ := security.NewTokenSigner(signingSecret)
	broker := events.NewBroker()
	authSvc := auth.NewService(panelStore, cfg)
	nodeMgr := nodes.NewManager(panelStore, broker, signingSecret, logger)
	autoSvc := automation.NewService(panelStore, cfg.Database.PanelDBPath, filepath.Join(tmpDir, "backups"), logger)

	localNodeDB, err := nodedb.Open(ctx, filepath.Join(tmpDir, "node.db"), 5000)
	if err != nil {
		t.Fatalf("開啟 Node DB 失敗: %v", err)
	}
	defer localNodeDB.Close()

	localStorage, err := storage.NewManager(filepath.Join(tmpDir, "storage"), 50, 1)
	if err != nil {
		t.Fatalf("建立儲存失敗: %v", err)
	}
	localSvc := nodesvc.New("", "Local", "TW", localNodeDB, localStorage, logger)
	localNode, err := nodeMgr.RegisterLocalNode(ctx, "Local", "TW", "", 50, localSvc)
	if err != nil {
		t.Fatalf("註冊本機節點失敗: %v", err)
	}
	localSvc.SetNodeID(localNode.ID)
	localSvc.SetSigner(signer.ForNode(localNode.ID))

	panelSrv := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, autoSvc, localSvc, localSvc.Router(), logger)
	localSvc.SetCallbacks(panelSrv.HandleNodeUploadCompleted, nil)

	ts := httptest.NewServer(panelSrv.Router())
	defer ts.Close()

	// 初始化管理員並建立 API Key
	jar, _ := cookiejar.New(nil)
	httpClient := &http.Client{Jar: jar, Timeout: 15 * time.Second}
	initBody, _ := json.Marshal(map[string]string{
		"site_name": "MyCloud Sync Test",
		"username":  "admin",
		"email":     "admin@example.com",
		"password":  "AdminPass1234!",
	})
	resp, err := httpClient.Post(ts.URL+"/api/v1/setup/initialize", "application/json", bytes.NewReader(initBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("初始化失敗: status=%v err=%v", resp.StatusCode, err)
	}
	var initOut struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&initOut)
	resp.Body.Close()

	// 取得預設硬碟 ID
	drivesResp, err := httpClient.Get(ts.URL + "/api/v1/drives")
	if err != nil {
		t.Fatalf("查詢硬碟失敗: %v", err)
	}
	var drivesOut struct {
		Drives []domain.Drive `json:"drives"`
	}
	_ = json.NewDecoder(drivesResp.Body).Decode(&drivesOut)
	drivesResp.Body.Close()
	if len(drivesOut.Drives) == 0 {
		t.Fatal("初始化後應至少有一顆預設硬碟")
	}
	driveID := drivesOut.Drives[0].ID

	// 建立 API Key
	keyReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/api-keys", strings.NewReader(`{"name":"sync-test-key"}`))
	keyReq.Header.Set("Content-Type", "application/json")
	keyReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	keyResp, err := httpClient.Do(keyReq)
	if err != nil || keyResp.StatusCode != http.StatusCreated {
		t.Fatalf("建立 API Key 失敗: status=%v err=%v", keyResp.StatusCode, err)
	}
	var keyOut struct {
		RawKey string `json:"raw_key"`
	}
	_ = json.NewDecoder(keyResp.Body).Decode(&keyOut)
	keyResp.Body.Close()

	// 準備本機同步目錄（包含兩層子資料夾）
	syncDir := filepath.Join(tmpDir, "sync-local")
	subDir := filepath.Join(syncDir, "docs", "nested")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("建立本機子目錄失敗: %v", err)
	}
	localNotePath := filepath.Join(subDir, "note.txt")
	if err := os.WriteFile(localNotePath, []byte("initial-note-v1"), 0o644); err != nil {
		t.Fatalf("寫入測試檔失敗: %v", err)
	}

	fixedTime := time.Date(2026, 12, 28, 12, 30, 0, 0, time.UTC)
	sc, err := syncclient.New(syncclient.Config{
		PanelURL:       ts.URL,
		APIKey:         keyOut.RawKey,
		DriveID:        driveID,
		SyncDir:        syncDir,
		ConflictPolicy: syncclient.ConflictKeepBoth,
		NowFunc:        func() time.Time { return fixedTime },
	})
	if err != nil {
		t.Fatalf("建立 syncclient 失敗: %v", err)
	}

	// 1. 首次同步：驗證本機多層子資料夾與檔案皆成功上傳至雲端
	sum1, err := sc.SyncOnce(ctx)
	if err != nil {
		t.Fatalf("首次同步失敗: %v", err)
	}
	if sum1.FoldersCreated != 2 || sum1.Uploaded != 1 {
		t.Fatalf("首次同步統計不符預期: got=%+v (預期 FoldersCreated=2, Uploaded=1)", sum1)
	}

	// 驗證雲端資料夾結構與檔案確實存在
	rootFiles, err := panelStore.ListFiles(ctx, driveID, "", false)
	if err != nil || len(rootFiles) != 1 || !rootFiles[0].IsDir || rootFiles[0].Name != "docs" {
		t.Fatalf("雲端根目錄應建立 docs 資料夾: files=%+v err=%v", rootFiles, err)
	}
	docsChildren, _ := panelStore.ListFiles(ctx, driveID, rootFiles[0].ID, false)
	if len(docsChildren) != 1 || !docsChildren[0].IsDir || docsChildren[0].Name != "nested" {
		t.Fatalf("雲端 docs 下應建立 nested 資料夾: files=%+v", docsChildren)
	}
	nestedChildren, _ := panelStore.ListFiles(ctx, driveID, docsChildren[0].ID, false)
	if len(nestedChildren) != 1 || nestedChildren[0].Name != "note.txt" {
		t.Fatalf("雲端 nested 下應存在 note.txt: files=%+v", nestedChildren)
	}
	remoteNoteID := nestedChildren[0].ID

	// 2. 模擬雙邊同時修改 note.txt -> 驗證衝突保護（不覆蓋雲端，產生衝突副本保留雙方版本）
	// 2a. 雲端線上編輯 note.txt
	cloudEditReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/files/"+remoteNoteID+"/content", strings.NewReader("cloud-edited-v2"))
	cloudEditReq.Header.Set("Content-Type", "text/plain")
	cloudEditReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	cloudEditResp, err := httpClient.Do(cloudEditReq)
	if err != nil || cloudEditResp.StatusCode != http.StatusOK {
		t.Fatalf("雲端編輯失敗: status=%v err=%v", cloudEditResp.StatusCode, err)
	}
	cloudEditResp.Body.Close()

	// 2b. 本機同時修改 note.txt 為不同內容
	if err := os.WriteFile(localNotePath, []byte("local-edited-v2"), 0o644); err != nil {
		t.Fatalf("修改本機檔案失敗: %v", err)
	}

	sum2, err := sc.SyncOnce(ctx)
	if err != nil {
		t.Fatalf("第二次同步（衝突測試）失敗: %v", err)
	}
	if sum2.Conflicts != 1 {
		t.Fatalf("預期偵測到 1 次衝突，實際=%+v", sum2)
	}

	// 驗證本機 note.txt 已同步為雲端內容（保護雲端修改不遺失）
	gotOriginal, err := os.ReadFile(localNotePath)
	if err != nil {
		t.Fatalf("讀取本機 note.txt 失敗: %v", err)
	}
	if string(gotOriginal) != "cloud-edited-v2" {
		t.Fatalf("衝突保護後本機原檔應為雲端版本，實際=%q", string(gotOriginal))
	}

	// 驗證本機與雲端皆保存了衝突副本 note.conflict-20261228-123000.txt
	conflictPath := filepath.Join(subDir, "note.conflict-20261228-123000.txt")
	gotConflict, err := os.ReadFile(conflictPath)
	if err != nil {
		t.Fatalf("應產生本機衝突副本 %s: %v", conflictPath, err)
	}
	if string(gotConflict) != "local-edited-v2" {
		t.Fatalf("本機衝突副本內容應保留本機修改，實際=%q", string(gotConflict))
	}

	nestedAfter, _ := panelStore.ListFiles(ctx, driveID, docsChildren[0].ID, false)
	if len(nestedAfter) != 2 {
		t.Fatalf("雲端 nested 目錄應同時保留原檔與衝突副本（共 2 檔），實際=%d (%+v)", len(nestedAfter), nestedAfter)
	}
}
