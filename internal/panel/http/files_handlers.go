package httpapi

import (
	"context"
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
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// resolveDriveAccess 檢查使用者對硬碟的存取權限；若為擁有者或管理員，回傳的 member 為 nil（代表完整權限）。
// 若本次請求使用個人 API Key，亦強制檢查該金鑰是否允許存取指定硬碟。
func (s *Server) resolveDriveAccess(ctx context.Context, user *domain.User, driveID string) (*domain.Drive, *domain.DriveMember, error) {
	if key := auth.APIKeyFromContext(ctx); key != nil && !key.AllowsDrive(driveID) {
		return nil, nil, domain.ErrForbidden
	}
	drive, err := s.extStore.GetDriveByID(ctx, driveID)
	if err != nil {
		return nil, nil, err
	}
	if user.Role == domain.RoleAdmin || drive.OwnerUserID == user.ID {
		return drive, nil, nil
	}
	member, err := s.extStore.GetDriveMember(ctx, driveID, user.ID)
	if err != nil {
		return nil, nil, domain.ErrForbidden
	}
	return drive, member, nil
}

// canAccessDrive 檢查使用者是否為硬碟擁有者、管理員或共用硬碟成員（採用角色白名單判斷寫入權限）。
func (s *Server) canAccessDrive(ctx context.Context, user *domain.User, driveID string, needWrite bool) (*domain.Drive, error) {
	drive, member, err := s.resolveDriveAccess(ctx, user, driveID)
	if err != nil {
		return nil, err
	}
	if member != nil && needWrite && member.Role != "editor" && member.Role != "admin" {
		return nil, domain.ErrForbidden
	}
	return drive, nil
}

// isSafeFileName 檢查檔案或資料夾名稱是否安全（禁止空字串、路徑分隔符、`.`、`..` 與控制字元）。
func isSafeFileName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// validateParentFolder 驗證目標父資料夾是否存在、為資料夾、未在垃圾桶中且屬於同一硬碟。
func (s *Server) validateParentFolder(ctx context.Context, driveID, parentID string) error {
	if parentID == "" {
		return nil
	}
	parent, err := s.extStore.GetFileByID(ctx, parentID)
	if err != nil || parent == nil || parent.DriveID != driveID || !parent.IsDir || parent.IsTrashed {
		return errors.New("無效的目標資料夾")
	}
	return nil
}

// resolveNodeBaseURL 決定前端直連 Node 傳輸的 URL（All-in-One 使用同源 /node/api/v1；外部 Node 使用其 PublicURL）。
func (s *Server) resolveNodeBaseURL(node *domain.Node) string {
	if node.IsLocal || strings.TrimSpace(node.PublicURL) == "" {
		return "/node/api/v1"
	}
	return strings.TrimRight(node.PublicURL, "/") + "/node/api/v1"
}

// HandleNodeUploadCompleted 當本機或遠端 Node 完成背景整檔校驗時，更新 Panel 資料庫並透過 SSE 推播前端。
func (s *Server) HandleNodeUploadCompleted(uploadID, objectID, sha256Hex string, sizeBytes int64, verifyErr error) {
	ctx := context.Background()
	if verifyErr != nil {
		ownerID := ""
		if u, uErr := s.extStore.GetUploadByID(ctx, uploadID); uErr == nil && u != nil {
			ownerID = u.UserID
		}
		_ = s.extStore.FailOrCancelUpload(ctx, uploadID, "failed", verifyErr.Error())
		s.broker.PublishToUser(ownerID, "upload.failed", map[string]any{
			"upload_id": uploadID,
			"error":     verifyErr.Error(),
		})
		return
	}

	fileNode, err := s.extStore.CompleteUploadAndCreateFile(ctx, uploadID, objectID, sha256Hex, sizeBytes)
	if err != nil {
		s.logger.Error("寫入完成上傳檔案中繼資料失敗", "upload_id", uploadID, "error", err)
		return
	}
	ownerID := ""
	if fileNode != nil {
		ownerID = fileNode.CreatedBy
		if db, ok := s.store.(domain.ProtectionStore); ok {
			if e := db.ProtectionChanged(ctx, fileNode.DriveID); e != nil {
				s.logger.Warn("backup schedule update failed", "drive", fileNode.DriveID)
			}
		}
		_ = s.fullStore.AddDailyUsage(ctx, fileNode.CreatedBy, sizeBytes, 0)
	}
	s.broker.PublishToUser(ownerID, "upload.completed", map[string]any{
		"upload_id": uploadID,
		"file":      fileNode,
	})
	if s.eventBus != nil && fileNode != nil {
		s.eventBus.PublishAsync(eventbus.Event{
			Topic:      eventbus.TopicFileUploaded,
			ActorID:    fileNode.CreatedBy,
			ResourceID: fileNode.ID,
			Payload: map[string]any{
				"file_id":    fileNode.ID,
				"drive_id":   fileNode.DriveID,
				"name":       fileNode.Name,
				"size_bytes": fileNode.SizeBytes,
				"mime_type":  fileNode.MimeType,
				"sha256":     fileNode.SHA256,
			},
		})
	}
}

// resolveUploadChunkSize 依據目標節點的有效 transfer_mode（若為 inherit 則沿用全域 transfer.mode）決定本次上傳的分片大小與總片數。
// - cloudflare：強制分片且單片上限鎖定 64 MiB，避免觸發 Cloudflare 免費 Tunnel 100 MB 限制。
// - direct / custom：允許關閉分片（整檔串流直傳）或自訂更大分片。
func (s *Server) resolveUploadChunkSize(node *domain.Node, totalBytes, requestedChunkSize int64, disableChunking bool) (int64, int) {
	const cfMaxChunkBytes int64 = 64 * 1024 * 1024
	effectiveMode := s.effectiveNodeTransferMode(node)

	if effectiveMode == config.TransferModeCloudflare {
		chunkSize := requestedChunkSize
		if chunkSize <= 0 {
			chunkSize = int64(s.cfg.Transfer.ChunkSizeMB) * 1024 * 1024
		}
		if chunkSize > cfMaxChunkBytes {
			chunkSize = cfMaxChunkBytes
		}
		if totalBytes == 0 {
			return chunkSize, 1
		}
		return chunkSize, int((totalBytes + chunkSize - 1) / chunkSize)
	}

	// direct 或 custom 模式：支援關閉分片（整檔單一串流直傳）
	if disableChunking || (effectiveMode == config.TransferModeDirect && requestedChunkSize <= 0) {
		chunkSize := totalBytes
		if chunkSize <= 0 {
			chunkSize = 1
		}
		return chunkSize, 1
	}

	chunkSize := requestedChunkSize
	if chunkSize <= 0 {
		chunkSize = int64(s.cfg.Transfer.ChunkSizeMB) * 1024 * 1024
	}
	if totalBytes == 0 {
		return chunkSize, 1
	}
	return chunkSize, int((totalBytes + chunkSize - 1) / chunkSize)
}

func (s *Server) handleCreateUpload(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	plan, planErr := s.store.GetPlanByID(r.Context(), user.PlanID)
	if planErr != nil || plan == nil {
		writeError(w, 503, "無法取得上傳方案")
		return
	}
	var req struct {
		DriveID         string `json:"drive_id"`
		ParentID        string `json:"parent_id"`
		FileName        string `json:"file_name"`
		MimeType        string `json:"mime_type"`
		TotalBytes      int64  `json:"total_bytes"`
		ChunkSize       int64  `json:"chunk_size"`
		DisableChunking bool   `json:"disable_chunking"`
		ConflictAction  string `json:"conflict_action"` // replace（預設，覆蓋並將舊檔存為歷史版本）| keep_both（另存為 檔名 (1).ext）
		SHA256          string `json:"sha256"`          // 可選：提供整檔 SHA-256 時可觸發同節點秒傳去重
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的上傳請求格式")
		return
	}

	if plan.MaxFileSizeGB > 0 && req.TotalBytes > plan.MaxFileSizeGB<<30 {
		writeError(w, 413, "超過方案單檔上限")
		return
	}
	if !s.withinTraffic(r.Context(), user, plan.Policy, req.TotalBytes) {
		writeError(w, 403, "本月流量額度不足")
		return
	}
	req.FileName = strings.TrimSpace(req.FileName)
	if req.DriveID == "" || req.FileName == "" || req.TotalBytes < 0 {
		writeError(w, http.StatusBadRequest, "缺少必要上傳參數（drive_id / file_name / total_bytes）")
		return
	}
	if !isSafeFileName(req.FileName) {
		writeError(w, http.StatusBadRequest, "檔案名稱包含不合法字元")
		return
	}

	// 同步攔截鉤子：允許具備 hooks.intercept:before_upload 的執行中插件進行上傳前審查
	if s.pluginMgr != nil {
		if allow, reason := s.pluginMgr.InterceptSync(r.Context(), plugins.SyncHookBeforeUpload, user.ID, map[string]any{
			"drive_id":    req.DriveID,
			"file_name":   req.FileName,
			"total_bytes": req.TotalBytes,
			"mime_type":   req.MimeType,
		}); !allow {
			writeError(w, http.StatusForbidden, reason)
			return
		}
	}

	drive, err := s.canAccessDrive(r.Context(), user, req.DriveID, true)
	if err != nil {
		writeError(w, http.StatusForbidden, "您沒有權限上傳至此硬碟")
		return
	}

	node, err := s.store.GetNodeByID(r.Context(), drive.NodeID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "找不到硬碟對應的儲存節點")
		return
	}
	if node.MaintenanceMode || node.Status == domain.NodeStatusDisabled {
		writeError(w, http.StatusServiceUnavailable, "儲存節點目前處於維護或停用狀態")
		return
	}

	chunkSize, totalChunks := s.resolveUploadChunkSize(node, req.TotalBytes, req.ChunkSize, req.DisableChunking)

	parentID := strings.TrimSpace(req.ParentID)
	if err := s.validateParentFolder(r.Context(), drive.ID, parentID); err != nil {
		writeError(w, http.StatusBadRequest, "請選擇同一硬碟內有效的目標資料夾")
		return
	}
	finalFileName := req.FileName
	// 當使用者於同名衝突彈窗選擇「另存（保留兩者）」時，自動於同目錄解析不重複檔名（例如 1 (1).png）
	if strings.EqualFold(strings.TrimSpace(req.ConflictAction), "keep_both") {
		if siblings, err := s.extStore.ListFiles(r.Context(), drive.ID, parentID, false); err == nil {
			existing := make(map[string]bool, len(siblings))
			for _, item := range siblings {
				existing[item.Name] = true
			}
			finalFileName = resolveUniqueFileName(existing, req.FileName)
		}
	}

	mimeType := strings.TrimSpace(req.MimeType)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	// 同節點 SHA-256 秒傳去重：若管理員已開啟秒傳功能、前端提供完整 64 字元 SHA-256 且同節點已有相同物件，直接建立檔案紀錄免重傳
	shaHex := strings.ToLower(strings.TrimSpace(req.SHA256))
	var mirror *domain.Protection
	if db, ok := s.store.(domain.ProtectionStore); ok {
		pairs, e := db.ProtectionList(r.Context())
		if e != nil {
			writeError(w, 503, "無法確認備援設定")
			return
		}
		for _, p := range pairs {
			if p.Source == node.ID && p.Kind == "standby" && p.Mode == "strict" {
				if _, e = s.nodeMgr.ClientForNode(p.Target); e != nil {
					if !p.Degrade {
						writeError(w, 503, "熱備援離線，嚴謹模式暫停上傳")
						return
					}
				} else {
					mirror = &p
					chunkSize = 4 << 20
					totalChunks = int(max(1, 1+(req.TotalBytes-1)/chunkSize))
				}
			}
		}
	}
	if mirror == nil && len(shaHex) == 64 && (s.featMgr == nil || s.featMgr.Get(r.Context()).Security.InstantUploadEnabled) {
		avail := drive.QuotaBytes - drive.UsedBytes - drive.ReservedBytes - drive.TrashBytes - drive.VersionBytes
		if avail >= req.TotalBytes {
			if existingObj, found, err := s.fullStore.FindExistingObjectBySHA256OnNode(r.Context(), node.ID, user.ID, shaHex, req.TotalBytes); err == nil && found {
				var targetFile *domain.FileNode
				if !strings.EqualFold(strings.TrimSpace(req.ConflictAction), "keep_both") {
					if siblings, sErr := s.extStore.ListFiles(r.Context(), drive.ID, parentID, false); sErr == nil {
						for i := range siblings {
							if !siblings[i].IsDir && siblings[i].Name == finalFileName {
								updated, rErr := s.fullStore.ReplaceFileWithNewVersion(r.Context(), siblings[i].ID, existingObj, shaHex, req.TotalBytes, user.ID)
								if rErr == nil {
									targetFile = updated
								}
								break
							}
						}
					}
				}
				if targetFile == nil {
					nowInstant := time.Now().UTC()
					fn := &domain.FileNode{
						ID:        uuid.NewString(),
						DriveID:   drive.ID,
						ParentID:  parentID,
						Name:      finalFileName,
						IsDir:     false,
						MimeType:  mimeType,
						SizeBytes: req.TotalBytes,
						ObjectID:  existingObj,
						SHA256:    shaHex,
						CreatedBy: user.ID,
						CreatedAt: nowInstant,
						UpdatedAt: nowInstant,
					}
					if cErr := s.extStore.CreateFile(r.Context(), fn); cErr == nil {
						targetFile = fn
					}
				}
				if targetFile != nil {
					_ = s.fullStore.ReconcileDriveUsage(r.Context(), drive.ID)
					s.metricsCol.RecordInstantUpload()
					if s.eventBus != nil {
						s.eventBus.PublishAsync(eventbus.Event{
							Topic:      eventbus.TopicFileUploaded,
							ActorID:    user.ID,
							ResourceID: targetFile.ID,
							Payload: map[string]any{
								"file_id":    targetFile.ID,
								"drive_id":   targetFile.DriveID,
								"name":       targetFile.Name,
								"size_bytes": targetFile.SizeBytes,
								"mime_type":  targetFile.MimeType,
								"sha256":     targetFile.SHA256,
								"instant":    true,
							},
						})
					}
					writeJSON(w, http.StatusCreated, map[string]any{
						"instant": true,
						"file":    targetFile,
						"message": "已透過同節點雜湊秒傳完成",
					})
					return
				}
			}
		}
	}

	now := time.Now().UTC()
	exp := now.Add(time.Duration(s.cfg.Transfer.UploadSessionHrs) * time.Hour)
	upload := &domain.UploadSession{
		ID:          uuid.NewString(),
		DriveID:     drive.ID,
		NodeID:      node.ID,
		ParentID:    parentID,
		UserID:      user.ID,
		FileName:    finalFileName,
		MimeType:    mimeType,
		TotalBytes:  req.TotalBytes,
		ChunkSize:   chunkSize,
		TotalChunks: totalChunks,
		Status:      "pending",
		ExpiresAt:   exp,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	// 1. 交易式檢查硬碟配額並預留 ReservedBytes（避免並行上傳超額）
	mirrorURL := ""
	if mirror != nil {
		target, e := s.store.GetNodeByID(r.Context(), mirror.Target)
		if e != nil || target.MaintenanceMode || s.protectionEndpoint(target) == "" {
			writeError(w, 503, "熱備援需要可用的 HTTPS 位址")
			return
		}
		mode := "plain"
		if mirror.Encrypted {
			mode = "encrypted"
		}
		ticket, e := s.signer.Sign(security.TransferClaims{UserID: node.ID, NodeID: target.ID, DriveID: drive.ID, FileID: mirror.Pool, UploadID: upload.ID, MaxBytes: upload.TotalBytes, Scope: "vault.mirror", VersionID: mode, ExpiresAt: exp.Unix()}, time.Until(exp))
		if e != nil {
			writeError(w, 503, "無法簽發熱備援授權")
			return
		}
		mirrorURL = s.protectionEndpoint(target) + "/protection/mirror?token=" + url.QueryEscape(ticket)
	}
	if err := s.extStore.ReserveQuotaAndCreateUpload(r.Context(), upload); err != nil {
		writeError(w, http.StatusInsufficientStorage, err.Error())
		return
	}

	// 2. 透過 LocalNodeClient / RemoteNodeClient 通知 Node 建立暫存檔案
	nodeClient, err := s.nodeMgr.ClientForNode(node.ID)
	if err != nil {
		_ = s.extStore.FailOrCancelUpload(r.Context(), upload.ID, "failed", err.Error())
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if err := nodeClient.CreateUpload(r.Context(), protocol.UploadRequest{MirrorURL: mirrorURL,
		UploadID:   upload.ID,
		DriveID:    drive.ID,
		FileName:   upload.FileName,
		TotalBytes: upload.TotalBytes,
		ChunkSize:  upload.ChunkSize,
		ExpiresAt:  exp.Unix(),
	}); err != nil {
		_ = s.extStore.FailOrCancelUpload(r.Context(), upload.ID, "failed", err.Error())
		writeError(w, http.StatusBadGateway, "節點建立暫存檔失敗: "+err.Error())
		return
	}

	// 3. 簽發 5 分鐘短效 Upload Bearer Token
	ttl := time.Duration(s.cfg.Transfer.UploadTicketSec) * time.Second
	token, err := s.signer.Sign(security.TransferClaims{
		UserID:   user.ID,
		DriveID:  drive.ID,
		NodeID:   node.ID,
		UploadID: upload.ID,
		Scope:    security.ScopeUpload,
		MaxBytes: upload.TotalBytes, MaxBytesPerSec: int64(plan.MaxUploadMBps) * 1024 * 1024, MaxFiles: plan.MaxConcurrency,
	}, ttl)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "簽發上傳憑證失敗")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"upload":        upload,
		"node_base_url": s.resolveNodeBaseURL(node),
		"upload_token":  token,
		"expires_in":    s.cfg.Transfer.UploadTicketSec,
	})
}

