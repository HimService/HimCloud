package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/database"
)

func init() {
	panelMigrations = append(panelMigrations, database.Migration{
		Version: 2,
		Name:    "v02_to_v10_files_uploads_shares_jobs_totp",
		SQL: `
CREATE TABLE IF NOT EXISTS files (
	id TEXT PRIMARY KEY,
	drive_id TEXT NOT NULL,
	parent_id TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL,
	is_dir INTEGER NOT NULL DEFAULT 0,
	mime_type TEXT NOT NULL DEFAULT 'application/octet-stream',
	size_bytes INTEGER NOT NULL DEFAULT 0,
	object_id TEXT NOT NULL DEFAULT '',
	sha256 TEXT NOT NULL DEFAULT '',
	version_count INTEGER NOT NULL DEFAULT 1,
	is_starred INTEGER NOT NULL DEFAULT 0,
	is_trashed INTEGER NOT NULL DEFAULT 0,
	trashed_at TEXT,
	created_by TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	FOREIGN KEY (drive_id) REFERENCES drives(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_files_drive_parent ON files(drive_id, parent_id, is_trashed);

CREATE TABLE IF NOT EXISTS file_versions (
	id TEXT PRIMARY KEY,
	file_id TEXT NOT NULL,
	version_num INTEGER NOT NULL,
	object_id TEXT NOT NULL,
	size_bytes INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	created_by TEXT NOT NULL,
	created_at TEXT NOT NULL,
	FOREIGN KEY (file_id) REFERENCES files(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_file_versions_file ON file_versions(file_id, version_num DESC);

CREATE TABLE IF NOT EXISTS uploads (
	id TEXT PRIMARY KEY,
	drive_id TEXT NOT NULL,
	node_id TEXT NOT NULL,
	parent_id TEXT NOT NULL DEFAULT '',
	user_id TEXT NOT NULL,
	file_name TEXT NOT NULL,
	mime_type TEXT NOT NULL DEFAULT 'application/octet-stream',
	total_bytes INTEGER NOT NULL,
	chunk_size INTEGER NOT NULL,
	total_chunks INTEGER NOT NULL,
	status TEXT NOT NULL,
	error_message TEXT NOT NULL DEFAULT '',
	file_id TEXT NOT NULL DEFAULT '',
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_uploads_user ON uploads(user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS quota_reservations (
	upload_id TEXT PRIMARY KEY,
	drive_id TEXT NOT NULL,
	node_id TEXT NOT NULL,
	reserved_bytes INTEGER NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS drive_members (
	drive_id TEXT NOT NULL,
	user_id TEXT NOT NULL,
	role TEXT NOT NULL,
	can_download INTEGER NOT NULL DEFAULT 1,
	can_delete INTEGER NOT NULL DEFAULT 0,
	can_share INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	PRIMARY KEY (drive_id, user_id),
	FOREIGN KEY (drive_id) REFERENCES drives(id) ON DELETE CASCADE,
	FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS shares (
	id TEXT PRIMARY KEY,
	token TEXT NOT NULL UNIQUE,
	share_type TEXT NOT NULL,
	drive_id TEXT NOT NULL,
	file_id TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL,
	password_hash TEXT NOT NULL DEFAULT '',
	expires_at TEXT,
	max_downloads INTEGER NOT NULL DEFAULT 0,
	download_count INTEGER NOT NULL DEFAULT 0,
	allow_preview INTEGER NOT NULL DEFAULT 1,
	allow_download INTEGER NOT NULL DEFAULT 1,
	allow_upload INTEGER NOT NULL DEFAULT 0,
	require_login INTEGER NOT NULL DEFAULT 0,
	revoked INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_shares_creator ON shares(created_by, created_at DESC);

CREATE TABLE IF NOT EXISTS jobs (
	id TEXT PRIMARY KEY,
	job_type TEXT NOT NULL,
	status TEXT NOT NULL,
	payload_json TEXT NOT NULL DEFAULT '{}',
	progress REAL NOT NULL DEFAULT 0,
	error_message TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS user_totp (
	user_id TEXT PRIMARY KEY,
	secret TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 0,
	backup_codes TEXT NOT NULL DEFAULT '[]',
	updated_at TEXT NOT NULL,
	FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
`,
	})
}

// 確保 *Store 完整實作 domain.ExtendedStore。
var _ domain.ExtendedStore = (*Store)(nil)

