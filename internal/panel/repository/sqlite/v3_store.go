package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/database"
)

func init() {
	panelMigrations = append(panelMigrations, database.Migration{
		Version: 3,
		Name:    "v11_api_keys_and_daily_usage",
		SQL: `
CREATE TABLE IF NOT EXISTS api_keys (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	name TEXT NOT NULL,
	prefix TEXT NOT NULL,
	key_hash TEXT NOT NULL UNIQUE,
	last_used_at TEXT,
	created_at TEXT NOT NULL,
	FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_api_keys_user ON api_keys(user_id);

CREATE TABLE IF NOT EXISTS usage_daily (
	user_id TEXT NOT NULL,
	date TEXT NOT NULL,
	upload_bytes INTEGER NOT NULL DEFAULT 0,
	download_bytes INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (user_id, date)
);
`,
	}, database.Migration{
		Version: 4,
		Name:    "v13_node_config_sync_and_enrollment_ttl",
		SQL: `
ALTER TABLE nodes ADD COLUMN transfer_mode TEXT NOT NULL DEFAULT 'inherit';
ALTER TABLE nodes ADD COLUMN storage_reserved_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE nodes ADD COLUMN config_version INTEGER NOT NULL DEFAULT 1;
ALTER TABLE nodes ADD COLUMN enrollment_expires_at TEXT;
`}, database.Migration{Version: 5, Name: "plan_policy", SQL: `
ALTER TABLE plans ADD COLUMN policy TEXT NOT NULL DEFAULT '{}';
CREATE TRIGGER download_budget BEFORE INSERT ON usage_daily WHEN new.download_bytes>0 BEGIN
 SELECT RAISE(ABORT,'plan_traffic_limit') FROM users u JOIN plans p ON u.plan_id=p.id
 WHERE u.id=new.user_id AND json_extract(p.policy,'$.monthlygb')>0 AND
 new.download_bytes+(SELECT coalesce(sum(upload_bytes+download_bytes),0) FROM usage_daily WHERE user_id=u.id AND substr(date,1,7)=substr(new.date,1,7))>json_extract(p.policy,'$.monthlygb')*1073741824;
END;
CREATE VIEW plan_limits AS SELECT u.id uid,p.allow_public_share pub,p.allow_shared_drive shared,
 json_extract(policy,'$.maxmembers') members,json_extract(policy,'$.maxshared') drivecap,json_extract(policy,'$.maxshares') links
 FROM users u JOIN plans p ON p.id=u.plan_id;
CREATE VIEW shared_count AS SELECT owner_user_id uid,count(*) total FROM drives d WHERE is_shared=1 OR EXISTS(SELECT 1 FROM drive_members WHERE drive_id=d.id AND user_id<>d.owner_user_id) GROUP BY owner_user_id;
CREATE TRIGGER member_policy BEFORE INSERT ON drive_members WHEN NOT EXISTS(SELECT 1 FROM drive_members WHERE drive_id=new.drive_id AND user_id=new.user_id)
BEGIN
 SELECT RAISE(ABORT,'plan_member_limit') FROM drives d JOIN plan_limits l ON l.uid=d.owner_user_id WHERE d.id=new.drive_id AND new.user_id<>l.uid AND
 (shared=0 OR (members>0 AND members<=(SELECT count(*) FROM drive_members WHERE drive_id=d.id AND user_id<>l.uid)) OR
 (drivecap>0 AND d.is_shared=0 AND NOT EXISTS(SELECT 1 FROM drive_members WHERE drive_id=d.id AND user_id<>l.uid) AND drivecap<=(SELECT total FROM shared_count WHERE uid=l.uid)));
END;
CREATE TRIGGER shared_policy BEFORE INSERT ON drives WHEN new.is_shared=1 BEGIN
 SELECT RAISE(ABORT,'plan_shared_limit') FROM plan_limits l WHERE uid=new.owner_user_id AND (shared=0 OR (drivecap>0 AND drivecap<=(SELECT total FROM shared_count WHERE uid=l.uid)));
END;
CREATE TRIGGER link_policy BEFORE INSERT ON shares BEGIN
 SELECT RAISE(ABORT,'plan_link_limit') FROM plan_limits WHERE uid=new.created_by AND (pub=0 OR (links>0 AND links<=(SELECT count(*) FROM shares WHERE created_by=new.created_by AND revoked=0 AND (expires_at IS NULL OR datetime(expires_at)>datetime('now')) AND (max_downloads=0 OR download_count<max_downloads))));
END;
`,
	})
}

