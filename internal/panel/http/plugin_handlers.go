package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/pluginrpc"
	"github.com/mycloud/mycloud/internal/shared/security"
)

const (
	pluginInstallMaxUploadBytes = 50 << 20 // 50 MiB 插件安裝包上限
	pluginWebhookMaxBodyBytes   = 1 << 20  // 1 MiB 外部 Webhook 負載上限
	pluginDownloadTicketTTLSec  = 60       // 插件讀取檔案內容之短效唯讀票券（60 秒）
)

// issuePluginFileDownloadURL 為已核准 files.content.read 的插件簽發 60 秒短效唯讀 Node 下載網址。
func (s *Server) issuePluginFileDownloadURL(ctx context.Context, fileID string) (string, int, error) {
	fileNode, err := s.extStore.GetFileByID(ctx, fileID)
	if err != nil || fileNode == nil || fileNode.IsDir {
		return "", 0, errors.New("找不到指定檔案")
	}
	drive, err := s.extStore.GetDriveByID(ctx, fileNode.DriveID)
	if err != nil || drive == nil {
		return "", 0, errors.New("找不到檔案所屬硬碟")
	}
	node, err := s.store.GetNodeByID(ctx, drive.NodeID)
	if err != nil || node == nil {
		return "", 0, errors.New("找不到目標儲存節點")
	}
	token, err := s.signer.ForNode(node.ID).Sign(security.TransferClaims{
		UserID:  "plugin",
		DriveID: drive.ID,
		NodeID:  node.ID,
		FileID:  fileNode.ObjectID,
		Scope:   security.ScopeDownload,
	}, time.Duration(pluginDownloadTicketTTLSec)*time.Second)
	if err != nil {
		return "", 0, fmt.Errorf("簽發短效下載票券失敗: %w", err)
	}
	signedURL := fmt.Sprintf("%s/files/%s/content?token=%s&filename=%s&mime=%s",
		s.resolveNodeBaseURL(node),
		url.PathEscape(fileNode.ObjectID),
		url.QueryEscape(token),
		url.QueryEscape(fileNode.Name),
		url.QueryEscape(fileNode.MimeType),
	)
	return signedURL, pluginDownloadTicketTTLSec, nil
}

// handleAdminListPlugins 列出所有已掃描的 Panel 插件與其狀態、權限、統計及設定 Schema。
func (s *Server) handleAdminListPlugins(w http.ResponseWriter, r *http.Request) {
	if s.pluginMgr == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled":     false,
			"plugins_dir": "",
			"plugins":     []any{},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":     s.pluginMgr.Enabled(),
		"plugins_dir": s.pluginMgr.PluginsDir(),
		"plugins":     s.pluginMgr.List(r.Context()),
	})
}

// handleAdminRescanPlugins 重新掃描 plugins/ 目錄，新發現插件維持預設停用狀態。
func (s *Server) handleAdminRescanPlugins(w http.ResponseWriter, r *http.Request) {
	if s.pluginMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "插件系統尚未初始化")
		return
	}
	if err := s.pluginMgr.Rescan(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "重新掃描插件目錄失敗: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message":     "已完成重新掃描（新發現插件預設為停用）",
		"enabled":     s.pluginMgr.Enabled(),
		"plugins_dir": s.pluginMgr.PluginsDir(),
		"plugins":     s.pluginMgr.List(r.Context()),
	})
}

// handleAdminEnablePlugin 由管理員審閱並明確核准權限後啟用指定插件。
func (s *Server) handleAdminEnablePlugin(w http.ResponseWriter, r *http.Request) {
	if s.pluginMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "插件系統尚未初始化")
		return
	}
	pluginID := strings.TrimSpace(chi.URLParam(r, "id"))
	var req struct {
		ApprovedCapabilities []string `json:"approved_capabilities"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的啟用請求格式")
		return
	}

	view, err := s.pluginMgr.Enable(r.Context(), pluginID, req.ApprovedCapabilities)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  err.Error(),
			"plugin": view,
		})
		return
	}

	if u := auth.UserFromContext(r.Context()); u != nil {
		_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
			ID:         uuid.NewString(),
			UserID:     u.ID,
			Username:   u.Username,
			Action:     "plugin.enable",
			TargetType: "plugin",
			TargetID:   pluginID,
			IPAddress:  s.authSvc.ClientIP(r),
			Detail:     fmt.Sprintf("管理員審閱權限並啟用插件 %s（核准權限：%d 項）", pluginID, len(req.ApprovedCapabilities)),
			CreatedAt:  time.Now().UTC(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "插件已啟用",
		"plugin":  view,
	})
}

// handleAdminDisablePlugin 停用指定插件並優雅關閉其子行程。
func (s *Server) handleAdminDisablePlugin(w http.ResponseWriter, r *http.Request) {
	if s.pluginMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "插件系統尚未初始化")
		return
	}
	pluginID := strings.TrimSpace(chi.URLParam(r, "id"))
	view, err := s.pluginMgr.Disable(r.Context(), pluginID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if u := auth.UserFromContext(r.Context()); u != nil {
		_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
			ID:         uuid.NewString(),
			UserID:     u.ID,
			Username:   u.Username,
			Action:     "plugin.disable",
			TargetType: "plugin",
			TargetID:   pluginID,
			IPAddress:  s.authSvc.ClientIP(r),
			Detail:     fmt.Sprintf("管理員停用插件 %s", pluginID),
			CreatedAt:  time.Now().UTC(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "插件已停用",
		"plugin":  view,
	})
}

// handleAdminUpdatePluginConfig 更新插件設定並即時熱推送至執行中插件。
func (s *Server) handleAdminUpdatePluginConfig(w http.ResponseWriter, r *http.Request) {
	if s.pluginMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "插件系統尚未初始化")
		return
	}
	pluginID := strings.TrimSpace(chi.URLParam(r, "id"))
	var req struct {
		Config map[string]any `json:"config"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的設定格式")
		return
	}

	view, err := s.pluginMgr.UpdateConfig(r.Context(), pluginID, req.Config)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if u := auth.UserFromContext(r.Context()); u != nil {
		_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
			ID:         uuid.NewString(),
			UserID:     u.ID,
			Username:   u.Username,
			Action:     "plugin.config",
			TargetType: "plugin",
			TargetID:   pluginID,
			IPAddress:  s.authSvc.ClientIP(r),
			Detail:     fmt.Sprintf("更新插件 %s 設定", pluginID),
			CreatedAt:  time.Now().UTC(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "插件設定已儲存",
		"plugin":  view,
	})
}

