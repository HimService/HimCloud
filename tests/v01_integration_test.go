package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/node/control"
	nodedb "github.com/mycloud/mycloud/internal/node/db"
	nodesvc "github.com/mycloud/mycloud/internal/node/service"
	"github.com/mycloud/mycloud/internal/node/storage"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/events"
	httpapi "github.com/mycloud/mycloud/internal/panel/http"
	"github.com/mycloud/mycloud/internal/panel/nodes"
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestV01EndToEndSetupAuthAndRemoteNodeWSS(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tmpDir := t.TempDir()
	logger := logging.New("error", "text")

	cfg := config.Default()
	cfg.Database.PanelDBPath = filepath.Join(tmpDir, "panel.db")
	cfg.Node.DBPath = filepath.Join(tmpDir, "local-node.db")
	cfg.Node.StoragePath = filepath.Join(tmpDir, "local-storage")
	cfg.Security.SigningSecret = "0123456789abcdef0123456789abcdef"

	// 1. 啟動 Panel + LocalNode (All-in-One)
	panelStore, err := panelsqlite.Open(ctx, cfg.Database.PanelDBPath, 5000)
	if err != nil {
		t.Fatalf("開啟 Panel DB 失敗: %v", err)
	}
	defer panelStore.Close()

	localNodeStore, err := nodedb.Open(ctx, cfg.Node.DBPath, 5000)
	if err != nil {
		t.Fatalf("開啟 LocalNode DB 失敗: %v", err)
	}
	defer localNodeStore.Close()

	localStorage, err := storage.NewManager(cfg.Node.StoragePath, 100, 5)
	if err != nil {
		t.Fatalf("建立 LocalNode 儲存失敗: %v", err)
	}

	broker := events.NewBroker()
	authSvc := auth.NewService(panelStore, cfg)
	nodeMgr := nodes.NewManager(panelStore, broker, cfg.Security.SigningSecret, logger)

	signer, _ := security.NewTokenSigner(cfg.Security.SigningSecret)
	localSvc := nodesvc.New("", "TW-Local", "Taiwan", localNodeStore, localStorage, logger)
	localSvc.SetSigner(signer)
	localNode, err := nodeMgr.RegisterLocalNode(ctx, "TW-Local", "Taiwan", "http://localhost:8080", 100, localSvc)
	if err != nil {
		t.Fatalf("註冊內建節點失敗: %v", err)
	}
	localSvc.SetNodeID(localNode.ID)

	srv := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, nil, localSvc, localSvc.Router(), logger)
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	// 2. 檢查尚未初始化狀態
	resp, err := client.Get(ts.URL + "/api/v1/setup/status")
	if err != nil {
		t.Fatalf("GET /setup/status 失敗: %v", err)
	}
	var setupStatus struct {
		Initialized bool `json:"initialized"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&setupStatus)
	resp.Body.Close()
	if setupStatus.Initialized {
		t.Fatal("新資料庫不應為已初始化狀態")
	}

	// 3. 執行初始化安裝精靈建立首位管理員
	initBody, _ := json.Marshal(map[string]string{
		"site_name": "MyCloud Test",
		"username":  "admin",
		"email":     "admin@example.com",
		"password":  "AdminPass1234!",
	})
	resp, err = client.Post(ts.URL+"/api/v1/setup/initialize", "application/json", bytes.NewReader(initBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("初始化失敗: status=%v err=%v", resp.StatusCode, err)
	}
	var initResp struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&initResp)
	resp.Body.Close()
	if initResp.CSRFToken == "" {
		t.Fatal("初始化後應回傳 csrf_token")
	}

	// 4. 驗證 CSRF 防護：沒有帶 X-CSRF-Token 呼叫寫入型 API 應被拒絕 (403)
	createNodeBody, _ := json.Marshal(map[string]any{
		"name":             "TW-02",
		"region":           "Taiwan",
		"public_url":       "https://tw02-drive.example.com",
		"storage_limit_gb": 500,
	})
	reqNoCSRF, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admin/nodes", bytes.NewReader(createNodeBody))
	reqNoCSRF.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(reqNoCSRF)
	if err != nil {
		t.Fatalf("測試 CSRF 失敗: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("缺少 CSRF Token 應回傳 403，實際=%d", resp.StatusCode)
	}

	// 5. 攜帶 CSRF Token 建立外部節點並取得一次性 Enrollment Token
	reqWithCSRF, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admin/nodes", bytes.NewReader(createNodeBody))
	reqWithCSRF.Header.Set("Content-Type", "application/json")
	reqWithCSRF.Header.Set(auth.CSRFHeaderName, initResp.CSRFToken)
	resp, err = client.Do(reqWithCSRF)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("建立外部節點失敗: status=%v err=%v", resp.StatusCode, err)
	}
	var createdNodeResp struct {
		Node struct {
			ID string `json:"id"`
		} `json:"node"`
		EnrollmentToken string `json:"enrollment_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&createdNodeResp)
	resp.Body.Close()
	if createdNodeResp.EnrollmentToken == "" {
		t.Fatal("建立外部節點應回傳一次性 enrollment_token")
	}

	// 6. 啟動獨立外部 Node 並主動透過 WebSocket 回連 Panel
	remoteDB, err := nodedb.Open(ctx, filepath.Join(tmpDir, "remote-node.db"), 5000)
	if err != nil {
		t.Fatalf("開啟 RemoteNode DB 失敗: %v", err)
	}
	defer remoteDB.Close()

	remoteStorage, err := storage.NewManager(filepath.Join(tmpDir, "remote-storage"), 500, 10)
	if err != nil {
		t.Fatalf("建立 RemoteNode 儲存失敗: %v", err)
	}

	remoteSvc := nodesvc.New("", "TW-02", "Taiwan", remoteDB, remoteStorage, logger)
	wsClient := control.NewClient(config.NodeConfig{
		Name:            "TW-02",
		Region:          "Taiwan",
		PanelURL:        ts.URL,
		PublicURL:       "https://tw02-drive.example.com",
		EnrollmentToken: createdNodeResp.EnrollmentToken,
	}, remoteSvc, logger)
	go wsClient.Run(ctx)

	// 等待外部節點完成 WSS 連線與註冊
	deadline := time.Now().Add(5 * time.Second)
	var remoteClientOk bool
	for time.Now().Before(deadline) {
		nc, err := nodeMgr.ClientForNode(createdNodeResp.Node.ID)
		if err == nil {
			stats, err := nc.GetStats(ctx)
			if err != nil {
				t.Fatalf("透過 WSS RemoteNodeClient 下發 GetStats 指令失敗: %v", err)
			}
			if stats.Version != nodesvc.AppVersion {
				t.Fatalf("預期節點版本=%s，實際=%s", nodesvc.AppVersion, stats.Version)
			}
			remoteClientOk = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !remoteClientOk {
		t.Fatal("外部節點未能在時間內完成 WSS 主動回連與註冊")
	}

	// 7. 驗證 All-in-One 內建 Node HTTP 健康檢查端點可存取
	resp, err = client.Get(ts.URL + "/node/api/v1/health")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("內建 Node 健康檢查失敗: status=%v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()
}
