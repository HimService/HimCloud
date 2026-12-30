package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	nodedb "github.com/mycloud/mycloud/internal/node/db"
	nodesvc "github.com/mycloud/mycloud/internal/node/service"
	"github.com/mycloud/mycloud/internal/node/storage"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/nodes"
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestNodeEnrollmentPersistRestartAndHotSync(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	logger := logging.New("error", "text")

	panelStore, err := panelsqlite.Open(ctx, filepath.Join(tmpDir, "panel.db"), 5000)
	if err != nil {
		t.Fatalf("開啟 panel.db 失敗: %v", err)
	}
	defer panelStore.Close()

	masterSecret := "panel-master-secret-0123456789abcdef"
	nodeMgr := nodes.NewManager(panelStore, nil, masterSecret, logger)
	nodeMgr.SetGlobalTransferMode(config.TransferModeCloudflare)

	enrollToken := "test-enroll-token-abcdef1234567890"
	exp := time.Now().UTC().Add(30 * time.Minute)
	now := time.Now().UTC()
	panelNode := &domain.Node{
		ID:                   "node-tw-02",
		Name:                 "TW-02",
		Region:               "Taiwan",
		PublicURL:            "https://tw02.example.com",
		TransferMode:         "direct",
		Status:               domain.NodeStatusPending,
		AllowNewDrives:       true,
		StorageLimitBytes:    250 * 1024 * 1024 * 1024,
		StorageReservedBytes: 10 * 1024 * 1024 * 1024,
		ConfigVersion:        1,
		EnrollmentTokenHash:  security.SHA256Hex(enrollToken),
		EnrollmentExpiresAt:  &exp,
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	if err := panelStore.CreateNode(ctx, panelNode); err != nil {
		t.Fatalf("建立測試節點失敗: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/ws/node/v1", nodeMgr.HandleWS)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	nodeStore, err := nodedb.Open(ctx, filepath.Join(tmpDir, "node.db"), 5000)
	if err != nil {
		t.Fatalf("開啟 node.db 失敗: %v", err)
	}
	defer nodeStore.Close()

	storageMgr, err := storage.NewManager(filepath.Join(tmpDir, "storage"), 100, 5)
	if err != nil {
		t.Fatalf("初始化 storage 失敗: %v", err)
	}
	svc := nodesvc.New("", "", "", nodeStore, storageMgr, logger)

	nodeCfg := config.NodeConfig{
		PanelURL:          srv.URL,
		EnrollmentToken:   enrollToken,
		StorageReservedGB: 5,
	}

	// 1. 首次使用 enrollment_token 連線綁定
	runCtx1, cancel1 := context.WithCancel(ctx)
	client1 := NewClient(nodeCfg, svc, logger)
	done1 := make(chan struct{})
	go func() {
		defer close(done1)
		client1.Run(runCtx1)
	}()

	waitFor(t, 5*time.Second, func() bool {
		return client1.IsConnected() && svc.NodeID() == "node-tw-02" && svc.HasSigner()
	}, "首次綁定應成功連線並取得節點 ID 與專屬簽章器")

	// 驗證 Panel 下發的設定已持久化至 node.db 並熱套用至 StorageManager
	limitBytes, reservedBytes := storageMgr.Limits()
	if limitBytes != 250*1024*1024*1024 || reservedBytes != 10*1024*1024*1024 {
		t.Fatalf("Panel 下發的容量設定未套用: limit=%d reserved=%d", limitBytes, reservedBytes)
	}
	rawSnap, ok, err := nodeStore.GetMeta(ctx, metaKeyConfigSnapshot)
	if err != nil || !ok {
		t.Fatalf("node_config_snapshot 應持久化於 node.db: ok=%v err=%v", ok, err)
	}
	var savedSnap protocol.NodeConfigSnapshot
	if err := json.Unmarshal([]byte(rawSnap), &savedSnap); err != nil || savedSnap.TransferMode != "direct" || savedSnap.ConfigVersion != 1 {
		t.Fatalf("快取快照內容異常: %s", rawSnap)
	}

	// 2. 測試 Panel 修改節點設定後即時熱推送（CmdSyncConfig）
	panelNode.StorageLimitBytes = 500 * 1024 * 1024 * 1024
	panelNode.StorageReservedBytes = 2 * 1024 * 1024 * 1024 // 低於本機 5 GB 底線，應被本機底線保護
	panelNode.TransferMode = "cloudflare"
	panelNode.ConfigVersion = 2
	if err := panelStore.UpdateNode(ctx, panelNode); err != nil {
		t.Fatalf("更新 Panel 節點失敗: %v", err)
	}
	if err := nodeMgr.SyncNodeConfig(ctx, panelNode); err != nil {
		t.Fatalf("熱推送節點設定失敗: %v", err)
	}

	limitBytes, reservedBytes = storageMgr.Limits()
	if limitBytes != 500*1024*1024*1024 {
		t.Fatalf("熱更新後容量上限應為 500 GiB，實際=%d", limitBytes)
	}
	if reservedBytes != 5*1024*1024*1024 {
		t.Fatalf("本機保留空間底線 5 GiB 應生效，實際=%d", reservedBytes)
	}

	cancel1()
	<-done1

	// 3. 模擬 Node 重啟，且設定檔中「仍殘留舊的 enrollment_token」：應自動優先走 node.db 憑證成功重連！
	svc2 := nodesvc.New("", "", "", nodeStore, storageMgr, logger)
	cachedID, cachedVer := svc2.LoadCachedConfig(ctx, 5*1024*1024*1024)
	if cachedID != "node-tw-02" || cachedVer != 2 || !svc2.HasSigner() {
		t.Fatalf("Offline-First 載入快取失敗: id=%s ver=%d hasSigner=%v", cachedID, cachedVer, svc2.HasSigner())
	}

	runCtx2, cancel2 := context.WithCancel(ctx)
	client2 := NewClient(nodeCfg, svc2, logger) // 故意保留舊 EnrollmentToken
	done2 := make(chan struct{})
	go func() {
		defer close(done2)
		client2.Run(runCtx2)
	}()

	waitFor(t, 5*time.Second, func() bool {
		return client2.IsConnected()
	}, "即使殘留舊 enrollment_token，重啟後仍應使用 node.db 憑證成功重連")

	cancel2()
	<-done2
}

func TestExpiredEnrollmentTokenRejected(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	logger := logging.New("error", "text")

	panelStore, err := panelsqlite.Open(ctx, filepath.Join(tmpDir, "panel.db"), 5000)
	if err != nil {
		t.Fatalf("開啟 panel.db 失敗: %v", err)
	}
	defer panelStore.Close()

	nodeMgr := nodes.NewManager(panelStore, nil, "panel-master-secret-0123456789abcdef", logger)
	enrollToken := "expired-enroll-token-1234567890"
	expiredAt := time.Now().UTC().Add(-5 * time.Minute)
	now := time.Now().UTC()
	if err := panelStore.CreateNode(ctx, &domain.Node{
		ID:                  "node-expired",
		Name:                "EXP-01",
		Region:              "Taiwan",
		Status:              domain.NodeStatusPending,
		AllowNewDrives:      true,
		StorageLimitBytes:   100 * 1024 * 1024 * 1024,
		ConfigVersion:       1,
		EnrollmentTokenHash: security.SHA256Hex(enrollToken),
		EnrollmentExpiresAt: &expiredAt,
		CreatedAt:           now,
		UpdatedAt:           now,
	}); err != nil {
		t.Fatalf("建立過期測試節點失敗: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/ws/node/v1", nodeMgr.HandleWS)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	nodeStore, err := nodedb.Open(ctx, filepath.Join(tmpDir, "node.db"), 5000)
	if err != nil {
		t.Fatalf("開啟 node.db 失敗: %v", err)
	}
	defer nodeStore.Close()
	storageMgr, _ := storage.NewManager(filepath.Join(tmpDir, "storage"), 100, 5)
	svc := nodesvc.New("", "", "", nodeStore, storageMgr, logger)

	client := NewClient(config.NodeConfig{
		PanelURL:        srv.URL,
		EnrollmentToken: enrollToken,
	}, svc, logger)

	err = client.connectAndServe(ctx)
	if err == nil {
		t.Fatal("過期的 enrollment_token 應被 Panel 拒絕")
	}
}

func TestPanelConnectionWarnings(t *testing.T) {
	if w := config.CheckPanelConnectionWarnings("https://drive.example.com", false); len(w) != 0 {
		t.Fatalf("HTTPS 連線不應產生警告: %v", w)
	}
	if w := config.CheckPanelConnectionWarnings("http://localhost:8080", false); len(w) != 0 {
		t.Fatalf("本機 localhost HTTP 不應產生警告: %v", w)
	}
	if w := config.CheckPanelConnectionWarnings("http://drive.example.com", false); len(w) == 0 {
		t.Fatal("公網明文 HTTP 應產生安全警告")
	}
	if w := config.CheckPanelConnectionWarnings("https://drive.example.com", true); len(w) == 0 {
		t.Fatal("啟用 tls_insecure 應產生安全警告")
	}
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("逾時：%s", msg)
}
