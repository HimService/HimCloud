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
		Version: 7,
		Name:    "v17_features_invites_resets_remotedl_apikey_scopes",
		SQL: `
ALTER TABLE api_keys ADD COLUMN scopes TEXT NOT NULL DEFAULT '[]';
ALTER TABLE api_keys ADD COLUMN drive_id TEXT NOT NULL DEFAULT '';
ALTER TABLE api_keys ADD COLUMN expires_at TEXT;

CREATE TABLE IF NOT EXISTS invite_codes (
	id TEXT PRIMARY KEY,
	code TEXT NOT NULL UNIQUE,
	plan_id TEXT NOT NULL DEFAULT '',
	max_uses INTEGER NOT NULL DEFAULT 1,
	used_count INTEGER NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	expires_at TEXT,
	revoked INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_invite_codes_code ON invite_codes(code);

CREATE TABLE IF NOT EXISTS password_resets (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	expires_at TEXT NOT NULL,
	used_at TEXT,
	created_at TEXT NOT NULL,
	FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_password_resets_user ON password_resets(user_id);

CREATE TABLE IF NOT EXISTS totp_recovery_codes (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	code_hash TEXT NOT NULL,
	used_at TEXT,
	created_at TEXT NOT NULL,
	FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_totp_recovery_user ON totp_recovery_codes(user_id);

CREATE TABLE IF NOT EXISTS remote_downloads (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	drive_id TEXT NOT NULL,
	parent_id TEXT NOT NULL DEFAULT '',
	url TEXT NOT NULL,
	file_name TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	total_bytes INTEGER NOT NULL DEFAULT 0,
	downloaded_bytes INTEGER NOT NULL DEFAULT 0,
	file_id TEXT NOT NULL DEFAULT '',
	error_message TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
	FOREIGN KEY (drive_id) REFERENCES drives(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_remote_downloads_user ON remote_downloads(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_files_sha256_size ON files(sha256, size_bytes);
`,
	})
}

// --- Invite Codes ---

func (s *Store) CreateInviteCode(ctx context.Context, inv *domain.InviteCode) error {
	now := inv.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var exp sql.NullString
	if inv.ExpiresAt != nil {
		exp = sql.NullString{String: inv.ExpiresAt.UTC().Format(time.RFC3339), Valid: true}
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO invite_codes (id, code, plan_id, max_uses, used_count, note, created_by, expires_at, revoked, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		inv.ID, strings.ToUpper(strings.TrimSpace(inv.Code)), inv.PlanID, inv.MaxUses, inv.UsedCount,
		inv.Note, inv.CreatedBy, exp, boolToInt(inv.Revoked), now.UTC().Format(time.RFC3339))
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) ListInviteCodes(ctx context.Context) ([]domain.InviteCode, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, code, plan_id, max_uses, used_count, note, created_by, expires_at, revoked, created_at
		FROM invite_codes ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.InviteCode, 0)
	for rows.Next() {
		inv, err := scanInviteCode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *inv)
	}
	return out, rows.Err()
}

func (s *Store) GetInviteCodeByCode(ctx context.Context, code string) (*domain.InviteCode, error) {
	row := s.db.SQL.QueryRowContext(ctx, `
		SELECT id, code, plan_id, max_uses, used_count, note, created_by, expires_at, revoked, created_at
		FROM invite_codes WHERE code = ?`, strings.ToUpper(strings.TrimSpace(code)))
	return scanInviteCode(row)
}