func (s *Server) handleRefreshUploadToken(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	uploadID := chi.URLParam(r, "id")
	upload, err := s.extStore.GetUploadByID(r.Context(), uploadID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到上傳工作")
		return
	}
	if upload.UserID != user.ID && user.Role != domain.RoleAdmin {
		writeError(w, http.StatusForbidden, "無權操作此上傳工作")
		return
	}
	if key := auth.APIKeyFromContext(r.Context()); key != nil && !key.AllowsDrive(upload.DriveID) {
		writeError(w, http.StatusForbidden, "此 API Key 無權存取該硬碟的上傳工作")
		return
	}

	owner, err := s.store.GetUserByID(r.Context(), upload.UserID)
	if err != nil {
		writeError(w, 503, "無法取得上傳帳號")
		return
	}
	plan, err := s.store.GetPlanByID(r.Context(), owner.PlanID)
	if err != nil || plan == nil {
		writeError(w, 503, "無法取得上傳方案")
		return
	}
	ttl := time.Duration(s.cfg.Transfer.UploadTicketSec) * time.Second
	token, err := s.signer.Sign(security.TransferClaims{
		UserID:   owner.ID,
		DriveID:  upload.DriveID,
		NodeID:   upload.NodeID,
		UploadID: upload.ID,
		Scope:    security.ScopeUpload,
		MaxBytes: upload.TotalBytes, MaxBytesPerSec: int64(plan.MaxUploadMBps) * 1024 * 1024, MaxFiles: plan.MaxConcurrency,
	}, ttl)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "重新簽發上傳憑證失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"upload_token": token,
		"expires_in":   s.cfg.Transfer.UploadTicketSec,
	})
}