var _ domain.FullStore = (*Store)(nil)

func (s *Store) CreateAPIKey(ctx context.Context, k *domain.APIKey) error {
	now := time.Now().UTC().Format(time.RFC3339)
	scopesJSON, _ := json.Marshal(k.Scopes)
	var exp sql.NullString
	if k.ExpiresAt != nil {
		exp = sql.NullString{String: k.ExpiresAt.UTC().Format(time.RFC3339), Valid: true}
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO api_keys (id, user_id, name, prefix, key_hash, scopes, drive_id, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		k.ID, k.UserID, k.Name, k.Prefix, k.KeyHash, string(scopesJSON), k.DriveID, exp, now)
	return err
}

func (s *Store) GetAPIKeyByHash(ctx context.Context, keyHash string) (*domain.APIKey, error) {
	var k domain.APIKey
	var scopesRaw string
	var exp, lastUsed sql.NullString
	var cStr string
	err := s.db.SQL.QueryRowContext(ctx, `
		SELECT id, user_id, name, prefix, key_hash, scopes, drive_id, expires_at, last_used_at, created_at
		FROM api_keys WHERE key_hash = ?`, keyHash).Scan(
		&k.ID, &k.UserID, &k.Name, &k.Prefix, &k.KeyHash, &scopesRaw, &k.DriveID, &exp, &lastUsed, &cStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if scopesRaw != "" && scopesRaw != "null" {
		_ = json.Unmarshal([]byte(scopesRaw), &k.Scopes)
	}
	if exp.Valid && exp.String != "" {
		if t, err := time.Parse(time.RFC3339, exp.String); err == nil {
			k.ExpiresAt = &t
		}
	}
	if lastUsed.Valid && lastUsed.String != "" {
		if t, err := time.Parse(time.RFC3339, lastUsed.String); err == nil {
			k.LastUsedAt = &t
		}
	}
	k.CreatedAt, _ = time.Parse(time.RFC3339, cStr)
	return &k, nil
}

func (s *Store) ListAPIKeysByUser(ctx context.Context, userID string) ([]domain.APIKey, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, user_id, name, prefix, key_hash, scopes, drive_id, expires_at, last_used_at, created_at
		FROM api_keys WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]domain.APIKey, 0)
	for rows.Next() {
		var k domain.APIKey
		var scopesRaw string
		var exp, lastUsed sql.NullString
		var cStr string
		if err := rows.Scan(&k.ID, &k.UserID, &k.Name, &k.Prefix, &k.KeyHash, &scopesRaw, &k.DriveID, &exp, &lastUsed, &cStr); err != nil {
			return nil, err
		}
		if scopesRaw != "" && scopesRaw != "null" {
			_ = json.Unmarshal([]byte(scopesRaw), &k.Scopes)
		}
		if exp.Valid && exp.String != "" {
			if t, err := time.Parse(time.RFC3339, exp.String); err == nil {
				k.ExpiresAt = &t
			}
		}
		if lastUsed.Valid && lastUsed.String != "" {
			if t, err := time.Parse(time.RFC3339, lastUsed.String); err == nil {
				k.LastUsedAt = &t
			}
		}
		k.CreatedAt, _ = time.Parse(time.RFC3339, cStr)
		list = append(list, k)
	}
	return list, rows.Err()
}