func (s *Store) ConsumeInviteCode(ctx context.Context, code string, now time.Time) (*domain.InviteCode, error) {
	norm := strings.ToUpper(strings.TrimSpace(code))
	nowStr := now.UTC().Format(time.RFC3339)
	var consumed *domain.InviteCode
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE invite_codes
			SET used_count = used_count + 1
			WHERE code = ?
			  AND revoked = 0
			  AND (expires_at IS NULL OR expires_at = '' OR expires_at > ?)
			  AND (max_uses <= 0 OR used_count < max_uses)`,
			norm, nowStr)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		row := tx.QueryRowContext(ctx, `
			SELECT id, code, plan_id, max_uses, used_count, note, created_by, expires_at, revoked, created_at
			FROM invite_codes WHERE code = ?`, norm)
		inv, err := scanInviteCode(row)
		if err != nil {
			return err
		}
		consumed = inv
		return nil
	})
	return consumed, err
}

func (s *Store) RefundInviteCode(ctx context.Context, code string) error {
	norm := strings.ToUpper(strings.TrimSpace(code))
	if norm == "" {
		return nil
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		UPDATE invite_codes
		SET used_count = CASE WHEN used_count > 0 THEN used_count - 1 ELSE 0 END
		WHERE code = ?`, norm)
	return err
}

func (s *Store) RevokeInviteCode(ctx context.Context, id string) error {
	res, err := s.db.SQL.ExecContext(ctx, `UPDATE invite_codes SET revoked = 1 WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func scanInviteCode(scanner interface{ Scan(dest ...any) error }) (*domain.InviteCode, error) {
	var inv domain.InviteCode
	var exp sql.NullString
	var rev int
	var cStr string
	err := scanner.Scan(&inv.ID, &inv.Code, &inv.PlanID, &inv.MaxUses, &inv.UsedCount, &inv.Note, &inv.CreatedBy, &exp, &rev, &cStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	inv.Revoked = rev != 0
	if exp.Valid && exp.String != "" {
		if t, err := time.Parse(time.RFC3339, exp.String); err == nil {
			inv.ExpiresAt = &t
		}
	}
	inv.CreatedAt, _ = time.Parse(time.RFC3339, cStr)
	return &inv, nil
}

// --- Password Resets ---

func (s *Store) CreatePasswordReset(ctx context.Context, tok *domain.PasswordResetToken) error {
	now := tok.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO password_resets (id, user_id, token_hash, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		tok.ID, tok.UserID, tok.TokenHash, tok.ExpiresAt.UTC().Format(time.RFC3339), now.UTC().Format(time.RFC3339))
	return err
}

func (s *Store) ConsumePasswordReset(ctx context.Context, tokenHash string, now time.Time) (*domain.PasswordResetToken, error) {
	nowStr := now.UTC().Format(time.RFC3339)
	var out *domain.PasswordResetToken
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE password_resets
			SET used_at = ?
			WHERE token_hash = ? AND (used_at IS NULL OR used_at = '') AND expires_at > ?`,
			nowStr, tokenHash, nowStr)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.ErrNotFound
		}
		var t domain.PasswordResetToken
		var eStr, uStr, cStr string
		if err := tx.QueryRowContext(ctx, `
			SELECT id, user_id, token_hash, expires_at, used_at, created_at
			FROM password_resets WHERE token_hash = ?`, tokenHash).Scan(
			&t.ID, &t.UserID, &t.TokenHash, &eStr, &uStr, &cStr); err != nil {
			return err
		}
		t.ExpiresAt, _ = time.Parse(time.RFC3339, eStr)
		if parsed, err := time.Parse(time.RFC3339, uStr); err == nil {
			t.UsedAt = &parsed
		}
		t.CreatedAt, _ = time.Parse(time.RFC3339, cStr)
		out = &t
		return nil
	})
	return out, err
}

func (s *Store) UpdateUserPassword(ctx context.Context, userID, newPasswordHash string) error {
	res, err := s.db.SQL.ExecContext(ctx, `
		UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`,
		newPasswordHash, time.Now().UTC().Format(time.RFC3339), userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) DeleteAllSessionsByUser(ctx context.Context, userID string) error {
	_, err := s.db.SQL.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	return err
}

// --- 2FA Recovery Codes ---

func (s *Store) ReplaceTOTPRecoveryCodes(ctx context.Context, userID string, codeHashes []string) error {
	nowStr := time.Now().UTC().Format(time.RFC3339)
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM totp_recovery_codes WHERE user_id = ?`, userID); err != nil {
			return err
		}
		for _, h := range codeHashes {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO totp_recovery_codes (id, user_id, code_hash, created_at)
				VALUES (?, ?, ?, ?)`, uuid.NewString(), userID, h, nowStr); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) CountTOTPRecoveryCodes(ctx context.Context, userID string) (int, error) {
	var cnt int
	err := s.db.SQL.QueryRowContext(ctx, `
		SELECT COUNT(1) FROM totp_recovery_codes
		WHERE user_id = ? AND (used_at IS NULL OR used_at = '')`, userID).Scan(&cnt)
	return cnt, err
}