func (s *Store) GetDriveByID(ctx context.Context, driveID string) (*domain.Drive, error) {
	var d domain.Drive
	var shared int
	var createdStr, updatedStr string
	err := s.db.SQL.QueryRowContext(ctx, `
		SELECT d.id, d.owner_user_id, COALESCE(u.username, ''), d.node_id, COALESCE(n.name, ''), d.name, d.is_shared,
		       (SELECT COUNT(*) FROM drive_members dm WHERE dm.drive_id = d.id AND dm.user_id != d.owner_user_id) AS member_count,
		       d.quota_bytes, d.used_bytes, d.reserved_bytes, d.trash_bytes, d.version_bytes, d.created_at, d.updated_at
		FROM drives d
		LEFT JOIN users u ON u.id = d.owner_user_id
		LEFT JOIN nodes n ON n.id = d.node_id
		WHERE d.id = ?`, driveID).Scan(
		&d.ID, &d.OwnerUserID, &d.OwnerUsername, &d.NodeID, &d.NodeName, &d.Name, &shared,
		&d.MemberCount,
		&d.QuotaBytes, &d.UsedBytes, &d.ReservedBytes, &d.TrashBytes, &d.VersionBytes,
		&createdStr, &updatedStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.IsShared = shared == 1
	d.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
	d.UpdatedAt, _ = time.Parse(time.RFC3339, updatedStr)
	return &d, nil
}

func (s *Store) ListAllDrives(ctx context.Context) ([]domain.Drive, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT d.id, d.owner_user_id, COALESCE(u.username, ''), d.node_id, COALESCE(n.name, ''), d.name, d.is_shared,
		       (SELECT COUNT(*) FROM drive_members dm WHERE dm.drive_id = d.id AND dm.user_id != d.owner_user_id) AS member_count,
		       d.quota_bytes, d.used_bytes, d.reserved_bytes, d.trash_bytes, d.version_bytes, d.created_at, d.updated_at
		FROM drives d
		LEFT JOIN users u ON u.id = d.owner_user_id
		LEFT JOIN nodes n ON n.id = d.node_id
		ORDER BY d.created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanDrives(rows)
}

// UpdateDriveName 更新硬碟顯示名稱，供硬碟擁有者或系統管理員辨識不同用途的硬碟。
func (s *Store) UpdateDriveName(ctx context.Context, driveID, name string) error {
	res, err := s.db.SQL.ExecContext(ctx, `UPDATE drives SET name = ?, updated_at = ? WHERE id = ?`,
		name, time.Now().UTC().Format(time.RFC3339), driveID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err == nil && affected == 0 {
		return domain.ErrNotFound
	}
	return err
}

func (s *Store) UpdateDriveNode(ctx context.Context, driveID, newNodeID string) error {
	_, err := s.db.SQL.ExecContext(ctx, `UPDATE drives SET node_id = ?, updated_at = ? WHERE id = ?`,
		newNodeID, time.Now().UTC().Format(time.RFC3339), driveID)
	return err
}

func (s *Store) UpsertDriveMember(ctx context.Context, m *domain.DriveMember) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO drive_members (drive_id, user_id, role, can_download, can_delete, can_share, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(drive_id, user_id) DO UPDATE SET role=excluded.role, can_download=excluded.can_download, can_delete=excluded.can_delete, can_share=excluded.can_share`,
		m.DriveID, m.UserID, m.Role, boolToInt(m.CanDownload), boolToInt(m.CanDelete), boolToInt(m.CanShare), now)
	return err
}

func (s *Store) ListDriveMembers(ctx context.Context, driveID string) ([]domain.DriveMember, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT dm.drive_id, dm.user_id, COALESCE(u.username, ''), dm.role, dm.can_download, dm.can_delete, dm.can_share, dm.created_at
		FROM drive_members dm LEFT JOIN users u ON u.id = dm.user_id
		WHERE dm.drive_id = ? ORDER BY dm.created_at ASC`, driveID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]domain.DriveMember, 0)
	for rows.Next() {
		var m domain.DriveMember
		var dl, del, sh int
		var createdStr string
		if err := rows.Scan(&m.DriveID, &m.UserID, &m.Username, &m.Role, &dl, &del, &sh, &createdStr); err != nil {
			return nil, err
		}
		m.CanDownload = dl == 1
		m.CanDelete = del == 1
		m.CanShare = sh == 1
		m.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
		list = append(list, m)
	}
	return list, rows.Err()
}

func (s *Store) RemoveDriveMember(ctx context.Context, driveID, userID string) error {
	_, err := s.db.SQL.ExecContext(ctx, `DELETE FROM drive_members WHERE drive_id = ? AND user_id = ?`, driveID, userID)
	return err
}

