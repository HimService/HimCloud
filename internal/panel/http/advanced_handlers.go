package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/automation"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

const maxInlineEditBytes = 5 * 1024 * 1024 // 線上純文字編輯上限 5 MiB

// --- 公開檔案收集連結 (/request/{token}) ---

func (s *Server) handlePublicRequestInfo(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	sh, err := s.extStore.GetShareByToken(r.Context(), token)
	if err != nil || sh.Revoked || sh.ShareType != "request" || !sh.AllowUpload {
		writeError(w, http.StatusNotFound, "此檔案收集連結無效或已關閉")
		return
	}
	if !s.checkShareRequireLogin(w, r, sh) {
		return
	}
	if sh.ExpiresAt != nil && time.Now().UTC().After(*sh.ExpiresAt) {
		writeError(w, http.StatusGone, "此檔案收集連結已過期")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request": map[string]any{
			"token":        sh.Token,
			"has_password": sh.HasPassword,
			"expires_at":   sh.ExpiresAt,
		},
	})
}

func (s *Server) handlePublicRequestCreateUpload(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	sh, err := s.extStore.GetShareByToken(r.Context(), token)
	if err != nil || sh.Revoked || sh.ShareType != "request" || !sh.AllowUpload {
		writeError(w, http.StatusNotFound, "檔案收集連結無效或已撤銷")
		return
	}
	if !s.checkShareRequireLogin(w, r, sh) {
		return
	}
	if sh.ExpiresAt != nil && time.Now().UTC().After(*sh.ExpiresAt) {
		writeError(w, http.StatusGone, "檔案收集連結已過期")
		return
	}

	var req struct {
		Password        string `json:"password"`
		FileName        string `json:"file_name"`
		MimeType        string `json:"mime_type"`
		TotalBytes      int64  `json:"total_bytes"`
		ChunkSize       int64  `json:"chunk_size"`
		DisableChunking bool   `json:"disable_chunking"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的上傳請求格式")
		return
	}
	if sh.HasPassword {
		rateKey := "request:" + token + ":" + s.authSvc.ClientIP(r)
		if !s.authSvc.AllowPublicAction(rateKey) {
			writeError(w, http.StatusTooManyRequests, "嘗試次數過多，請稍後再試")
			return
		}
		if !verifySharePassword(req.Password, sh.PasswordHash) {
			s.authSvc.RecordPublicFailure(rateKey)
			writeError(w, http.StatusUnauthorized, "收集連結密碼錯誤")
			return
		}
		s.authSvc.ResetPublicAction(rateKey)
	}

	req.FileName = strings.TrimSpace(req.FileName)
	if !isSafeFileName(req.FileName) || req.TotalBytes < 0 {
		writeError(w, http.StatusBadRequest, "無效的檔案名稱或大小")
		return
	}

	drive, err := s.extStore.GetDriveByID(r.Context(), sh.DriveID)
	if err != nil {
		writeError(w, http.StatusNotFound, "目標硬碟不存在")
		return
	}
	node, err := s.store.GetNodeByID(r.Context(), drive.NodeID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "儲存節點無法連線")
		return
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
	if plan.MaxFileSizeGB > 0 && req.TotalBytes > plan.MaxFileSizeGB<<30 || !s.withinTraffic(r.Context(), creator, plan.Policy, req.TotalBytes) {
		writeError(w, 403, "超過單檔或月流量限制")
		return
	}
	chunkSize, totalChunks := s.resolveUploadChunkSize(node, req.TotalBytes, req.ChunkSize, req.DisableChunking)

	now := time.Now().UTC()
	exp := now.Add(time.Duration(s.cfg.Transfer.UploadSessionHrs) * time.Hour)
	upload := &domain.UploadSession{
		ID:          uuid.NewString(),
		DriveID:     drive.ID,
		NodeID:      node.ID,
		ParentID:    sh.FileID, // 若指定目標資料夾 ID 則自動存入該資料夾
		UserID:      sh.CreatedBy,
		FileName:    req.FileName,
		MimeType:    req.MimeType,
		TotalBytes:  req.TotalBytes,
		ChunkSize:   chunkSize,
		TotalChunks: totalChunks,
		Status:      "pending",
		ExpiresAt:   exp,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := s.extStore.ReserveQuotaAndCreateUpload(r.Context(), upload); err != nil {
		writeError(w, http.StatusInsufficientStorage, err.Error())
		return
	}

	nc, err := s.nodeMgr.ClientForNode(node.ID)
	if err != nil {
		_ = s.extStore.FailOrCancelUpload(r.Context(), upload.ID, "failed", err.Error())
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if err := nc.CreateUpload(r.Context(), protocol.UploadRequest{
		UploadID:   upload.ID,
		DriveID:    drive.ID,
		FileName:   upload.FileName,
		TotalBytes: upload.TotalBytes,
		ChunkSize:  upload.ChunkSize,
		ExpiresAt:  exp.Unix(),
	}); err != nil {
		_ = s.extStore.FailOrCancelUpload(r.Context(), upload.ID, "failed", err.Error())
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	uploadToken, err := s.signer.Sign(security.TransferClaims{
		UserID:   sh.CreatedBy,
		DriveID:  drive.ID,
		NodeID:   node.ID,
		UploadID: upload.ID,
		Scope:    security.ScopeUpload,
		MaxBytes: upload.TotalBytes, MaxFiles: plan.MaxConcurrency, MaxBytesPerSec: int64(plan.MaxUploadMBps) << 20,
	}, time.Duration(s.cfg.Transfer.UploadTicketSec)*time.Second)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "簽發上傳憑證失敗")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"upload":        upload,
		"node_base_url": s.resolveNodeBaseURL(node),
		"upload_token":  uploadToken,
	})
}

// --- 線上文字／程式碼編輯（自動產生歷史版本） ---

func (s *Server) handleEditTextFileContent(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	fileID := chi.URLParam(r, "id")
	fileNode, err := s.extStore.GetFileByID(r.Context(), fileID)
	if err != nil || fileNode.IsDir {
		writeError(w, http.StatusNotFound, "找不到可編輯的檔案")
		return
	}
	drive, err := s.canAccessDrive(r.Context(), user, fileNode.DriveID, true)
	if err != nil {
		writeError(w, http.StatusForbidden, "沒有編輯權限")
		return
	}
	node, err := s.store.GetNodeByID(r.Context(), drive.NodeID)
	if err != nil || node.MaintenanceMode || node.Status == domain.NodeStatusDisabled {
		writeError(w, http.StatusServiceUnavailable, "目標儲存節點目前處於維護或停用狀態")
		return
	}
	nodeClient, err := s.nodeMgr.ClientForNode(drive.NodeID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "目標儲存節點目前離線或無法連線")
		return
	}

	data, err := io.ReadAll(io.LimitReader(r.Body, maxInlineEditBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "讀取檔案內容失敗")
		return
	}
	if len(data) > maxInlineEditBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "線上編輯檔案不得超過 5 MiB")
		return
	}
	if drive.UsedBytes+drive.ReservedBytes+drive.TrashBytes+drive.VersionBytes+int64(len(data)) > drive.QuotaBytes {
		writeError(w, http.StatusInsufficientStorage, "硬碟剩餘容量不足")
		return
	}
	plan, planErr := s.store.GetPlanByID(r.Context(), user.PlanID)
	if planErr != nil || !s.withinTraffic(r.Context(), user, plan.Policy, int64(len(data))) {
		writeError(w, http.StatusForbidden, "本月流量額度不足")
		return
	}

	saved, err := nodeClient.SaveInline(r.Context(), protocol.SaveInlineObjectRequest{
		DriveID: drive.ID,
		Data:    data,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "保存新版本物件失敗")
		return
	}

	updated, err := s.fullStore.ReplaceFileWithNewVersion(r.Context(), fileNode.ID, saved.ObjectID, saved.SHA256, int64(len(data)), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新檔案版本紀錄失敗")
		return
	}
	_ = s.fullStore.AddDailyUsage(r.Context(), user.ID, int64(len(data)), 0)
	writeJSON(w, http.StatusOK, map[string]any{"file": updated})
}

// --- ZIP 線上列表與圖片縮圖 Signed URL ---

func (s *Server) handleFileAuxTickets(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	fileID := chi.URLParam(r, "id")
	fileNode, err := s.extStore.GetFileByID(r.Context(), fileID)
	if err != nil || fileNode.IsDir {
		writeError(w, http.StatusNotFound, "找不到檔案")
		return
	}
	drive, member, err := s.resolveDriveAccess(r.Context(), user, fileNode.DriveID)
	if err != nil || (member != nil && !member.CanDownload) {
		writeError(w, http.StatusForbidden, "沒有權限")
		return
	}
	node, err := s.store.GetNodeByID(r.Context(), drive.NodeID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "找不到節點")
		return
	}

	token, err := s.signer.Sign(security.TransferClaims{
		UserID:  user.ID,
		DriveID: drive.ID,
		NodeID:  node.ID,
		FileID:  fileNode.ObjectID,
		Scope:   security.ScopePreviewImage,
	}, 10*time.Minute)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "簽發預覽憑證失敗")
		return
	}

	base := s.resolveNodeBaseURL(node)
	q := url.QueryEscape(token)
	thumbURL := fmt.Sprintf("%s/files/%s/thumbnail?token=%s", base, url.PathEscape(fileNode.ObjectID), q)
	resp := map[string]any{
		"zip_list_url":  fmt.Sprintf("%s/files/%s/zip-list?token=%s", base, url.PathEscape(fileNode.ObjectID), q),
		"thumbnail_url": thumbURL,
	}

	// 若目標檔案為影片，附上 kind=video 供 Node 嘗試 FFmpeg 縮圖，並額外簽發串流預覽 URL 作為前端擷取首幀的降級來源
	if videoMIME, ok := detectVideoMIME(fileNode.Name, fileNode.MimeType); ok {
		resp["thumbnail_url"] = thumbURL + "&kind=video"
		mediaTTL := time.Duration(s.cfg.Transfer.PreviewMediaSec) * time.Second
		if mediaTTL <= 0 {
			mediaTTL = 10 * time.Minute
		}
		if mediaToken, mErr := s.signer.Sign(security.TransferClaims{
			UserID:  user.ID,
			DriveID: drive.ID,
			NodeID:  node.ID,
			FileID:  fileNode.ObjectID,
			Scope:   security.ScopePreviewMedia,
		}, mediaTTL); mErr == nil {
			resp["preview_url"] = fmt.Sprintf(
				"%s/files/%s/content?token=%s&filename=%s&mime=%s",
				base,
				url.PathEscape(fileNode.ObjectID),
				url.QueryEscape(mediaToken),
				url.QueryEscape(fileNode.Name),
				url.QueryEscape(videoMIME),
			)
		}
	}

	writeJSON(w, http.StatusOK, resp)
}

// detectVideoMIME 依據副檔名與已記錄 MIME 判斷檔案是否為影片，並回傳標準化 MIME 類型。
func detectVideoMIME(name, rawMIME string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(name)))
	switch ext {
	case ".mp4", ".m4v":
		return "video/mp4", true
	case ".webm":
		return "video/webm", true
	case ".mov":
		return "video/quicktime", true
	case ".ogv":
		return "video/ogg", true
	case ".mkv":
		return "video/x-matroska", true
	case ".avi":
		return "video/x-msvideo", true
	}
	baseMIME := strings.ToLower(strings.TrimSpace(strings.Split(rawMIME, ";")[0]))
	if strings.HasPrefix(baseMIME, "video/") {
		return baseMIME, true
	}
	return "", false
}

// --- 個人 API Key 管理 ---

func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	keys, err := s.fullStore.ListAPIKeysByUser(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取 API Key 失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"api_keys": keys})
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	var req struct {
		Name          string   `json:"name"`
		Scopes        []string `json:"scopes"`
		DriveID       string   `json:"drive_id"`
		ExpiresInDays int      `json:"expires_in_days"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "請輸入 API Key 名稱")
		return
	}
	allowedScopes := map[string]bool{"*": true, "read": true, "write": true, "webdav": true, "s3": true, "sync": true}
	var scopes []string
	for _, sc := range req.Scopes {
		sc = strings.ToLower(strings.TrimSpace(sc))
		if sc == "" {
			continue
		}
		if !allowedScopes[sc] {
			writeError(w, http.StatusBadRequest, "不支援的 API Key 權限範圍: "+sc)
			return
		}
		scopes = append(scopes, sc)
	}
	driveID := strings.TrimSpace(req.DriveID)
	if driveID != "" {
		if _, err := s.canAccessDrive(r.Context(), user, driveID, false); err != nil {
			writeError(w, http.StatusForbidden, "您無權將 API Key 綁定至此硬碟")
			return
		}
	}
	var expiresAt *time.Time
	if req.ExpiresInDays > 0 {
		t := time.Now().UTC().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		expiresAt = &t
	}
	randHex, err := security.GenerateRandomHex(24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "產生金鑰失敗")
		return
	}
	rawKey := "mc_" + randHex
	k := &domain.APIKey{
		ID:        uuid.NewString(),
		UserID:    user.ID,
		Name:      strings.TrimSpace(req.Name),
		Prefix:    rawKey[:11],
		KeyHash:   security.SHA256Hex(rawKey),
		Scopes:    scopes,
		DriveID:   driveID,
		ExpiresAt: expiresAt,
	}
	if err := s.fullStore.CreateAPIKey(r.Context(), k); err != nil {
		writeError(w, http.StatusInternalServerError, "保存 API Key 失敗")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"api_key": k,
		"raw_key": rawKey, // 僅顯示一次
	})
}