func (s *Store) DeleteAPIKey(ctx context.Context, id, userID string) error {
	_, err := s.db.SQL.ExecContext(ctx, `DELETE FROM api_keys WHERE id = ? AND user_id = ?`, id, userID)
	return err
}

func (s *Store) TouchAPIKey(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.SQL.ExecContext(ctx, `UPDATE api_keys SET last_used_at = ? WHERE id = ?`, at.UTC().Format(time.RFC3339), id)
	return err
}

func (s *Store) AddDailyUsage(ctx context.Context, userID string, uploadDelta, downloadDelta int64) error {
	day := time.Now().UTC().Format("2006-01-02")
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO usage_daily (user_id, date, upload_bytes, download_bytes)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id, date) DO UPDATE SET
			upload_bytes = upload_bytes + excluded.upload_bytes,
			download_bytes = download_bytes + excluded.download_bytes`,
		userID, day, uploadDelta, downloadDelta)
	return err
}

func (s *Store) GetMonthlyUsage(ctx context.Context, userID, yearMonth string) (int64, int64, error) {
	var up, down int64
	err := s.db.SQL.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(upload_bytes), 0), COALESCE(SUM(download_bytes), 0)
		FROM usage_daily WHERE user_id = ? AND date LIKE ?`,
		userID, yearMonth+"%").Scan(&up, &down)
	return up, down, err
}

func (s *Store) ListExpiredUploads(ctx context.Context, now time.Time) ([]domain.UploadSession, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, drive_id, node_id, parent_id, user_id, file_name, mime_type, total_bytes, chunk_size, total_chunks, status, error_message, file_id, expires_at, created_at, updated_at
		FROM uploads
		WHERE status IN ('pending', 'uploading', 'paused') AND expires_at < ?`, now.UTC().Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]domain.UploadSession, 0)
	for rows.Next() {
		var u domain.UploadSession
		var expStr, cStr, uStr string
		if err := rows.Scan(&u.ID, &u.DriveID, &u.NodeID, &u.ParentID, &u.UserID, &u.FileName, &u.MimeType,
			&u.TotalBytes, &u.ChunkSize, &u.TotalChunks, &u.Status, &u.ErrorMessage, &u.FileID,
			&expStr, &cStr, &uStr); err != nil {
			return nil, err
		}
		u.ExpiresAt, _ = time.Parse(time.RFC3339, expStr)
		u.CreatedAt, _ = time.Parse(time.RFC3339, cStr)
		u.UpdatedAt, _ = time.Parse(time.RFC3339, uStr)
		list = append(list, u)
	}
	return list, rows.Err()
}

func (s *Store) ListExpiredTrash(ctx context.Context, cutoff time.Time) ([]domain.FileNode, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, drive_id, parent_id, name, is_dir, mime_type, size_bytes, object_id, sha256, version_count, is_starred, is_trashed, trashed_at, created_by, created_at, updated_at
		FROM files WHERE is_trashed = 1 AND trashed_at IS NOT NULL AND trashed_at < ?`, cutoff.UTC().Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFiles(rows)
}

func (s *Store) ListAllFilesInDrive(ctx context.Context, driveID string) ([]domain.FileNode, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, drive_id, parent_id, name, is_dir, mime_type, size_bytes, object_id, sha256, version_count, is_starred, is_trashed, trashed_at, created_by, created_at, updated_at
		FROM files WHERE drive_id = ? AND is_dir = 0`, driveID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFiles(rows)
}

func (s *Store) ListPendingJobsByType(ctx context.Context, jobType string) ([]domain.BackgroundJob, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, job_type, status, payload_json, progress, error_message, created_at, updated_at
		FROM jobs WHERE job_type = ? AND status = 'pending' ORDER BY created_at ASC`, jobType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]domain.BackgroundJob, 0)
	for rows.Next() {
		var j domain.BackgroundJob
		var cStr, uStr string
		if err := rows.Scan(&j.ID, &j.JobType, &j.Status, &j.PayloadJSON, &j.Progress, &j.ErrorMessage, &cStr, &uStr); err != nil {
			return nil, err
		}
		j.CreatedAt, _ = time.Parse(time.RFC3339, cStr)
		j.UpdatedAt, _ = time.Parse(time.RFC3339, uStr)
		list = append(list, j)
	}
	return list, rows.Err()
}

