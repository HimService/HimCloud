package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/updater"
)

func (s *Server) handleAdminUpdateStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.updaterSvc.Status(r.Context()))
}

func (s *Server) handleAdminSaveUpdateSettings(w http.ResponseWriter, r *http.Request) {
	admin := auth.UserFromContext(r.Context())
	var req struct {
		Settings         updater.Settings `json:"settings"`
		ClearGitHubToken bool             `json:"clear_github_token"`
		ClearWebhookAuth bool             `json:"clear_webhook_auth"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的更新設定格式")
		return
	}
	saved, err := s.updaterSvc.SaveSettings(r.Context(), req.Settings, req.ClearGitHubToken, req.ClearWebhookAuth)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     admin.ID,
		Username:   admin.Username,
		Action:     "admin.updater.settings",
		TargetType: "settings",
		TargetID:   updater.SettingKey,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     fmt.Sprintf("更新系統升級設定（來源=%s、含預發行=%v、已設定Webhook=%v）", saved.Repo, saved.AllowPrerelease, saved.WebhookURL != ""),
		CreatedAt:  time.Now().UTC(),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": saved.Masked(),
		"message":  "系統更新設定已儲存",
	})
}

func (s *Server) handleAdminCheckUpdates(w http.ResponseWriter, r *http.Request) {
	snap, err := s.updaterSvc.CheckUpdates(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":  err.Error(),
			"status": snap,
		})
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleAdminApplyUpdate(w http.ResponseWriter, r *http.Request) {
	admin := auth.UserFromContext(r.Context())
	var req struct {
		TagName string `json:"tag_name"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)

	if err := s.updaterSvc.StartApplyRelease(r.Context(), req.TagName); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	target := strings.TrimSpace(req.TagName)
	if target == "" {
		target = "latest"
	}
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     admin.ID,
		Username:   admin.Username,
		Action:     "admin.updater.apply",
		TargetType: "system",
		TargetID:   target,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     fmt.Sprintf("觸發一鍵下載並實裝系統更新（目標版本=%s）", target),
		CreatedAt:  time.Now().UTC(),
	})
	writeJSON(w, http.StatusAccepted, map[string]any{
		"message": "已開始下載並實裝更新，請勿關閉頁面",
		"status":  s.updaterSvc.Status(r.Context()),
	})
}

func (s *Server) handleAdminRollbackUpdate(w http.ResponseWriter, r *http.Request) {
	admin := auth.UserFromContext(r.Context())
	var req struct {
		TagName          string `json:"tag_name"`
		RestoreBaseImage bool   `json:"restore_base_image"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)

	if err := s.updaterSvc.Rollback(r.Context(), req.TagName, req.RestoreBaseImage); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	target := strings.TrimSpace(req.TagName)
	if req.RestoreBaseImage {
		target = "base-image"
	} else if target == "" {
		target = "previous"
	}
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     admin.ID,
		Username:   admin.Username,
		Action:     "admin.updater.rollback",
		TargetType: "system",
		TargetID:   target,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     fmt.Sprintf("執行系統版本回滾（目標=%s）", target),
		CreatedAt:  time.Now().UTC(),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "已切換版本並啟動服務重啟",
		"status":  s.updaterSvc.Status(r.Context()),
	})
}

func (s *Server) handleAdminTriggerUpdateWebhook(w http.ResponseWriter, r *http.Request) {
	admin := auth.UserFromContext(r.Context())
	statusCode, body, err := s.updaterSvc.TriggerWebhook(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     admin.ID,
		Username:   admin.Username,
		Action:     "admin.updater.webhook",
		TargetType: "system",
		TargetID:   "webhook",
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     fmt.Sprintf("觸發外部更新 Webhook（HTTP %d）", statusCode),
		CreatedAt:  time.Now().UTC(),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"message":     fmt.Sprintf("已觸發外部更新 Webhook（HTTP %d）", statusCode),
		"status_code": statusCode,
		"response":    body,
		"status":      s.updaterSvc.Status(r.Context()),
	})
}

func (s *Server) handleAdminDeleteInstalledRelease(w http.ResponseWriter, r *http.Request) {
	admin := auth.UserFromContext(r.Context())
	tag := strings.TrimSpace(chi.URLParam(r, "tag"))
	freedBytes, err := s.updaterSvc.DeleteInstalledRelease(r.Context(), tag)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     admin.ID,
		Username:   admin.Username,
		Action:     "admin.updater.delete_installed",
		TargetType: "system",
		TargetID:   tag,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     fmt.Sprintf("刪除本機已安裝舊版本 %s（釋放 %d bytes）", tag, freedBytes),
		CreatedAt:  time.Now().UTC(),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"message":     fmt.Sprintf("已刪除本機版本 %s", tag),
		"freed_bytes": freedBytes,
		"status":      s.updaterSvc.Status(r.Context()),
	})
}

func (s *Server) handleAdminPruneInstalledReleases(w http.ResponseWriter, r *http.Request) {
	admin := auth.UserFromContext(r.Context())
	var req struct {
		KeepCount int `json:"keep_count"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)

	res, err := s.updaterSvc.PruneInstalledReleases(r.Context(), req.KeepCount)
	if err != nil && len(res.DeletedTags) == 0 {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     admin.ID,
		Username:   admin.Username,
		Action:     "admin.updater.prune_installed",
		TargetType: "system",
		TargetID:   "installed_releases",
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     fmt.Sprintf("清理本機舊版本（刪除 %d 個、保留 %d 個、釋放 %d bytes）", len(res.DeletedTags), res.KeptCount, res.FreedBytes),
		CreatedAt:  time.Now().UTC(),
	})
	msg := "目前沒有需要清理的舊版本"
	if len(res.DeletedTags) > 0 {
		msg = fmt.Sprintf("已清理 %d 個過舊版本，保留 %d 個版本", len(res.DeletedTags), res.KeptCount)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": msg,
		"result":  res,
		"status":  s.updaterSvc.Status(r.Context()),
	})
}