func (s *Server) handleListUploads(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	list, err := s.extStore.ListUploadsByUser(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "查詢上傳紀錄失敗")
		return
	}
	if key := auth.APIKeyFromContext(r.Context()); key != nil && key.DriveID != "" {
		filtered := make([]domain.UploadSession, 0, len(list))
		for _, item := range list {
			if key.AllowsDrive(item.DriveID) {
				filtered = append(filtered, item)
			}
		}
		list = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"uploads": list})
}

func (s *Server) handleGetUpload(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	uploadID := chi.URLParam(r, "id")
	u, err := s.extStore.GetUploadByID(r.Context(), uploadID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到上傳工作")
		return
	}
	if u.UserID != user.ID && user.Role != domain.RoleAdmin {
		writeError(w, http.StatusForbidden, "無權檢視此上傳工作")
		return
	}
	if key := auth.APIKeyFromContext(r.Context()); key != nil && !key.AllowsDrive(u.DriveID) {
		writeError(w, http.StatusForbidden, "此 API Key 無權存取該硬碟的上傳工作")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"upload": u})
}

func (s *Server) handleCancelUpload(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	uploadID := chi.URLParam(r, "id")
	u, err := s.extStore.GetUploadByID(r.Context(), uploadID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到上傳工作")
		return
	}
	if u.UserID != user.ID && user.Role != domain.RoleAdmin {
		writeError(w, http.StatusForbidden, "無權取消此上傳工作")
		return
	}
	if key := auth.APIKeyFromContext(r.Context()); key != nil && !key.AllowsDrive(u.DriveID) {
		writeError(w, http.StatusForbidden, "此 API Key 無權存取該硬碟的上傳工作")
		return
	}
	if nc, err := s.nodeMgr.ClientForNode(u.NodeID); err == nil {
		_ = nc.CancelJob(r.Context(), u.ID)
	}
	_ = s.extStore.FailOrCancelUpload(r.Context(), u.ID, "cancelled", "使用者取消")
	writeJSON(w, http.StatusOK, map[string]any{"message": "上傳工作已取消並釋放預留空間"})
}