// ReplaceFileWithNewVersion 將舊版移入 file_versions 並更新檔案指向新物件，供線上文字編輯器使用。
func (s *Store) ReplaceFileWithNewVersion(ctx context.Context, fileID, newObjectID, newSHA256 string, newSize int64, actorID string) (*domain.FileNode, error) {

	if err := s.replaceVersion(ctx, fileID, newObjectID, newSHA256, newSize, actorID, nil, ""); err != nil {
		return nil, err
	}
	return s.GetFileByID(ctx, fileID)
}
func (s *Store) SaveOfficeVersion(ctx context.Context, f *domain.FileNode, node, object, sha string, size int64, user string) error {
	return s.replaceVersion(ctx, f.ID, object, sha, size, user, f, node)
}
func (s *Store) replaceVersion(ctx context.Context, fileID, newObjectID, newSHA256 string, newSize int64, actorID string, expected *domain.FileNode, node string) error {
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var driveID, oldObj, oldSHA string
		var oldSize int64
		var oldVer int
		err := tx.QueryRowContext(ctx, `
			SELECT drive_id, object_id, sha256, size_bytes, version_count
			FROM files WHERE id = ? AND is_dir = 0`, fileID).Scan(&driveID, &oldObj, &oldSHA, &oldSize, &oldVer)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}

		if expected != nil {
			if oldObj != expected.ObjectID || oldVer != expected.VersionCount || driveID != expected.DriveID {
				return domain.ErrConflict
			}
			var available int64
			if err := tx.QueryRowContext(ctx, "SELECT quota_bytes-used_bytes-reserved_bytes-trash_bytes-version_bytes FROM drives WHERE id=? AND node_id=? AND EXISTS(SELECT 1 FROM files WHERE id=? AND is_trashed=0)", driveID, node, fileID).Scan(&available); err != nil {
				return err
			}
			if newSize > available {
				return domain.ErrDAVQuota
			}
		}
		if oldObj != "" {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO file_versions (id, file_id, version_num, object_id, size_bytes, sha256, created_by, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				uuid.NewString(), fileID, oldVer, oldObj, oldSize, oldSHA, actorID, nowStr); err != nil {
				return err
			}
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE files SET object_id = ?, sha256 = ?, size_bytes = ?, version_count = ?, updated_at = ? WHERE id = ?`,
			newObjectID, newSHA256, newSize, oldVer+1, nowStr, fileID); err != nil {
			return err
		}

		_, err = recalculateDriveUsageTx(ctx, tx, driveID)
		return err
	})
}

// RestoreFileVersion 將檔案無損回滾至指定歷史版本：先將目前現行版本保留為一筆新的歷史紀錄，
// 再將檔案指向目標歷史版本的實體物件並遞增版本計數，確保任何回滾操作皆可再次復原。
func (s *Store) RestoreFileVersion(ctx context.Context, fileID, versionID, actorID string) (*domain.FileNode, error) {
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var driveID, curObj, curSHA string
		var curSize int64
		var curVer int
		err := tx.QueryRowContext(ctx, `
			SELECT drive_id, object_id, sha256, size_bytes, version_count
			FROM files WHERE id = ? AND is_dir = 0 AND is_trashed = 0`, fileID).Scan(&driveID, &curObj, &curSHA, &curSize, &curVer)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}

		var targetObj, targetSHA string
		var targetSize int64
		err = tx.QueryRowContext(ctx, `
			SELECT object_id, sha256, size_bytes
			FROM file_versions WHERE id = ? AND file_id = ?`, versionID, fileID).Scan(&targetObj, &targetSHA, &targetSize)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}

		// 防呆：若目標歷史版本與目前現行版本內容完全相同，不重複回滾也不遞增版本號
		if curObj == targetObj || (curSHA != "" && curSHA == targetSHA) {
			return domain.ErrVersionSameAsCurrent
		}

		// 將回滾前的現行版本保留至 file_versions，避免回滾誤操作導致最新內容遺失
		if curObj != "" {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO file_versions (id, file_id, version_num, object_id, size_bytes, sha256, created_by, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				uuid.NewString(), fileID, curVer, curObj, curSize, curSHA, actorID, nowStr); err != nil {
				return err
			}
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE files SET object_id = ?, sha256 = ?, size_bytes = ?, version_count = ?, updated_at = ? WHERE id = ?`,
			targetObj, targetSHA, targetSize, curVer+1, nowStr, fileID); err != nil {
			return err
		}

		_, err = recalculateDriveUsageTx(ctx, tx, driveID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetFileByID(ctx, fileID)
}

