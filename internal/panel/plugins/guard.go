package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/pluginrpc"
	"github.com/mycloud/mycloud/internal/shared/security"
)

const (
	pluginHTTPFetchTimeout  = 15 * time.Second
	pluginHTTPFetchMaxBytes = 1 * 1024 * 1024 // 限制插件出站回應體上限 1 MiB，防記憶體濫用
)

// HostServices 封裝由上層（Panel Server）注入的進階服務回呼，保持 plugins 套件與 HTTP/Notifier 解耦。
type HostServices struct {
	IssueFileDownloadURL func(ctx context.Context, fileID string) (url string, expiresInSec int, err error)
	SendNotification     func(ctx context.Context, req pluginrpc.HostNotifyParams) error
	OnLog                func(pluginID, level, message string, fields map[string]any)
}

// PermissionGuard 負責攔截並驗證插件反呼 Host API 的每一次請求。
// 遵循最小權限原則：僅允許存取管理員已明確核准的 Capability，且所有資料存取皆受隔離。
type PermissionGuard struct {
	store      domain.FullStore
	services   HostServices
	httpClient *http.Client
	logger     *slog.Logger
}

// NewPermissionGuard 建立插件權限守衛。
func NewPermissionGuard(store domain.FullStore, logger *slog.Logger) *PermissionGuard {
	if logger == nil {
		logger = slog.Default()
	}
	return &PermissionGuard{
		store:      store,
		httpClient: security.NewSafeHTTPClient(pluginHTTPFetchTimeout, true),
		logger:     logger,
	}
}

// SetHostServices 注入上層進階服務（短效下載票券、通知發送、日誌緩衝回呼）。
func (g *PermissionGuard) SetHostServices(svc HostServices) {
	g.services = svc
}

// HasCapability 檢查指定權限是否在已核准清單內（事件訂閱支援萬用字元）。
func HasCapability(approved []string, required string) bool {
	for _, c := range approved {
		if c == required {
			return true
		}
		if strings.HasPrefix(required, "events.subscribe:") && c == CapEventsSubscribeWildcard {
			return true
		}
	}
	return false
}

// HandleCallback 依據插件 ID 與其核准的權限清單，驗證並執行 Host API 回呼。
func (g *PermissionGuard) HandleCallback(
	ctx context.Context,
	pluginID string,
	approvedCaps []string,
	method string,
	params json.RawMessage,
) (any, error) {
	switch method {
	case pluginrpc.MethodHostLog:
		return g.handleLog(pluginID, params)

	case pluginrpc.MethodHostKVGet:
		if !HasCapability(approvedCaps, CapKVStorage) {
			return nil, g.deny(pluginID, method, CapKVStorage)
		}
		return g.handleKVGet(ctx, pluginID, params)

	case pluginrpc.MethodHostKVSet:
		if !HasCapability(approvedCaps, CapKVStorage) {
			return nil, g.deny(pluginID, method, CapKVStorage)
		}
		return g.handleKVSet(ctx, pluginID, params)

	case pluginrpc.MethodHostKVDelete:
		if !HasCapability(approvedCaps, CapKVStorage) {
			return nil, g.deny(pluginID, method, CapKVStorage)
		}
		return g.handleKVDelete(ctx, pluginID, params)

	case pluginrpc.MethodHostFileGetMetadata:
		if !HasCapability(approvedCaps, CapFilesMetadataRead) {
			return nil, g.deny(pluginID, method, CapFilesMetadataRead)
		}
		return g.handleFileGetMetadata(ctx, params)

	case pluginrpc.MethodHostFileGetDownloadURL:
		if !HasCapability(approvedCaps, CapFilesContentRead) {
			return nil, g.deny(pluginID, method, CapFilesContentRead)
		}
		return g.handleFileGetDownloadURL(ctx, params)

	case pluginrpc.MethodHostFileAddTag:
		if !HasCapability(approvedCaps, CapFilesTagsWrite) {
			return nil, g.deny(pluginID, method, CapFilesTagsWrite)
		}
		return g.handleFileAddTag(ctx, params)

	case pluginrpc.MethodHostFileIndexText:
		if !HasCapability(approvedCaps, CapFilesFTSWrite) {
			return nil, g.deny(pluginID, method, CapFilesFTSWrite)
		}
		return g.handleFileIndexText(ctx, params)

	case pluginrpc.MethodHostNotify:
		if !HasCapability(approvedCaps, CapNotificationsSend) {
			return nil, g.deny(pluginID, method, CapNotificationsSend)
		}
		return g.handleNotify(ctx, params)

	case pluginrpc.MethodHostHTTPFetch:
		if !HasCapability(approvedCaps, CapNetworkOutbound) {
			return nil, g.deny(pluginID, method, CapNetworkOutbound)
		}
		return g.handleHTTPFetch(ctx, params)

	default:
		return nil, &pluginrpc.RPCError{
			Code:    pluginrpc.ErrCodeMethodNotFound,
			Message: fmt.Sprintf("未知的 Host 方法: %s", method),
		}
	}
}