func (s *Server) handleDownloadTicket(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	fileID := chi.URLParam(r, "id")
	fileNode, err := s.extStore.GetFileByID(r.Context(), fileID)
	if err != nil || fileNode.IsDir {
		writeError(w, http.StatusNotFound, "找不到指定檔案")
		return
	}

	drive, member, err := s.resolveDriveAccess(r.Context(), user, fileNode.DriveID)
	if err != nil || (member != nil && !member.CanDownload) {
		writeError(w, http.StatusForbidden, "沒有下載此檔案的權限")
		return
	}
	node, err := s.store.GetNodeByID(r.Context(), drive.NodeID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "找不到儲存節點")
		return
	}

	var req struct {
		Purpose   string `json:"purpose"` // download | preview_image | preview_media
		VersionID string `json:"version_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	downloadSize := fileNode.SizeBytes
	targetObjectID := fileNode.ObjectID
	if req.VersionID != "" {
		versions, _ := s.extStore.ListFileVersions(r.Context(), fileNode.ID)
		for _, v := range versions {
			if v.ID == req.VersionID {
				downloadSize = v.SizeBytes
				targetObjectID = v.ObjectID
				break
			}
		}
	}

	plan, e := s.store.GetPlanByID(r.Context(), user.PlanID)
	if e != nil || !s.withinTraffic(r.Context(), user, plan.Policy, downloadSize) {
		writeError(w, 403, "本月流量額度不足")
		return
	}
	scope := security.ScopeDownload
	ttlSec := s.cfg.Transfer.DownloadTicketSec
	switch req.Purpose {
	case "preview_image":
		scope = security.ScopePreviewImage
		ttlSec = s.cfg.Transfer.PreviewImageSec
	case "preview_media":
		scope = security.ScopePreviewMedia
		ttlSec = s.cfg.Transfer.PreviewMediaSec
	}

	token, err := s.signer.Sign(security.TransferClaims{
		UserID: user.ID, MaxFiles: plan.Policy.Downloads, MaxBytesPerSec: int64(plan.MaxDownloadMBps) << 20, DriveID: drive.ID, NodeID: node.ID, FileID: targetObjectID,
		VersionID: req.VersionID,
		Scope:     scope,
	}, time.Duration(ttlSec)*time.Second)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "簽發下載憑證失敗")
		return
	}

	signedURL := fmt.Sprintf("%s/files/%s/content?token=%s&filename=%s&mime=%s",
		s.resolveNodeBaseURL(node),
		url.PathEscape(targetObjectID),
		url.QueryEscape(token),
		url.QueryEscape(fileNode.Name),
		url.QueryEscape(fileNode.MimeType),
	)

	if err := s.fullStore.AddDailyUsage(r.Context(), user.ID, 0, downloadSize); err != nil {
		writeError(w, 403, "本月流量不足或無法記錄用量")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"url":        signedURL,
		"expires_in": ttlSec,
		"file":       fileNode,
	})
}

func (s *Server) handleListDriveFiles(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	driveID := chi.URLParam(r, "id")
	if _, err := s.canAccessDrive(r.Context(), user, driveID, false); err != nil {
		writeError(w, http.StatusForbidden, "沒有權限檢視此硬碟")
		return
	}
	parentID := strings.TrimSpace(r.URL.Query().Get("parent_id"))
	files, err := s.extStore.ListFiles(r.Context(), driveID, parentID, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "載入檔案清單失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (s *Server) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	var req struct {
		DriveID       string `json:"drive_id"`
		ParentID      string `json:"parent_id"`
		Name          string `json:"name"`
		ReuseExisting bool   `json:"reuse_existing"` // 整個資料夾上傳時設為 true，若已存在同名資料夾則自動合併回傳既有 ID
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.ParentID = strings.TrimSpace(req.ParentID)
	if req.DriveID == "" || !isSafeFileName(req.Name) {
		writeError(w, http.StatusBadRequest, "請輸入有效的資料夾名稱")
		return
	}
	if _, err := s.canAccessDrive(r.Context(), user, req.DriveID, true); err != nil {
		writeError(w, http.StatusForbidden, "沒有權限在此硬碟建立資料夾")
		return
	}
	if err := s.validateParentFolder(r.Context(), req.DriveID, req.ParentID); err != nil {
		writeError(w, http.StatusBadRequest, "請選擇同一硬碟內有效的目標資料夾")
		return
	}

	if req.ReuseExisting {
		if siblings, err := s.extStore.ListFiles(r.Context(), req.DriveID, req.ParentID, false); err == nil {
			for i := range siblings {
				if siblings[i].IsDir && siblings[i].Name == req.Name {
					writeJSON(w, http.StatusOK, map[string]any{"file": siblings[i], "reused": true})
					return
				}
			}
		}
	}

	now := time.Now().UTC()
	folder := &domain.FileNode{
		ID:        uuid.NewString(),
		DriveID:   req.DriveID,
		ParentID:  req.ParentID,
		Name:      req.Name,
		IsDir:     true,
		MimeType:  "inode/directory",
		CreatedBy: user.ID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.extStore.CreateFile(r.Context(), folder); err != nil {
		writeError(w, http.StatusInternalServerError, "建立資料夾失敗")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"file": folder})
}

func (s *Server) handleUpdateFile(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	fileID := chi.URLParam(r, "id")
	fileNode, err := s.extStore.GetFileByID(r.Context(), fileID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到檔案")
		return
	}
	if _, err := s.canAccessDrive(r.Context(), user, fileNode.DriveID, true); err != nil {
		writeError(w, http.StatusForbidden, "沒有修改權限")
		return
	}

	var req struct {
		Name      string  `json:"name"`
		ParentID  *string `json:"parent_id"`
		IsStarred *bool   `json:"is_starred"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}
	if req.Name != "" {
		req.Name = strings.TrimSpace(req.Name)
		if !isSafeFileName(req.Name) {
			writeError(w, http.StatusBadRequest, "檔案或資料夾名稱包含不合法字元")
			return
		}
	}
	parentArg := "__KEEP__"
	if req.ParentID != nil {
		parentArg = strings.TrimSpace(*req.ParentID)
		seen := map[string]bool{fileID: true}
		for id := parentArg; id != ""; {
			parent, err := s.extStore.GetFileByID(r.Context(), id)
			if seen[id] || err != nil || parent.DriveID != fileNode.DriveID || !parent.IsDir || parent.IsTrashed {
				writeError(w, 400, "請選擇同一硬碟內有效的目的資料夾")
				return
			}
			seen[id] = true
			id = parent.ParentID
		}
	}
	if err := s.extStore.UpdateFileMeta(r.Context(), fileID, req.Name, parentArg, req.IsStarred); err != nil {
		writeError(w, http.StatusInternalServerError, "更新檔案失敗")
		return
	}
	updated, _ := s.extStore.GetFileByID(r.Context(), fileID)
	writeJSON(w, http.StatusOK, map[string]any{"file": updated})
}

