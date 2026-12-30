package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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

// buildBackupObjectFetcher 建立跨節點通用實體檔案讀取器：
// 本機內建節點直讀磁碟物件；外部 WSS 節點則透過短效 Signed URL 串流拉取。
func (s *Server) buildBackupObjectFetcher() automation.ObjectFetcher {
	httpClient := &http.Client{
		Timeout: 120 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return func(ctx context.Context, drive *domain.Drive, file *domain.FileNode) (io.ReadCloser, error) {
		if s.localNodeSvc != nil && drive.NodeID == s.localNodeSvc.NodeID() {
			return s.localNodeSvc.OpenObject(file.ObjectID)
		}
		node, err := s.store.GetNodeByID(ctx, drive.NodeID)
		if err != nil {
			return nil, err
		}
		baseURL := strings.TrimRight(node.PublicURL, "/")
		if baseURL == "" {
			return nil, errors.New("外部節點未設定 PublicURL，無法拉取備份物件")
		}
		tok, err := s.signer.ForNode(node.ID).Sign(security.TransferClaims{
			UserID:  drive.OwnerUserID,
			DriveID: drive.ID,
			NodeID:  node.ID,
			FileID:  file.ObjectID,
			Scope:   security.ScopeDownload,
		}, 10*time.Minute)
		if err != nil {
			return nil, err
		}
		dlURL := fmt.Sprintf("%s/node/api/v1/files/%s/content?token=%s", baseURL, url.PathEscape(file.ObjectID), url.QueryEscape(tok))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
		if err != nil {
			return nil, err
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			resp.Body.Close()
			return nil, fmt.Errorf("遠端節點回應 HTTP %d", resp.StatusCode)
		}
		return resp.Body, nil
	}
}

func (s *Server) handleAdminListBackups(w http.ResponseWriter, r *http.Request) {
	if s.autoSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "備份服務未啟用")
		return
	}
	snaps, err := s.autoSvc.ListSnapshots()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取備份快照清單失敗: "+err.Error())
		return
	}
	policy := s.autoSvc.GetBackupPolicy(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"snapshots": snaps,
		"policy":    policy,
	})
}