func (g *PermissionGuard) deny(pluginID, method, requiredCap string) error {
	g.logger.Warn("攔截插件越權 Host API 呼叫",
		"plugin_id", pluginID,
		"method", method,
		"required_capability", requiredCap,
	)
	return &pluginrpc.RPCError{
		Code:    pluginrpc.ErrCodePermissionDenied,
		Message: fmt.Sprintf("權限不足：呼叫 %s 需要 %s 權限", method, requiredCap),
	}
}

func (g *PermissionGuard) handleLog(pluginID string, params json.RawMessage) (any, error) {
	var req pluginrpc.HostLogParams
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: "無效的 log 參數"}
	}
	level := strings.ToLower(strings.TrimSpace(req.Level))
	if level == "" {
		level = "info"
	}
	attrs := []any{"plugin_id", pluginID}
	for k, v := range req.Fields {
		attrs = append(attrs, k, v)
	}
	switch level {
	case "debug":
		g.logger.Debug(req.Message, attrs...)
	case "warn", "warning":
		level = "warn"
		g.logger.Warn(req.Message, attrs...)
	case "error":
		g.logger.Error(req.Message, attrs...)
	default:
		level = "info"
		g.logger.Info(req.Message, attrs...)
	}
	if g.services.OnLog != nil {
		g.services.OnLog(pluginID, level, req.Message, req.Fields)
	}
	return map[string]any{"ok": true}, nil
}

func (g *PermissionGuard) handleKVGet(ctx context.Context, pluginID string, params json.RawMessage) (any, error) {
	var req pluginrpc.HostKVParams
	if err := json.Unmarshal(params, &req); err != nil || strings.TrimSpace(req.Key) == "" {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: "缺少 key 參數"}
	}
	valJSON, found, err := g.store.GetPluginKV(ctx, pluginID, req.Key)
	if err != nil {
		return nil, err
	}
	if !found {
		return map[string]any{"found": false, "value": nil}, nil
	}
	var decoded any
	_ = json.Unmarshal([]byte(valJSON), &decoded)
	return map[string]any{"found": true, "value": decoded}, nil
}

func (g *PermissionGuard) handleKVSet(ctx context.Context, pluginID string, params json.RawMessage) (any, error) {
	var req pluginrpc.HostKVParams
	if err := json.Unmarshal(params, &req); err != nil || strings.TrimSpace(req.Key) == "" {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: "缺少 key 參數"}
	}
	raw, err := json.Marshal(req.Value)
	if err != nil {
		return nil, err
	}
	if err := g.store.SetPluginKV(ctx, pluginID, req.Key, string(raw)); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (g *PermissionGuard) handleKVDelete(ctx context.Context, pluginID string, params json.RawMessage) (any, error) {
	var req pluginrpc.HostKVParams
	if err := json.Unmarshal(params, &req); err != nil || strings.TrimSpace(req.Key) == "" {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: "缺少 key 參數"}
	}
	if err := g.store.DeletePluginKV(ctx, pluginID, req.Key); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (g *PermissionGuard) handleFileGetMetadata(ctx context.Context, params json.RawMessage) (any, error) {
	var req pluginrpc.HostFileMetadataParams
	if err := json.Unmarshal(params, &req); err != nil || strings.TrimSpace(req.FileID) == "" {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: "缺少 file_id 參數"}
	}
	f, err := g.store.GetFileByID(ctx, strings.TrimSpace(req.FileID))
	if err != nil {
		return nil, err
	}
	if f == nil {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeNotFound, Message: "找不到指定檔案"}
	}
	return map[string]any{
		"id":         f.ID,
		"drive_id":   f.DriveID,
		"name":       f.Name,
		"is_dir":     f.IsDir,
		"size_bytes": f.SizeBytes,
		"mime_type":  f.MimeType,
		"sha256":     f.SHA256,
		"created_at": f.CreatedAt,
		"updated_at": f.UpdatedAt,
	}, nil
}