func (s *Store) GetDriveMember(ctx context.Context, driveID, userID string) (*domain.DriveMember, error) {
	var m domain.DriveMember
	var dl, del, sh int
	var createdStr string
	err := s.db.SQL.QueryRowContext(ctx, `
		SELECT drive_id, user_id, role, can_download, can_delete, can_share, created_at
		FROM drive_members WHERE drive_id = ? AND user_id = ?`, driveID, userID).Scan(
		&m.DriveID, &m.UserID, &m.Role, &dl, &del, &sh, &createdStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m.CanDownload = dl == 1
	m.CanDelete = del == 1
	m.CanShare = sh == 1
	m.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
	return &m, nil
}

func (s *Store) ListSharedDrivesForUser(ctx context.Context, userID string) ([]domain.Drive, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT d.id, d.owner_user_id, COALESCE(u.username, ''), d.node_id, COALESCE(n.name, ''), d.name, d.is_shared,
		       (SELECT COUNT(*) FROM drive_members dm2 WHERE dm2.drive_id = d.id AND dm2.user_id != d.owner_user_id) AS member_count,
		       dm.role, dm.can_download, dm.can_delete, dm.can_share,
		       d.quota_bytes, d.used_bytes, d.reserved_bytes, d.trash_bytes, d.version_bytes, d.created_at, d.updated_at
		FROM drives d
		INNER JOIN drive_members dm ON dm.drive_id = d.id
		LEFT JOIN users u ON u.id = d.owner_user_id
		LEFT JOIN nodes n ON n.id = d.node_id
		WHERE dm.user_id = ? AND d.owner_user_id != ?
		ORDER BY d.created_at ASC`, userID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	drives := make([]domain.Drive, 0)
	for rows.Next() {
		var d domain.Drive
		var shared, canDownload, canDelete, canShare int
		var createdStr, updatedStr string
		if err := rows.Scan(
			&d.ID, &d.OwnerUserID, &d.OwnerUsername, &d.NodeID, &d.NodeName, &d.Name, &shared,
			&d.MemberCount, &d.AccessRole, &canDownload, &canDelete, &canShare,
			&d.QuotaBytes, &d.UsedBytes, &d.ReservedBytes, &d.TrashBytes, &d.VersionBytes,
			&createdStr, &updatedStr,
		); err != nil {
			return nil, err
		}
		d.IsShared = shared == 1
		d.CanDownload = canDownload == 1
		d.CanDelete = canDelete == 1
		d.CanShare = canShare == 1
		d.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
		d.UpdatedAt, _ = time.Parse(time.RFC3339, updatedStr)
		drives = append(drives, d)
	}
	return drives, rows.Err()
}

func (s *Store) CreateFile(ctx context.Context, f *domain.FileNode) error {
	now := time.Now().UTC().Format(time.RFC3339)
	if f.VersionCount <= 0 {
		f.VersionCount = 1
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO files (id, drive_id, parent_id, name, is_dir, mime_type, size_bytes, object_id, sha256, version_count, is_starred, is_trashed, created_by, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			f.ID, f.DriveID, f.ParentID, f.Name, boolToInt(f.IsDir), f.MimeType, f.SizeBytes, f.ObjectID, f.SHA256,
			f.VersionCount, boolToInt(f.IsStarred), boolToInt(f.IsTrashed), f.CreatedBy, now, now); err != nil {
			return err
		}
		// 非目錄檔案（如複製檔案、S3 PUT）建立後需立即重算硬碟容量，避免漏算 used_bytes
		if !f.IsDir {
			if _, err := recalculateDriveUsageTx(ctx, tx, f.DriveID); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) GetFileByID(ctx context.Context, id string) (*domain.FileNode, error) {
	row := s.db.SQL.QueryRowContext(ctx, `
		SELECT id, drive_id, parent_id, name, is_dir, mime_type, size_bytes, object_id, sha256, version_count, is_starred, is_trashed, trashed_at, created_by, created_at, updated_at
		FROM files WHERE id = ?`, id)
	return scanFile(row)
}

// Compute logical size only for displayed folders, skipping entire trashed subtrees.
const listedSize = `CASE WHEN f.is_dir = 0 THEN f.size_bytes ELSE (
    WITH RECURSIVE contents(id, is_dir, size_bytes) AS (
        SELECT id, is_dir, size_bytes FROM files
        WHERE drive_id = f.drive_id AND parent_id = f.id AND is_trashed = 0
        UNION
        SELECT c.id, c.is_dir, c.size_bytes FROM contents p JOIN files c
        ON p.is_dir = 1 AND c.drive_id = f.drive_id AND c.parent_id = p.id AND c.is_trashed = 0
    )
    SELECT COALESCE(SUM(size_bytes), 0) FROM contents WHERE is_dir = 0
) END AS size_bytes`

func (s *Store) ListFiles(ctx context.Context, driveID, parentID string, includeTrashed bool) ([]domain.FileNode, error) {
	q := `SELECT id, drive_id, parent_id, name, is_dir, mime_type, ` + listedSize + `, object_id, sha256, version_count, is_starred, is_trashed, trashed_at, created_by, created_at, updated_at
		  FROM files f WHERE drive_id = ? AND parent_id = ?`
	if !includeTrashed {
		q += ` AND is_trashed = 0`
	}
	q += ` ORDER BY is_dir DESC, name ASC`
	rows, err := s.db.SQL.QueryContext(ctx, q, driveID, parentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFiles(rows)
}

func (s *Store) ListTrashedFiles(ctx context.Context, userID string) ([]domain.FileNode, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT f.id, f.drive_id, f.parent_id, f.name, f.is_dir, f.mime_type, f.size_bytes, f.object_id, f.sha256, f.version_count, f.is_starred, f.is_trashed, f.trashed_at, f.created_by, f.created_at, f.updated_at
		FROM files f INNER JOIN drives d ON d.id = f.drive_id
		WHERE d.owner_user_id = ? AND f.is_trashed = 1 ORDER BY f.trashed_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFiles(rows)
}

func (s *Store) ListStarredFiles(ctx context.Context, userID string) ([]domain.FileNode, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT f.id, f.drive_id, f.parent_id, f.name, f.is_dir, f.mime_type, f.size_bytes, f.object_id, f.sha256, f.version_count, f.is_starred, f.is_trashed, f.trashed_at, f.created_by, f.created_at, f.updated_at
		FROM files f INNER JOIN drives d ON d.id = f.drive_id
		WHERE d.owner_user_id = ? AND f.is_starred = 1 AND f.is_trashed = 0 ORDER BY f.updated_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFiles(rows)
}

func (s *Store) ListRecentFiles(ctx context.Context, userID string, limit int) ([]domain.FileNode, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT f.id, f.drive_id, f.parent_id, f.name, f.is_dir, f.mime_type, f.size_bytes, f.object_id, f.sha256, f.version_count, f.is_starred, f.is_trashed, f.trashed_at, f.created_by, f.created_at, f.updated_at
		FROM files f INNER JOIN drives d ON d.id = f.drive_id
		WHERE d.owner_user_id = ? AND f.is_dir = 0 AND f.is_trashed = 0 ORDER BY f.updated_at DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFiles(rows)
}

func (s *Store) SearchFiles(ctx context.Context, userID, query string) ([]domain.FileNode, error) {
	like := "%" + strings.TrimSpace(query) + "%"
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT f.id, f.drive_id, f.parent_id, f.name, f.is_dir, f.mime_type, `+listedSize+`, f.object_id, f.sha256, f.version_count, f.is_starred, f.is_trashed, f.trashed_at, f.created_by, f.created_at, f.updated_at
		FROM files f INNER JOIN drives d ON d.id = f.drive_id
		WHERE d.owner_user_id = ? AND f.is_trashed = 0 AND lower(f.name) LIKE lower(?) ORDER BY f.is_dir DESC, f.updated_at DESC LIMIT 100`, userID, like)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFiles(rows)
}

