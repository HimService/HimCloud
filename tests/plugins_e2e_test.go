package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/automation"
	"github.com/mycloud/mycloud/internal/panel/eventbus"
	"github.com/mycloud/mycloud/internal/panel/events"
	httpapi "github.com/mycloud/mycloud/internal/panel/http"
	"github.com/mycloud/mycloud/internal/panel/nodes"
	"github.com/mycloud/mycloud/internal/panel/plugins"
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/pluginrpc"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// TestPanelPluginSubprocessEndToEnd 驗證真實獨立子行程範例插件的完整生命週期：
// 預設停用 -> 管理員審閱權限後啟用 -> JSON-RPC 握手 -> 事件派發 -> 反呼 host.kv.set -> action.invoke -> 設定熱更新 -> 安全停用。
func TestPanelPluginSubprocessEndToEnd(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	pluginsRoot := filepath.Join(tmp, "plugins")
	pluginDir := filepath.Join(pluginsRoot, "example-event-logger")
	binDir := filepath.Join(pluginDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. 編譯官方範例插件為符合當前 OS/Arch 的獨立執行檔
	binName := "plugin-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(binDir, binName)
	buildCmd := exec.Command("go", "build", "-o", binPath, "../plugins/example-event-logger")
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("編譯範例插件失敗: %v\n%s", err, string(out))
	}

	// 2. 複製 plugin.json 至臨時插件目錄
	manifestRaw, err := os.ReadFile(filepath.Join("..", "plugins", "example-event-logger", "plugin.json"))
	if err != nil {
		t.Fatalf("讀取範例 plugin.json 失敗: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), manifestRaw, 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. 初始化 Panel SQLite、EventBus 與 Plugin Manager
	store, err := panelsqlite.Open(ctx, filepath.Join(tmp, "panel.db"), 3000)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	bus := eventbus.New(nil)
	defer bus.Close()

	mgr := plugins.NewManager(config.PluginsConfig{
		Enabled:        true,
		Dir:            pluginsRoot,
		CallTimeoutSec: 10,
		MaxRestarts:    3,
	}, store, bus, nil)
	defer mgr.Close()

	if err := mgr.Start(ctx); err != nil {
		t.Fatalf("啟動 Plugin Manager 失敗: %v", err)
	}

	const pluginID = "com.mycloud.example-event-logger"

	// 4. 確認新放入目錄的插件預設為停用狀態
	view := mgr.Get(ctx, pluginID)
	if view == nil {
		t.Fatalf("應發現插件 %s", pluginID)
	}
	if view.Enabled || view.Status != plugins.StatusDisabled {
		t.Fatalf("新插件應預設停用，實際 enabled=%v status=%s", view.Enabled, view.Status)
	}

	// 5. 模擬管理員審閱所有宣告權限並啟用插件
	allCaps := make([]string, 0, len(view.Capabilities))
	for _, c := range view.Capabilities {
		allCaps = append(allCaps, c.ID)
	}
	view, err = mgr.Enable(ctx, pluginID, allCaps)
	if err != nil {
		t.Fatalf("核准權限後啟用真實子行程插件失敗: %v", err)
	}
	if !view.Enabled || view.Status != plugins.StatusRunning {
		t.Fatalf("預期插件為 running，實際 enabled=%v status=%s last_error=%s", view.Enabled, view.Status, view.LastError)
	}

	// 6. 發布真實領域事件，驗證插件處理並透過 host.kv.set 寫入 SQLite plugin_kv 表
	bus.PublishAsync(eventbus.Event{
		Topic:      eventbus.TopicFileUploaded,
		ActorID:    "user-e2e",
		ResourceID: "file-e2e-1",
		Payload:    map[string]any{"name": "report.pdf", "size_bytes": 1024},
	})

	deadline := time.Now().Add(5 * time.Second)
	var kvVal string
	var kvFound bool
	for time.Now().Before(deadline) {
		kvVal, kvFound, _ = store.GetPluginKV(ctx, pluginID, "event_count")
		if kvFound {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !kvFound || kvVal != "1" {
		t.Fatalf("預期插件透過 host.kv.set 寫入 event_count=1，實際 found=%v val=%q", kvFound, kvVal)
	}

	// 7. 熱更新設定並驗證 action.invoke 回傳新前綴與事件統計
	if _, err := mgr.UpdateConfig(ctx, pluginID, map[string]any{"log_prefix": "[HotReloaded]", "verbose": false}); err != nil {
		t.Fatalf("熱更新設定失敗: %v", err)
	}

	actRes, err := mgr.InvokeFileAction(ctx, pluginID, pluginrpc.ActionInvokeParams{
		ActionID: "stats",
		ActorID:  "user-e2e",
	})
	if err != nil {
		t.Fatalf("呼叫 action.invoke 失敗: %v", err)
	}
	if !actRes.OK {
		t.Fatalf("預期 action.invoke 回傳 ok=true")
	}
	rawData, _ := json.Marshal(actRes.Data)
	if actRes.Data["log_prefix"] != "[HotReloaded]" {
		t.Fatalf("預期熱更新後 log_prefix=[HotReloaded]，實際 data=%s", string(rawData))
	}

	// 8. 驗證停用可優雅關閉子行程
	view, err = mgr.Disable(ctx, pluginID)
	if err != nil {
		t.Fatalf("停用插件失敗: %v", err)
	}
	if view.Enabled || view.Status != plugins.StatusDisabled {
		t.Fatalf("預期停用後狀態為 disabled，實際 enabled=%v status=%s", view.Enabled, view.Status)
	}
}

// TestPanelHTTPServerWithPluginNoDeadlock 驗證完整 Panel HTTP 伺服器啟用真實子行程插件後，
// 併發請求登入、儀表板、插件清單、動作呼叫與停用皆不會發生任何死鎖或阻塞。
func TestPanelHTTPServerWithPluginNoDeadlock(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	pluginsRoot := filepath.Join(tmp, "plugins")
	pluginDir := filepath.Join(pluginsRoot, "example-event-logger")
	binDir := filepath.Join(pluginDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}

	binName := "plugin-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(binDir, binName)
	buildCmd := exec.Command("go", "build", "-o", binPath, "../plugins/example-event-logger")
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("編譯範例插件失敗: %v\n%s", err, string(out))
	}
	manifestRaw, err := os.ReadFile(filepath.Join("..", "plugins", "example-event-logger", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), manifestRaw, 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.App.DataDir = tmp
	cfg.Database.PanelDBPath = filepath.Join(tmp, "panel.db")
	cfg.Plugins.Enabled = true
	cfg.Plugins.Dir = pluginsRoot
	cfg.Security.SigningSecret = "0123456789abcdef0123456789abcdef"

	store, err := panelsqlite.Open(ctx, cfg.Database.PanelDBPath, 3000)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	signer, _ := security.NewTokenSigner(cfg.Security.SigningSecret)
	broker := events.NewBroker()
	defer broker.Close()
	authSvc := auth.NewService(store, cfg)
	nodeMgr := nodes.NewManager(store, broker, cfg.Security.SigningSecret, nil)
	defer nodeMgr.CloseAll()
	autoSvc := automation.NewService(store, cfg.Database.PanelDBPath, filepath.Join(tmp, "backups"), nil)

	srv := httpapi.NewServer(cfg, store, authSvc, nodeMgr, broker, signer, autoSvc, nil, nil, slog.Default())
	if err := srv.StartPlugins(ctx); err != nil {
		t.Fatalf("StartPlugins 失敗: %v", err)
	}
	defer srv.ClosePlugins()

	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	client := ts.Client()
	// 1. 初始化管理員
	initBody, _ := json.Marshal(map[string]any{
		"username": "admin",
		"email":    "admin@example.com",
		"password": "Password123!",
	})
	resp, err := client.Post(ts.URL+"/api/v1/setup/initialize", "application/json", bytes.NewReader(initBody))
	if err != nil || resp.StatusCode >= 300 {
		t.Fatalf("初始化失敗: err=%v status=%v", err, resp)
	}
	resp.Body.Close()

	// 2. 登入並取得 Cookie 與 CSRF Token
	loginBody, _ := json.Marshal(map[string]any{
		"identifier": "admin",
		"password":   "Password123!",
	})
	resp, err = client.Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("登入失敗: err=%v status=%d", err, resp.StatusCode)
	}
	cookies := resp.Cookies()
	var csrf string
	for _, c := range cookies {
		if c.Name == "mycloud_csrf" {
			csrf = c.Value
		}
	}
	resp.Body.Close()

	doReq := func(method, path string, body any) *http.Response {
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(method, ts.URL+path, rdr)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("HTTP %s %s 失敗: %v", method, path, err)
		}
		return res
	}

	// 3. 啟用插件
	const pluginID = "com.mycloud.example-event-logger"
	enRes := doReq("POST", "/api/v1/admin/plugins/"+pluginID+"/enable", map[string]any{
		"approved_capabilities": []string{
			"events.subscribe:file.uploaded",
			"events.subscribe:file.deleted",
			"events.subscribe:share.created",
			"events.subscribe:user.logged_in",
			"kv.storage",
		},
	})
	if enRes.StatusCode != 200 {
		t.Fatalf("啟用插件失敗: status=%d", enRes.StatusCode)
	}
	enRes.Body.Close()

	// 4. 併發發送 20 個請求（含登入觸發事件、查詢儀表板、查詢插件清單、呼叫插件動作）
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(4)
		go func() {
			defer wg.Done()
			r := doReq("GET", "/api/v1/admin/dashboard", nil)
			r.Body.Close()
		}()
		go func() {
			defer wg.Done()
			r := doReq("GET", "/api/v1/admin/plugins", nil)
			r.Body.Close()
		}()
		go func() {
			defer wg.Done()
			r := doReq("POST", "/api/v1/plugins/"+pluginID+"/actions/stats", map[string]any{})
			r.Body.Close()
		}()
		go func() {
			defer wg.Done()
			r, err := client.Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(loginBody))
			if err == nil {
				r.Body.Close()
			}
		}()
	}
	wg.Wait()

	// 5. 確認停用與重載都不阻塞
	disRes := doReq("POST", "/api/v1/admin/plugins/"+pluginID+"/disable", map[string]any{})
	if disRes.StatusCode != 200 {
		t.Fatalf("停用插件失敗: status=%d", disRes.StatusCode)
	}
	disRes.Body.Close()
}
