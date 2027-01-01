package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/eventbus"
	"github.com/mycloud/mycloud/internal/panel/plugins"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// --- V0.6 共用硬碟成員權限 ---

// maxDriveNameLength 限制硬碟自訂名稱長度，避免過長名稱破壞介面排版。
const maxDriveNameLength = 64

func (s *Server) handleUpdateDrive(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	driveID := chi.URLParam(r, "id")
	if key := auth.APIKeyFromContext(r.Context()); key != nil && !key.AllowsDrive(driveID) {
		writeError(w, http.StatusForbidden, "此 API Key 無權存取指定硬碟")
		return
	}
	drive, err := s.extStore.GetDriveByID(r.Context(), driveID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到指定硬碟")
		return
	}
	if drive.OwnerUserID != user.ID && user.Role != domain.RoleAdmin {
		writeError(w, http.StatusForbidden, "僅硬碟擁有者或系統管理員可重新命名硬碟")
		return
	}

	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}
	newName := strings.TrimSpace(req.Name)
	if newName == "" {
		writeError(w, http.StatusBadRequest, "硬碟名稱不可為空")
		return
	}
	if len([]rune(newName)) > maxDriveNameLength {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("硬碟名稱不可超過 %d 個字元", maxDriveNameLength))
		return
	}

	if err := s.extStore.UpdateDriveName(r.Context(), driveID, newName); err != nil {
		writeError(w, http.StatusInternalServerError, "更新硬碟名稱失敗")
		return
	}

	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     user.ID,
		Username:   user.Username,
		Action:     "drive.rename",
		TargetType: "drive",
		TargetID:   driveID,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     fmt.Sprintf("將硬碟「%s」重新命名為「%s」", drive.Name, newName),
		CreatedAt:  time.Now().UTC(),
	})

	updated, err := s.extStore.GetDriveByID(r.Context(), driveID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取更新後的硬碟資訊失敗")
		return
	}
	if updated.OwnerUserID == user.ID {
		updated.AccessRole = "owner"
		updated.CanDownload = true
		updated.CanDelete = true
		updated.CanShare = true
	}
	writeJSON(w, http.StatusOK, map[string]any{"drive": updated})
}

func (s *Server) handleListSharedDrives(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	drives, err := s.extStore.ListSharedDrivesForUser(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取共用硬碟失敗")
		return
	}
	if key := auth.APIKeyFromContext(r.Context()); key != nil && key.DriveID != "" {
		filtered := make([]domain.Drive, 0, len(drives))
		for _, d := range drives {
			if key.AllowsDrive(d.ID) {
				filtered = append(filtered, d)
			}
		}
		drives = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"drives": drives})
}

