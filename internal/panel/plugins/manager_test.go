package plugins

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/panel/eventbus"
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/pluginrpc"
)

type fakeRuntime struct {
	mu      sync.Mutex
	alive   bool
	opts    RuntimeOptions
	events  []pluginrpc.EventParams
	configs []map[string]any
}

func (f *fakeRuntime) Start(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.alive = true
	return nil
}

func (f *fakeRuntime) Call(_ context.Context, method string, params any, result any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch method {
	case pluginrpc.MethodPluginInit:
		if out, ok := result.(*pluginrpc.InitResult); ok {
			out.Ready = true
			out.Version = f.opts.Manifest.Version
		}
	case pluginrpc.MethodEventDispatch:
		if ev, ok := params.(pluginrpc.EventParams); ok {
			f.events = append(f.events, ev)
		}
	case pluginrpc.MethodPluginConfigUpdate:
		if cfg, ok := params.(pluginrpc.ConfigUpdateParams); ok {
			f.configs = append(f.configs, cfg.Config)
		}
	case pluginrpc.MethodActionInvoke:
		if out, ok := result.(*pluginrpc.ActionInvokeResult); ok {
			out.OK = true
			out.Message = "action ok"
		}
	}
	return nil
}

func (f *fakeRuntime) Stop(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.alive = false
	return nil
}

func (f *fakeRuntime) Alive() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.alive
}

func TestManifestRejectsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	m := &Manifest{
		ID:      "com.test.bad",
		Name:    "Bad Plugin",
		Version: "1.0.0",
		Runtime: RuntimeProcess,
		Entrypoint: map[string]string{
			"default": "../escape.exe",
		},
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate 不應失敗: %v", err)
	}
	if _, err := m.ResolveEntrypoint(dir); err == nil {
		t.Fatal("預期路徑穿越 entrypoint 必須被拒絕")
	}
}

func TestPluginDefaultDisabledAndApprovalWorkflow(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "panel.db")
	pluginsDir := filepath.Join(tmp, "plugins")
	pDir := filepath.Join(pluginsDir, "demo-plugin")
	if err := os.MkdirAll(pDir, 0o755); err != nil {
		t.Fatal(err)
	}

	manifestJSON := `{
		"id": "com.mycloud.demo",
		"name": "Demo Plugin",
		"version": "1.0.0",
		"runtime": "process",
		"entrypoint": { "default": "bin/demo" },
		"capabilities": ["events.subscribe:file.uploaded", "kv.storage"],
		"extensions": {
			"hooks": ["file.uploaded"],
			"file_actions": [{ "id": "ping", "label": "測試動作" }]
		},
		"config_schema": {
			"type": "object",
			"properties": { "prefix": { "type": "string", "default": "[DEMO]" } }
		}
	}`
	if err := os.WriteFile(filepath.Join(pDir, "plugin.json"), []byte(manifestJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := panelsqlite.Open(ctx, dbPath, 3000)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	bus := eventbus.New(nil)
	defer bus.Close()

	mgr := NewManager(config.PluginsConfig{
		Enabled:        true,
		Dir:            pluginsDir,
		CallTimeoutSec: 5,
		MaxRestarts:    3,
	}, store, bus, nil)

	var activeRT *fakeRuntime
	mgr.SetRuntimeFactory(func(opts RuntimeOptions) (Runtime, error) {
		activeRT = &fakeRuntime{opts: opts}
		return activeRT, nil
	})
	defer mgr.Close()

	if err := mgr.Start(ctx); err != nil {
		t.Fatalf("Start 失敗: %v", err)
	}

	// 1. 新發現插件必須預設停用且不啟動行程
	view := mgr.Get(ctx, "com.mycloud.demo")
	if view == nil {
		t.Fatal("應掃描到 com.mycloud.demo")
	}
	if view.Enabled || view.Status != StatusDisabled {
		t.Fatalf("新插件應預設停用，實際 enabled=%v status=%s", view.Enabled, view.Status)
	}
	if activeRT != nil {
		t.Fatal("新插件預設停用時不應啟動 Runtime")
	}

	// 2. 未核准完整權限時必須拒絕啟用
	if _, err := mgr.Enable(ctx, "com.mycloud.demo", []string{CapKVStorage}); err == nil {
		t.Fatal("缺少權限核准時不應允許啟用")
	}

	// 3. 管理員核准全部宣告權限後可成功啟用
	view, err = mgr.Enable(ctx, "com.mycloud.demo", []string{CapEventsFileUploaded, CapKVStorage})
	if err != nil {
		t.Fatalf("核准權限後啟用失敗: %v", err)
	}
	if !view.Enabled || view.Status != StatusRunning {
		t.Fatalf("預期插件處於 running 狀態，實際 enabled=%v status=%s", view.Enabled, view.Status)
	}

	// 4. 驗證 Permission Guard：允許已核准的 KV，拒絕未核准的 files.metadata.read
	rawKVSet, _ := json.Marshal(pluginrpc.HostKVParams{Key: "count", Value: 42})
	if _, err := activeRT.opts.Callback(ctx, pluginrpc.MethodHostKVSet, rawKVSet); err != nil {
		t.Fatalf("已核准的 KV 寫入不應失敗: %v", err)
	}
	rawMeta, _ := json.Marshal(pluginrpc.HostFileMetadataParams{FileID: "f-1"})
	if _, err := activeRT.opts.Callback(ctx, pluginrpc.MethodHostFileGetMetadata, rawMeta); err == nil {
		t.Fatal("未核准的 files.metadata.read 必須被 PermissionGuard 攔截")
	}

	// 5. 驗證領域事件派發
	bus.PublishAsync(eventbus.Event{
		Topic:      eventbus.TopicFileUploaded,
		ActorID:    "u-1",
		ResourceID: "f-1",
		Payload:    map[string]any{"name": "hello.txt"},
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		activeRT.mu.Lock()
		n := len(activeRT.events)
		activeRT.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	activeRT.mu.Lock()
	gotEvents := len(activeRT.events)
	activeRT.mu.Unlock()
	if gotEvents != 1 {
		t.Fatalf("預期收到 1 筆 file.uploaded 事件，實際 %d", gotEvents)
	}

	// 6. 驗證設定熱更新與停用
	if _, err := mgr.UpdateConfig(ctx, "com.mycloud.demo", map[string]any{"prefix": "[NEW]"}); err != nil {
		t.Fatalf("UpdateConfig 失敗: %v", err)
	}
	if _, err := mgr.Disable(ctx, "com.mycloud.demo"); err != nil {
		t.Fatalf("Disable 失敗: %v", err)
	}
	if activeRT.Alive() {
		t.Fatal("停用後 Runtime 應已停止")
	}
}