func (s *Server) handleCopyFile(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	fileID := chi.URLParam(r, "id")
	src, err := s.extStore.GetFileByID(r.Context(), fileID)
	if err != nil || src.IsDir {
		writeError(w, http.StatusNotFound, "找不到可複製的檔案")
		return
	}
	drive, err := s.canAccessDrive(r.Context(), user, src.DriveID, true)
	if err != nil {
		writeError(w, http.StatusForbidden, "沒有權限")
		return
	}
	if drive.UsedBytes+drive.ReservedBytes+drive.TrashBytes+drive.VersionBytes+src.SizeBytes > drive.QuotaBytes {
		writeError(w, http.StatusInsufficientStorage, "硬碟剩餘容量不足，無法複製檔案")
		return
	}

	var req struct {
		TargetParentID string `json:"parent_id"`
		NewName        string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	newName := strings.TrimSpace(req.NewName)
	if newName == "" {
		newName = "複本 - " + src.Name
	}
	if !isSafeFileName(newName) {
		writeError(w, http.StatusBadRequest, "檔案名稱包含不合法字元")
		return
	}
	targetParentID := strings.TrimSpace(req.TargetParentID)
	if err := s.validateParentFolder(r.Context(), src.DriveID, targetParentID); err != nil {
		writeError(w, http.StatusBadRequest, "請選擇同一硬碟內有效的目的資料夾")
		return
	}

	now := time.Now().UTC()
	copied := &domain.FileNode{
		ID:        uuid.NewString(),
		DriveID:   src.DriveID,
		ParentID:  targetParentID,
		Name:      newName,
		IsDir:     false,
		MimeType:  src.MimeType,
		SizeBytes: src.SizeBytes,
		ObjectID:  src.ObjectID,
		SHA256:    src.SHA256,
		CreatedBy: user.ID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.extStore.CreateFile(r.Context(), copied); err != nil {
		writeError(w, http.StatusInternalServerError, "複製檔案失敗")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"file": copied})
}

func (s *Server) handleDeleteFile(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	fileID := chi.URLParam(r, "id")
	fileNode, err := s.extStore.GetFileByID(r.Context(), fileID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到檔案")
		return
	}
	drive, member, err := s.resolveDriveAccess(r.Context(), user, fileNode.DriveID)
	if err != nil || (member != nil && (member.Role != "editor" && member.Role != "admin" || !member.CanDelete)) {
		writeError(w, http.StatusForbidden, "沒有刪除權限")
		return
	}

	if r.URL.Query().Get("permanent") == "true" {
		// 資料安全原則：先要求 Node 刪除實體物件，若 Node 離線則中止永久刪除避免產生孤兒資料或誤刪紀錄
		referenced, refErr := s.store.OtherReferences(r.Context(), fileID, fileNode.ObjectID)
		if refErr != nil {
			writeError(w, 500, "無法確認資料引用狀態")
			return
		}
		if !referenced && !fileNode.IsDir && fileNode.ObjectID != "" {
			nc, err := s.nodeMgr.ClientForNode(drive.NodeID)
			if err != nil {
				writeError(w, http.StatusServiceUnavailable, "儲存節點目前離線，為保護資料安全暫停永久刪除")
				return
			}
			if err := nc.DeleteObject(r.Context(), fileNode.ObjectID); err != nil {
				writeError(w, http.StatusBadGateway, "節點刪除實體物件失敗: "+err.Error())
				return
			}
		}
		if _, err := s.extStore.PermanentDeleteFile(r.Context(), fileID); err != nil {
			writeError(w, http.StatusInternalServerError, "永久刪除檔案失敗")
			return
		}
		if s.eventBus != nil {
			s.eventBus.PublishAsync(eventbus.Event{
				Topic:      eventbus.TopicFileDeleted,
				ActorID:    user.ID,
				ResourceID: fileID,
				Payload: map[string]any{
					"file_id":   fileID,
					"drive_id":  fileNode.DriveID,
					"name":      fileNode.Name,
					"permanent": true,
				},
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{"message": "已永久刪除檔案"})
		return
	}

	if err := s.extStore.TrashFile(r.Context(), fileID, true); err != nil {
		writeError(w, http.StatusInternalServerError, "移至垃圾桶失敗")
		return
	}
	if s.eventBus != nil {
		s.eventBus.PublishAsync(eventbus.Event{
			Topic:      eventbus.TopicFileDeleted,
			ActorID:    user.ID,
			ResourceID: fileID,
			Payload: map[string]any{
				"file_id":   fileID,
				"drive_id":  fileNode.DriveID,
				"name":      fileNode.Name,
				"permanent": false,
			},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "已移至垃圾桶"})
}

func (s *Server) handleRestoreFile(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	fileID := chi.URLParam(r, "id")
	fileNode, err := s.extStore.GetFileByID(r.Context(), fileID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到檔案")
		return
	}
	if _, err := s.canAccessDrive(r.Context(), user, fileNode.DriveID, true); err != nil {
		writeError(w, http.StatusForbidden, "沒有還原權限")
		return
	}
	if err := s.extStore.TrashFile(r.Context(), fileID, false); err != nil {
		writeError(w, http.StatusInternalServerError, "還原失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "已從垃圾桶還原"})
}

func (s *Server) handleListSpecialFiles(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := auth.UserFromContext(r.Context())
		var (
			files []domain.FileNode
			err   error
		)
		switch kind {
		case "trash":
			files, err = s.extStore.ListTrashedFiles(r.Context(), user.ID)
		case "starred":
			files, err = s.extStore.ListStarredFiles(r.Context(), user.ID)
		case "recent":
			files, err = s.extStore.ListRecentFiles(r.Context(), user.ID, 30)
		case "search":
			q := strings.TrimSpace(r.URL.Query().Get("q"))
			if q == "" {
				writeJSON(w, http.StatusOK, map[string]any{"files": []domain.FileNode{}})
				return
			}
			files, err = s.extStore.SearchFiles(r.Context(), user.ID, q)
			if err == nil {
				s.enrichFilePaths(r.Context(), files)
			}
		default:
			err = errors.New("不支援的查詢類型")
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "查詢檔案失敗")
			return
		}
		if key := auth.APIKeyFromContext(r.Context()); key != nil && key.DriveID != "" {
			filtered := make([]domain.FileNode, 0, len(files))
			for _, f := range files {
				if key.AllowsDrive(f.DriveID) {
					filtered = append(filtered, f)
				}
			}
			files = filtered
		}
		writeJSON(w, http.StatusOK, map[string]any{"files": files})
	}
}

// enrichFilePaths 為搜尋結果的每筆檔案向上回溯父資料夾名稱與硬碟名稱，組出完整可讀路徑（例如 /我的硬碟/子目錄/file.txt）。
func (s *Server) enrichFilePaths(ctx context.Context, files []domain.FileNode) {
	if len(files) == 0 {
		return
	}
	driveNameCache := make(map[string]string)
	folderCache := make(map[string]*domain.FileNode)

	resolveFolder := func(id string) *domain.FileNode {
		if id == "" {
			return nil
		}
		if cached, ok := folderCache[id]; ok {
			return cached
		}
		node, err := s.extStore.GetFileByID(ctx, id)
		if err != nil {
			folderCache[id] = nil
			return nil
		}
		folderCache[id] = node
		return node
	}

	resolveDriveName := func(driveID string) string {
		if name, ok := driveNameCache[driveID]; ok {
			return name
		}
		d, err := s.extStore.GetDriveByID(ctx, driveID)
		if err != nil || d == nil {
			driveNameCache[driveID] = ""
			return ""
		}
		driveNameCache[driveID] = d.Name
		return d.Name
	}

	for i := range files {
		segments := []string{files[i].Name}
		curParent := files[i].ParentID
		// 防止異常資料造成無限迴圈，最多向上回溯 32 層
		for depth := 0; curParent != "" && depth < 32; depth++ {
			parent := resolveFolder(curParent)
			if parent == nil || parent.DriveID != files[i].DriveID {
				break
			}
			segments = append(segments, parent.Name)
			curParent = parent.ParentID
		}
		if dName := resolveDriveName(files[i].DriveID); dName != "" {
			segments = append(segments, dName)
		}
		// 反轉 segments 組成正序路徑
		for l, r := 0, len(segments)-1; l < r; l, r = l+1, r-1 {
			segments[l], segments[r] = segments[r], segments[l]
		}
		files[i].Path = "/" + strings.Join(segments, "/")
	}
}

func (s *Server) handleListFileVersions(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	fileID := chi.URLParam(r, "id")
	f, err := s.extStore.GetFileByID(r.Context(), fileID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到檔案")
		return
	}
	if _, err := s.canAccessDrive(r.Context(), user, f.DriveID, false); err != nil {
		writeError(w, http.StatusForbidden, "沒有權限")
		return
	}
	versions, err := s.extStore.ListFileVersions(r.Context(), fileID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取歷史版本失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": versions})
}

// handleRestoreFileVersion 將檔案無損回滾至指定歷史版本（現行版本將自動保留為歷史紀錄）。
func (s *Server) handleRestoreFileVersion(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	fileID := chi.URLParam(r, "id")
	versionID := chi.URLParam(r, "versionId")
	if fileID == "" || versionID == "" {
		writeError(w, http.StatusBadRequest, "缺少檔案或版本識別碼")
		return
	}
	f, err := s.extStore.GetFileByID(r.Context(), fileID)
	if err != nil || f.IsDir || f.IsTrashed {
		writeError(w, http.StatusNotFound, "找不到可回滾的檔案")
		return
	}
	if _, err := s.canAccessDrive(r.Context(), user, f.DriveID, true); err != nil {
		writeError(w, http.StatusForbidden, "沒有權限回滾此檔案版本")
		return
	}
	updated, err := s.fullStore.RestoreFileVersion(r.Context(), fileID, versionID, user.ID)
	if errors.Is(err, domain.ErrVersionSameAsCurrent) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if errors.Is(err, domain.ErrNotFound) {
		writeError(w, http.StatusNotFound, "找不到指定的歷史版本")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "回滾歷史版本失敗: "+err.Error())
		return
	}
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     user.ID,
		Action:     "file.version.restore",
		TargetType: "file",
		TargetID:   fileID,
		Detail:     fmt.Sprintf("回滾檔案 %s 至歷史版本 %s", f.Name, versionID),
		CreatedAt:  time.Now().UTC(),
	})
	writeJSON(w, http.StatusOK, map[string]any{"file": updated})
}

// handleDeleteFileVersion 刪除指定歷史版本紀錄，並在該物件已無其他引用時釋放儲存節點實體空間。
func (s *Server) handleDeleteFileVersion(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	fileID := chi.URLParam(r, "id")
	versionID := chi.URLParam(r, "versionId")
	if fileID == "" || versionID == "" {
		writeError(w, http.StatusBadRequest, "缺少檔案或版本識別碼")
		return
	}
	f, err := s.extStore.GetFileByID(r.Context(), fileID)
	if err != nil || f.IsDir {
		writeError(w, http.StatusNotFound, "找不到目標檔案")
		return
	}
	drive, member, err := s.resolveDriveAccess(r.Context(), user, f.DriveID)
	if err != nil || (member != nil && (member.Role != "editor" && member.Role != "admin" || !member.CanDelete)) {
		writeError(w, http.StatusForbidden, "沒有權限刪除此檔案的歷史版本")
		return
	}

	deletedObjID, stillReferenced, err := s.fullStore.DeleteFileVersion(r.Context(), fileID, versionID)
	if errors.Is(err, domain.ErrNotFound) {
		writeError(w, http.StatusNotFound, "找不到指定的歷史版本")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "刪除歷史版本失敗: "+err.Error())
		return
	}

	// 僅在確認沒有其他檔案或歷史版本引用此 ObjectID 時，才刪除節點實體物件
	if !stillReferenced && deletedObjID != "" {
		if nc, err := s.nodeMgr.ClientForNode(drive.NodeID); err == nil {
			_ = nc.DeleteObject(r.Context(), deletedObjID)
		}
	}

	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     user.ID,
		Action:     "file.version.delete",
		TargetType: "file",
		TargetID:   fileID,
		Detail:     fmt.Sprintf("刪除檔案 %s 的歷史版本 %s", f.Name, versionID),
		CreatedAt:  time.Now().UTC(),
	})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "freed_object": !stillReferenced && deletedObjID != ""})
}