func (s *Server) handleListDriveMembers(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	driveID := chi.URLParam(r, "id")
	if _, err := s.canAccessDrive(r.Context(), user, driveID, false); err != nil {
		writeError(w, http.StatusForbidden, "無權查看成員")
		return
	}
	members, err := s.extStore.ListDriveMembers(r.Context(), driveID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取成員列表失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

func (s *Server) handleAddDriveMember(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	driveID := chi.URLParam(r, "id")
	if key := auth.APIKeyFromContext(r.Context()); key != nil && !key.AllowsDrive(driveID) {
		writeError(w, http.StatusForbidden, "此 API Key 無權存取指定硬碟")
		return
	}
	drive, err := s.extStore.GetDriveByID(r.Context(), driveID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到硬碟")
		return
	}
	if drive.OwnerUserID != user.ID && user.Role != domain.RoleAdmin {
		writeError(w, http.StatusForbidden, "僅硬碟擁有者或管理員可管理成員")
		return
	}

	var req struct {
		Identifier  string `json:"identifier"` // 使用者帳號或 Email
		Role        string `json:"role"`       // admin | editor | viewer
		CanDownload bool   `json:"can_download"`
		CanDelete   bool   `json:"can_delete"`
		CanShare    bool   `json:"can_share"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}

	target, err := s.store.GetUserByUsernameOrEmail(r.Context(), req.Identifier)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到指定使用者")
		return
	}
	if target.ID == drive.OwnerUserID {
		writeError(w, http.StatusBadRequest, "硬碟擁有者本身已具備完整權限，無需重複加入共用成員")
		return
	}
	if req.Role == "" {
		req.Role = "viewer"
	}
	switch req.Role {
	case "admin", "editor", "viewer":
	default:
		writeError(w, http.StatusBadRequest, "無效的成員角色（僅允許 admin / editor / viewer）")
		return
	}

	m := &domain.DriveMember{
		DriveID:     driveID,
		UserID:      target.ID,
		Role:        req.Role,
		CanDownload: req.CanDownload,
		CanDelete:   req.CanDelete,
		CanShare:    req.CanShare,
	}
	if err := s.extStore.UpsertDriveMember(r.Context(), m); err != nil {
		if strings.Contains(err.Error(), "plan_") {
			writeError(w, 403, "方案未開放此功能或已達方案數量上限")
			return
		}
		writeError(w, http.StatusInternalServerError, "新增共用成員失敗")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"member": m})
}

func (s *Server) handleRemoveDriveMember(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	driveID := chi.URLParam(r, "id")
	memberUserID := chi.URLParam(r, "userId")
	if key := auth.APIKeyFromContext(r.Context()); key != nil && !key.AllowsDrive(driveID) {
		writeError(w, http.StatusForbidden, "此 API Key 無權存取指定硬碟")
		return
	}
	drive, err := s.extStore.GetDriveByID(r.Context(), driveID)
	if err != nil || (drive.OwnerUserID != user.ID && user.Role != domain.RoleAdmin) {
		writeError(w, http.StatusForbidden, "沒有權限移除成員")
		return
	}
	_ = s.extStore.RemoveDriveMember(r.Context(), driveID, memberUserID)
	writeJSON(w, http.StatusOK, map[string]any{"message": "已移除成員"})
}

// --- V0.6 公開分享連結 & 檔案收集 ---

func (s *Server) handleCreateShare(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	p, e := s.store.GetPlanByID(r.Context(), user.PlanID)
	if e != nil || !p.AllowPublicShare {
		writeError(w, 403, "方案未開放公開分享")
		return
	}
	var req struct {
		ShareType       string `json:"share_type"` // file | folder | request
		DriveID         string `json:"drive_id"`
		FileID          string `json:"file_id"`
		Password        string `json:"password"`
		ExpireHours     int    `json:"expire_hours"`
		MaxDownloads    int    `json:"max_downloads"`
		AllowPreview    bool   `json:"allow_preview"`
		AllowDownload   bool   `json:"allow_download"`
		AllowUpload     bool   `json:"allow_upload"`
		RequireLogin    bool   `json:"require_login"`
		ReplaceExisting bool   `json:"replace_existing"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的分享請求")
		return
	}
	if req.ShareType == "" {
		req.ShareType = "file"
	}

	// 同步攔截鉤子：允許具備 hooks.intercept:before_share 的執行中插件進行分享前合規檢查
	if s.pluginMgr != nil {
		if allow, reason := s.pluginMgr.InterceptSync(r.Context(), plugins.SyncHookBeforeShare, user.ID, map[string]any{
			"share_type":     req.ShareType,
			"drive_id":       req.DriveID,
			"file_id":        req.FileID,
			"has_password":   strings.TrimSpace(req.Password) != "",
			"expire_hours":   req.ExpireHours,
			"require_login":  req.RequireLogin,
		}); !allow {
			writeError(w, http.StatusForbidden, reason)
			return
		}
	}

	driveID := req.DriveID
	var targetFileName string
	if req.FileID != "" {
		f, err := s.extStore.GetFileByID(r.Context(), req.FileID)
		if err != nil {
			writeError(w, http.StatusNotFound, "找不到欲分享的檔案")
			return
		}
		driveID = f.DriveID
		targetFileName = f.Name
	}
	_, member, err := s.resolveDriveAccess(r.Context(), user, driveID)
	if err != nil {
		writeError(w, http.StatusForbidden, "沒有分享此資源的權限")
		return
	}
	if member != nil {
		if !member.CanShare {
			writeError(w, http.StatusForbidden, "您在此共用硬碟沒有建立分享的權限")
			return
		}
		if (req.ShareType == "request" || req.AllowUpload) && member.Role != "editor" && member.Role != "admin" {
			writeError(w, http.StatusForbidden, "唯讀成員無法建立檔案收集或允許上傳的分享連結")
			return
		}
		if (req.AllowDownload || req.ShareType == "file") && !member.CanDownload {
			writeError(w, http.StatusForbidden, "您在此共用硬碟沒有下載權限，無法建立可下載的分享連結")
			return
		}
	}

	// 檢查密碼格式（留空不設密碼；有設密碼至少 4 個字元），改採 Argon2id 加鹽雜湊
	var pwHash string
	if trimmedPw := strings.TrimSpace(req.Password); trimmedPw != "" {
		if len(trimmedPw) < 4 {
			writeError(w, http.StatusBadRequest, "分享密碼至少需要 4 個字元（若不設密碼請留空）")
			return
		}
		hashed, hashErr := security.HashSecret(trimmedPw)
		if hashErr != nil {
			writeError(w, http.StatusInternalServerError, "分享密碼加密失敗")
			return
		}
		pwHash = hashed
	}

	var replaced *domain.ShareLink
	// 單檔不可同時存在多個有效分享連結：若已分享且未指定替換，回傳 409 與既有分享資訊
	if req.ShareType == "file" && req.FileID != "" {
		if existing, err := s.fullStore.GetActiveShareByFileID(r.Context(), req.FileID, user.ID); err == nil && existing != nil {
			if !req.ReplaceExisting {
				writeJSON(w, http.StatusConflict, map[string]any{
					"error":          "此檔案已經建立過分享連結，請選擇是否撤銷舊連結並重新分享",
					"already_shared": true,
					"existing_share": existing,
					"existing_url":   "/s/" + existing.Token,
				})
				return
			}
			replaced = existing
		}
	}

	token, err := security.GenerateRandomHex(12)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "產生分享代碼失敗")
		return
	}

	var exp *time.Time
	if req.ExpireHours > 0 {
		t := time.Now().UTC().Add(time.Duration(req.ExpireHours) * time.Hour)
		exp = &t
	}

	sh := &domain.ShareLink{
		ID:            uuid.NewString(),
		Token:         token,
		ShareType:     req.ShareType,
		DriveID:       driveID,
		FileID:        req.FileID,
		FileName:      targetFileName,
		CreatedBy:     user.ID,
		PasswordHash:  pwHash,
		HasPassword:   pwHash != "",
		ExpiresAt:     exp,
		MaxDownloads:  req.MaxDownloads,
		AllowPreview:  req.AllowPreview || req.ShareType == "file",
		AllowDownload: req.AllowDownload || req.ShareType == "file",
		AllowUpload:   req.AllowUpload || req.ShareType == "request",
		RequireLogin:  req.RequireLogin,
		CreatedAt:     time.Now().UTC(),
	}
	if replaced != nil {
		sh.ReplaceID = replaced.ID
	}
	if err := s.extStore.CreateShare(r.Context(), sh); err != nil {
		if strings.Contains(err.Error(), "plan_") {
			writeError(w, 403, "方案未開放此功能或已達方案數量上限")
			return
		}
		writeError(w, http.StatusInternalServerError, "建立分享連結失敗")
		return
	}

	if existing := replaced; existing != nil {
		_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
			ID:         uuid.NewString(),
			UserID:     user.ID,
			Username:   user.Username,
			Action:     "share.revoke",
			TargetType: "share",
			TargetID:   existing.ID,
			IPAddress:  s.authSvc.ClientIP(r),
			Detail:     fmt.Sprintf("撤銷檔案「%s」的舊公開分享連結 (/s/%s) 以重新分享", targetFileName, existing.Token),
			CreatedAt:  time.Now().UTC(),
		})
	}
	prefix := "/s/"
	if sh.ShareType == "request" {
		prefix = "/request/"
	}
	pwDesc := "無密碼"
	if sh.HasPassword {
		pwDesc = "含密碼保護"
	}
	detail := fmt.Sprintf("建立檔案「%s」的公開分享連結 (%s%s，%s)", targetFileName, prefix, sh.Token, pwDesc)
	if sh.ShareType == "request" {
		detail = fmt.Sprintf("建立檔案收集連結 (%s%s，%s)", prefix, sh.Token, pwDesc)
	}
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     user.ID,
		Username:   user.Username,
		Action:     "share.create",
		TargetType: "share",
		TargetID:   sh.ID,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     detail,
		CreatedAt:  time.Now().UTC(),
	})

	if s.eventBus != nil {
		s.eventBus.PublishAsync(eventbus.Event{
			Topic:      eventbus.TopicShareCreated,
			ActorID:    user.ID,
			ResourceID: sh.ID,
			Payload: map[string]any{
				"share_id":   sh.ID,
				"share_type": sh.ShareType,
				"drive_id":   sh.DriveID,
				"file_id":    sh.FileID,
				"file_name":  targetFileName,
			},
		})
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"share":     sh,
		"share_url": prefix + sh.Token,
	})
}