func (s *Server) handleAdminRunFullBackup(w http.ResponseWriter, r *http.Request) {
	if s.autoSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "備份服務未啟用")
		return
	}
	var req struct {
		PushS3 bool `json:"push_s3"`
		Async  bool `json:"async"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	if req.Async {
		snap, err := s.autoSvc.StartFullIncrementalBackupAsync(s.buildBackupObjectFetcher(), req.PushS3)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "啟動完整增量備份失敗: "+err.Error())
			return
		}
		if admin := auth.UserFromContext(r.Context()); admin != nil {
			_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
				ID:         uuid.NewString(),
				UserID:     admin.ID,
				Action:     "backup.full.start",
				TargetType: "backup",
				TargetID:   snap.SnapshotID,
				Detail:     fmt.Sprintf("已啟動背景完整增量備份 %s", snap.SnapshotID),
				CreatedAt:  time.Now().UTC(),
			})
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"snapshot": snap})
		return
	}

	manifest, err := s.autoSvc.RunFullIncrementalBackup(r.Context(), s.buildBackupObjectFetcher(), req.PushS3)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "執行完整增量備份失敗: "+err.Error())
		return
	}
	if admin := auth.UserFromContext(r.Context()); admin != nil {
		_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
			ID:         uuid.NewString(),
			UserID:     admin.ID,
			Action:     "backup.full.run",
			TargetType: "backup",
			TargetID:   manifest.SnapshotID,
			Detail:     fmt.Sprintf("執行完整增量備份 %s（共 %d 檔，新增物件 %d，去重 %d）", manifest.SnapshotID, manifest.TotalFiles, manifest.NewObjects, manifest.ReusedObjects),
			CreatedAt:  time.Now().UTC(),
		})
	}
	// 回傳不含巨大逐檔陣列的摘要，減輕回應體積
	summary := *manifest
	summary.Files = nil
	writeJSON(w, http.StatusOK, map[string]any{"snapshot": summary})
}

func (s *Server) handleAdminGetBackupDetail(w http.ResponseWriter, r *http.Request) {
	if s.autoSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "備份服務未啟用")
		return
	}
	snapID := chi.URLParam(r, "id")
	manifest, err := s.autoSvc.LoadSnapshotManifest(snapID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到指定的備份快照")
		return
	}

	// 建立 userID -> (username, email) 對照表，讓管理員清楚辨識所屬使用者而非 UUID
	userNameMap := make(map[string]string)
	userEmailMap := make(map[string]string)
	if allUsers, err := s.store.ListUsers(r.Context()); err == nil {
		for _, u := range allUsers {
			userNameMap[u.ID] = u.Username
			userEmailMap[u.ID] = u.Email
		}
	}
	resolveUser := func(uid string) (string, string) {
		name := userNameMap[uid]
		if name == "" {
			if len(uid) >= 8 {
				name = "已刪除使用者 (" + uid[:8] + ")"
			} else {
				name = uid
			}
		}
		return name, userEmailMap[uid]
	}

	// 建立 folderID -> SnapshotFileEntry 索引，組裝每個資料夾的完整階層路徑
	folderByID := make(map[string]automation.SnapshotFileEntry)
	for _, f := range manifest.Files {
		if f.IsDir {
			folderByID[f.ID] = f
		}
	}
	buildFolderPath := func(folderID string) string {
		parts := make([]string, 0)
		cur := folderID
		for depth := 0; cur != "" && depth < 32; depth++ {
			node, ok := folderByID[cur]
			if !ok {
				break
			}
			parts = append(parts, node.Name)
			cur = node.ParentID
		}
		for l, r := 0, len(parts)-1; l < r; l, r = l+1, r-1 {
			parts[l], parts[r] = parts[r], parts[l]
		}
		return "/" + strings.Join(parts, "/")
	}

	type userOption struct {
		UserID     string `json:"user_id"`
		Username   string `json:"username"`
		Email      string `json:"email"`
		DriveCount int    `json:"drive_count"`
		FileCount  int    `json:"file_count"`
	}
	type driveOption struct {
		DriveID       string `json:"drive_id"`
		DriveName     string `json:"drive_name"`
		OwnerUserID   string `json:"owner_user_id"`
		OwnerUsername string `json:"owner_username"`
		OwnerEmail    string `json:"owner_email"`
		FileCount     int    `json:"file_count"`
		FolderCount   int    `json:"folder_count"`
	}
	type folderOption struct {
		ID            string `json:"id"`
		ParentID      string `json:"parent_id"`
		Name          string `json:"name"`
		Path          string `json:"path"`
		DriveID       string `json:"drive_id"`
		DriveName     string `json:"drive_name"`
		OwnerUserID   string `json:"owner_user_id"`
		OwnerUsername string `json:"owner_username"`
		OwnerEmail    string `json:"owner_email"`
	}

	userMap := make(map[string]*userOption)
	userDrivesSeen := make(map[string]map[string]bool)
	driveMap := make(map[string]*driveOption)
	folders := make([]folderOption, 0)

	for _, f := range manifest.Files {
		uName, uEmail := resolveUser(f.OwnerUserID)
		uOpt, ok := userMap[f.OwnerUserID]
		if !ok {
			uOpt = &userOption{
				UserID:   f.OwnerUserID,
				Username: uName,
				Email:    uEmail,
			}
			userMap[f.OwnerUserID] = uOpt
			userDrivesSeen[f.OwnerUserID] = make(map[string]bool)
		}
		if f.DriveID != "" && !userDrivesSeen[f.OwnerUserID][f.DriveID] {
			userDrivesSeen[f.OwnerUserID][f.DriveID] = true
			uOpt.DriveCount++
		}

		dOpt, ok := driveMap[f.DriveID]
		if !ok && f.DriveID != "" {
			dOpt = &driveOption{
				DriveID:       f.DriveID,
				DriveName:     f.DriveName,
				OwnerUserID:   f.OwnerUserID,
				OwnerUsername: uName,
				OwnerEmail:    uEmail,
			}
			driveMap[f.DriveID] = dOpt
		}

		if f.IsDir {
			if dOpt != nil {
				dOpt.FolderCount++
			}
			folders = append(folders, folderOption{
				ID:            f.ID,
				ParentID:      f.ParentID,
				Name:          f.Name,
				Path:          buildFolderPath(f.ID),
				DriveID:       f.DriveID,
				DriveName:     f.DriveName,
				OwnerUserID:   f.OwnerUserID,
				OwnerUsername: uName,
				OwnerEmail:    uEmail,
			})
		} else {
			uOpt.FileCount++
			if dOpt != nil {
				dOpt.FileCount++
			}
		}
	}

	users := make([]userOption, 0, len(userMap))
	for _, u := range userMap {
		users = append(users, *u)
	}
	drives := make([]driveOption, 0, len(driveMap))
	for _, d := range driveMap {
		drives = append(drives, *d)
	}

	summary := *manifest
	summary.Files = nil
	writeJSON(w, http.StatusOK, map[string]any{
		"snapshot": summary,
		"users":    users,
		"drives":   drives,
		"folders":  folders,
	})
}

func (s *Server) handleAdminVerifyBackup(w http.ResponseWriter, r *http.Request) {
	if s.autoSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "備份服務未啟用")
		return
	}
	snapID := chi.URLParam(r, "id")
	res, err := s.autoSvc.VerifySnapshot(r.Context(), snapID)
	if err != nil {
		writeError(w, http.StatusNotFound, "驗證備份快照失敗: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": res})
}

func (s *Server) handleAdminDeleteBackup(w http.ResponseWriter, r *http.Request) {
	if s.autoSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "備份服務未啟用")
		return
	}
	snapID := chi.URLParam(r, "id")
	freedBlobs, err := s.autoSvc.DeleteSnapshot(snapID)
	if err != nil {
		writeError(w, http.StatusNotFound, "刪除備份快照失敗: "+err.Error())
		return
	}
	if admin := auth.UserFromContext(r.Context()); admin != nil {
		_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
			ID:         uuid.NewString(),
			UserID:     admin.ID,
			Action:     "backup.delete",
			TargetType: "backup",
			TargetID:   snapID,
			Detail:     fmt.Sprintf("刪除備份快照 %s（同時回收 %d 個孤兒備份物件）", snapID, freedBlobs),
			CreatedAt:  time.Now().UTC(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "freed_blobs": freedBlobs})
}

func (s *Server) handleAdminUpdateBackupPolicy(w http.ResponseWriter, r *http.Request) {
	if s.autoSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "備份服務未啟用")
		return
	}
	var req automation.BackupPolicy
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的備份策略格式")
		return
	}
	if err := s.autoSvc.SaveBackupPolicy(r.Context(), req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"policy": s.autoSvc.GetBackupPolicy(r.Context())})
}

// handleAdminRestoreBackup 從指定快照還原「單一使用者」或「單一資料夾」的所有檔案與子目錄至目標硬碟的獨立還原資料夾，
// 全程非破壞性還原，不覆蓋使用者現有資料。
func (s *Server) handleAdminRestoreBackup(w http.ResponseWriter, r *http.Request) {
	if s.autoSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "備份服務未啟用")
		return
	}
	admin := auth.UserFromContext(r.Context())
	snapID := chi.URLParam(r, "id")
	manifest, err := s.autoSvc.LoadSnapshotManifest(snapID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到指定的備份快照")
		return
	}

	var req struct {
		Scope         string `json:"scope"`           // user | drive | folder
		UserID        string `json:"user_id"`         // scope=user 時必填
		DriveID       string `json:"drive_id"`        // scope=drive 時必填（整顆被分發的虛擬空間）
		FolderID      string `json:"folder_id"`       // scope=folder 時必填
		TargetDriveID string `json:"target_drive_id"` // 選填，未指定時自動還原至來源硬碟
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的還原請求格式")
		return
	}
	req.Scope = strings.TrimSpace(req.Scope)
	if req.Scope != "user" && req.Scope != "drive" && req.Scope != "folder" {
		writeError(w, http.StatusBadRequest, "scope 僅支援 user（單一使用者）、drive（整顆虛擬硬碟）或 folder（單一資料夾）")
		return
	}

	// 篩選要還原的項目清單
	selected := make([]automation.SnapshotFileEntry, 0)
	var defaultDriveID string

	switch req.Scope {
	case "user":
		if strings.TrimSpace(req.UserID) == "" {
			writeError(w, http.StatusBadRequest, "請指定要還原的 user_id")
			return
		}
		for _, f := range manifest.Files {
			if f.OwnerUserID == req.UserID {
				selected = append(selected, f)
				if defaultDriveID == "" {
					defaultDriveID = f.DriveID
				}
			}
		}
	case "drive":
		if strings.TrimSpace(req.DriveID) == "" {
			writeError(w, http.StatusBadRequest, "請指定要還原的虛擬硬碟 drive_id")
			return
		}
		defaultDriveID = strings.TrimSpace(req.DriveID)
		for _, f := range manifest.Files {
			if f.DriveID == defaultDriveID {
				selected = append(selected, f)
			}
		}
	case "folder":
		if strings.TrimSpace(req.FolderID) == "" {
			writeError(w, http.StatusBadRequest, "請指定要還原的 folder_id")
			return
		}
		// 遞迴找出目標資料夾及其所有子孫項目
		includedIDs := map[string]bool{req.FolderID: true}
		changed := true
		for changed {
			changed = false
			for _, f := range manifest.Files {
				if !includedIDs[f.ID] && includedIDs[f.ParentID] {
					includedIDs[f.ID] = true
					changed = true
				}
			}
		}
		for _, f := range manifest.Files {
			if includedIDs[f.ID] {
				selected = append(selected, f)
				if defaultDriveID == "" {
					defaultDriveID = f.DriveID
				}
			}
		}
	}

	if len(selected) == 0 {
		writeError(w, http.StatusNotFound, "該快照中找不到符合條件的檔案或資料夾")
		return
	}

	targetDriveID := strings.TrimSpace(req.TargetDriveID)
	if targetDriveID == "" {
		targetDriveID = defaultDriveID
	}
	targetDrive, err := s.extStore.GetDriveByID(r.Context(), targetDriveID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到還原目標硬碟")
		return
	}
	nodeClient, err := s.nodeMgr.ClientForNode(targetDrive.NodeID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "目標儲存節點目前離線，無法還原檔案")
		return
	}

	// 在目標硬碟根目錄建立獨立還原資料夾，避免覆蓋使用者現有檔案
	now := time.Now().UTC()
	restoreRootName := fmt.Sprintf("還原-%s", manifest.CreatedAt.Format("20060102-150405"))
	restoreRoot := &domain.FileNode{
		ID:        uuid.NewString(),
		DriveID:   targetDrive.ID,
		ParentID:  "",
		Name:      restoreRootName,
		IsDir:     true,
		MimeType:  "inode/directory",
		CreatedBy: admin.ID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.extStore.CreateFile(r.Context(), restoreRoot); err != nil {
		writeError(w, http.StatusInternalServerError, "建立還原根資料夾失敗")
		return
	}

	// 先建立所有資料夾（多輪拓撲排序，確保父資料夾先建立）
	oldToNewDir := make(map[string]string)
	dirEntries := make([]automation.SnapshotFileEntry, 0)
	fileEntries := make([]automation.SnapshotFileEntry, 0)
	for _, item := range selected {
		if item.IsDir {
			dirEntries = append(dirEntries, item)
		} else {
			fileEntries = append(fileEntries, item)
		}
	}

	remainingDirs := dirEntries
	for pass := 0; pass < 32 && len(remainingDirs) > 0; pass++ {
		next := make([]automation.SnapshotFileEntry, 0)
		progressed := false
		for _, d := range remainingDirs {
			newParentID := restoreRoot.ID
			if mapped, ok := oldToNewDir[d.ParentID]; ok {
				newParentID = mapped
			} else if d.ParentID != "" && d.ID != req.FolderID {
				// 檢查父資料夾是否也在本次還原清單內，若在則等下一輪建立
				parentInScope := false
				for _, cand := range dirEntries {
					if cand.ID == d.ParentID {
						parentInScope = true
						break
					}
				}
				if parentInScope {
					next = append(next, d)
					continue
				}
			}
			newDir := &domain.FileNode{
				ID:        uuid.NewString(),
				DriveID:   targetDrive.ID,
				ParentID:  newParentID,
				Name:      d.Name,
				IsDir:     true,
				MimeType:  "inode/directory",
				CreatedBy: admin.ID,
				CreatedAt: now,
				UpdatedAt: now,
			}
			if err := s.extStore.CreateFile(r.Context(), newDir); err == nil {
				oldToNewDir[d.ID] = newDir.ID
				progressed = true
			}
		}
		remainingDirs = next
		if !progressed {
			break
		}
	}

	// 逐一還原實體檔案內容回目標節點
	restoredFiles := 0
	skippedFiles := 0
	for _, f := range fileEntries {
		if f.SHA256 == "" {
			skippedFiles++
			continue
		}
		blobFile, err := s.autoSvc.OpenSnapshotBlob(f.SHA256)
		if err != nil {
			skippedFiles++
			continue
		}
		const maxInlineRestoreBytes = 64 << 20 // 單檔記憶體還原上限 64 MiB，避免超大檔案造成 Panel OOM
		rawData, readErr := io.ReadAll(io.LimitReader(blobFile, maxInlineRestoreBytes+1))
		blobFile.Close()
		if readErr != nil || len(rawData) > maxInlineRestoreBytes {
			skippedFiles++
			continue
		}

		saved, err := nodeClient.SaveInline(r.Context(), protocol.SaveInlineObjectRequest{
			DriveID: targetDrive.ID,
			Data:    rawData,
		})
		if err != nil {
			skippedFiles++
			continue
		}

		parentID := restoreRoot.ID
		if mapped, ok := oldToNewDir[f.ParentID]; ok {
			parentID = mapped
		}
		newFile := &domain.FileNode{
			ID:           uuid.NewString(),
			DriveID:      targetDrive.ID,
			ParentID:     parentID,
			Name:         f.Name,
			IsDir:        false,
			MimeType:     f.MimeType,
			SizeBytes:    int64(len(rawData)),
			ObjectID:     saved.ObjectID,
			SHA256:       saved.SHA256,
			VersionCount: 1,
			CreatedBy:    admin.ID,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := s.extStore.CreateFile(r.Context(), newFile); err == nil {
			restoredFiles++
		} else {
			skippedFiles++
		}
	}

	_ = s.fullStore.ReconcileDriveUsage(r.Context(), targetDrive.ID)
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     admin.ID,
		Action:     "backup.restore",
		TargetType: "backup",
		TargetID:   manifest.SnapshotID,
		Detail:     fmt.Sprintf("從快照 %s 還原（scope=%s，成功還原 %d 檔、%d 資料夾至 %s/%s）", manifest.SnapshotID, req.Scope, restoredFiles, len(oldToNewDir), targetDrive.Name, restoreRootName),
		CreatedAt:  time.Now().UTC(),
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"restore_folder_id":   restoreRoot.ID,
		"restore_folder_name": restoreRootName,
		"target_drive_id":     targetDrive.ID,
		"restored_files":      restoredFiles,
		"restored_folders":    len(oldToNewDir),
		"skipped_files":       skippedFiles,
	})
}