// DeleteFileVersion 刪除指定歷史版本紀錄，並檢查其底層 ObjectID 是否仍被其他檔案或版本引用。
func (s *Store) DeleteFileVersion(ctx context.Context, fileID, versionID string) (string, bool, error) {
	var deletedObjID string
	var stillReferenced bool

	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var driveID string
		err := tx.QueryRowContext(ctx, `
			SELECT f.drive_id, v.object_id
			FROM file_versions v
			JOIN files f ON f.id = v.file_id
			WHERE v.id = ? AND v.file_id = ?`, versionID, fileID).Scan(&driveID, &deletedObjID)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM file_versions WHERE id = ? AND file_id = ?`, versionID, fileID); err != nil {
			return err
		}

		if deletedObjID != "" {
			var fileRefs, verRefs int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM files WHERE object_id = ?`, deletedObjID).Scan(&fileRefs); err != nil {
				return err
			}
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM file_versions WHERE object_id = ?`, deletedObjID).Scan(&verRefs); err != nil {
				return err
			}
			stillReferenced = (fileRefs + verRefs) > 0
		}

		_, err = recalculateDriveUsageTx(ctx, tx, driveID)
		return err
	})
	if err != nil {
		return "", false, err
	}
	return deletedObjID, stillReferenced, nil
}

func (s *Store) RotateNodeEnrollment(ctx context.Context, nodeID, newEnrollHash string, expiresAt *time.Time) error {
	var exp sql.NullString
	if expiresAt != nil {
		exp = sql.NullString{String: expiresAt.UTC().Format(time.RFC3339), Valid: true}
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		UPDATE nodes SET enrollment_token_hash = ?, enrollment_expires_at = ?, node_secret_hash = '', status = 'pending', updated_at = ? WHERE id = ?`,
		newEnrollHash, exp, time.Now().UTC().Format(time.RFC3339), nodeID)
	return err
}

func (s *Store) UpdateUserFull(ctx context.Context, u *domain.User) error {
	res, err := s.db.SQL.ExecContext(ctx, `
		UPDATE users
		SET username = ?, email = ?, password_hash = ?, role = ?, plan_id = ?, storage_limit_gb = ?, is_active = ?, updated_at = ?
		WHERE id = ?`,
		u.Username, u.Email, u.PasswordHash, string(u.Role), u.PlanID, u.StorageLimitGB,
		boolToInt(u.IsActive), time.Now().UTC().Format(time.RFC3339), u.ID)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) UpdatePlan(ctx context.Context, p *domain.Plan) error {
	res, err := s.db.SQL.ExecContext(ctx, `
		UPDATE plans
		SET name = ?, storage_limit_gb = ?, max_file_size_gb = ?, max_upload_mbps = ?, max_download_mbps = ?,
		    max_concurrency = ?, trash_retention_days = ?, version_retention = ?, allow_public_share = ?, allow_shared_drive = ?,policy=?
		WHERE id = ?`,
		p.Name, p.StorageLimitGB, p.MaxFileSizeGB, p.MaxUploadMBps, p.MaxDownloadMBps,
		p.MaxConcurrency, p.TrashRetentionDays, p.VersionRetention,
		boolToInt(p.AllowPublicShare), boolToInt(p.AllowSharedDrive), policyJSON(p.Policy), p.ID)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) DeletePlan(ctx context.Context, planID string) error {
	_, err := s.db.SQL.ExecContext(ctx, `DELETE FROM plans WHERE id = ?`, planID)
	return err
}