func (s *Server) handleListMyShares(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	shares, err := s.extStore.ListSharesByUser(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取分享清單失敗")
		return
	}
	if key := auth.APIKeyFromContext(r.Context()); key != nil && key.DriveID != "" {
		filtered := make([]domain.ShareLink, 0, len(shares))
		for _, sh := range shares {
			if key.AllowsDrive(sh.DriveID) {
				filtered = append(filtered, sh)
			}
		}
		shares = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"shares": shares})
}

func (s *Server) handleRevokeShare(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	shareID := chi.URLParam(r, "id")

	sh, err := s.fullStore.GetShareByID(r.Context(), shareID)
	if err != nil || sh == nil || (sh.CreatedBy != user.ID && user.Role != domain.RoleAdmin) {
		writeError(w, http.StatusNotFound, "找不到分享連結或沒有撤銷權限")
		return
	}
	if key := auth.APIKeyFromContext(r.Context()); key != nil && !key.AllowsDrive(sh.DriveID) {
		writeError(w, http.StatusForbidden, "此 API Key 無權操作該硬碟的分享連結")
		return
	}

	detail := fmt.Sprintf("撤銷分享連結 (%s)", shareID)
	if sh.ShareType == "request" {
		detail = fmt.Sprintf("撤銷檔案收集連結 (/request/%s)", sh.Token)
	} else if sh.FileName != "" {
		detail = fmt.Sprintf("撤銷檔案「%s」的公開分享連結 (/s/%s)", sh.FileName, sh.Token)
	} else {
		detail = fmt.Sprintf("撤銷公開分享連結 (/s/%s)", sh.Token)
	}

	_ = s.extStore.RevokeShare(r.Context(), shareID, sh.CreatedBy)
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     user.ID,
		Username:   user.Username,
		Action:     "share.revoke",
		TargetType: "share",
		TargetID:   shareID,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     detail,
		CreatedAt:  time.Now().UTC(),
	})
	if s.eventBus != nil {
		s.eventBus.PublishAsync(eventbus.Event{
			Topic:      eventbus.TopicShareRevoked,
			ActorID:    user.ID,
			ResourceID: shareID,
			Payload: map[string]any{
				"share_id":   shareID,
				"share_type": sh.ShareType,
				"drive_id":   sh.DriveID,
				"file_id":    sh.FileID,
				"file_name":  sh.FileName,
			},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "已撤銷分享連結"})
}