// handleAdminReloadPlugin 重新讀取插件 Manifest 並重啟（若已啟用）。
func (s *Server) handleAdminReloadPlugin(w http.ResponseWriter, r *http.Request) {
	if s.pluginMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "插件系統尚未初始化")
		return
	}
	pluginID := strings.TrimSpace(chi.URLParam(r, "id"))
	view, err := s.pluginMgr.Reload(r.Context(), pluginID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  err.Error(),
			"plugin": view,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "插件已重新載入",
		"plugin":  view,
	})
}

// handleAdminPluginLogs 取得指定插件最近的即時日誌（來自 host.log、stderr 與生命週期事件）。
func (s *Server) handleAdminPluginLogs(w http.ResponseWriter, r *http.Request) {
	if s.pluginMgr == nil {
		writeJSON(w, http.StatusOK, map[string]any{"logs": []any{}})
		return
	}
	pluginID := strings.TrimSpace(chi.URLParam(r, "id"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin_id": pluginID,
		"logs":      s.pluginMgr.GetLogs(pluginID, limit),
	})
}

// handleAdminPingPlugin 主動對執行中插件執行健康探測並回傳延遲毫秒數。
func (s *Server) handleAdminPingPlugin(w http.ResponseWriter, r *http.Request) {
	if s.pluginMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "插件系統尚未初始化")
		return
	}
	pluginID := strings.TrimSpace(chi.URLParam(r, "id"))
	latencyMs, err := s.pluginMgr.Ping(r.Context(), pluginID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "健康探測失敗: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"latency_ms": latencyMs,
		"plugin":     s.pluginMgr.Get(r.Context(), pluginID),
	})
}

// handleAdminInstallPlugin 接受 .zip / .mcplugin 上傳並安全解壓安裝（安裝後一律預設停用）。
func (s *Server) handleAdminInstallPlugin(w http.ResponseWriter, r *http.Request) {
	if s.pluginMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "插件系統尚未初始化")
		return
	}
	if err := r.ParseMultipartForm(pluginInstallMaxUploadBytes); err != nil {
		writeError(w, http.StatusBadRequest, "解析插件上傳表單失敗（壓縮包上限 50 MiB）")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "請選擇要上傳的 .zip 或 .mcplugin 插件壓縮包")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, pluginInstallMaxUploadBytes+1))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取插件壓縮包失敗")
		return
	}
	if int64(len(data)) > pluginInstallMaxUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "插件壓縮包大小超過 50 MiB 上限")
		return
	}

	view, err := s.pluginMgr.InstallZip(r.Context(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		writeError(w, http.StatusBadRequest, "安裝插件失敗: "+err.Error())
		return
	}
	if u := auth.UserFromContext(r.Context()); u != nil {
		_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
			ID:         uuid.NewString(),
			UserID:     u.ID,
			Username:   u.Username,
			Action:     "plugin.install",
			TargetType: "plugin",
			TargetID:   view.ID,
			IPAddress:  s.authSvc.ClientIP(r),
			Detail:     fmt.Sprintf("上傳安裝插件包 %s (%s v%s，預設停用)", header.Filename, view.ID, view.Version),
			CreatedAt:  time.Now().UTC(),
		})
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"message": "插件安裝成功（預設為停用，請審閱權限後手動啟用）",
		"plugin":  view,
	})
}