func (s *Store) ConsumeTOTPRecoveryCode(ctx context.Context, userID, codeHash string) (bool, error) {
	res, err := s.db.SQL.ExecContext(ctx, `
		UPDATE totp_recovery_codes
		SET used_at = ?
		WHERE user_id = ? AND code_hash = ? AND (used_at IS NULL OR used_at = '')`,
		time.Now().UTC().Format(time.RFC3339), userID, codeHash)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// --- Remote Downloads ---

func (s *Store) CreateRemoteDownload(ctx context.Context, task *domain.RemoteDownloadTask) error {
	now := task.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	nowStr := now.UTC().Format(time.RFC3339)
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO remote_downloads (id, user_id, drive_id, parent_id, url, file_name, status, total_bytes, downloaded_bytes, file_id, error_message, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		task.ID, task.UserID, task.DriveID, task.ParentID, task.URL, task.FileName,
		task.Status, task.TotalBytes, task.DownloadedBytes, task.FileID, task.ErrorMessage, nowStr, nowStr)
	return err
}

func (s *Store) GetRemoteDownloadByID(ctx context.Context, id string) (*domain.RemoteDownloadTask, error) {
	row := s.db.SQL.QueryRowContext(ctx, `
		SELECT id, user_id, drive_id, parent_id, url, file_name, status, total_bytes, downloaded_bytes, file_id, error_message, created_at, updated_at
		FROM remote_downloads WHERE id = ?`, id)
	return scanRemoteDownload(row)
}

func (s *Store) ListRemoteDownloadsByUser(ctx context.Context, userID string, limit int) ([]domain.RemoteDownloadTask, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, user_id, drive_id, parent_id, url, file_name, status, total_bytes, downloaded_bytes, file_id, error_message, created_at, updated_at
		FROM remote_downloads WHERE user_id = ? ORDER BY created_at DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.RemoteDownloadTask, 0)
	for rows.Next() {
		item, err := scanRemoteDownload(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (s *Store) CountActiveRemoteDownloadsByUser(ctx context.Context, userID string) (int, error) {
	var cnt int
	err := s.db.SQL.QueryRowContext(ctx, `
		SELECT COUNT(1) FROM remote_downloads
		WHERE user_id = ? AND status IN ('queued', 'downloading')`, userID).Scan(&cnt)
	return cnt, err
}

func (s *Store) UpdateRemoteDownloadProgress(ctx context.Context, id, status string, downloadedBytes, totalBytes int64, fileName, fileID, errMsg string) error {
	_, err := s.db.SQL.ExecContext(ctx, `
		UPDATE remote_downloads
		SET status = ?, downloaded_bytes = ?, total_bytes = ?,
		    file_name = CASE WHEN ? <> '' THEN ? ELSE file_name END,
		    file_id = CASE WHEN ? <> '' THEN ? ELSE file_id END,
		    error_message = ?, updated_at = ?
		WHERE id = ?`,
		status, downloadedBytes, totalBytes,
		fileName, fileName, fileID, fileID,
		errMsg, time.Now().UTC().Format(time.RFC3339), id)
	return err
}

func (s *Store) DeleteRemoteDownload(ctx context.Context, id, userID string) error {
	res, err := s.db.SQL.ExecContext(ctx, `DELETE FROM remote_downloads WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func scanRemoteDownload(scanner interface{ Scan(dest ...any) error }) (*domain.RemoteDownloadTask, error) {
	var t domain.RemoteDownloadTask
	var cStr, uStr string
	err := scanner.Scan(&t.ID, &t.UserID, &t.DriveID, &t.ParentID, &t.URL, &t.FileName,
		&t.Status, &t.TotalBytes, &t.DownloadedBytes, &t.FileID, &t.ErrorMessage, &cStr, &uStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.CreatedAt, _ = time.Parse(time.RFC3339, cStr)
	t.UpdatedAt, _ = time.Parse(time.RFC3339, uStr)
	return &t, nil
}

// --- Instant Upload / Deduplication ---

// FindExistingObjectBySHA256OnNode 在同一儲存節點且同一使用者名下尋找完全相符（SHA-256 與大小一致）的現有實體物件，
// 嚴格隔離不同使用者，避免跨帳號雜湊探測或未授權取得他人檔案。
func (s *Store) FindExistingObjectBySHA256OnNode(ctx context.Context, nodeID, ownerUserID, sha256 string, sizeBytes int64) (string, bool, error) {
	sha := strings.ToLower(strings.TrimSpace(sha256))
	if nodeID == "" || strings.TrimSpace(ownerUserID) == "" || len(sha) != 64 || sizeBytes < 0 {
		return "", false, nil
	}
	var objectID string
	err := s.db.SQL.QueryRowContext(ctx, `
		SELECT f.object_id
		FROM files f
		JOIN drives d ON d.id = f.drive_id
		WHERE d.node_id = ?
		  AND d.owner_user_id = ?
		  AND f.is_dir = 0
		  AND f.is_trashed = 0
		  AND f.object_id <> ''
		  AND LOWER(f.sha256) = ?
		  AND f.size_bytes = ?
		LIMIT 1`, nodeID, ownerUserID, sha, sizeBytes).Scan(&objectID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return objectID, true, nil
}

// --- Per-Plan Trash Retention ---

// ListExpiredTrashByPlan 依據每位硬碟擁有者所屬方案的 trash_retention_days 篩選出已過期的垃圾桶項目。
func (s *Store) ListExpiredTrashByPlan(ctx context.Context, now time.Time, fallbackDays int) ([]domain.FileNode, error) {
	if fallbackDays <= 0 {
		fallbackDays = 30
	}
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT f.id, f.drive_id, f.parent_id, f.name, f.is_dir, f.mime_type, f.size_bytes,
		       f.object_id, f.sha256, f.is_starred, f.is_trashed, f.trashed_at, f.created_by, f.created_at, f.updated_at,
		       COALESCE(p.trash_retention_days, ?) AS retention_days
		FROM files f
		JOIN drives d ON d.id = f.drive_id
		LEFT JOIN users u ON u.id = d.owner_user_id
		LEFT JOIN plans p ON p.id = u.plan_id
		WHERE f.is_trashed = 1 AND f.trashed_at IS NOT NULL AND f.trashed_at <> ''`, fallbackDays)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.FileNode, 0)
	for rows.Next() {
		var f domain.FileNode
		var isDir, isStarred, isTrashed, retentionDays int
		var trashedAt sql.NullString
		var cStr, uStr string
		if err := rows.Scan(&f.ID, &f.DriveID, &f.ParentID, &f.Name, &isDir, &f.MimeType, &f.SizeBytes,
			&f.ObjectID, &f.SHA256, &isStarred, &isTrashed, &trashedAt, &f.CreatedBy, &cStr, &uStr, &retentionDays); err != nil {
			return nil, err
		}
		if retentionDays <= 0 {
			retentionDays = fallbackDays
		}
		if !trashedAt.Valid || trashedAt.String == "" {
			continue
		}
		ts, err := time.Parse(time.RFC3339, trashedAt.String)
		if err != nil {
			continue
		}
		if now.UTC().Sub(ts) >= time.Duration(retentionDays)*24*time.Hour {
			f.IsDir = isDir != 0
			f.IsStarred = isStarred != 0
			f.IsTrashed = isTrashed != 0
			f.TrashedAt = &ts
			f.CreatedAt, _ = time.Parse(time.RFC3339, cStr)
			f.UpdatedAt, _ = time.Parse(time.RFC3339, uStr)
			out = append(out, f)
		}
	}
	return out, rows.Err()
}