// verifySharePassword 驗證分享連結密碼（支援新版 Argon2id 雜湊與舊版無鹽 SHA-256 向下相容）。
func verifySharePassword(raw, storedHash string) bool {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(storedHash, "$argon2id$") {
		ok, err := security.VerifyPassword(trimmed, storedHash)
		return err == nil && ok
	}
	return security.ConstantTimeEqual(security.SHA256Hex("share:"+trimmed), storedHash)
}

// checkShareRequireLogin 當分享連結設定 RequireLogin 時，強制驗證請求已附帶有效的已登入 Session。
func (s *Server) checkShareRequireLogin(w http.ResponseWriter, r *http.Request, sh *domain.ShareLink) bool {
	if !sh.RequireLogin {
		return true
	}
	if _, err := s.authSvc.AuthenticateSession(r); err != nil {
		writeError(w, http.StatusUnauthorized, "此分享連結僅限已登入使用者存取，請先登入系統")
		return false
	}
	return true
}

func (s *Server) handlePublicShareInfo(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	sh, err := s.extStore.GetShareByToken(r.Context(), token)
	if err != nil || sh.Revoked {
		writeError(w, http.StatusNotFound, "此分享連結不存在或已撤銷")
		return
	}
	if !s.checkShareRequireLogin(w, r, sh) {
		return
	}
	if sh.ExpiresAt != nil && time.Now().UTC().After(*sh.ExpiresAt) {
		writeError(w, http.StatusGone, "此分享連結已過期")
		return
	}
	if sh.MaxDownloads > 0 && sh.DownloadCount >= sh.MaxDownloads {
		writeError(w, http.StatusGone, "此分享連結已達最大下載次數")
		return
	}
	// 有設密碼時不洩漏檔案名稱與詳細資訊，待輸入正確密碼解鎖後才回傳
	if sh.HasPassword {
		writeJSON(w, http.StatusOK, map[string]any{
			"locked": true,
			"share": map[string]any{
				"token":        sh.Token,
				"share_type":   sh.ShareType,
				"has_password": true,
			},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"locked": false,
		"share":  sh,
	})
}

func (s *Server) handlePublicShareUnlock(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	sh, err := s.extStore.GetShareByToken(r.Context(), token)
	if err != nil || sh.Revoked {
		writeError(w, http.StatusNotFound, "此分享連結不存在或已撤銷")
		return
	}
	if !s.checkShareRequireLogin(w, r, sh) {
		return
	}
	if sh.ExpiresAt != nil && time.Now().UTC().After(*sh.ExpiresAt) {
		writeError(w, http.StatusGone, "此分享連結已過期")
		return
	}
	if sh.MaxDownloads > 0 && sh.DownloadCount >= sh.MaxDownloads {
		writeError(w, http.StatusGone, "此分享連結已達最大下載次數")
		return
	}
	if !s.authSvc.AllowPublicAction("share:" + token + ":" + s.authSvc.ClientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "嘗試次數過多，請稍後再試")
		return
	}
	var req struct {
		Password       string `json:"password"`
		TurnstileToken string `json:"turnstile_token"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
	if ok, msg := s.verifyTurnstileIfRequired(r, "share", req.TurnstileToken); !ok {
		writeError(w, http.StatusForbidden, msg)
		return
	}
	if sh.HasPassword && !verifySharePassword(req.Password, sh.PasswordHash) {
		s.authSvc.RecordPublicFailure("share:" + token + ":" + s.authSvc.ClientIP(r))
		writeError(w, http.StatusUnauthorized, "分享密碼錯誤，請重新輸入")
		return
	}
	s.authSvc.ResetPublicAction("share:" + token + ":" + s.authSvc.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"locked": false,
		"share":  sh,
	})
}

func (s *Server) handlePublicShareTicket(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	sh, err := s.extStore.GetShareByToken(r.Context(), token)
	if err != nil || sh.Revoked || sh.ShareType == "request" {
		writeError(w, http.StatusNotFound, "分享連結無效或已撤銷")
		return
	}
	if !s.checkShareRequireLogin(w, r, sh) {
		return
	}
	if sh.ExpiresAt != nil && time.Now().UTC().After(*sh.ExpiresAt) {
		writeError(w, http.StatusGone, "分享連結已過期")
		return
	}
	if sh.MaxDownloads > 0 && sh.DownloadCount >= sh.MaxDownloads {
		writeError(w, http.StatusGone, "已達最大下載次數")
		return
	}

	var req struct {
		Password string `json:"password"`
		Purpose  string `json:"purpose"` // download | preview_image | preview_media
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)

	if sh.HasPassword {
		rateKey := "share:" + token + ":" + s.authSvc.ClientIP(r)
		if !s.authSvc.AllowPublicAction(rateKey) {
			writeError(w, http.StatusTooManyRequests, "嘗試次數過多，請稍後再試")
			return
		}
		if !verifySharePassword(req.Password, sh.PasswordHash) {
			s.authSvc.RecordPublicFailure(rateKey)
			writeError(w, http.StatusUnauthorized, "分享密碼錯誤")
			return
		}
		s.authSvc.ResetPublicAction(rateKey)
	}

	fileNode, err := s.extStore.GetFileByID(r.Context(), sh.FileID)
	if err != nil || fileNode.IsTrashed {
		writeError(w, http.StatusNotFound, "分享的檔案已不存在")
		return
	}
	drive, err := s.extStore.GetDriveByID(r.Context(), sh.DriveID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到所屬硬碟")
		return
	}
	node, err := s.store.GetNodeByID(r.Context(), drive.NodeID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "儲存節點無法存取")
		return
	}

	scope := security.ScopeDownload
	ttlSec := s.cfg.Transfer.DownloadTicketSec
	isPreview := false
	switch req.Purpose {
	case "preview_image":
		if !sh.AllowPreview {
			writeError(w, http.StatusForbidden, "此分享連結未開放線上預覽")
			return
		}
		scope = security.ScopePreviewImage
		ttlSec = s.cfg.Transfer.PreviewImageSec
		isPreview = true
	case "preview_media":
		if !sh.AllowPreview {
			writeError(w, http.StatusForbidden, "此分享連結未開放線上預覽")
			return
		}
		scope = security.ScopePreviewMedia
		ttlSec = s.cfg.Transfer.PreviewMediaSec
		isPreview = true
	default:
		if !sh.AllowDownload {
			writeError(w, http.StatusForbidden, "此分享連結未開放下載")
			return
		}
	}

	creator, e := s.store.GetUserByID(r.Context(), sh.CreatedBy)
	if e != nil || !creator.IsActive {
		writeError(w, 403, "分享者帳號無法使用")
		return
	}
	plan, e := s.store.GetPlanByID(r.Context(), creator.PlanID)
	if e != nil || !plan.AllowPublicShare {
		writeError(w, 403, "方案未開放分享")
		return
	}
	signedToken, err := s.signer.Sign(security.TransferClaims{UserID: creator.ID, MaxFiles: plan.Policy.Downloads, MaxBytesPerSec: int64(plan.MaxDownloadMBps) << 20,
		DriveID: drive.ID,
		NodeID:  node.ID,
		FileID:  fileNode.ObjectID,
		Scope:   scope,
	}, time.Duration(ttlSec)*time.Second)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "簽發下載憑證失敗")
		return
	}

	if err := s.fullStore.AddDailyUsage(r.Context(), creator.ID, 0, fileNode.SizeBytes); err != nil {
		writeError(w, 403, "本月流量不足或無法記錄用量")
		return
	}
	if !isPreview {
		_ = s.extStore.IncrementShareDownload(r.Context(), sh.ID)
	}
	signedURL := fmt.Sprintf("%s/files/%s/content?token=%s&filename=%s&mime=%s",
		s.resolveNodeBaseURL(node),
		url.PathEscape(fileNode.ObjectID),
		url.QueryEscape(signedToken),
		url.QueryEscape(fileNode.Name),
		url.QueryEscape(fileNode.MimeType),
	)
	zipListURL := fmt.Sprintf("%s/files/%s/zip-list?token=%s",
		s.resolveNodeBaseURL(node),
		url.PathEscape(fileNode.ObjectID),
		url.QueryEscape(signedToken),
	)
	writeJSON(w, http.StatusOK, map[string]any{
		"url":          signedURL,
		"zip_list_url": zipListURL,
		"file_name":    fileNode.Name,
		"mime_type":    fileNode.MimeType,
		"size_bytes":   fileNode.SizeBytes,
	})
}

// --- V0.5 / V0.7 管理員進階功能（多硬碟、遷移、方案、備份、Webhook） ---

func (s *Server) handleAdminCreateDrive(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OwnerUserID string `json:"owner_user_id"`
		NodeID      string `json:"node_id"`
		Name        string `json:"name"`
		QuotaGB     int64  `json:"quota_gb"`
		IsShared    bool   `json:"is_shared"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}
	if req.OwnerUserID == "" || strings.TrimSpace(req.Name) == "" || req.QuotaGB <= 0 {
		writeError(w, http.StatusBadRequest, "缺少必要參數（owner_user_id / name / quota_gb）")
		return
	}
	now := time.Now().UTC()
	owner, e := s.store.GetUserByID(r.Context(), req.OwnerUserID)
	if e != nil {
		writeError(w, 404, "找不到使用者")
		return
	}
	s.placementMu.Lock()
	defer s.placementMu.Unlock()
	req.NodeID = s.place(r.Context(), owner.PlanID, req.NodeID, req.QuotaGB)
	if req.NodeID == "" {
		writeError(w, 409, "沒有符合方案與容量要求的可用節點")
		return
	}
	d := &domain.Drive{
		ID:          uuid.NewString(),
		OwnerUserID: req.OwnerUserID,
		NodeID:      req.NodeID,
		Name:        strings.TrimSpace(req.Name),
		IsShared:    req.IsShared,
		QuotaBytes:  req.QuotaGB * 1024 * 1024 * 1024,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.store.CreateDrive(r.Context(), d); err != nil {
		if strings.Contains(err.Error(), "plan_") {
			writeError(w, 403, "方案未開放此功能或已達方案數量上限")
			return
		}
		writeError(w, http.StatusInternalServerError, "建立硬碟失敗")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"drive": d})
}