func (s *Store) UpdateFileMeta(ctx context.Context, id, name, parentID string, isStarred *bool) error {
	f, err := s.GetFileByID(ctx, id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(name) != "" {
		f.Name = strings.TrimSpace(name)
	}
	if parentID != "__KEEP__" {
		f.ParentID = parentID
	}
	if isStarred != nil {
		f.IsStarred = *isStarred
	}
	_, err = s.db.SQL.ExecContext(ctx, `
		UPDATE files SET name = ?, parent_id = ?, is_starred = ?, updated_at = ? WHERE id = ?`,
		f.Name, f.ParentID, boolToInt(f.IsStarred), time.Now().UTC().Format(time.RFC3339), id)
	return err
}

func (s *Store) TrashFile(ctx context.Context, id string, trashed bool) error {
	now := time.Now().UTC().Format(time.RFC3339)
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var driveID string
		var isDir int
		var wasTrashed int
		err := tx.QueryRowContext(ctx, `SELECT drive_id, is_dir, is_trashed FROM files WHERE id = ?`, id).Scan(&driveID, &isDir, &wasTrashed)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		if (wasTrashed == 1) == trashed {
			return nil
		}

		var trashedAt sql.NullString
		if trashed {
			trashedAt = sql.NullString{String: now, Valid: true}
		}

		// 若為資料夾，連同底下所有子孫節點一併更新垃圾桶狀態，確保容量統計一致
		targetIDs := []string{id}
		if isDir == 1 {
			ids, err := collectSubtreeFileIDsTx(ctx, tx, driveID, id)
			if err != nil {
				return err
			}
			targetIDs = ids
		}
		for _, targetID := range targetIDs {
			if _, err := tx.ExecContext(ctx, `UPDATE files SET is_trashed = ?, trashed_at = ?, updated_at = ? WHERE id = ?`,
				boolToInt(trashed), trashedAt, now, targetID); err != nil {
				return err
			}
		}

		// 以實際資料表重新彙總硬碟 UsedBytes 與 TrashBytes，杜絕增量加減漂移
		_, err = recalculateDriveUsageTx(ctx, tx, driveID)
		return err
	})
}

