package pluginsdk

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mycloud/mycloud/internal/shared/pluginrpc"
)

const defaultHostCallTimeout = 10 * time.Second

// App 封裝 MyCloud Panel 插件的完整 JSON-RPC 2.0 雙向通訊迴圈、設定熱更新與 Host API 呼叫。
// 開發者僅需註冊事件、動作、攔截、排程或 Webhook 處理函式並呼叫 Run() 即可。
type App struct {
	version string

	mu               sync.RWMutex
	config           map[string]any
	onConfigUpdated  func(cfg map[string]any)
	onEvent          func(ev pluginrpc.EventParams) error
	actions          map[string]func(req pluginrpc.ActionInvokeParams) (pluginrpc.ActionInvokeResult, error)
	intercepts       map[string]func(req pluginrpc.InterceptParams) (pluginrpc.InterceptResult, error)
	schedules        map[string]func(req pluginrpc.ScheduleTriggerParams) error
	webhooks         map[string]func(req pluginrpc.WebhookReceiveParams) (pluginrpc.WebhookReceiveResult, error)

	writeMu     sync.Mutex
	nextHostReq atomic.Uint64
	hostRespMu  sync.Mutex
	hostResps   map[string]chan pluginrpc.Message
}

// New 建立新的 Go 插件實例。
func New(version string) *App {
	if version == "" {
		version = "1.0.0"
	}
	return &App{
		version:    version,
		config:     map[string]any{},
		actions:    make(map[string]func(pluginrpc.ActionInvokeParams) (pluginrpc.ActionInvokeResult, error)),
		intercepts: make(map[string]func(pluginrpc.InterceptParams) (pluginrpc.InterceptResult, error)),
		schedules:  make(map[string]func(pluginrpc.ScheduleTriggerParams) error),
		webhooks:   make(map[string]func(pluginrpc.WebhookReceiveParams) (pluginrpc.WebhookReceiveResult, error)),
		hostResps:  make(map[string]chan pluginrpc.Message),
	}
}

// Config 回傳目前最新插件設定（執行緒安全複製）。
func (a *App) Config() map[string]any {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make(map[string]any, len(a.config))
	for k, v := range a.config {
		out[k] = v
	}
	return out
}

// ConfigString 讀取字串設定值，若不存在或非字串則回傳預設值。
func (a *App) ConfigString(key, fallback string) string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if v, ok := a.config[key].(string); ok && v != "" {
		return v
	}
	return fallback
}

// OnConfigUpdated 註冊設定熱更新回呼。
func (a *App) OnConfigUpdated(fn func(cfg map[string]any)) {
	a.mu.Lock()
	a.onConfigUpdated = fn
	a.mu.Unlock()
}

// OnEvent 註冊領域事件處理函式。
func (a *App) OnEvent(fn func(ev pluginrpc.EventParams) error) {
	a.mu.Lock()
	a.onEvent = fn
	a.mu.Unlock()
}

// OnAction 註冊指定動作 ID 的處理函式。
func (a *App) OnAction(actionID string, fn func(req pluginrpc.ActionInvokeParams) (pluginrpc.ActionInvokeResult, error)) {
	a.mu.Lock()
	a.actions[actionID] = fn
	a.mu.Unlock()
}

// OnIntercept 註冊同步攔截鉤子（before_upload / before_share）。
func (a *App) OnIntercept(hook string, fn func(req pluginrpc.InterceptParams) (pluginrpc.InterceptResult, error)) {
	a.mu.Lock()
	a.intercepts[hook] = fn
	a.mu.Unlock()
}

// OnSchedule 註冊定時排程任務處理函式。
func (a *App) OnSchedule(scheduleID string, fn func(req pluginrpc.ScheduleTriggerParams) error) {
	a.mu.Lock()
	a.schedules[scheduleID] = fn
	a.mu.Unlock()
}

// OnWebhook 註冊外部 Webhook 回呼處理函式（支援 "*" 作為預設處理）。
func (a *App) OnWebhook(hookName string, fn func(req pluginrpc.WebhookReceiveParams) (pluginrpc.WebhookReceiveResult, error)) {
	a.mu.Lock()
	a.webhooks[hookName] = fn
	a.mu.Unlock()
}

// --- Host API 封裝 ---

func (a *App) Log(level, message string, fields map[string]any) error {
	return a.CallHost(pluginrpc.MethodHostLog, pluginrpc.HostLogParams{
		Level: level, Message: message, Fields: fields,
	}, nil)
}