// resolveUniqueFileName 在既有檔名集合中為 desired 產生不重複的另存名稱（例如 1.png -> 1 (1).png -> 1 (2).png）。
func resolveUniqueFileName(existing map[string]bool, desired string) string {
	if !existing[desired] {
		return desired
	}
	base := desired
	ext := ""
	if dot := strings.LastIndex(desired, "."); dot > 0 {
		base = desired[:dot]
		ext = desired[dot:]
	}
	for idx := 1; ; idx++ {
		candidate := fmt.Sprintf("%s (%d)%s", base, idx, ext)
		if !existing[candidate] {
			return candidate
		}
	}
}

// handleCheckFileConflicts 上傳前批次預檢指定資料夾內的同名檔案衝突，並回傳建議的另存檔名。
func (s *Server) handleCheckFileConflicts(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	driveID := chi.URLParam(r, "id")
	if _, err := s.canAccessDrive(r.Context(), user, driveID, true); err != nil {
		writeError(w, http.StatusForbidden, "沒有權限上傳至此硬碟")
		return
	}
	var req struct {
		ParentID string   `json:"parent_id"`
		Names    []string `json:"names"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}
	siblings, err := s.extStore.ListFiles(r.Context(), driveID, strings.TrimSpace(req.ParentID), false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "查詢目錄檔案失敗")
		return
	}

	existingByName := make(map[string]domain.FileNode, len(siblings))
	occupied := make(map[string]bool, len(siblings))
	for _, item := range siblings {
		occupied[item.Name] = true
		if !item.IsDir {
			existingByName[item.Name] = item
		}
	}

	type conflictItem struct {
		Name              string    `json:"name"`
		ExistingFileID    string    `json:"existing_file_id"`
		ExistingSizeBytes int64     `json:"existing_size_bytes"`
		ExistingUpdatedAt time.Time `json:"existing_updated_at"`
		SuggestedName     string    `json:"suggested_name"`
	}

	conflicts := make([]conflictItem, 0)
	for _, rawName := range req.Names {
		name := strings.TrimSpace(rawName)
		if name == "" {
			continue
		}
		if existing, exists := existingByName[name]; exists {
			suggested := resolveUniqueFileName(occupied, name)
			occupied[suggested] = true
			conflicts = append(conflicts, conflictItem{
				Name:              name,
				ExistingFileID:    existing.ID,
				ExistingSizeBytes: existing.SizeBytes,
				ExistingUpdatedAt: existing.UpdatedAt,
				SuggestedName:     suggested,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"conflicts": conflicts})
}

// handleCreateTextFile 建立新的純文字／程式碼檔案（支援本機與遠端節點），供空白處右鍵選單使用。
func (s *Server) handleCreateTextFile(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	var req struct {
		DriveID  string `json:"drive_id"`
		ParentID string `json:"parent_id"`
		Name     string `json:"name"`
		Content  string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.ParentID = strings.TrimSpace(req.ParentID)
	if req.DriveID == "" || !isSafeFileName(req.Name) {
		writeError(w, http.StatusBadRequest, "請輸入有效的檔案名稱")
		return
	}
	drive, err := s.canAccessDrive(r.Context(), user, req.DriveID, true)
	if err != nil {
		writeError(w, http.StatusForbidden, "沒有權限在此硬碟建立檔案")
		return
	}
	if err := s.validateParentFolder(r.Context(), drive.ID, req.ParentID); err != nil {
		writeError(w, http.StatusBadRequest, "請選擇同一硬碟內有效的目標資料夾")
		return
	}
	data := []byte(req.Content)
	if len(data) > maxInlineEditBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "文字檔案初始內容不得超過 5 MiB")
		return
	}
	if drive.UsedBytes+drive.ReservedBytes+drive.TrashBytes+drive.VersionBytes+int64(len(data)) > drive.QuotaBytes {
		writeError(w, http.StatusInsufficientStorage, "硬碟剩餘容量不足")
		return
	}
	nodeClient, err := s.nodeMgr.ClientForNode(drive.NodeID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "目標儲存節點目前離線或無法連線")
		return
	}
	saved, err := nodeClient.SaveInline(r.Context(), protocol.SaveInlineObjectRequest{
		DriveID: drive.ID,
		Data:    data,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "建立文字檔案物件失敗: "+err.Error())
		return
	}

	finalName := req.Name
	if siblings, err := s.extStore.ListFiles(r.Context(), drive.ID, req.ParentID, false); err == nil {
		occupied := make(map[string]bool, len(siblings))
		for _, item := range siblings {
			occupied[item.Name] = true
		}
		finalName = resolveUniqueFileName(occupied, req.Name)
	}

	now := time.Now().UTC()
	fileNode := &domain.FileNode{
		ID:           uuid.NewString(),
		DriveID:      drive.ID,
		ParentID:     req.ParentID,
		Name:         finalName,
		IsDir:        false,
		MimeType:     "text/plain; charset=utf-8",
		SizeBytes:    int64(len(data)),
		ObjectID:     saved.ObjectID,
		SHA256:       saved.SHA256,
		VersionCount: 1,
		CreatedBy:    user.ID,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.extStore.CreateFile(r.Context(), fileNode); err != nil {
		writeError(w, http.StatusInternalServerError, "建立文字檔案紀錄失敗")
		return
	}
	_ = s.fullStore.ReconcileDriveUsage(r.Context(), drive.ID)
	if s.eventBus != nil {
		s.eventBus.PublishAsync(eventbus.Event{
			Topic:      eventbus.TopicFileUploaded,
			ActorID:    user.ID,
			ResourceID: fileNode.ID,
			Payload: map[string]any{
				"file_id":    fileNode.ID,
				"drive_id":   fileNode.DriveID,
				"name":       fileNode.Name,
				"size_bytes": fileNode.SizeBytes,
				"mime_type":  fileNode.MimeType,
				"sha256":     fileNode.SHA256,
				"inline":     true,
			},
		})
	}
	writeJSON(w, http.StatusCreated, map[string]any{"file": fileNode})
}