func (s *Store) UpdateDriveQuota(ctx context.Context, driveID, name string, newQuotaBytes int64) error {
	now := time.Now().UTC().Format(time.RFC3339)
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var nodeID string
		var oldQuota int64
		err := tx.QueryRowContext(ctx, `SELECT node_id, quota_bytes FROM drives WHERE id = ?`, driveID).Scan(&nodeID, &oldQuota)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE drives SET name = ?, quota_bytes = ?, updated_at = ? WHERE id = ?`,
			name, newQuotaBytes, now, driveID); err != nil {
			return err
		}
		delta := newQuotaBytes - oldQuota
		_, err = tx.ExecContext(ctx, `UPDATE nodes SET storage_allocated_bytes = MAX(0, storage_allocated_bytes + ?), updated_at = ? WHERE id = ?`,
			delta, now, nodeID)
		return err
	})
}

func (s *Store) DeleteDrive(ctx context.Context, driveID string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var nodeID string
		var oldQuota int64
		err := tx.QueryRowContext(ctx, `SELECT node_id, quota_bytes FROM drives WHERE id = ?`, driveID).Scan(&nodeID, &oldQuota)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM drives WHERE id = ?`, driveID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE nodes SET storage_allocated_bytes = MAX(0, storage_allocated_bytes - ?), updated_at = ? WHERE id = ?`,
			oldQuota, now, nodeID)
		return err
	})
}

func (s *Store) ListAuditLogsByUser(ctx context.Context, userID string, limit int) ([]domain.AuditLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, user_id, username, action, target_type, target_id, ip_address, detail, created_at
		FROM audit_logs WHERE user_id = ? ORDER BY created_at DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	logs := make([]domain.AuditLog, 0)
	for rows.Next() {
		var l domain.AuditLog
		var createdStr string
		if err := rows.Scan(&l.ID, &l.UserID, &l.Username, &l.Action, &l.TargetType, &l.TargetID, &l.IPAddress, &l.Detail, &createdStr); err != nil {
			return nil, err
		}
		l.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
		logs = append(logs, l)
	}
	return logs, rows.Err()
}

func (s *Store) GetShareByID(ctx context.Context, shareID string) (*domain.ShareLink, error) {
	row := s.db.SQL.QueryRowContext(ctx, `
		SELECT sh.id, sh.token, sh.share_type, sh.drive_id, sh.file_id, COALESCE(f.name, ''), sh.created_by, sh.password_hash,
		       sh.expires_at, sh.max_downloads, sh.download_count, sh.allow_preview, sh.allow_download, sh.allow_upload, sh.require_login, sh.revoked, sh.created_at
		FROM shares sh LEFT JOIN files f ON f.id = sh.file_id WHERE sh.id = ?`, shareID)
	return scanShare(row)
}

func (s *Store) GetActiveShareByFileID(ctx context.Context, fileID, userID string) (*domain.ShareLink, error) {
	row := s.db.SQL.QueryRowContext(ctx, `
		SELECT sh.id, sh.token, sh.share_type, sh.drive_id, sh.file_id, COALESCE(f.name, ''), sh.created_by, sh.password_hash,
		       sh.expires_at, sh.max_downloads, sh.download_count, sh.allow_preview, sh.allow_download, sh.allow_upload, sh.require_login, sh.revoked, sh.created_at
		FROM shares sh LEFT JOIN files f ON f.id = sh.file_id
		WHERE sh.file_id = ? AND sh.created_by = ? AND sh.share_type = 'file' AND sh.revoked = 0
		LIMIT 1`, fileID, userID)
	return scanShare(row)
}