func (s *Store) PermanentDeleteFile(ctx context.Context, id string) (*domain.FileNode, error) {
	f, err := s.GetFileByID(ctx, id)
	if err != nil {
		return nil, err
	}
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		targetIDs := []string{id}
		if f.IsDir {
			ids, err := collectSubtreeFileIDsTx(ctx, tx, f.DriveID, id)
			if err != nil {
				return err
			}
			targetIDs = ids
		}
		for _, targetID := range targetIDs {
			if _, err := tx.ExecContext(ctx, `DELETE FROM files WHERE id = ?`, targetID); err != nil {
				return err
			}
		}
		// 刪除後重算（含 ON DELETE CASCADE 自動移除的 file_versions），確保 used / trash / version 皆精確歸正
		_, err := recalculateDriveUsageTx(ctx, tx, f.DriveID)
		return err
	})
	return f, err
}

func (s *Store) CreateFileVersion(ctx context.Context, v *domain.FileVersion) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO file_versions (id, file_id, version_num, object_id, size_bytes, sha256, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		v.ID, v.FileID, v.VersionNum, v.ObjectID, v.SizeBytes, v.SHA256, v.CreatedBy, now)
	return err
}

func (s *Store) ListFileVersions(ctx context.Context, fileID string) ([]domain.FileVersion, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, file_id, version_num, object_id, size_bytes, sha256, created_by, created_at
		FROM file_versions WHERE file_id = ? ORDER BY version_num DESC`, fileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]domain.FileVersion, 0)
	for rows.Next() {
		var v domain.FileVersion
		var createdStr string
		if err := rows.Scan(&v.ID, &v.FileID, &v.VersionNum, &v.ObjectID, &v.SizeBytes, &v.SHA256, &v.CreatedBy, &createdStr); err != nil {
			return nil, err
		}
		v.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
		list = append(list, v)
	}
	return list, rows.Err()
}

// ReserveQuotaAndCreateUpload 在單一資料庫交易內驗證硬碟配額、預留 ReservedBytes 並建立上傳工作，確保並行上傳絕不超額。
func (s *Store) ReserveQuotaAndCreateUpload(ctx context.Context, u *domain.UploadSession) error {
	now := time.Now().UTC().Format(time.RFC3339)
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var quota int64
		err := tx.QueryRowContext(ctx, `SELECT quota_bytes FROM drives WHERE id = ?`, u.DriveID).Scan(&quota)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}

		// 先以實際資料表重新計算最新容量，確保配額檢查絕不受到過期快取影響
		snap, err := recalculateDriveUsageTx(ctx, tx, u.DriveID)
		if err != nil {
			return err
		}
		if snap.UsedBytes+snap.ReservedBytes+snap.TrashBytes+snap.VersionBytes+u.TotalBytes > quota {
			return errors.New("硬碟剩餘容量不足（含進行中上傳預留空間）")
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO quota_reservations (upload_id, drive_id, node_id, reserved_bytes, created_at)
			VALUES (?, ?, ?, ?, ?)`,
			u.ID, u.DriveID, u.NodeID, u.TotalBytes, now); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO uploads (id, drive_id, node_id, parent_id, user_id, file_name, mime_type, total_bytes, chunk_size, total_chunks, status, error_message, file_id, expires_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '', ?, ?, ?)`,
			u.ID, u.DriveID, u.NodeID, u.ParentID, u.UserID, u.FileName, u.MimeType,
			u.TotalBytes, u.ChunkSize, u.TotalChunks, u.Status,
			u.ExpiresAt.UTC().Format(time.RFC3339), now, now); err != nil {
			return err
		}

		_, err = recalculateDriveUsageTx(ctx, tx, u.DriveID)
		return err
	})
}

func (s *Store) GetUploadByID(ctx context.Context, uploadID string) (*domain.UploadSession, error) {
	var u domain.UploadSession
	var expStr, createdStr, updatedStr string
	err := s.db.SQL.QueryRowContext(ctx, `
		SELECT id, drive_id, node_id, parent_id, user_id, file_name, mime_type, total_bytes, chunk_size, total_chunks, status, error_message, file_id, expires_at, created_at, updated_at
		FROM uploads WHERE id = ?`, uploadID).Scan(
		&u.ID, &u.DriveID, &u.NodeID, &u.ParentID, &u.UserID, &u.FileName, &u.MimeType,
		&u.TotalBytes, &u.ChunkSize, &u.TotalChunks, &u.Status, &u.ErrorMessage, &u.FileID,
		&expStr, &createdStr, &updatedStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.ExpiresAt, _ = time.Parse(time.RFC3339, expStr)
	u.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
	u.UpdatedAt, _ = time.Parse(time.RFC3339, updatedStr)
	return &u, nil
}

func (s *Store) ListUploadsByUser(ctx context.Context, userID string) ([]domain.UploadSession, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, drive_id, node_id, parent_id, user_id, file_name, mime_type, total_bytes, chunk_size, total_chunks, status, error_message, file_id, expires_at, created_at, updated_at
		FROM uploads WHERE user_id = ? ORDER BY created_at DESC LIMIT 50`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]domain.UploadSession, 0)
	for rows.Next() {
		var u domain.UploadSession
		var expStr, createdStr, updatedStr string
		if err := rows.Scan(&u.ID, &u.DriveID, &u.NodeID, &u.ParentID, &u.UserID, &u.FileName, &u.MimeType,
			&u.TotalBytes, &u.ChunkSize, &u.TotalChunks, &u.Status, &u.ErrorMessage, &u.FileID,
			&expStr, &createdStr, &updatedStr); err != nil {
			return nil, err
		}
		u.ExpiresAt, _ = time.Parse(time.RFC3339, expStr)
		u.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
		u.UpdatedAt, _ = time.Parse(time.RFC3339, updatedStr)
		list = append(list, u)
	}
	return list, rows.Err()
}

