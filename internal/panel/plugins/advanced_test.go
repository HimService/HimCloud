package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/panel/eventbus"
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/pluginrpc"
)

type interceptRuntime struct {
	fakeRuntime
	denyReason string
}

func (r *interceptRuntime) Call(ctx context.Context, method string, params any, result any) error {
	if method == pluginrpc.MethodHookIntercept {
		if out, ok := result.(*pluginrpc.InterceptResult); ok {
			if r.denyReason != "" {
				out.Allow = false
				out.Reason = r.denyReason
			} else {
				out.Allow = true
			}
			return nil
		}
	}
	if method == pluginrpc.MethodPluginPing {
		return nil
	}
	if method == pluginrpc.MethodWebhookReceive {
		if out, ok := result.(*pluginrpc.WebhookReceiveResult); ok {
			out.Status = 200
			out.Body = map[string]any{"received": true}
			return nil
		}
	}
	return r.fakeRuntime.Call(ctx, method, params, result)
}

func buildTestPluginZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInstallZipSlipProtectionAndUninstall(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	store, err := panelsqlite.Open(ctx, filepath.Join(tmp, "panel.db"), 3000)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	mgr := NewManager(config.PluginsConfig{
		Enabled: true,
		Dir:     filepath.Join(tmp, "plugins"),
	}, store, eventbus.New(nil), nil)
	defer mgr.Close()

	// 1. Zip Slip 惡意壓縮包必須被拒絕
	badZip := buildTestPluginZip(t, map[string]string{
		"../evil.txt": "pwned",
	})
	if _, err := mgr.InstallZip(ctx, bytes.NewReader(badZip), int64(len(badZip))); err == nil {
		t.Fatal("預期 Zip Slip 壓縮包必須被拒絕")
	}

	// 2. 合法插件包安裝後必須維持預設停用狀態
	goodZip := buildTestPluginZip(t, map[string]string{
		"plugin.json": `{
			"id": "com.test.zip-plugin",
			"name": "ZIP 安裝測試",
			"version": "1.2.3",
			"runtime": "process",
			"entrypoint": { "default": "bin/run" },
			"capabilities": ["kv.storage"]
		}`,
		"bin/run": "stub",
	})
	view, err := mgr.InstallZip(ctx, bytes.NewReader(goodZip), int64(len(goodZip)))
	if err != nil {
		t.Fatalf("合法插件包安裝失敗: %v", err)
	}
	if view.Enabled || view.Status != StatusDisabled {
		t.Fatalf("ZIP 安裝後必須預設停用，實際 enabled=%v status=%s", view.Enabled, view.Status)
	}

	// 3. 驗證卸載會徹底刪除目錄與資料庫紀錄
	if err := mgr.Uninstall(ctx, "com.test.zip-plugin"); err != nil {
		t.Fatalf("Uninstall 失敗: %v", err)
	}
	if mgr.Get(ctx, "com.test.zip-plugin") != nil {
		t.Fatal("卸載後不應再於 Manager 中看到該插件")
	}
	if _, statErr := os.Stat(filepath.Join(tmp, "plugins", "com.test.zip-plugin")); !os.IsNotExist(statErr) {
		t.Fatal("卸載後插件目錄應已徹底移除")
	}
}

func TestSyncInterceptWebhookPingAndLogs(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	pluginsDir := filepath.Join(tmp, "plugins")
	pDir := filepath.Join(pluginsDir, "guard-plugin")
	if err := os.MkdirAll(pDir, 0o755); err != nil {
		t.Fatal(err)
	}

	manifestJSON := `{
		"id": "com.test.guard",
		"name": "Guard Plugin",
		"version": "1.0.0",
		"runtime": "process",
		"entrypoint": { "default": "bin/run" },
		"capabilities": ["hooks.intercept:before_upload", "webhook.inbound", "files.content.read"],
		"extensions": {
			"sync_hooks": ["before_upload"],
			"webhooks": ["notify"]
		}
	}`
	if err := os.WriteFile(filepath.Join(pDir, "plugin.json"), []byte(manifestJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := panelsqlite.Open(ctx, filepath.Join(tmp, "panel.db"), 3000)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	mgr := NewManager(config.PluginsConfig{Enabled: true, Dir: pluginsDir}, store, eventbus.New(nil), nil)
	mgr.SetHostServices(HostServices{
		IssueFileDownloadURL: func(_ context.Context, fileID string) (string, int, error) {
			return "http://localhost/node/" + fileID, 60, nil
		},
	})

	var rt *interceptRuntime
	mgr.SetRuntimeFactory(func(opts RuntimeOptions) (Runtime, error) {
		rt = &interceptRuntime{
			fakeRuntime: fakeRuntime{opts: opts},
			denyReason:  "禁止上傳 .exe 執行檔",
		}
		return rt, nil
	})
	defer mgr.Close()

	if err := mgr.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Enable(ctx, "com.test.guard", []string{
		CapInterceptBeforeUpload, CapWebhookInbound, CapFilesContentRead,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. 驗證同步攔截
	allow, reason := mgr.InterceptSync(ctx, SyncHookBeforeUpload, "u1", map[string]any{"file_name": "virus.exe"})
	if allow || reason != "禁止上傳 .exe 執行檔" {
		t.Fatalf("預期攔截拒絕，實際 allow=%v reason=%q", allow, reason)
	}

	// 2. 驗證 Webhook 轉發
	whRes, err := mgr.DispatchWebhook(ctx, "com.test.guard", pluginrpc.WebhookReceiveParams{
		Hook: "notify", Method: "POST", Body: `{"ok":true}`,
	})
	if err != nil || whRes.Status != 200 {
		t.Fatalf("Webhook 轉發失敗: err=%v res=%+v", err, whRes)
	}

	// 3. 驗證 Ping 與日誌緩衝
	if _, err := mgr.Ping(ctx, "com.test.guard"); err != nil {
		t.Fatalf("Ping 失敗: %v", err)
	}
	if len(mgr.GetLogs("com.test.guard", 50)) == 0 {
		t.Fatal("預期日誌緩衝應收錄生命週期與攔截日誌")
	}

	// 4. 驗證已核准 files.content.read 可取得短效下載 URL
	rawDL, _ := json.Marshal(pluginrpc.HostFileMetadataParams{FileID: "f-99"})
	res, err := rt.opts.Callback(ctx, pluginrpc.MethodHostFileGetDownloadURL, rawDL)
	if err != nil {
		t.Fatalf("已核准的 host.file.get_download_url 不應失敗: %v", err)
	}
	resMap, _ := res.(map[string]any)
	if resMap["url"] != "http://localhost/node/f-99" {
		t.Fatalf("預期短效 URL 符合，實際 %+v", resMap)
	}
}

func TestShouldFireSchedule(t *testing.T) {
	now := time.Date(2026, 12, 29, 9, 0, 15, 0, time.Local)
	if !shouldFireSchedule("@every 5m", now, time.Time{}) {
		t.Fatal("首次 @every 5m 應觸發")
	}
	if shouldFireSchedule("@every 5m", now, now.Add(-2*time.Minute)) {
		t.Fatal("未滿 5 分鐘不應重複觸發")
	}
	if !shouldFireSchedule("09:00", now, time.Time{}) {
		t.Fatal("每日 09:00 應觸發")
	}
	if shouldFireSchedule("09:00", now, now.Add(-10*time.Second)) {
		t.Fatal("同一分鐘內不應重複觸發 09:00")
	}
}
