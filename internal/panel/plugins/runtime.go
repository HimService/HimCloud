package plugins

import (
	"context"
	"encoding/json"
)

// HostCallback 定義插件透過 JSON-RPC 反呼 Host 時的處理函式。
type HostCallback func(ctx context.Context, method string, params json.RawMessage) (any, error)

// RuntimeOptions 封裝啟動單一插件執行環境所需的參數。
type RuntimeOptions struct {
	PluginID  string
	PluginDir string
	Manifest  *Manifest
	Config    map[string]any
	Callback  HostCallback
	OnStderr  func(line string)
	OnExit    func(err error)
}

// Runtime 抽象插件的底層執行環境（目前為獨立子行程 ProcessRuntime，未來可無縫新增 WASM Runtime）。
type Runtime interface {
	Start(ctx context.Context) error
	Call(ctx context.Context, method string, params any, result any) error
	Stop(ctx context.Context) error
	Alive() bool
}

// RuntimeFactory 依 Manifest 與設定建立對應的 Runtime 實例（方便依賴注入與測試替換）。
type RuntimeFactory func(opts RuntimeOptions) (Runtime, error)