func (g *PermissionGuard) handleFileGetDownloadURL(ctx context.Context, params json.RawMessage) (any, error) {
	var req pluginrpc.HostFileMetadataParams
	if err := json.Unmarshal(params, &req); err != nil || strings.TrimSpace(req.FileID) == "" {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: "缺少 file_id 參數"}
	}
	if g.services.IssueFileDownloadURL == nil {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInternalError, Message: "Host 未配置檔案下載票券簽發服務"}
	}
	dlURL, expiresIn, err := g.services.IssueFileDownloadURL(ctx, strings.TrimSpace(req.FileID))
	if err != nil {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeNotFound, Message: err.Error()}
	}
	return map[string]any{
		"url":        dlURL,
		"expires_in": expiresIn,
	}, nil
}

func (g *PermissionGuard) handleFileAddTag(ctx context.Context, params json.RawMessage) (any, error) {
	var req pluginrpc.HostFileAddTagParams
	if err := json.Unmarshal(params, &req); err != nil || strings.TrimSpace(req.FileID) == "" || strings.TrimSpace(req.Tag) == "" {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: "缺少 file_id 或 tag 參數"}
	}
	if err := g.store.AddFileTag(ctx, &domain.FileTag{
		FileID: strings.TrimSpace(req.FileID),
		UserID: strings.TrimSpace(req.UserID),
		Tag:    strings.TrimSpace(req.Tag),
		Color:  strings.TrimSpace(req.Color),
	}); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (g *PermissionGuard) handleFileIndexText(ctx context.Context, params json.RawMessage) (any, error) {
	var req pluginrpc.HostFileIndexTextParams
	if err := json.Unmarshal(params, &req); err != nil || strings.TrimSpace(req.FileID) == "" {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: "缺少 file_id 參數"}
	}
	f, err := g.store.GetFileByID(ctx, strings.TrimSpace(req.FileID))
	if err != nil || f == nil {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeNotFound, Message: "找不到指定檔案"}
	}
	if err := g.store.IndexFileText(ctx, f.ID, f.DriveID, f.Name, req.Content); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (g *PermissionGuard) handleNotify(ctx context.Context, params json.RawMessage) (any, error) {
	var req pluginrpc.HostNotifyParams
	if err := json.Unmarshal(params, &req); err != nil || strings.TrimSpace(req.Title) == "" {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: "缺少 title 參數"}
	}
	if g.services.SendNotification == nil {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInternalError, Message: "Host 未配置通知發送服務"}
	}
	if err := g.services.SendNotification(ctx, req); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (g *PermissionGuard) handleHTTPFetch(ctx context.Context, params json.RawMessage) (any, error) {
	var req pluginrpc.HostHTTPFetchParams
	if err := json.Unmarshal(params, &req); err != nil || strings.TrimSpace(req.URL) == "" {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: "缺少 url 參數"}
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, strings.TrimSpace(req.URL), strings.NewReader(req.Body))
	if err != nil {
		return nil, &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInvalidParams, Message: "無效的 HTTP 請求: " + err.Error()}
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}
	resp, err := g.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("出站 HTTP 請求失敗（可能受 SSRF 防護阻擋或連線異常）: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, pluginHTTPFetchMaxBytes))
	if err != nil {
		return nil, err
	}
	respHeaders := make(map[string]string, len(resp.Header))
	for k, vals := range resp.Header {
		if len(vals) > 0 {
			respHeaders[k] = vals[0]
		}
	}
	return pluginrpc.HostHTTPFetchResult{
		Status:  resp.StatusCode,
		Headers: respHeaders,
		Body:    string(bodyBytes),
	}, nil
}