func (s *Server) handleAdminMigrateDrive(w http.ResponseWriter, r *http.Request) {
	driveID := chi.URLParam(r, "id")
	var req struct {
		TargetNodeID string `json:"target_node_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.TargetNodeID == "" {
		writeError(w, http.StatusBadRequest, "請指定目標節點 target_node_id")
		return
	}
	job := &domain.BackgroundJob{
		ID:          uuid.NewString(),
		JobType:     "migrate_drive",
		Status:      "pending",
		PayloadJSON: fmt.Sprintf(`{"drive_id":%q,"target_node_id":%q}`, driveID, req.TargetNodeID),
		Progress:    0,
	}
	if err := s.extStore.CreateJob(r.Context(), job); err != nil {
		writeError(w, http.StatusInternalServerError, "建立遷移工作失敗")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job, "message": "已排入跨節點遷移工作佇列"})
}

func (s *Server) handleAdminCreatePlan(w http.ResponseWriter, r *http.Request) {
	var p domain.Plan
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil || strings.TrimSpace(p.Name) == "" {
		writeError(w, http.StatusBadRequest, "無效的儲存方案格式")
		return
	}
	if !validPolicy(p.Policy) {
		writeError(w, 400, "無效的方案限制或分配策略")
		return
	}
	p.ID = "plan-" + uuid.NewString()[:8]
	if err := s.extStore.CreatePlan(r.Context(), &p); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			writeError(w, http.StatusConflict, "儲存方案名稱已存在")
			return
		}
		writeError(w, http.StatusInternalServerError, "建立儲存方案失敗")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"plan": p})
}

func (s *Server) handleAdminRunBackup(w http.ResponseWriter, r *http.Request) {
	if s.autoSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "備份服務未啟用")
		return
	}
	manifest, err := s.autoSvc.RunDatabaseBackup(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "執行資料庫備份失敗: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"manifest": manifest})
}

func (s *Server) handleAdminListJobs(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.extStore.ListJobs(r.Context(), 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取背景工作失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (s *Server) handleAdminSetWebhook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DiscordWebhookURL string `json:"discord_webhook_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}
	webhookURL := strings.TrimSpace(req.DiscordWebhookURL)
	if err := security.ValidateDiscordWebhookURL(webhookURL); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.SetSetting(r.Context(), "discord_webhook_url", webhookURL); err != nil {
		writeError(w, http.StatusInternalServerError, "保存 Webhook 設定失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "已更新 Discord Webhook 設定"})
}

// --- V1.0 TOTP 雙因素驗證 ---

func (s *Server) handleTOTPStatus(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	t, err := s.extStore.GetUserTOTP(r.Context(), user.ID)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "recovery_codes_remaining": 0})
		return
	}
	remaining, _ := s.fullStore.CountTOTPRecoveryCodes(r.Context(), user.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":                  t.Enabled,
		"recovery_codes_remaining": remaining,
	})
}