func (a *App) KVSet(key string, value any) error {
	return a.CallHost(pluginrpc.MethodHostKVSet, pluginrpc.HostKVParams{Key: key, Value: value}, nil)
}

func (a *App) KVGet(key string) (any, bool, error) {
	var res struct {
		Found bool `json:"found"`
		Value any  `json:"value"`
	}
	if err := a.CallHost(pluginrpc.MethodHostKVGet, pluginrpc.HostKVParams{Key: key}, &res); err != nil {
		return nil, false, err
	}
	return res.Value, res.Found, nil
}

func (a *App) KVDelete(key string) error {
	return a.CallHost(pluginrpc.MethodHostKVDelete, pluginrpc.HostKVParams{Key: key}, nil)
}

func (a *App) FileGetDownloadURL(fileID string) (string, int, error) {
	var res struct {
		URL       string `json:"url"`
		ExpiresIn int    `json:"expires_in"`
	}
	if err := a.CallHost(pluginrpc.MethodHostFileGetDownloadURL, pluginrpc.HostFileMetadataParams{FileID: fileID}, &res); err != nil {
		return "", 0, err
	}
	return res.URL, res.ExpiresIn, nil
}

func (a *App) FileAddTag(fileID, userID, tag, color string) error {
	return a.CallHost(pluginrpc.MethodHostFileAddTag, pluginrpc.HostFileAddTagParams{
		FileID: fileID, UserID: userID, Tag: tag, Color: color,
	}, nil)
}

func (a *App) FileIndexText(fileID, content string) error {
	return a.CallHost(pluginrpc.MethodHostFileIndexText, pluginrpc.HostFileIndexTextParams{
		FileID: fileID, Content: content,
	}, nil)
}

func (a *App) Notify(req pluginrpc.HostNotifyParams) error {
	return a.CallHost(pluginrpc.MethodHostNotify, req, nil)
}