func (s *Server) handleDeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	_ = s.fullStore.DeleteAPIKey(r.Context(), id, user.ID)
	writeJSON(w, http.StatusOK, map[string]any{"message": "已刪除 API Key"})
}

func (s *Server) handleMonthlyUsage(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	ym := time.Now().UTC().Format("2006-01")
	up, down, err := s.fullStore.GetMonthlyUsage(r.Context(), user.ID, ym)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取流量統計失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"month":          ym,
		"upload_bytes":   up,
		"download_bytes": down,
	})
}

// --- 管理員進階：硬碟列表、Node 憑證輪替、Cloudflare Auto Tunnel ---

func (s *Server) handleAdminListDrives(w http.ResponseWriter, r *http.Request) {
	drives, err := s.extStore.ListAllDrives(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取硬碟列表失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"drives": drives})
}

func (s *Server) handleAdminRotateNodeToken(w http.ResponseWriter, r *http.Request) {
	nodeID := chi.URLParam(r, "id")
	node, err := s.store.GetNodeByID(r.Context(), nodeID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeError(w, http.StatusNotFound, "找不到指定節點")
			return
		}
		writeError(w, http.StatusInternalServerError, "查詢節點失敗")
		return
	}
	newToken, err := security.GenerateRandomHex(24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "產生新憑證失敗")
		return
	}
	exp := time.Now().UTC().Add(defaultNodeEnrollmentTTL)
	if err := s.fullStore.RotateNodeEnrollment(r.Context(), nodeID, security.SHA256Hex(newToken), &exp); err != nil {
		writeError(w, http.StatusInternalServerError, "輪替節點憑證失敗")
		return
	}
	// 立即強制踢除該節點既有 WSS 連線，防止舊憑證繼續運作
	s.nodeMgr.DisconnectNode(nodeID)
	bootstrap := s.buildNodeBootstrap(r, node, newToken)
	writeJSON(w, http.StatusOK, map[string]any{
		"enrollment_token":      newToken,
		"enrollment_expires_at": exp,
		"panel_url":             bootstrap.PanelURL,
		"bootstrap":             bootstrap,
		"message":               "已重置節點憑證並中斷舊連線，請於 30 分鐘內使用新的密鑰重新綁定節點",
	})
}