func (s *Server) handleTOTPSetup(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	// 若已啟用 2FA，重新設定必須驗證目前密碼與現行 TOTP，防止工作階段遭竊時直接重設 2FA
	if existing, err := s.extStore.GetUserTOTP(r.Context(), user.ID); err == nil && existing != nil && existing.Enabled {
		var req struct {
			Password string `json:"password"`
			Code     string `json:"code"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "已啟用 2FA 時重新設定須提供目前密碼與驗證碼")
			return
		}
		if !s.authSvc.AllowTOTP(user.ID) {
			writeError(w, http.StatusTooManyRequests, "2FA 驗證失敗次數過多，請稍後再試")
			return
		}
		if _, err := s.authSvc.VerifyCredentials(r.Context(), user.Username, req.Password, s.authSvc.ClientIP(r)); err != nil {
			writeError(w, http.StatusForbidden, "目前密碼驗證失敗")
			return
		}
		if !security.VerifyTOTPCode(existing.Secret, req.Code, time.Now()) {
			s.authSvc.RecordTOTPFailure(user.ID)
			writeError(w, http.StatusUnauthorized, "現行 2FA 驗證碼錯誤")
			return
		}
		s.authSvc.ResetTOTP(user.ID)
	}
	secret, err := security.GenerateTOTPSecret()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "產生 TOTP 密鑰失敗")
		return
	}
	if err := s.extStore.SaveUserTOTP(r.Context(), &domain.UserTOTP{
		UserID:      user.ID,
		Secret:      secret,
		Enabled:     false,
		BackupCodes: "[]",
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "保存 TOTP 密鑰失敗")
		return
	}
	uri := security.BuildOTPAuthURI(s.cfg.App.Name, user.Email, secret)
	writeJSON(w, http.StatusOK, map[string]any{
		"secret":      secret,
		"otpauth_uri": uri,
	})
}

func (s *Server) handleTOTPEnable(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if !s.authSvc.AllowTOTP(user.ID) {
		writeError(w, http.StatusTooManyRequests, "2FA 驗證失敗次數過多，請稍後再試")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的驗證碼格式")
		return
	}
	t, err := s.extStore.GetUserTOTP(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "請先執行 TOTP 設定")
		return
	}
	if !security.VerifyTOTPCode(t.Secret, req.Code, time.Now()) {
		s.authSvc.RecordTOTPFailure(user.ID)
		writeError(w, http.StatusUnauthorized, "TOTP 驗證碼錯誤，請確認手機驗證器時間是否同步")
		return
	}
	s.authSvc.ResetTOTP(user.ID)
	t.Enabled = true
	if err := s.extStore.SaveUserTOTP(r.Context(), t); err != nil {
		writeError(w, http.StatusInternalServerError, "啟用雙因素驗證失敗")
		return
	}
	plainCodes, codeHashes, _ := generateRecoveryCodes(8)
	if len(codeHashes) > 0 {
		_ = s.fullStore.ReplaceTOTPRecoveryCodes(r.Context(), user.ID, codeHashes)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message":        "已成功啟用雙因素驗證 (2FA)，請妥善保存以下一次性備用救援碼",
		"recovery_codes": plainCodes,
	})
}

func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	t, err := s.extStore.GetUserTOTP(r.Context(), user.ID)
	if err != nil || !t.Enabled {
		writeJSON(w, http.StatusOK, map[string]any{"message": "尚未啟用 2FA"})
		return
	}
	if !s.authSvc.AllowTOTP(user.ID) {
		writeError(w, http.StatusTooManyRequests, "2FA 驗證失敗次數過多，請稍後再試")
		return
	}
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || strings.TrimSpace(req.Password) == "" || strings.TrimSpace(req.Code) == "" {
		writeError(w, http.StatusBadRequest, "停用雙因素驗證須提供目前密碼與現行 6 位數驗證碼")
		return
	}
	if _, err := s.authSvc.VerifyCredentials(r.Context(), user.Username, req.Password, s.authSvc.ClientIP(r)); err != nil {
		writeError(w, http.StatusForbidden, "目前密碼驗證失敗")
		return
	}
	if !security.VerifyTOTPCode(t.Secret, req.Code, time.Now()) {
		s.authSvc.RecordTOTPFailure(user.ID)
		writeError(w, http.StatusUnauthorized, "雙因素驗證碼錯誤")
		return
	}
	s.authSvc.ResetTOTP(user.ID)
	t.Enabled = false
	_ = s.extStore.SaveUserTOTP(r.Context(), t)
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     user.ID,
		Username:   user.Username,
		Action:     "auth.totp.disable",
		TargetType: "user",
		TargetID:   user.ID,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     "使用者驗證密碼與 TOTP 後停用雙因素驗證",
		CreatedAt:  time.Now().UTC(),
	})
	writeJSON(w, http.StatusOK, map[string]any{"message": "已停用雙因素驗證"})
}