func (a *App) HTTPFetch(req pluginrpc.HostHTTPFetchParams) (*pluginrpc.HostHTTPFetchResult, error) {
	var res pluginrpc.HostHTTPFetchResult
	if err := a.CallHost(pluginrpc.MethodHostHTTPFetch, req, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// CallHost 呼叫 Host JSON-RPC API 並解析回傳結果（含 10 秒逾時保護）。
func (a *App) CallHost(method string, params any, out any) error {
	rawParams, err := json.Marshal(params)
	if err != nil {
		return err
	}
	id := fmt.Sprintf("sdk-%d", a.nextHostReq.Add(1))
	ch := make(chan pluginrpc.Message, 1)
	a.hostRespMu.Lock()
	a.hostResps[id] = ch
	a.hostRespMu.Unlock()
	defer func() {
		a.hostRespMu.Lock()
		delete(a.hostResps, id)
		a.hostRespMu.Unlock()
	}()

	if err := a.writeJSON(pluginrpc.Message{
		JSONRPC: pluginrpc.JSONRPCVersion,
		ID:      id,
		Method:  method,
		Params:  rawParams,
	}); err != nil {
		return err
	}
	select {
	case resp := <-ch:
		if resp.Error != nil {
			return resp.Error
		}
		if out != nil && len(resp.Result) > 0 {
			return json.Unmarshal(resp.Result, out)
		}
		return nil
	case <-time.After(defaultHostCallTimeout):
		return fmt.Errorf("呼叫 Host 方法 %s 逾時", method)
	}
}

// Run 啟動 stdin/stdout NDJSON 訊息迴圈，直到 stdin 關閉或收到 plugin.shutdown。
func (a *App) Run() error {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var msg pluginrpc.Message
		if err := json.Unmarshal(line, &msg); err != nil {
			continue
		}
		if msg.Method == "" && msg.ID != "" {
			a.hostRespMu.Lock()
			ch, ok := a.hostResps[msg.ID]
			a.hostRespMu.Unlock()
			if ok {
				ch <- msg
			}
			continue
		}
		go a.dispatch(msg)
	}
	return scanner.Err()
}

func (a *App) dispatch(msg pluginrpc.Message) {
	var (
		res any
		err error
	)
	switch msg.Method {
	case pluginrpc.MethodPluginInit:
		var params pluginrpc.InitParams
		if uErr := json.Unmarshal(msg.Params, &params); uErr == nil && params.Config != nil {
			a.mu.Lock()
			a.config = params.Config
			cb := a.onConfigUpdated
			a.mu.Unlock()
			if cb != nil {
				cb(a.Config())
			}
		}
		res = pluginrpc.InitResult{Ready: true, Version: a.version}

	case pluginrpc.MethodPluginPing:
		res = map[string]any{"pong": true}

	case pluginrpc.MethodPluginConfigUpdate:
		var params pluginrpc.ConfigUpdateParams
		if uErr := json.Unmarshal(msg.Params, &params); uErr == nil && params.Config != nil {
			a.mu.Lock()
			a.config = params.Config
			cb := a.onConfigUpdated
			a.mu.Unlock()
			if cb != nil {
				cb(a.Config())
			}
		}
		res = map[string]any{"ok": true}

	case pluginrpc.MethodEventDispatch:
		var ev pluginrpc.EventParams
		if uErr := json.Unmarshal(msg.Params, &ev); uErr != nil {
			err = &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: uErr.Error()}
		} else {
			a.mu.RLock()
			fn := a.onEvent
			a.mu.RUnlock()
			if fn != nil {
				err = fn(ev)
			}
			res = map[string]any{"handled": true}
		}

	case pluginrpc.MethodActionInvoke:
		var req pluginrpc.ActionInvokeParams
		if uErr := json.Unmarshal(msg.Params, &req); uErr != nil {
			err = &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: uErr.Error()}
		} else {
			a.mu.RLock()
			fn := a.actions[req.ActionID]
			a.mu.RUnlock()
			if fn == nil {
				err = &pluginrpc.RPCError{Code: pluginrpc.ErrCodeMethodNotFound, Message: "未註冊動作: " + req.ActionID}
			} else {
				res, err = fn(req)
			}
		}

	case pluginrpc.MethodHookIntercept:
		var req pluginrpc.InterceptParams
		if uErr := json.Unmarshal(msg.Params, &req); uErr != nil {
			err = &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: uErr.Error()}
		} else {
			a.mu.RLock()
			fn := a.intercepts[req.Hook]
			a.mu.RUnlock()
			if fn == nil {
				res = pluginrpc.InterceptResult{Allow: true}
			} else {
				res, err = fn(req)
			}
		}

	case pluginrpc.MethodScheduleTrigger:
		var req pluginrpc.ScheduleTriggerParams
		if uErr := json.Unmarshal(msg.Params, &req); uErr != nil {
			err = &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: uErr.Error()}
		} else {
			a.mu.RLock()
			fn := a.schedules[req.ScheduleID]
			a.mu.RUnlock()
			if fn != nil {
				err = fn(req)
			}
			res = map[string]any{"ok": true}
		}

	case pluginrpc.MethodWebhookReceive:
		var req pluginrpc.WebhookReceiveParams
		if uErr := json.Unmarshal(msg.Params, &req); uErr != nil {
			err = &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: uErr.Error()}
		} else {
			a.mu.RLock()
			fn := a.webhooks[req.Hook]
			if fn == nil {
				fn = a.webhooks["*"]
			}
			a.mu.RUnlock()
			if fn == nil {
				err = &pluginrpc.RPCError{Code: pluginrpc.ErrCodeNotFound, Message: "未註冊 Webhook: " + req.Hook}
			} else {
				res, err = fn(req)
			}
		}

	case pluginrpc.MethodPluginShutdown:
		a.reply(msg.ID, map[string]any{"ok": true}, nil)
		os.Exit(0)

	default:
		err = &pluginrpc.RPCError{Code: pluginrpc.ErrCodeMethodNotFound, Message: "不支援的方法: " + msg.Method}
	}

	if msg.ID != "" {
		a.reply(msg.ID, res, err)
	}
}

func (a *App) reply(id string, result any, err error) {
	msg := pluginrpc.Message{JSONRPC: pluginrpc.JSONRPCVersion, ID: id}
	if err != nil {
		if rpcErr, ok := err.(*pluginrpc.RPCError); ok {
			msg.Error = rpcErr
		} else {
			msg.Error = &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInternalError, Message: err.Error()}
		}
	} else if result != nil {
		raw, _ := json.Marshal(result)
		msg.Result = raw
	}
	_ = a.writeJSON(msg)
}

func (a *App) writeJSON(msg pluginrpc.Message) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	a.writeMu.Lock()
	defer a.writeMu.Unlock()
	_, err = os.Stdout.Write(b)
	return err
}
