package automation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/security"
)

const (
	defaultBackupRetentionDays = 30
	settingRetentionDaysKey    = "backup_retention_days"
	settingRemoteS3URLKey      = "backup_s3_endpoint_url"
	settingRemoteS3TokenKey    = "backup_s3_auth_token"
)

// BackupPolicy 定義備份保留天數與選配的遠端 S3 相容推送端點。
type BackupPolicy struct {
	RetentionDays   int    `json:"retention_days"`
	RemoteS3URL     string `json:"remote_s3_url"`
	RemoteS3Token   string `json:"remote_s3_token,omitempty"`
	HasRemoteS3Auth bool   `json:"has_remote_s3_auth"`
}

// SnapshotFileEntry 記錄快照當下的單一檔案或資料夾中繼資料，供單一使用者／單一資料夾精準還原使用。
type SnapshotFileEntry struct {
	ID          string `json:"id"`
	DriveID     string `json:"drive_id"`
	DriveName   string `json:"drive_name"`
	OwnerUserID string `json:"owner_user_id"`
	ParentID    string `json:"parent_id"`
	Name        string `json:"name"`
	IsDir       bool   `json:"is_dir"`
	MimeType    string `json:"mime_type"`
	SizeBytes   int64  `json:"size_bytes"`
	ObjectID    string `json:"object_id,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
}

// FullBackupManifest 為單次完整增量快照的清單（涵蓋資料庫 + 所有去重實體物件索引與即時執行進度）。
type FullBackupManifest struct {
	SnapshotID      string              `json:"snapshot_id"`
	Type            string              `json:"type"`   // full_incremental | db_only
	Status          string              `json:"status"` // running | completed | failed
	Progress        float64             `json:"progress"`
	ProcessedFiles  int                 `json:"processed_files"`
	ErrorMessage    string              `json:"error_message,omitempty"`
	CreatedAt       time.Time           `json:"created_at"`
	DBFileName      string              `json:"db_file_name"`
	DBSizeBytes     int64               `json:"db_size_bytes"`
	DBSHA256        string              `json:"db_sha256"`
	TotalFiles      int                 `json:"total_files"`
	TotalFolders    int                 `json:"total_folders"`
	NewObjects      int                 `json:"new_objects"`
	ReusedObjects   int                 `json:"reused_objects"`
	SkippedObjects  int                 `json:"skipped_objects"`
	TotalDataBytes  int64               `json:"total_data_bytes"`
	PushedToS3      bool                `json:"pushed_to_s3"`
	S3PushError     string              `json:"s3_push_error,omitempty"`
	LastVerifiedAt  *time.Time          `json:"last_verified_at,omitempty"`
	LastVerifyValid *bool               `json:"last_verify_valid,omitempty"`
	Files           []SnapshotFileEntry `json:"files,omitempty"`
}

// BackupVerifyResult 為快照完整性驗證結果。
type BackupVerifyResult struct {
	SnapshotID     string    `json:"snapshot_id"`
	VerifiedAt     time.Time `json:"verified_at"`
	Valid          bool      `json:"valid"`
	DBValid        bool      `json:"db_valid"`
	CheckedObjects int       `json:"checked_objects"`
	MissingObjects []string  `json:"missing_objects"`
	CorruptObjects []string  `json:"corrupt_objects"`
}

// ObjectFetcher 抽象化實體檔案讀取來源，讓備份引擎無縫支援本機內建節點與外部 WSS 節點。
type ObjectFetcher func(ctx context.Context, drive *domain.Drive, file *domain.FileNode) (io.ReadCloser, error)

func (s *Service) snapshotsDir() string {
	return filepath.Join(s.backupDir, "snapshots")
}

func (s *Service) objectsDir() string {
	return filepath.Join(s.backupDir, "objects")
}

func (s *Service) blobPath(shaHex string) string {
	clean := strings.ToLower(strings.TrimSpace(shaHex))
	if !security.IsValidSHA256Hex(clean) {
		return filepath.Join(s.objectsDir(), "_invalid.blob")
	}
	return filepath.Join(s.objectsDir(), clean[:2], clean+".blob")
}

func isValidHexID(s string, length int) bool {
	if len(s) != length {
		return false
	}
	for i := 0; i < length; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// GetBackupPolicy 讀取目前系統設定的備份保留天數與遠端 S3 設定（不回傳明文 Token）。
func (s *Service) GetBackupPolicy(ctx context.Context) BackupPolicy {
	policy := BackupPolicy{
		RetentionDays: defaultBackupRetentionDays,
	}
	if raw, ok, err := s.store.GetSetting(ctx, settingRetentionDaysKey); err == nil && ok {
		if days, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && days >= 1 && days <= 3650 {
			policy.RetentionDays = days
		}
	}
	if u, ok, err := s.store.GetSetting(ctx, settingRemoteS3URLKey); err == nil && ok {
		policy.RemoteS3URL = strings.TrimSpace(u)
	}
	if tok, ok, err := s.store.GetSetting(ctx, settingRemoteS3TokenKey); err == nil && ok && strings.TrimSpace(tok) != "" {
		policy.HasRemoteS3Auth = true
	}
	return policy
}

// SaveBackupPolicy 更新備份保留天數與遠端 S3 備份端點。
func (s *Service) SaveBackupPolicy(ctx context.Context, policy BackupPolicy) error {
	if policy.RetentionDays < 1 || policy.RetentionDays > 3650 {
		return errors.New("備份保留天數必須介於 1 至 3650 天之間")
	}
	newURL := strings.TrimRight(strings.TrimSpace(policy.RemoteS3URL), "/")
	if newURL != "" {
		if err := security.ValidateExternalURL(newURL, true); err != nil {
			return fmt.Errorf("遠端 S3 端點不合法: %w", err)
		}
	}
	prevURL, _, _ := s.store.GetSetting(ctx, settingRemoteS3URLKey)
	if err := s.store.SetSetting(ctx, settingRetentionDaysKey, strconv.Itoa(policy.RetentionDays)); err != nil {
		return err
	}
	if err := s.store.SetSetting(ctx, settingRemoteS3URLKey, newURL); err != nil {
		return err
	}
	if strings.TrimSpace(policy.RemoteS3Token) != "" {
		if err := s.store.SetSetting(ctx, settingRemoteS3TokenKey, strings.TrimSpace(policy.RemoteS3Token)); err != nil {
			return err
		}
	} else if strings.TrimRight(strings.TrimSpace(prevURL), "/") != newURL {
		// 變更遠端 S3 URL 且未提供新 Token 時主動清除舊 Token，防止憑證外洩至新位址
		_ = s.store.SetSetting(ctx, settingRemoteS3TokenKey, "")
	}
	return nil
}

// StartFullIncrementalBackupAsync 立即建立執行中的快照清單並回傳，實際備份於背景執行並持續更新磁碟進度（跨網頁重整不遺失）。
func (s *Service) StartFullIncrementalBackupAsync(fetcher ObjectFetcher, pushS3 bool) (*FullBackupManifest, error) {
	now := time.Now().UTC()
	snapID := fmt.Sprintf("snap-%s-%s", now.Format("20060102-150405"), uuid.NewString()[:8])
	snapDir := filepath.Join(s.snapshotsDir(), snapID)

	if err := os.MkdirAll(snapDir, 0o700); err != nil {
		return nil, fmt.Errorf("建立快照目錄失敗: %w", err)
	}
	if err := os.MkdirAll(s.objectsDir(), 0o700); err != nil {
		return nil, fmt.Errorf("建立備份物件池目錄失敗: %w", err)
	}

	manifest := &FullBackupManifest{
		SnapshotID: snapID,
		Type:       "full_incremental",
		Status:     "running",
		Progress:   2,
		CreatedAt:  now,
		DBFileName: "panel.db",
		Files:      make([]SnapshotFileEntry, 0),
	}
	manifestPath := filepath.Join(snapDir, "manifest.json")
	if err := s.writeManifestWorking(manifestPath, manifest); err != nil {
		return nil, fmt.Errorf("寫入初始快照狀態失敗: %w", err)
	}

	initialCopy := *manifest
	initialCopy.Files = nil

	go func() {
		bgCtx := context.Background()
		_, _ = s.executeFullBackupInDir(bgCtx, snapID, snapDir, manifest, fetcher, pushS3)
	}()

	return &initialCopy, nil
}

// RunFullIncrementalBackup 同步執行「資料庫 + 實體檔案」內容尋址增量備份並回傳最終快照清單。
func (s *Service) RunFullIncrementalBackup(ctx context.Context, fetcher ObjectFetcher, pushS3 bool) (*FullBackupManifest, error) {
	now := time.Now().UTC()
	snapID := fmt.Sprintf("snap-%s-%s", now.Format("20060102-150405"), uuid.NewString()[:8])
	snapDir := filepath.Join(s.snapshotsDir(), snapID)

	if err := os.MkdirAll(snapDir, 0o755); err != nil {
		return nil, fmt.Errorf("建立快照目錄失敗: %w", err)
	}
	if err := os.MkdirAll(s.objectsDir(), 0o755); err != nil {
		return nil, fmt.Errorf("建立備份物件池目錄失敗: %w", err)
	}

	manifest := &FullBackupManifest{
		SnapshotID: snapID,
		Type:       "full_incremental",
		Status:     "running",
		Progress:   2,
		CreatedAt:  now,
		DBFileName: "panel.db",
		Files:      make([]SnapshotFileEntry, 0),
	}
	return s.executeFullBackupInDir(ctx, snapID, snapDir, manifest, fetcher, pushS3)
}

func (s *Service) executeFullBackupInDir(
	ctx context.Context,
	snapID, snapDir string,
	manifest *FullBackupManifest,
	fetcher ObjectFetcher,
	pushS3 bool,
) (*FullBackupManifest, error) {
	manifestPath := filepath.Join(snapDir, "manifest.json")
	jobID := uuid.NewString()
	_ = s.store.CreateJob(ctx, &domain.BackgroundJob{
		ID:          jobID,
		JobType:     "backup_full",
		Status:      "running",
		PayloadJSON: fmt.Sprintf(`{"snapshot_id":%q}`, snapID),
		Progress:    5,
	})

	failBackup := func(msg string, err error) (*FullBackupManifest, error) {
		manifest.Status = "failed"
		manifest.ErrorMessage = msg
		_ = s.writeManifestWorking(manifestPath, manifest)
		_ = s.store.UpdateJob(ctx, jobID, "failed", manifest.Progress, msg)
		return nil, err
	}

	// 1. 複製 panel.db 並計算 SHA-256
	dbDst := filepath.Join(snapDir, "panel.db")
	dbSize, dbSHA, err := copyFileAndHash(s.panelDB, dbDst)
	if err != nil {
		return failBackup("備份資料庫失敗: "+err.Error(), err)
	}
	_ = os.Chmod(dbDst, 0o400)
	manifest.DBSizeBytes = dbSize
	manifest.DBSHA256 = dbSHA
	manifest.Progress = 15
	_ = s.writeManifestWorking(manifestPath, manifest)

	// 2. 掃描所有硬碟樹並計算總檔數，讓前端進度條百分比精準平滑
	drives, err := s.store.ListAllDrives(ctx)
	if err != nil {
		return failBackup("讀取硬碟清單失敗: "+err.Error(), err)
	}

	var collectDriveTree func(driveID, parentID string, out *[]domain.FileNode) error
	collectDriveTree = func(driveID, parentID string, out *[]domain.FileNode) error {
		children, err := s.store.ListFiles(ctx, driveID, parentID, false)
		if err != nil {
			return err
		}
		for _, ch := range children {
			if ch.IsTrashed {
				continue
			}
			*out = append(*out, ch)
			if ch.IsDir {
				if err := collectDriveTree(driveID, ch.ID, out); err != nil {
					return err
				}
			}
		}
		return nil
	}

	type driveFilePair struct {
		drive domain.Drive
		file  domain.FileNode
	}
	fileWork := make([]driveFilePair, 0)
	for _, drv := range drives {
		var items []domain.FileNode
		if err := collectDriveTree(drv.ID, "", &items); err != nil {
			continue
		}
		for _, f := range items {
			entry := SnapshotFileEntry{
				ID:          f.ID,
				DriveID:     drv.ID,
				DriveName:   drv.Name,
				OwnerUserID: drv.OwnerUserID,
				ParentID:    f.ParentID,
				Name:        f.Name,
				IsDir:       f.IsDir,
				MimeType:    f.MimeType,
				SizeBytes:   f.SizeBytes,
				ObjectID:    f.ObjectID,
				SHA256:      f.SHA256,
			}
			manifest.Files = append(manifest.Files, entry)
			if f.IsDir {
				manifest.TotalFolders++
				continue
			}
			manifest.TotalFiles++
			manifest.TotalDataBytes += f.SizeBytes
			fileWork = append(fileWork, driveFilePair{drive: drv, file: f})
		}
	}

	manifest.Progress = 20
	_ = s.writeManifestWorking(manifestPath, manifest)
	_ = s.store.UpdateJob(ctx, jobID, "running", manifest.Progress, "")

	// 3. 逐檔執行內容尋址增量物件備份並即時回寫進度
	seenSHA := make(map[string]bool)
	lastFlush := time.Now()
	for idx, item := range fileWork {
		f := item.file
		drv := item.drive

		if f.SHA256 != "" && f.ObjectID != "" && fetcher != nil {
			if seenSHA[f.SHA256] {
				manifest.ReusedObjects++
			} else {
				targetBlob := s.blobPath(f.SHA256)
				if st, statErr := os.Stat(targetBlob); statErr == nil && !st.IsDir() {
					seenSHA[f.SHA256] = true
					manifest.ReusedObjects++
				} else {
					rc, fetchErr := fetcher(ctx, &drv, &f)
					if fetchErr != nil {
						s.logger.Warn("備份拉取實體物件失敗（略過此物件）", "file_id", f.ID, "name", f.Name, "error", fetchErr)
						manifest.SkippedObjects++
					} else {
						writeErr := writeReadOnlyBlob(rc, targetBlob, f.SHA256)
						rc.Close()
						if writeErr != nil {
							s.logger.Warn("寫入備份物件池失敗", "file_id", f.ID, "error", writeErr)
							manifest.SkippedObjects++
						} else {
							seenSHA[f.SHA256] = true
							manifest.NewObjects++
						}
					}
				}
			}
		}

		manifest.ProcessedFiles = idx + 1
		if len(fileWork) > 0 {
			manifest.Progress = 20 + float64(idx+1)/float64(len(fileWork))*65
		}
		if time.Since(lastFlush) >= 350*time.Millisecond || idx == len(fileWork)-1 {
			_ = s.writeManifestWorking(manifestPath, manifest)
			_ = s.store.UpdateJob(ctx, jobID, "running", manifest.Progress, "")
			lastFlush = time.Now()
		}
	}

	// 4. 選配：推送至遠端 S3 相容備份端點
	if pushS3 {
		manifest.Progress = 88
		_ = s.writeManifestWorking(manifestPath, manifest)
		if err := s.pushSnapshotToRemoteS3(ctx, snapDir, manifest); err != nil {
			manifest.S3PushError = err.Error()
		} else {
			manifest.PushedToS3 = true
		}
	}

	// 5. 標記完成並鎖定唯讀 manifest.json
	manifest.Status = "completed"
	manifest.Progress = 100
	if err := s.rewriteManifest(manifestPath, manifest); err != nil {
		return failBackup("寫入快照清單失敗: "+err.Error(), err)
	}

	// 6. 依自訂保留天數清理過期快照與孤兒物件
	policy := s.GetBackupPolicy(ctx)
	_, _ = s.PruneExpiredSnapshots(ctx, policy.RetentionDays)

	_ = s.store.UpdateJob(ctx, jobID, "completed", 100, "")
	_ = s.NotifyDiscord(
		ctx,
		"MyCloud 完整增量備份完成",
		fmt.Sprintf("快照 `%s` 完成：共 %d 個檔案（新增實體物件 %d、增量去重 %d、資料庫 %d KB）。",
			snapID, manifest.TotalFiles, manifest.NewObjects, manifest.ReusedObjects, manifest.DBSizeBytes/1024),
	)
	return manifest, nil
}

// ListSnapshots 列出所有已保存的完整增量快照（依建立時間由新到舊排序，不含龐大檔案細項以加快列表載入）。
func (s *Service) ListSnapshots() ([]FullBackupManifest, error) {
	entries, err := os.ReadDir(s.snapshotsDir())
	if errors.Is(err, os.ErrNotExist) {
		return []FullBackupManifest{}, nil
	}
	if err != nil {
		return nil, err
	}
	list := make([]FullBackupManifest, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		m, err := s.LoadSnapshotManifest(e.Name())
		if err != nil {
			continue
		}
		m.Files = nil // 列表模式省略逐檔細節，還原時再讀取完整清單
		list = append(list, *m)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	return list, nil
}

// LoadSnapshotManifest 讀取指定快照的完整 manifest（含檔案樹清單）。
func (s *Service) LoadSnapshotManifest(snapshotID string) (*FullBackupManifest, error) {
	cleanID := filepath.Base(strings.TrimSpace(snapshotID))
	if cleanID == "" || cleanID == "." || cleanID == ".." {
		return nil, errors.New("無效的快照 ID")
	}
	s.manifestMu.RLock()
	raw, err := os.ReadFile(filepath.Join(s.snapshotsDir(), cleanID, "manifest.json"))
	s.manifestMu.RUnlock()
	if err != nil {
		return nil, err
	}
	var m FullBackupManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if m.Status == "" {
		m.Status = "completed"
		m.Progress = 100
	}
	return &m, nil
}

// OpenSnapshotBlob 開啟指定 SHA-256 對應的唯讀備份實體檔，供單一使用者／資料夾還原使用。
func (s *Service) OpenSnapshotBlob(shaHex string) (*os.File, error) {
	clean := strings.ToLower(strings.TrimSpace(shaHex))
	if !security.IsValidSHA256Hex(clean) {
		return nil, errors.New("無效的備份物件雜湊格式")
	}
	return os.Open(s.blobPath(clean))
}

// VerifySnapshot 自動驗證快照中的資料庫與所有引用實體物件之 SHA-256 完整性，並更新驗證結果紀錄。
func (s *Service) VerifySnapshot(ctx context.Context, snapshotID string) (*BackupVerifyResult, error) {
	manifest, err := s.LoadSnapshotManifest(snapshotID)
	if err != nil {
		return nil, err
	}
	snapDir := filepath.Join(s.snapshotsDir(), filepath.Base(snapshotID))
	res := &BackupVerifyResult{
		SnapshotID:     manifest.SnapshotID,
		VerifiedAt:     time.Now().UTC(),
		MissingObjects: make([]string, 0),
		CorruptObjects: make([]string, 0),
	}

	// 1. 驗證資料庫快照檔案名稱與 SHA-256（嚴格阻絕路徑穿越）
	dbFileName := manifest.DBFileName
	if dbFileName != "" && filepath.Base(dbFileName) == dbFileName && dbFileName != "." && dbFileName != ".." {
		dbHash, err := hashFileSHA256(filepath.Join(snapDir, dbFileName))
		res.DBValid = err == nil && strings.EqualFold(dbHash, manifest.DBSHA256)
	}

	// 2. 驗證所有去重實體物件 SHA-256
	checked := make(map[string]bool)
	for _, f := range manifest.Files {
		if f.IsDir || f.SHA256 == "" || checked[f.SHA256] {
			continue
		}
		checked[f.SHA256] = true
		res.CheckedObjects++
		bp := s.blobPath(f.SHA256)
		actualHash, err := hashFileSHA256(bp)
		if errors.Is(err, os.ErrNotExist) {
			res.MissingObjects = append(res.MissingObjects, f.SHA256)
			continue
		}
		if err != nil || !strings.EqualFold(actualHash, f.SHA256) {
			res.CorruptObjects = append(res.CorruptObjects, f.SHA256)
		}
	}

	res.Valid = res.DBValid && len(res.MissingObjects) == 0 && len(res.CorruptObjects) == 0
	now := res.VerifiedAt
	validCopy := res.Valid
	manifest.LastVerifiedAt = &now
	manifest.LastVerifyValid = &validCopy
	_ = s.rewriteManifest(filepath.Join(snapDir, "manifest.json"), manifest)

	if !res.Valid {
		_ = s.NotifyDiscord(
			ctx,
			"MyClaud 備份完整性驗證異常",
			fmt.Sprintf("快照 `%s` 驗證失敗：DB正常=%t，遺失物件=%d，損毀物件=%d。",
				manifest.SnapshotID, res.DBValid, len(res.MissingObjects), len(res.CorruptObjects)),
		)
	}
	return res, nil
}

// RecoverInterruptedBackups 於伺服器啟動時自動巡檢並回收因關機／重啟而中斷的 running 快照與背景工作紀錄，
// 避免中斷的備份任務永久卡在 running (5%) 狀態。
func (s *Service) RecoverInterruptedBackups(ctx context.Context) int {
	recovered := 0

	// 1. 回收磁碟上殘留 status=running 的快照 manifest.json
	if entries, err := os.ReadDir(s.snapshotsDir()); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			m, err := s.LoadSnapshotManifest(e.Name())
			if err != nil || m.Status != "running" {
				continue
			}
			m.Status = "failed"
			m.ErrorMessage = "伺服器重啟或關機導致備份中斷，請刪除此不完整快照或重新執行備份"
			manifestPath := filepath.Join(s.snapshotsDir(), e.Name(), "manifest.json")
			if err := s.writeManifestWorking(manifestPath, m); err == nil {
				recovered++
			}
		}
	}

	// 2. 回收資料庫 jobs 表中卡在 running 的背景任務紀錄
	if jobs, err := s.store.ListJobs(ctx, 200); err == nil {
		for _, j := range jobs {
			if j.Status != "running" {
				continue
			}
			if j.JobType == "backup_full" || j.JobType == "backup_db" || j.JobType == "migrate_drive" {
				if err := s.store.UpdateJob(ctx, j.ID, "failed", j.Progress, "伺服器重啟或關機導致背景工作意外中斷"); err == nil {
					recovered++
				}
			}
		}
	}

	if recovered > 0 && s.logger != nil {
		s.logger.Warn("啟動巡檢已自動回收中斷的背景備份／遷移任務", "recovered_count", recovered)
	}
	return recovered
}

// DeleteSnapshot 刪除指定快照並自動執行物件池垃圾回收（GC），移除已無任何快照引用的孤兒物件。
func (s *Service) DeleteSnapshot(snapshotID string) (int, error) {
	cleanID := filepath.Base(strings.TrimSpace(snapshotID))
	if cleanID == "" || cleanID == "." || cleanID == ".." {
		return 0, errors.New("無效的快照 ID")
	}
	snapDir := filepath.Join(s.snapshotsDir(), cleanID)
	if _, err := os.Stat(snapDir); err != nil {
		return 0, err
	}
	// 先恢復可寫權限以便 Windows 安全移除唯讀快照檔
	_ = filepath.Walk(snapDir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			_ = os.Chmod(p, 0o644)
		}
		return nil
	})
	if err := os.RemoveAll(snapDir); err != nil {
		return 0, err
	}
	return s.gcUnreferencedBlobs(), nil
}

// PruneExpiredSnapshots 清理超過指定保留天數的舊快照，並回收孤兒備份物件。
func (s *Service) PruneExpiredSnapshots(_ context.Context, retentionDays int) (int, error) {
	if retentionDays <= 0 {
		return 0, nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays)
	snaps, err := s.ListSnapshots()
	if err != nil {
		return 0, err
	}
	pruned := 0
	for _, snap := range snaps {
		if snap.CreatedAt.Before(cutoff) {
			if _, err := s.DeleteSnapshot(snap.SnapshotID); err == nil {
				pruned++
			}
		}
	}
	return pruned, nil
}

func (s *Service) gcUnreferencedBlobs() int {
	referenced := make(map[string]bool)
	entries, err := os.ReadDir(s.snapshotsDir())
	if err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if m, err := s.LoadSnapshotManifest(e.Name()); err == nil {
				for _, f := range m.Files {
					if !f.IsDir && f.SHA256 != "" {
						referenced[strings.ToLower(f.SHA256)] = true
					}
				}
			}
		}
	}

	removed := 0
	_ = filepath.Walk(s.objectsDir(), func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(info.Name(), ".blob") {
			return nil
		}
		sha := strings.ToLower(strings.TrimSuffix(info.Name(), ".blob"))
		if !referenced[sha] {
			_ = os.Chmod(p, 0o644)
			if os.Remove(p) == nil {
				removed++
			}
		}
		return nil
	})
	return removed
}

func (s *Service) pushSnapshotToRemoteS3(ctx context.Context, snapDir string, manifest *FullBackupManifest) error {
	endpoint, ok, err := s.store.GetSetting(ctx, settingRemoteS3URLKey)
	if err != nil || !ok || strings.TrimSpace(endpoint) == "" {
		return errors.New("尚未設定遠端 S3 備份端點 URL")
	}
	token, _, _ := s.store.GetSetting(ctx, settingRemoteS3TokenKey)
	base := strings.TrimRight(strings.TrimSpace(endpoint), "/")

	client := *s.httpClient
	if s.backupTransport != nil {
		client.Transport = s.backupTransport
	}
	putFile := func(remoteKey, localPath string) error {
		f, err := os.Open(localPath)
		if err != nil {
			return err
		}
		defer f.Close()
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, base+"/"+remoteKey, f)
		if err != nil {
			return err
		}
		if strings.TrimSpace(token) != "" {
			req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			return fmt.Errorf("遠端 S3 回應 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		return nil
	}

	if err := putFile("snapshots/"+manifest.SnapshotID+"/panel.db", filepath.Join(snapDir, "panel.db")); err != nil {
		return err
	}
	if err := putFile("snapshots/"+manifest.SnapshotID+"/manifest.json", filepath.Join(snapDir, "manifest.json")); err != nil {
		return err
	}

	pushedSHA := make(map[string]bool)
	for _, f := range manifest.Files {
		if f.IsDir || f.SHA256 == "" || pushedSHA[f.SHA256] {
			continue
		}
		pushedSHA[f.SHA256] = true
		bp := s.blobPath(f.SHA256)
		if _, err := os.Stat(bp); err != nil {
			continue
		}
		if err := putFile("objects/"+f.SHA256+".blob", bp); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) writeManifestWorking(path string, m *FullBackupManifest) error {
	s.manifestMu.Lock()
	defer s.manifestMu.Unlock()
	_ = os.Chmod(path, 0o644)
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func (s *Service) rewriteManifest(path string, m *FullBackupManifest) error {
	s.manifestMu.Lock()
	defer s.manifestMu.Unlock()
	_ = os.Chmod(path, 0o644)
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, raw, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	return os.Chmod(path, 0o444)
}

func copyFileAndHash(srcPath, dstPath string) (int64, string, error) {
	src, err := os.Open(srcPath)
	if err != nil {
		return 0, "", err
	}
	defer src.Close()
	dst, err := os.Create(dstPath)
	if err != nil {
		return 0, "", err
	}
	defer dst.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), src)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

func writeReadOnlyBlob(src io.Reader, dstPath, expectedSHA string) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	tmpPath := dstPath + ".tmp"
	out, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), src); err != nil {
		out.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	actualSHA := hex.EncodeToString(h.Sum(nil))
	if expectedSHA != "" && !strings.EqualFold(actualSHA, expectedSHA) {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("備份實體物件校驗不符: expected=%s actual=%s", expectedSHA, actualSHA)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Chmod(dstPath, 0o444)
}

func hashFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
