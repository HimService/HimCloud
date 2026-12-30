package httpapi

import (
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/eventbus"
	"github.com/mycloud/mycloud/internal/shared/security"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"time"
)

func (s *Server) catalog(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	files, err := s.store.Catalog(ctx, auth.UserFromContext(ctx).ID, q.Get("cursor"), q.Get("own") == "1")
	if err != nil {
		writeError(w, 500, "無法讀取檔案")
		return
	}
	var cursor string
	if len(files) == 500 {
		cursor = files[499].ID
	}
	if key := auth.APIKeyFromContext(ctx); key != nil && key.DriveID != "" {
		filtered := make([]domain.FileNode, 0, len(files))
		for _, f := range files {
			if key.AllowsDrive(f.DriveID) {
				filtered = append(filtered, f)
			}
		}
		files = filtered
	}
	writeJSON(w, 200, map[string]any{"files": files, "cursor": cursor})
}
func (s *Server) preferences(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key := "preferences:" + auth.UserFromContext(ctx).ID
	if r.Method == "PUT" {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<10))
		var prefs map[string]json.RawMessage
		if err != nil || json.Unmarshal(raw, &prefs) != nil || prefs == nil {
			writeError(w, 400, "設定格式錯誤或超過 128 KB")
			return
		}
		if s.store.SetSetting(ctx, key, string(raw)) != nil {
			writeError(w, 500, "無法儲存偏好")
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	raw, ok, err := s.store.GetSetting(ctx, key)
	if err != nil {
		writeError(w, 500, "無法讀取偏好")
		return
	}
	if !ok {
		raw = "{}"
	}
	writeJSON(w, 200, json.RawMessage(raw))
}
func (s *Server) devices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.UserFromContext(ctx).ID
	current := auth.CurrentSessionID(ctx)
	if current == "" {
		writeError(w, 403, "請從瀏覽器登入")
		return
	}
	if r.Method == "DELETE" {
		id := chi.URLParam(r, "id")
		if id == current {
			writeError(w, 400, "請使用登出功能")
			return
		}
		var revokeErr error
		if id == "others" {
			revokeErr = s.store.RevokeOtherDevices(ctx, user, current)
		} else {
			revokeErr = s.store.RevokeDevice(ctx, user, id)
		}
		if revokeErr != nil {
			writeError(w, 500, "登出失敗")
			return
		}
	}
	devices, err := s.store.Devices(ctx, user)
	if err != nil {
		writeError(w, 500, "無法讀取裝置")
		return
	}
	writeJSON(w, 200, map[string]any{"current": current, "devices": devices})
}

func (s *Server) updateAccount(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.UserFromContext(ctx)
	current := auth.CurrentSessionID(ctx)
	var req struct{ Email, Password, NewPassword, Code string }
	if current == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req) != nil {
		writeError(w, 400, "請透過登入裝置操作")
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	addr, err := mail.ParseAddress(req.Email)
	if err != nil || addr.Address != req.Email || len(req.Email) > 254 || len(req.NewPassword) > 512 {
		writeError(w, 400, "請檢查電子郵件及密碼長度")
		return
	}
	verified, err := s.authSvc.VerifyCredentials(ctx, user.Username, req.Password, s.authSvc.ClientIP(r))
	if err != nil || verified.ID != user.ID {
		writeError(w, 403, "無法驗證目前密碼")
		return
	}
	t, err := s.extStore.GetUserTOTP(ctx, user.ID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		writeError(w, 403, "請確認雙因素驗證碼")
		return
	}
	if t != nil && t.Enabled {
		if !s.authSvc.AllowTOTP(user.ID) {
			writeError(w, http.StatusTooManyRequests, "2FA 驗證失敗次數過多，請稍後再試")
			return
		}
		if !security.VerifyTOTPCode(t.Secret, req.Code, time.Now()) {
			s.authSvc.RecordTOTPFailure(user.ID)
			writeError(w, 403, "請確認雙因素驗證碼")
			return
		}
		s.authSvc.ResetTOTP(user.ID)
	}
	hash := verified.PasswordHash
	if req.NewPassword != "" {
		hash, err = security.HashPassword(req.NewPassword)
		if err != nil {
			writeError(w, 400, "新密碼長度不足")
			return
		}
	}
	if err := s.store.UpdateAccount(ctx, user.ID, verified.PasswordHash, hash, req.Email); err != nil {
		writeError(w, 409, "信箱已使用或帳號資料已變更")
		return
	}
	if req.NewPassword != "" {
		_ = s.authSvc.RevokeUserSessions(ctx, user.ID, current)
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) batchTrash(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Drive string
		IDs   []string
		Trash *bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req) != nil || len(req.IDs) < 1 || len(req.IDs) > 10000 || req.Trash == nil {
		writeError(w, 400, "請選取 1 到 10000 個項目")
		return
	}
	ctx := r.Context()
	_, member, err := s.resolveDriveAccess(ctx, auth.UserFromContext(ctx), req.Drive)
	if err != nil || (member != nil && (member.Role != "editor" && member.Role != "admin" || (*req.Trash && !member.CanDelete))) {
		writeError(w, 403, "沒有編輯或刪除權限")
		return
	}
	if err := s.store.BatchTrash(ctx, req.Drive, req.IDs, *req.Trash); err != nil {
		writeError(w, 409, "檔案狀態已變更，沒有套用此次操作")
		return
	}
	if s.eventBus != nil && *req.Trash {
		actor := auth.UserFromContext(ctx)
		actorID := ""
		if actor != nil {
			actorID = actor.ID
		}
		for _, id := range req.IDs {
			s.eventBus.PublishAsync(eventbus.Event{
				Topic:      eventbus.TopicFileDeleted,
				ActorID:    actorID,
				ResourceID: id,
				Payload: map[string]any{
					"file_id":   id,
					"drive_id":  req.Drive,
					"permanent": false,
					"batch":     true,
				},
			})
		}
	}
	writeJSON(w, 200, map[string]int{"count": len(req.IDs)})
}
