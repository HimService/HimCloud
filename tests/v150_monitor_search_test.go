package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestV150SearchPathAndNodeMonitoringMaintenanceDrain(t *testing.T) {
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

	signingSecret := "v150-test-signing-secret"
	signer, _ := security.NewTokenSigner(signingSecret)
	broker := events.NewBroker()
	authSvc := auth.NewService(panelStore, cfg)
	nodeMgr := nodes.NewManager(panelStore, broker, signingSecret, logger)
	autoSvc := automation.NewService(panelStore, cfg.Database.PanelDBPath, filepath.Join(tmpDir, "backups"), logger)
	nodeMgr.SetAlertHandler(autoSvc.NotifyDiscord)

	localNodeDB, err := nodedb.Open(ctx, filepath.Join(tmpDir, "node.db"), 5000)
	if err != nil {
		t.Fatalf("開啟 Node DB 失敗: %v", err)
	}
	defer localNodeDB.Close()
	localStorage, err := storage.NewManager(filepath.Join(tmpDir, "storage"), 50, 1)
	if err != nil {
		t.Fatalf("建立儲存失敗: %v", err)
	}
	localSvc := nodesvc.New("", "Local-TW", "TW", localNodeDB, localStorage, logger)
	localNode, err := nodeMgr.RegisterLocalNode(ctx, "Local-TW", "TW", "", 50, localSvc)
	if err != nil {
		t.Fatalf("註冊內建節點失敗: %v", err)
	}
	localSvc.SetNodeID(localNode.ID)
	localSvc.SetSigner(signer.ForNode(localNode.ID))

	panelSrv := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, autoSvc, localSvc, localSvc.Router(), logger)
	ts := httptest.NewServer(panelSrv.Router())
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}

	// 初始化管理員
	initBody, _ := json.Marshal(map[string]string{
		"site_name": "MyCloud V150",
		"username":  "admin",
		"email":     "admin@example.com",
		"password":  "AdminPass1234!",
	})
	resp, err := client.Post(ts.URL+"/api/v1/setup/initialize", "application/json", bytes.NewReader(initBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("初始化失敗: status=%v err=%v", resp.StatusCode, err)
	}
	var initOut struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&initOut)
	resp.Body.Close()

	// 取得預設硬碟
	drivesResp, _ := client.Get(ts.URL + "/api/v1/drives")
	var drivesOut struct {
		Drives []domain.Drive `json:"drives"`
	}
	_ = json.NewDecoder(drivesResp.Body).Decode(&drivesOut)
	drivesResp.Body.Close()
	drive := drivesOut.Drives[0]

	// 1. 建立多層資料夾 /Roblox/Backup/Place1.rbxl 並驗證搜尋結果帶完整路徑
	createFolder := func(parentID, name string) string {
		b, _ := json.Marshal(map[string]any{"drive_id": drive.ID, "parent_id": parentID, "name": name})
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/folders", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
		r, err := client.Do(req)
		if err != nil || r.StatusCode != http.StatusCreated {
			t.Fatalf("建立資料夾失敗: status=%v err=%v", r.StatusCode, err)
		}
		var out struct {
			File domain.FileNode `json:"file"`
		}
		_ = json.NewDecoder(r.Body).Decode(&out)
		r.Body.Close()
		return out.File.ID
	}
	robloxDir := createFolder("", "Roblox")
	backupDir := createFolder(robloxDir, "Backup")

	txtReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/files/text", strings.NewReader(fmt.Sprintf(`{"drive_id":%q,"parent_id":%q,"name":"Place1.rbxl","content":"rbxl-data"}`, drive.ID, backupDir)))
	txtReq.Header.Set("Content-Type", "application/json")
	txtReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	txtResp, err := client.Do(txtReq)
	if err != nil || txtResp.StatusCode != http.StatusCreated {
		t.Fatalf("建立測試檔失敗: status=%v err=%v", txtResp.StatusCode, err)
	}
	txtResp.Body.Close()

	searchResp, err := client.Get(ts.URL + "/api/v1/files/search?q=Place1")
	if err != nil || searchResp.StatusCode != http.StatusOK {
		t.Fatalf("搜尋失敗: status=%v err=%v", searchResp.StatusCode, err)
	}
	var searchOut struct {
		Files []domain.FileNode `json:"files"`
	}
	_ = json.NewDecoder(searchResp.Body).Decode(&searchOut)
	searchResp.Body.Close()
	if len(searchOut.Files) != 1 {
		t.Fatalf("預期搜尋到 1 筆結果，實際=%d", len(searchOut.Files))
	}
	expectedPath := "/" + drive.Name + "/Roblox/Backup/Place1.rbxl"
	if searchOut.Files[0].Path != expectedPath {
		t.Fatalf("搜尋結果路徑不符預期: 預期=%q 實際=%q", expectedPath, searchOut.Files[0].Path)
	}

	// 2. 驗證節點即時監控 API
	metResp, err := client.Get(ts.URL + "/api/v1/admin/nodes/" + localNode.ID + "/metrics")
	if err != nil || metResp.StatusCode != http.StatusOK {
		t.Fatalf("查詢節點監控指標失敗: status=%v err=%v", metResp.StatusCode, err)
	}
	var metOut struct {
		LatencyMs int64                   `json:"latency_ms"`
		History   []nodes.NodeMetricPoint `json:"history"`
		Drives    []domain.Drive          `json:"drives"`
	}
	_ = json.NewDecoder(metResp.Body).Decode(&metOut)
	metResp.Body.Close()
	if metOut.LatencyMs < 0 || len(metOut.History) == 0 || len(metOut.Drives) != 1 {
		t.Fatalf("節點監控回傳異常: latency=%d history=%d drives=%d", metOut.LatencyMs, len(metOut.History), len(metOut.Drives))
	}

	// 3. 驗證維護模式切換（開啟後禁止建立新上傳，關閉後恢復）
	toggleMaint := func(enable bool) {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admin/nodes/"+localNode.ID+"/maintenance", strings.NewReader(fmt.Sprintf(`{"maintenance_mode":%t}`, enable)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
		r, err := client.Do(req)
		if err != nil || r.StatusCode != http.StatusOK {
			t.Fatalf("切換維護模式失敗: status=%v err=%v", r.StatusCode, err)
		}
		r.Body.Close()
	}
	toggleMaint(true)

	upReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/uploads", strings.NewReader(fmt.Sprintf(`{"drive_id":%q,"file_name":"blocked.txt","total_bytes":10}`, drive.ID)))
	upReq.Header.Set("Content-Type", "application/json")
	upReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	upResp, _ := client.Do(upReq)
	upResp.Body.Close()
	if upResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("維護模式下應拒絕新檔案上傳 (503)，實際=%d", upResp.StatusCode)
	}
	toggleMaint(false)

	// 4. 建立第二台目標節點並驗證一鍵排空遷移 API
	createNodeBody, _ := json.Marshal(map[string]any{
		"name":             "JP-Target",
		"region":           "Japan",
		"public_url":       "https://jp-target.example.com",
		"storage_limit_gb": 100,
	})
	cnReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admin/nodes", bytes.NewReader(createNodeBody))
	cnReq.Header.Set("Content-Type", "application/json")
	cnReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	cnResp, _ := client.Do(cnReq)
	var cnOut struct {
		Node struct {
			ID string `json:"id"`
		} `json:"node"`
	}
	_ = json.NewDecoder(cnResp.Body).Decode(&cnOut)
	cnResp.Body.Close()

	drainReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admin/nodes/"+localNode.ID+"/drain", strings.NewReader(fmt.Sprintf(`{"target_node_id":%q}`, cnOut.Node.ID)))
	drainReq.Header.Set("Content-Type", "application/json")
	drainReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	drainResp, err := client.Do(drainReq)
	if err != nil || drainResp.StatusCode != http.StatusAccepted {
		t.Fatalf("啟動節點排空遷移失敗: status=%v err=%v", drainResp.StatusCode, err)
	}
	var drainOut struct {
		QueuedCount int `json:"queued_count"`
	}
	_ = json.NewDecoder(drainResp.Body).Decode(&drainOut)
	drainResp.Body.Close()
	if drainOut.QueuedCount != 1 {
		t.Fatalf("預期排入 1 顆硬碟遷移任務，實際=%d", drainOut.QueuedCount)
	}
}