func (s *Server) handleAdminProvisionCloudflareTunnel(w http.ResponseWriter, r *http.Request) {
	if s.autoSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "自動化服務未啟用")
		return
	}
	var req automation.CloudflareAutoTunnelRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}
	tid, tToken, err := s.autoSvc.ProvisionCloudflareTunnel(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"tunnel_id":    tid,
		"tunnel_token": tToken,
	})
}

// --- V1.2 管理員進階：編輯方案、編輯／刪除硬碟、檢視指定使用者硬碟 ---

func (s *Server) handleAdminUpdatePlan(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	plan, err := s.store.GetPlanByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到指定儲存方案")
		return
	}
	req := *plan
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的方案格式")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		plan.Name = strings.TrimSpace(req.Name)
	}
	if req.StorageLimitGB >= 0 {
		plan.StorageLimitGB = req.StorageLimitGB
	}
	if req.MaxFileSizeGB >= 0 {
		plan.MaxFileSizeGB = req.MaxFileSizeGB
	}
	if req.MaxUploadMBps >= 0 {
		plan.MaxUploadMBps = req.MaxUploadMBps
	}
	if req.MaxDownloadMBps >= 0 {
		plan.MaxDownloadMBps = req.MaxDownloadMBps
	}
	if req.MaxConcurrency > 0 {
		plan.MaxConcurrency = req.MaxConcurrency
	}
	if req.TrashRetentionDays >= 0 {
		plan.TrashRetentionDays = req.TrashRetentionDays
	}
	if req.VersionRetention >= 0 {
		plan.VersionRetention = req.VersionRetention
	}
	plan.AllowPublicShare = req.AllowPublicShare
	plan.Policy = req.Policy
	plan.AllowSharedDrive = req.AllowSharedDrive
	if !validPolicy(plan.Policy) {
		writeError(w, 400, "無效的方案限制或分配策略")
		return
	}

	if err := s.fullStore.UpdatePlan(r.Context(), plan); err != nil {
		writeError(w, http.StatusInternalServerError, "更新儲存方案失敗: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan": plan})
}

