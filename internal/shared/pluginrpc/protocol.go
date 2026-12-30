package pluginrpc

import (
	"encoding/json"
	"fmt"
)

// JSONRPCVersion 固定採用標準 JSON-RPC 2.0。
const JSONRPCVersion = "2.0"

// Host 呼叫 Plugin 的標準方法常數。
const (
	MethodPluginInit         = "plugin.init"
	MethodPluginPing         = "plugin.ping"
	MethodPluginConfigUpdate = "plugin.config_update"
	MethodPluginShutdown     = "plugin.shutdown"
	MethodEventDispatch      = "event.dispatch"
	MethodActionInvoke       = "action.invoke"
	MethodHookIntercept      = "hook.intercept"
	MethodScheduleTrigger    = "schedule.trigger"
	MethodWebhookReceive     = "webhook.receive"
)

// Plugin 反呼 Host 的標準方法常數（皆受 Permission Guard 能力檢查保護）。
const (
	MethodHostLog                = "host.log"
	MethodHostKVGet              = "host.kv.get"
	MethodHostKVSet              = "host.kv.set"
	MethodHostKVDelete           = "host.kv.delete"
	MethodHostFileGetMetadata    = "host.file.get_metadata"
	MethodHostFileAddTag         = "host.file.add_tag"
	MethodHostFileGetDownloadURL = "host.file.get_download_url"
	MethodHostFileIndexText      = "host.file.index_text"
	MethodHostNotify             = "host.notify"
	MethodHostHTTPFetch          = "host.http.fetch"
)

// 標準 JSON-RPC 2.0 與 MyCloud 插件錯誤碼。
const (
	ErrCodeParseError       = -32700
	ErrCodeInvalidRequest   = -32600
	ErrCodeMethodNotFound   = -32601
	ErrCodeInvalidParams    = -32602
	ErrCodeInternalError    = -32603
	ErrCodePermissionDenied = -32001
	ErrCodeNotFound         = -32004
)

// Message 代表透過 NDJSON（每行一則 JSON）傳輸的雙向 JSON-RPC 2.0 訊框。
type Message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      string          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// RPCError 代表 JSON-RPC 2.0 錯誤物件。
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("rpc error (%d): %s", e.Code, e.Message)
}

// InitParams 為 Host 啟動插件後發送的第一則初始化握手參數。
type InitParams struct {
	PluginID       string         `json:"plugin_id"`
	MyCloudVersion string         `json:"mycloud_version"`
	Config         map[string]any `json:"config"`
}

// InitResult 為插件回覆握手成功的結果。
type InitResult struct {
	Ready   bool   `json:"ready"`
	Version string `json:"version,omitempty"`
}

// ConfigUpdateParams 為管理員在後台修改設定時，熱推送給插件的新設定。
type ConfigUpdateParams struct {
	Config map[string]any `json:"config"`
}

// EventParams 為 Host 派發領域事件給插件的負載。
type EventParams struct {
	Topic      string         `json:"topic"`
	EventID    string         `json:"event_id"`
	ActorID    string         `json:"actor_id,omitempty"`
	ResourceID string         `json:"resource_id,omitempty"`
	Timestamp  int64          `json:"timestamp"`
	Payload    map[string]any `json:"payload,omitempty"`
}

// ActionInvokeParams 為使用者觸發插件自訂動作時的請求參數。
type ActionInvokeParams struct {
	ActionID string         `json:"action_id"`
	ActorID  string         `json:"actor_id"`
	FileID   string         `json:"file_id,omitempty"`
	DriveID  string         `json:"drive_id,omitempty"`
	Input    map[string]any `json:"input,omitempty"`
}

// ActionInvokeResult 為插件執行自訂動作後的回傳結果。
type ActionInvokeResult struct {
	OK      bool           `json:"ok"`
	Message string         `json:"message,omitempty"`
	Data    map[string]any `json:"data,omitempty"`
}

// InterceptParams 為同步攔截鉤子（before_upload / before_share）的請求參數。
type InterceptParams struct {
	Hook    string         `json:"hook"`
	ActorID string         `json:"actor_id"`
	Payload map[string]any `json:"payload,omitempty"`
}

// InterceptResult 為同步攔截鉤子的決策結果（Allow=false 時將阻擋該操作並回傳 Reason）。
type InterceptResult struct {
	Allow  bool   `json:"allow"`
	Reason string `json:"reason,omitempty"`
}

// ScheduleTriggerParams 為定時排程觸發參數。
type ScheduleTriggerParams struct {
	ScheduleID  string `json:"schedule_id"`
	TriggeredAt int64  `json:"triggered_at"`
}

// WebhookReceiveParams 為外部 Webhook 轉發給插件的請求參數。
type WebhookReceiveParams struct {
	Hook    string            `json:"hook"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers,omitempty"`
	Query   map[string]string `json:"query,omitempty"`
	Body    string            `json:"body,omitempty"`
}

// WebhookReceiveResult 為插件處理外部 Webhook 後回傳給呼叫方的 HTTP 回應。
type WebhookReceiveResult struct {
	Status  int               `json:"status,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    any               `json:"body,omitempty"`
}

// HostLogParams 為插件透過 host.log 寫入主程式結構化日誌的參數。
type HostLogParams struct {
	Level   string         `json:"level"` // debug | info | warn | error
	Message string         `json:"message"`
	Fields  map[string]any `json:"fields,omitempty"`
}

// HostKVParams 為插件讀寫專屬隔離 KV 儲存空間的參數。
type HostKVParams struct {
	Key   string `json:"key"`
	Value any    `json:"value,omitempty"`
}

// HostFileMetadataParams 為插件查詢檔案中繼資料或下載票券的參數。
type HostFileMetadataParams struct {
	FileID string `json:"file_id"`
}

// HostFileAddTagParams 為插件為檔案加上標籤的參數。
type HostFileAddTagParams struct {
	FileID string `json:"file_id"`
	UserID string `json:"user_id"`
	Tag    string `json:"tag"`
	Color  string `json:"color,omitempty"`
}

// HostFileIndexTextParams 為插件將 OCR / PDF 萃取文字寫入 FTS5 全文檢索的參數。
type HostFileIndexTextParams struct {
	FileID  string `json:"file_id"`
	Content string `json:"content"`
}

// HostNotifyParams 為插件透過系統通知引擎發送通知的參數。
type HostNotifyParams struct {
	Type     string         `json:"type,omitempty"`
	Title    string         `json:"title"`
	Message  string         `json:"message"`
	UserID   string         `json:"user_id,omitempty"`
	Email    string         `json:"email,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// HostHTTPFetchParams 為插件透過 MyCloud SSRF 安全代理發起出站 HTTP 請求的參數。
type HostHTTPFetchParams struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

// HostHTTPFetchResult 為出站 HTTP 代理的回應結果。
type HostHTTPFetchResult struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body"`
}