// CompleteUploadAndCreateFile 在交易中釋放預留容量、增加正式已用容量並建立（或新增版本）檔案紀錄。
func (s *Store) CompleteUploadAndCreateFile(ctx context.Context, uploadID, objectID, sha256Hex string, sizeBytes int64) (*domain.FileNode, error) {
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	var createdFile *domain.FileNode

	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var u domain.UploadSession
		err := tx.QueryRowContext(ctx, `
			SELECT id, drive_id, node_id, parent_id, user_id, file_name, mime_type, total_bytes, status
			FROM uploads WHERE id = ?`, uploadID).Scan(
			&u.ID, &u.DriveID, &u.NodeID, &u.ParentID, &u.UserID, &u.FileName, &u.MimeType, &u.TotalBytes, &u.Status)
		if err != nil {
			return err
		}
		if u.Status == "completed" {
			return nil
		}
		var currentNode string
		if err := tx.QueryRowContext(ctx, "SELECT node_id FROM drives WHERE id=?", u.DriveID).Scan(&currentNode); err != nil {
			return err
		}
		if currentNode != u.NodeID {
			return domain.ErrConflict
		}

		// 檢查同目錄下是否有同名檔案 -> 自動建立新版本（V0.6 版本管理）
		var existingID, existingObj, existingSHA string
		var existingSize int64
		var existingVer int
		err = tx.QueryRowContext(ctx, `
			SELECT id, object_id, sha256, size_bytes, version_count
			FROM files WHERE drive_id = ? AND parent_id = ? AND name = ? AND is_dir = 0 AND is_trashed = 0 LIMIT 1`,
			u.DriveID, u.ParentID, u.FileName).Scan(&existingID, &existingObj, &existingSHA, &existingSize, &existingVer)

		var fileID string
		if err == nil {
			// 將舊版移入 file_versions
			fileID = existingID
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO file_versions (id, file_id, version_num, object_id, size_bytes, sha256, created_by, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				uuid.NewString(), existingID, existingVer, existingObj, existingSize, existingSHA, u.UserID, nowStr); err != nil {
				return err
			}
			newVer := existingVer + 1
			if _, err := tx.ExecContext(ctx, `
				UPDATE files SET object_id = ?, sha256 = ?, size_bytes = ?, version_count = ?, updated_at = ? WHERE id = ?`,
				objectID, sha256Hex, sizeBytes, newVer, nowStr, existingID); err != nil {
				return err
			}
			createdFile = &domain.FileNode{
				ID:           existingID,
				DriveID:      u.DriveID,
				ParentID:     u.ParentID,
				Name:         u.FileName,
				MimeType:     u.MimeType,
				SizeBytes:    sizeBytes,
				ObjectID:     objectID,
				SHA256:       sha256Hex,
				VersionCount: newVer,
				CreatedBy:    u.UserID,
				UpdatedAt:    now,
			}
		} else {
			fileID = uuid.NewString()
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO files (id, drive_id, parent_id, name, is_dir, mime_type, size_bytes, object_id, sha256, version_count, is_starred, is_trashed, created_by, created_at, updated_at)
				VALUES (?, ?, ?, ?, 0, ?, ?, ?, ?, 1, 0, 0, ?, ?, ?)`,
				fileID, u.DriveID, u.ParentID, u.FileName, u.MimeType, sizeBytes, objectID, sha256Hex, u.UserID, nowStr, nowStr); err != nil {
				return err
			}
			createdFile = &domain.FileNode{
				ID:           fileID,
				DriveID:      u.DriveID,
				ParentID:     u.ParentID,
				Name:         u.FileName,
				MimeType:     u.MimeType,
				SizeBytes:    sizeBytes,
				ObjectID:     objectID,
				SHA256:       sha256Hex,
				VersionCount: 1,
				CreatedBy:    u.UserID,
				CreatedAt:    now,
				UpdatedAt:    now,
			}
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM quota_reservations WHERE upload_id = ?`, uploadID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE uploads SET status = 'completed', file_id = ?, updated_at = ? WHERE id = ?`, fileID, nowStr, uploadID); err != nil {
			return err
		}
		// 於交易結束前統一重算硬碟容量（精確同步 used_bytes / reserved_bytes / version_bytes）
		_, err = recalculateDriveUsageTx(ctx, tx, u.DriveID)
		return err
	})
	return createdFile, err
}

func (s *Store) FailOrCancelUpload(ctx context.Context, uploadID, status, errMsg string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var driveID string
		_ = tx.QueryRowContext(ctx, `SELECT drive_id FROM quota_reservations WHERE upload_id = ?`, uploadID).Scan(&driveID)
		if driveID == "" {
			_ = tx.QueryRowContext(ctx, `SELECT drive_id FROM uploads WHERE id = ?`, uploadID).Scan(&driveID)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM quota_reservations WHERE upload_id = ?`, uploadID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE uploads SET status = ?, error_message = ?, updated_at = ? WHERE id = ?`,
			status, errMsg, now, uploadID); err != nil {
			return err
		}
		if driveID != "" {
			if _, err := recalculateDriveUsageTx(ctx, tx, driveID); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) CreateShare(ctx context.Context, sh *domain.ShareLink) error {
	var exp sql.NullString
	if sh.ExpiresAt != nil {
		exp = sql.NullString{String: sh.ExpiresAt.UTC().Format(time.RFC3339), Valid: true}
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if sh.ReplaceID != "" {
			if _, err := tx.ExecContext(ctx, "UPDATE shares SET revoked=1 WHERE id=? AND created_by=?", sh.ReplaceID, sh.CreatedBy); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `
		INSERT INTO shares (id, token, share_type, drive_id, file_id, created_by, password_hash, expires_at, max_downloads, download_count, allow_preview, allow_download, allow_upload, require_login, revoked, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, 0, ?)`,
			sh.ID, sh.Token, sh.ShareType, sh.DriveID, sh.FileID, sh.CreatedBy, sh.PasswordHash, exp,
			sh.MaxDownloads, boolToInt(sh.AllowPreview), boolToInt(sh.AllowDownload), boolToInt(sh.AllowUpload),
			boolToInt(sh.RequireLogin), time.Now().UTC().Format(time.RFC3339))
		return err
	})
}

func (s *Store) GetShareByToken(ctx context.Context, token string) (*domain.ShareLink, error) {
	row := s.db.SQL.QueryRowContext(ctx, `
		SELECT sh.id, sh.token, sh.share_type, sh.drive_id, sh.file_id, COALESCE(f.name, ''), sh.created_by, sh.password_hash,
		       sh.expires_at, sh.max_downloads, sh.download_count, sh.allow_preview, sh.allow_download, sh.allow_upload, sh.require_login, sh.revoked, sh.created_at
		FROM shares sh LEFT JOIN files f ON f.id = sh.file_id WHERE sh.token = ?`, token)
	return scanShare(row)
}

func (s *Store) ListSharesByUser(ctx context.Context, userID string) ([]domain.ShareLink, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT sh.id, sh.token, sh.share_type, sh.drive_id, sh.file_id, COALESCE(f.name, ''), sh.created_by, sh.password_hash,
		       sh.expires_at, sh.max_downloads, sh.download_count, sh.allow_preview, sh.allow_download, sh.allow_upload, sh.require_login, sh.revoked, sh.created_at
		FROM shares sh LEFT JOIN files f ON f.id = sh.file_id
		WHERE sh.created_by = ? AND sh.revoked = 0
		ORDER BY sh.created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]domain.ShareLink, 0)
	for rows.Next() {
		sh, err := scanShare(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *sh)
	}
	return list, rows.Err()
}

func (s *Store) RevokeShare(ctx context.Context, shareID, userID string) error {
	_, err := s.db.SQL.ExecContext(ctx, `UPDATE shares SET revoked = 1 WHERE id = ? AND created_by = ?`, shareID, userID)
	return err
}

func (s *Store) IncrementShareDownload(ctx context.Context, shareID string) error {
	_, err := s.db.SQL.ExecContext(ctx, `UPDATE shares SET download_count = download_count + 1 WHERE id = ?`, shareID)
	return err
}

func (s *Store) CreatePlan(ctx context.Context, p *domain.Plan) error {
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO plans (id, name, storage_limit_gb, max_file_size_gb, max_upload_mbps, max_download_mbps, max_concurrency, trash_retention_days, version_retention, allow_public_share, allow_shared_drive, policy, created_at)
		VALUES (?,?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Name, p.StorageLimitGB, p.MaxFileSizeGB, p.MaxUploadMBps, p.MaxDownloadMBps,
		p.MaxConcurrency, p.TrashRetentionDays, p.VersionRetention,
		boolToInt(p.AllowPublicShare), boolToInt(p.AllowSharedDrive), policyJSON(p.Policy), time.Now().UTC().Format(time.RFC3339))
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) CreateJob(ctx context.Context, j *domain.BackgroundJob) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO jobs (id, job_type, status, payload_json, progress, error_message, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, j.JobType, j.Status, j.PayloadJSON, j.Progress, j.ErrorMessage, now, now)
	return err
}

func (s *Store) UpdateJob(ctx context.Context, id, status string, progress float64, errMsg string) error {
	_, err := s.db.SQL.ExecContext(ctx, `
		UPDATE jobs SET status = ?, progress = ?, error_message = ?, updated_at = ? WHERE id = ?`,
		status, progress, errMsg, time.Now().UTC().Format(time.RFC3339), id)
	return err
}

func (s *Store) ListJobs(ctx context.Context, limit int) ([]domain.BackgroundJob, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, job_type, status, payload_json, progress, error_message, created_at, updated_at
		FROM jobs ORDER BY created_at DESC LIMIT ?`, limit)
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

func (s *Store) SaveUserTOTP(ctx context.Context, totp *domain.UserTOTP) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO user_totp (user_id, secret, enabled, backup_codes, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET secret=excluded.secret, enabled=excluded.enabled, backup_codes=excluded.backup_codes, updated_at=excluded.updated_at`,
		totp.UserID, totp.Secret, boolToInt(totp.Enabled), totp.BackupCodes, now)
	return err
}

func (s *Store) GetUserTOTP(ctx context.Context, userID string) (*domain.UserTOTP, error) {
	var t domain.UserTOTP
	var enabled int
	var uStr string
	err := s.db.SQL.QueryRowContext(ctx, `
		SELECT user_id, secret, enabled, backup_codes, updated_at FROM user_totp WHERE user_id = ?`, userID).Scan(
		&t.UserID, &t.Secret, &enabled, &t.BackupCodes, &uStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.Enabled = enabled == 1
	t.UpdatedAt, _ = time.Parse(time.RFC3339, uStr)
	return &t, nil
}

func scanDrives(rows *sql.Rows) ([]domain.Drive, error) {
	drives := make([]domain.Drive, 0)
	for rows.Next() {
		var d domain.Drive
		var shared int
		var createdStr, updatedStr string
		if err := rows.Scan(&d.ID, &d.OwnerUserID, &d.OwnerUsername, &d.NodeID, &d.NodeName, &d.Name, &shared,
			&d.MemberCount,
			&d.QuotaBytes, &d.UsedBytes, &d.ReservedBytes, &d.TrashBytes, &d.VersionBytes,
			&createdStr, &updatedStr); err != nil {
			return nil, err
		}
		d.IsShared = shared == 1
		d.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
		d.UpdatedAt, _ = time.Parse(time.RFC3339, updatedStr)
		drives = append(drives, d)
	}
	return drives, rows.Err()
}

func scanFile(row scanner) (*domain.FileNode, error) {
	var f domain.FileNode
	var isDir, isStarred, isTrashed int
	var trashedAt sql.NullString
	var cStr, uStr string
	err := row.Scan(&f.ID, &f.DriveID, &f.ParentID, &f.Name, &isDir, &f.MimeType, &f.SizeBytes,
		&f.ObjectID, &f.SHA256, &f.VersionCount, &isStarred, &isTrashed, &trashedAt, &f.CreatedBy, &cStr, &uStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	f.IsDir = isDir == 1
	f.IsStarred = isStarred == 1
	f.IsTrashed = isTrashed == 1
	if trashedAt.Valid && trashedAt.String != "" {
		if t, err := time.Parse(time.RFC3339, trashedAt.String); err == nil {
			f.TrashedAt = &t
		}
	}
	f.CreatedAt, _ = time.Parse(time.RFC3339, cStr)
	f.UpdatedAt, _ = time.Parse(time.RFC3339, uStr)
	return &f, nil
}

func scanFiles(rows *sql.Rows) ([]domain.FileNode, error) {
	list := make([]domain.FileNode, 0)
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *f)
	}
	return list, rows.Err()
}

func scanShare(row scanner) (*domain.ShareLink, error) {
	var sh domain.ShareLink
	var exp sql.NullString
	var prev, dl, up, login, rev int
	var cStr string
	err := row.Scan(&sh.ID, &sh.Token, &sh.ShareType, &sh.DriveID, &sh.FileID, &sh.FileName,
		&sh.CreatedBy, &sh.PasswordHash, &exp, &sh.MaxDownloads, &sh.DownloadCount,
		&prev, &dl, &up, &login, &rev, &cStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sh.HasPassword = sh.PasswordHash != ""
	sh.AllowPreview = prev == 1
	sh.AllowDownload = dl == 1
	sh.AllowUpload = up == 1
	sh.RequireLogin = login == 1
	sh.Revoked = rev == 1
	if exp.Valid && exp.String != "" {
		if t, err := time.Parse(time.RFC3339, exp.String); err == nil {
			sh.ExpiresAt = &t
		}
	}
	sh.CreatedAt, _ = time.Parse(time.RFC3339, cStr)
	return &sh, nil
}