// handleAdminUninstallPlugin 安全停用並徹底移除指定插件目錄、資料庫紀錄與 KV 資料。
func (s *Server) handleAdminUninstallPlugin(w http.ResponseWriter, r *http.Request) {
	if s.pluginMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "插件系統尚未初始化")
		return
	}
	pluginID := strings.TrimSpace(chi.URLParam(r, "id"))
	if err := s.pluginMgr.Uninstall(r.Context(), pluginID); err != nil {
		writeError(w, http.StatusBadRequest, "卸載插件失敗: "+err.Error())
		return
	}
	if u := auth.UserFromContext(r.Context()); u != nil {
		_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
			ID:         uuid.NewString(),
			UserID:     u.ID,
			Username:   u.Username,
			Action:     "plugin.uninstall",
			TargetType: "plugin",
			TargetID:   pluginID,
			IPAddress:  s.authSvc.ClientIP(r),
			Detail:     fmt.Sprintf("管理員徹底卸載插件 %s", pluginID),
			CreatedAt:  time.Now().UTC(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "插件已徹底卸載",
	})
}

// handlePluginsUIManifest 回傳給前端 UI 擴充槽使用的已啟用動作與 Sandboxed 預覽器清單。
func (s *Server) handlePluginsUIManifest(w http.ResponseWriter, _ *http.Request) {
	if s.pluginMgr == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"file_actions": []any{},
			"previewers":   []any{},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"file_actions": s.pluginMgr.ListUIActions(),
		"previewers":   s.pluginMgr.ListUIPreviewers(),
	})
}

// handlePluginAsset 安全提供已啟用插件的 Sandboxed Iframe 預覽器靜態檔案。
func (s *Server) handlePluginAsset(w http.ResponseWriter, r *http.Request) {
	if s.pluginMgr == nil {
		http.NotFound(w, r)
		return
	}
	pluginID := strings.TrimSpace(chi.URLParam(r, "id"))
	relPath := strings.TrimSpace(chi.URLParam(r, "*"))
	absPath, err := s.pluginMgr.ResolveAssetPath(pluginID, relPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	// 限制於 Sandboxed Iframe 執行環境，禁止存取主站敏感資源
	w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'self' data: blob: 'unsafe-inline'; connect-src *;")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, absPath)
}

// handlePluginWebhook 接收外部服務 HTTP 回呼並轉發給已核准 webhook.inbound 權限的執行中插件。
func (s *Server) handlePluginWebhook(w http.ResponseWriter, r *http.Request) {
	if s.pluginMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "插件系統尚未初始化")
		return
	}
	pluginID := strings.TrimSpace(chi.URLParam(r, "id"))
	hookName := strings.TrimSpace(chi.URLParam(r, "hook"))

	bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, pluginWebhookMaxBodyBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "讀取 Webhook 內容失敗")
		return
	}
	headers := make(map[string]string, len(r.Header))
	for k, vals := range r.Header {
		if strings.EqualFold(k, "Cookie") || strings.EqualFold(k, "Authorization") {
			continue
		}
		if len(vals) > 0 {
			headers[k] = vals[0]
		}
	}
	query := make(map[string]string, len(r.URL.Query()))
	for k, vals := range r.URL.Query() {
		if len(vals) > 0 {
			query[k] = vals[0]
		}
	}

	res, err := s.pluginMgr.DispatchWebhook(r.Context(), pluginID, pluginrpc.WebhookReceiveParams{
		Hook:    hookName,
		Method:  r.Method,
		Headers: headers,
		Query:   query,
		Body:    string(bodyBytes),
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	status := res.Status
	if status < 100 || status > 599 {
		status = http.StatusOK
	}
	for k, v := range res.Headers {
		w.Header().Set(k, v)
	}
	if res.Body == nil {
		writeJSON(w, status, map[string]any{"ok": true})
		return
	}
	writeJSON(w, status, res.Body)
}

// handleInvokePluginAction 驗證使用者權限後，呼叫已啟用插件的自訂檔案動作。
func (s *Server) handleInvokePluginAction(w http.ResponseWriter, r *http.Request) {
	if s.pluginMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "插件系統尚未初始化")
		return
	}
	user := auth.UserFromContext(r.Context())
	pluginID := strings.TrimSpace(chi.URLParam(r, "id"))
	actionID := strings.TrimSpace(chi.URLParam(r, "actionId"))

	var req struct {
		FileID  string         `json:"file_id"`
		DriveID string         `json:"drive_id"`
		Input   map[string]any `json:"input"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的動作參數格式")
		return
	}

	driveID := strings.TrimSpace(req.DriveID)
	if fileID := strings.TrimSpace(req.FileID); fileID != "" {
		f, err := s.extStore.GetFileByID(r.Context(), fileID)
		if err != nil || f == nil {
			writeError(w, http.StatusNotFound, "找不到目標檔案")
			return
		}
		driveID = f.DriveID
	}
	if driveID != "" {
		if _, _, err := s.resolveDriveAccess(r.Context(), user, driveID); err != nil {
			writeError(w, http.StatusForbidden, "沒有存取此硬碟或檔案的權限")
			return
		}
	}

	res, err := s.pluginMgr.InvokeFileAction(r.Context(), pluginID, pluginrpc.ActionInvokeParams{
		ActionID: actionID,
		ActorID:  user.ID,
		FileID:   strings.TrimSpace(req.FileID),
		DriveID:  driveID,
		Input:    req.Input,
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, "執行插件動作失敗: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