func (s *Server) handleAdminDeletePlan(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.fullStore.DeletePlan(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "刪除儲存方案失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "已刪除儲存方案"})
}

func (s *Server) handleAdminListUserDrives(w http.ResponseWriter, r *http.Request) {
	userID := chi.URLParam(r, "id")
	drives, err := s.store.ListDrivesByUser(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取使用者硬碟清單失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"drives": drives})
}

func (s *Server) handleAdminUpdateDrive(w http.ResponseWriter, r *http.Request) {
	driveID := chi.URLParam(r, "id")
	drive, err := s.extStore.GetDriveByID(r.Context(), driveID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到指定硬碟")
		return
	}
	var req struct {
		Name       string `json:"name"`
		QuotaGB    int64  `json:"quota_gb"`
		QuotaBytes int64  `json:"quota_bytes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}
	newName := drive.Name
	if strings.TrimSpace(req.Name) != "" {
		newName = strings.TrimSpace(req.Name)
	}
	const minDriveQuotaBytes int64 = 1024 * 1024 // 最小允許 1 MB 精細額度
	newQuota := drive.QuotaBytes
	if req.QuotaBytes < 0 {
		writeError(w, http.StatusBadRequest, "額度不可為負數")
		return
	}
	if req.QuotaBytes > 0 {
		if req.QuotaBytes < minDriveQuotaBytes {
			writeError(w, http.StatusBadRequest, "硬碟額度不可小於 1 MB")
			return
		}
		newQuota = req.QuotaBytes
	} else if req.QuotaGB > 0 {
		// 向後相容舊版僅傳遞 quota_gb 的請求
		newQuota = req.QuotaGB * 1024 * 1024 * 1024
	}
	if err := s.fullStore.UpdateDriveQuota(r.Context(), driveID, newName, newQuota); err != nil {
		writeError(w, http.StatusInternalServerError, "更新硬碟額度失敗")
		return
	}
	updated, _ := s.extStore.GetDriveByID(r.Context(), driveID)
	writeJSON(w, http.StatusOK, map[string]any{"drive": updated})
}

func (s *Server) handleAdminDeleteDrive(w http.ResponseWriter, r *http.Request) {
	driveID := chi.URLParam(r, "id")
	if err := s.fullStore.DeleteDrive(r.Context(), driveID); err != nil {
		writeError(w, http.StatusInternalServerError, "刪除硬碟失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "已刪除硬碟"})
}

func (s *Server) handleMyActivityLogs(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	logs, err := s.fullStore.ListAuditLogsByUser(r.Context(), user.ID, 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取個人操作紀錄失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

func (s *Server) handleAdminFactoryReset(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	var req struct {
		Confirm  string `json:"confirm"`
		Password string `json:"password"`
		TOTPCode string `json:"totp_code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || req.Confirm != "RESET" {
		writeError(w, http.StatusBadRequest, "請輸入正確的確認字詞 RESET 以執行回復原廠設定")
		return
	}
	if strings.TrimSpace(req.Password) == "" {
		writeError(w, http.StatusBadRequest, "執行回復原廠設定須驗證管理員目前密碼")
		return
	}
	ip := s.authSvc.ClientIP(r)
	if _, err := s.authSvc.VerifyCredentials(r.Context(), user.Username, req.Password, ip); err != nil {
		writeError(w, http.StatusForbidden, "管理員密碼驗證失敗")
		return
	}
	if t, err := s.extStore.GetUserTOTP(r.Context(), user.ID); err == nil && t != nil && t.Enabled {
		if !s.authSvc.AllowTOTP(user.ID) {
			writeError(w, http.StatusTooManyRequests, "2FA 驗證失敗次數過多，請稍後再試")
			return
		}
		if !security.VerifyTOTPCode(t.Secret, req.TOTPCode, time.Now()) {
			s.authSvc.RecordTOTPFailure(user.ID)
			writeError(w, http.StatusUnauthorized, "雙因素驗證碼錯誤")
			return
		}
		s.authSvc.ResetTOTP(user.ID)
	}
	if s.onFactoryReset == nil {
		writeError(w, http.StatusNotImplemented, "目前環境未啟用線上回復原廠，請使用命令列加上 -factory-reset -yes")
		return
	}
	s.logger.Warn("管理員觸發全系統回復原廠設定", "admin_id", user.ID, "username", user.Username, "ip", ip)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"message": "已啟動徹底回復原廠設定，伺服器將於 1 秒後清空所有資料並關閉，請重新啟動以回到初始化精靈。",
	})
	go func() {
		time.Sleep(800 * time.Millisecond)
		s.onFactoryReset()
	}()
}
