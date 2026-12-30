package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/database"
)

// Store 為 domain.Store 的 SQLite 實作。
type Store struct {
	db *database.DB
}

var panelMigrations = []database.Migration{
	{
		Version: 1,
		Name:    "init_panel_core_schema",
		SQL: `
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS plans (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	storage_limit_gb INTEGER NOT NULL,
	max_file_size_gb INTEGER NOT NULL,
	max_upload_mbps INTEGER NOT NULL,
	max_download_mbps INTEGER NOT NULL,
	max_concurrency INTEGER NOT NULL,
	trash_retention_days INTEGER NOT NULL,
	version_retention INTEGER NOT NULL,
	allow_public_share INTEGER NOT NULL DEFAULT 0,
	allow_shared_drive INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	username TEXT NOT NULL UNIQUE,
	email TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	role TEXT NOT NULL,
	plan_id TEXT NOT NULL,
	storage_limit_gb INTEGER NOT NULL,
	storage_used_bytes INTEGER NOT NULL DEFAULT 0,
	is_active INTEGER NOT NULL DEFAULT 1,
	last_login_at TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	csrf_token TEXT NOT NULL,
	ip_address TEXT NOT NULL,
	user_agent TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL,
	FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id);

CREATE TABLE IF NOT EXISTS nodes (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	region TEXT NOT NULL,
	is_local INTEGER NOT NULL DEFAULT 0,
	public_url TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	allow_new_drives INTEGER NOT NULL DEFAULT 1,
	maintenance_mode INTEGER NOT NULL DEFAULT 0,
	storage_limit_bytes INTEGER NOT NULL,
	storage_used_bytes INTEGER NOT NULL DEFAULT 0,
	storage_allocated_bytes INTEGER NOT NULL DEFAULT 0,
	version TEXT NOT NULL DEFAULT '',
	enrollment_token_hash TEXT NOT NULL DEFAULT '',
	node_secret_hash TEXT NOT NULL DEFAULT '',
	last_heartbeat_at TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS drives (
	id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL,
	node_id TEXT NOT NULL,
	name TEXT NOT NULL,
	is_shared INTEGER NOT NULL DEFAULT 0,
	quota_bytes INTEGER NOT NULL,
	used_bytes INTEGER NOT NULL DEFAULT 0,
	reserved_bytes INTEGER NOT NULL DEFAULT 0,
	trash_bytes INTEGER NOT NULL DEFAULT 0,
	version_bytes INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	FOREIGN KEY (owner_user_id) REFERENCES users(id) ON DELETE CASCADE,
	FOREIGN KEY (node_id) REFERENCES nodes(id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS idx_drives_owner ON drives(owner_user_id);
CREATE INDEX IF NOT EXISTS idx_drives_node ON drives(node_id);

CREATE TABLE IF NOT EXISTS audit_logs (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL DEFAULT '',
	username TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	target_type TEXT NOT NULL,
	target_id TEXT NOT NULL DEFAULT '',
	ip_address TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_audit_logs_created ON audit_logs(created_at DESC);
`,
	},
}

// Open 開啟並遷移 Panel SQLite 資料庫。
func Open(ctx context.Context, dbPath string, busyTimeoutMS int) (*Store, error) {
	conn, err := database.OpenSQLite(dbPath, busyTimeoutMS)
	if err != nil {
		return nil, err
	}
	if err := conn.Migrate(ctx, panelMigrations); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("遷移 Panel 資料庫失敗: %w", err)
	}
	s := &Store{db: conn}
	if _, err := conn.SQL.ExecContext(ctx, "UPDATE protection_runs SET state='interrupted',finished=0 WHERE state='running'"); err != nil {
		conn.Close()
		return nil, err
	}
	if err := s.EnsureDefaultPlans(ctx); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("初始化預設儲存方案失敗: %w", err)
	}
	// 啟動時自動校準所有硬碟容量統計，確保任何歷史異常或中斷造成的偏差都能自動歸正
	if err := s.ReconcileAllDriveUsage(ctx); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("校準硬碟容量統計失敗: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var count int
	err := s.db.SQL.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&count)
	return count, err
}

func (s *Store) CreateUser(ctx context.Context, u *domain.User) error {
	return s.Provision(ctx, u, nil)
}
func (s *Store) Provision(ctx context.Context, u *domain.User, d *domain.Drive) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
  INSERT INTO users (id, username, email, password_hash, role, plan_id, storage_limit_gb, storage_used_bytes, is_active, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			u.ID, u.Username, strings.ToLower(u.Email), u.PasswordHash, string(u.Role), u.PlanID,
			u.StorageLimitGB, u.StorageUsedByte, boolToInt(u.IsActive),
			u.CreatedAt.UTC().Format(time.RFC3339), u.UpdatedAt.UTC().Format(time.RFC3339))
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return domain.ErrConflict
			}
			return err
		}
		if d != nil {
			return insertDrive(ctx, tx, d)
		}
		return nil
	})
}

func (s *Store) GetUserByID(ctx context.Context, id string) (*domain.User, error) {
	row := s.db.SQL.QueryRowContext(ctx, `
		SELECT u.id, u.username, u.email, u.password_hash, u.role, u.plan_id, u.storage_limit_gb,
		       COALESCE((SELECT SUM(d.used_bytes + d.trash_bytes + d.version_bytes) FROM drives d WHERE d.owner_user_id = u.id), 0),
		       u.is_active, u.last_login_at, u.created_at, u.updated_at
		FROM users u WHERE u.id = ?`, id)
	return scanUser(row)
}

func (s *Store) GetUserByUsernameOrEmail(ctx context.Context, identifier string) (*domain.User, error) {
	id := strings.TrimSpace(identifier)
	row := s.db.SQL.QueryRowContext(ctx, `
		SELECT u.id, u.username, u.email, u.password_hash, u.role, u.plan_id, u.storage_limit_gb,
		       COALESCE((SELECT SUM(d.used_bytes + d.trash_bytes + d.version_bytes) FROM drives d WHERE d.owner_user_id = u.id), 0),
		       u.is_active, u.last_login_at, u.created_at, u.updated_at
		FROM users u WHERE lower(u.username) = lower(?) OR lower(u.email) = lower(?)`, id, id)
	return scanUser(row)
}

func (s *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT u.id, u.username, u.email, u.password_hash, u.role, u.plan_id, u.storage_limit_gb,
		       COALESCE((SELECT SUM(d.used_bytes + d.trash_bytes + d.version_bytes) FROM drives d WHERE d.owner_user_id = u.id), 0),
		       u.is_active, u.last_login_at, u.created_at, u.updated_at
		FROM users u ORDER BY u.created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	users := make([]domain.User, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, *u)
	}
	return users, rows.Err()
}

func (s *Store) UpdateUser(ctx context.Context, u *domain.User) error {
	res, err := s.db.SQL.ExecContext(ctx, `
		UPDATE users
		SET role = ?, plan_id = ?, storage_limit_gb = ?, is_active = ?, updated_at = ?
		WHERE id = ?`,
		string(u.Role), u.PlanID, u.StorageLimitGB, boolToInt(u.IsActive),
		time.Now().UTC().Format(time.RFC3339), u.ID)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) TouchUserLogin(ctx context.Context, userID string, at time.Time) error {
	_, err := s.db.SQL.ExecContext(ctx, `UPDATE users SET last_login_at = ?, updated_at = ? WHERE id = ?`,
		at.UTC().Format(time.RFC3339), at.UTC().Format(time.RFC3339), userID)
	return err
}

func (s *Store) CreateSession(ctx context.Context, sess *domain.Session) error {
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO sessions (id, user_id, token_hash, csrf_token, ip_address, user_agent, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		sess.ID, sess.UserID, sess.TokenHash, sess.CSRFToken, sess.IPAddress, sess.UserAgent,
		sess.ExpiresAt.UTC().Format(time.RFC3339), sess.CreatedAt.UTC().Format(time.RFC3339))
	return err
}

func (s *Store) GetSessionByTokenHash(ctx context.Context, tokenHash string) (*domain.Session, error) {
	var sess domain.Session
	var expStr, createdStr string
	err := s.db.SQL.QueryRowContext(ctx, `
		SELECT id, user_id, token_hash, csrf_token, ip_address, user_agent, expires_at, created_at
		FROM sessions WHERE token_hash = ?`, tokenHash).Scan(
		&sess.ID, &sess.UserID, &sess.TokenHash, &sess.CSRFToken,
		&sess.IPAddress, &sess.UserAgent, &expStr, &createdStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sess.ExpiresAt, _ = time.Parse(time.RFC3339, expStr)
	sess.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
	return &sess, nil
}

func (s *Store) DeleteSessionByTokenHash(ctx context.Context, tokenHash string) error {
	_, err := s.db.SQL.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) DeleteExpiredSessions(ctx context.Context, now time.Time) error {
	_, err := s.db.SQL.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, now.UTC().Format(time.RFC3339))
	return err
}

func (s *Store) EnsureDefaultPlans(ctx context.Context) error {
	now := time.Now().UTC().Format(time.RFC3339)
	defaults := []domain.Plan{
		{ID: "plan-free", Name: "Free", StorageLimitGB: 5, MaxFileSizeGB: 2, MaxUploadMBps: 5, MaxDownloadMBps: 10, MaxConcurrency: 2, TrashRetentionDays: 7, VersionRetention: 1, AllowPublicShare: false, AllowSharedDrive: false},
		{ID: "plan-basic", Name: "Basic", StorageLimitGB: 100, MaxFileSizeGB: 50, MaxUploadMBps: 20, MaxDownloadMBps: 40, MaxConcurrency: 4, TrashRetentionDays: 14, VersionRetention: 5, AllowPublicShare: true, AllowSharedDrive: true},
		{ID: "plan-pro", Name: "Pro", StorageLimitGB: 1024, MaxFileSizeGB: 500, MaxUploadMBps: 100, MaxDownloadMBps: 100, MaxConcurrency: 8, TrashRetentionDays: 30, VersionRetention: 20, AllowPublicShare: true, AllowSharedDrive: true},
		{ID: "plan-admin", Name: "Admin", StorageLimitGB: 10240, MaxFileSizeGB: 0, MaxUploadMBps: 0, MaxDownloadMBps: 0, MaxConcurrency: 16, TrashRetentionDays: 30, VersionRetention: 50, AllowPublicShare: true, AllowSharedDrive: true},
	}

	for _, p := range defaults {
		_, err := s.db.SQL.ExecContext(ctx, `
			INSERT OR IGNORE INTO plans (id, name, storage_limit_gb, max_file_size_gb, max_upload_mbps, max_download_mbps, max_concurrency, trash_retention_days, version_retention, allow_public_share, allow_shared_drive, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.ID, p.Name, p.StorageLimitGB, p.MaxFileSizeGB, p.MaxUploadMBps, p.MaxDownloadMBps,
			p.MaxConcurrency, p.TrashRetentionDays, p.VersionRetention,
			boolToInt(p.AllowPublicShare), boolToInt(p.AllowSharedDrive), now)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ListPlans(ctx context.Context) ([]domain.Plan, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, name, storage_limit_gb, max_file_size_gb, max_upload_mbps, max_download_mbps, max_concurrency, trash_retention_days, version_retention, allow_public_share, allow_shared_drive, policy, created_at
		FROM plans ORDER BY storage_limit_gb ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	plans := make([]domain.Plan, 0)
	for rows.Next() {
		var p domain.Plan
		var raw string
		var pub, shared int
		var createdStr string
		if err := rows.Scan(&p.ID, &p.Name, &p.StorageLimitGB, &p.MaxFileSizeGB, &p.MaxUploadMBps, &p.MaxDownloadMBps,
			&p.MaxConcurrency, &p.TrashRetentionDays, &p.VersionRetention, &pub, &shared, &raw, &createdStr); err != nil {
			return nil, err
		}
		p.AllowPublicShare = pub == 1
		if err := json.Unmarshal([]byte(raw), &p.Policy); err != nil {
			return nil, err
		}
		p.AllowSharedDrive = shared == 1
		p.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
		plans = append(plans, p)
	}
	return plans, rows.Err()
}

func (s *Store) GetPlanByID(ctx context.Context, id string) (*domain.Plan, error) {
	var p domain.Plan
	var raw string
	var pub, shared int
	var createdStr string
	err := s.db.SQL.QueryRowContext(ctx, `
		SELECT id, name, storage_limit_gb, max_file_size_gb, max_upload_mbps, max_download_mbps, max_concurrency, trash_retention_days, version_retention, allow_public_share, allow_shared_drive, policy, created_at
		FROM plans WHERE id = ?`, id).Scan(
		&p.ID, &p.Name, &p.StorageLimitGB, &p.MaxFileSizeGB, &p.MaxUploadMBps, &p.MaxDownloadMBps,
		&p.MaxConcurrency, &p.TrashRetentionDays, &p.VersionRetention, &pub, &shared, &raw, &createdStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.AllowPublicShare = pub == 1
	if err := json.Unmarshal([]byte(raw), &p.Policy); err != nil {
		return nil, err
	}
	p.AllowSharedDrive = shared == 1
	p.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
	return &p, nil
}

func (s *Store) CreateNode(ctx context.Context, n *domain.Node) error {
	var hb, enrollExp sql.NullString
	if n.LastHeartbeatAt != nil {
		hb = sql.NullString{String: n.LastHeartbeatAt.UTC().Format(time.RFC3339), Valid: true}
	}
	if n.EnrollmentExpiresAt != nil {
		enrollExp = sql.NullString{String: n.EnrollmentExpiresAt.UTC().Format(time.RFC3339), Valid: true}
	}
	transferMode := n.TransferMode
	if transferMode == "" {
		transferMode = "inherit"
	}
	cfgVer := n.ConfigVersion
	if cfgVer <= 0 {
		cfgVer = 1
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO nodes (id, name, region, is_local, public_url, transfer_mode, status, allow_new_drives, maintenance_mode, storage_limit_bytes, storage_reserved_bytes, storage_used_bytes, storage_allocated_bytes, config_version, version, enrollment_token_hash, enrollment_expires_at, node_secret_hash, last_heartbeat_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.ID, n.Name, n.Region, boolToInt(n.IsLocal), n.PublicURL, transferMode, string(n.Status),
		boolToInt(n.AllowNewDrives), boolToInt(n.MaintenanceMode),
		n.StorageLimitBytes, n.StorageReservedBytes, n.StorageUsedBytes, n.StorageAllocBytes, cfgVer, n.Version,
		n.EnrollmentTokenHash, enrollExp, n.NodeSecretHash, hb,
		n.CreatedAt.UTC().Format(time.RFC3339), n.UpdatedAt.UTC().Format(time.RFC3339))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return domain.ErrConflict
		}
		return err
	}
	return nil
}

const nodeSelectColumns = `id, name, region, is_local, public_url, transfer_mode, status, allow_new_drives, maintenance_mode, storage_limit_bytes, storage_reserved_bytes, storage_used_bytes, storage_allocated_bytes, config_version, version, enrollment_token_hash, enrollment_expires_at, node_secret_hash, last_heartbeat_at, created_at, updated_at`

func (s *Store) GetNodeByID(ctx context.Context, id string) (*domain.Node, error) {
	row := s.db.SQL.QueryRowContext(ctx, `SELECT `+nodeSelectColumns+` FROM nodes WHERE id = ?`, id)
	return scanNode(row)
}

func (s *Store) GetNodeByEnrollmentHash(ctx context.Context, tokenHash string) (*domain.Node, error) {
	row := s.db.SQL.QueryRowContext(ctx, `SELECT `+nodeSelectColumns+` FROM nodes WHERE enrollment_token_hash = ? AND enrollment_token_hash != ''`, tokenHash)
	return scanNode(row)
}

func (s *Store) GetLocalNode(ctx context.Context) (*domain.Node, error) {
	row := s.db.SQL.QueryRowContext(ctx, `SELECT `+nodeSelectColumns+` FROM nodes WHERE is_local = 1 LIMIT 1`)
	return scanNode(row)
}

func (s *Store) ListNodes(ctx context.Context) ([]domain.Node, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `SELECT `+nodeSelectColumns+` FROM nodes ORDER BY is_local DESC, created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	nodes := make([]domain.Node, 0)
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, *n)
	}
	return nodes, rows.Err()
}

func (s *Store) UpdateNode(ctx context.Context, n *domain.Node) error {
	transferMode := n.TransferMode
	if transferMode == "" {
		transferMode = "inherit"
	}
	cfgVer := n.ConfigVersion
	if cfgVer <= 0 {
		cfgVer = 1
	}
	res, err := s.db.SQL.ExecContext(ctx, `
		UPDATE nodes
		SET name = ?, region = ?, public_url = ?, transfer_mode = ?, status = ?, allow_new_drives = ?, maintenance_mode = ?, storage_limit_bytes = ?, storage_reserved_bytes = ?, config_version = ?, updated_at = ?
		WHERE id = ?`,
		n.Name, n.Region, n.PublicURL, transferMode, string(n.Status),
		boolToInt(n.AllowNewDrives), boolToInt(n.MaintenanceMode),
		n.StorageLimitBytes, n.StorageReservedBytes, cfgVer, time.Now().UTC().Format(time.RFC3339), n.ID)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) UpdateNodeHeartbeat(ctx context.Context, nodeID string, status domain.NodeStatus, version string, usedBytes int64, at time.Time) error {
	now := at.UTC().Format(time.RFC3339)
	_, err := s.db.SQL.ExecContext(ctx, `
		UPDATE nodes
		SET status = CASE WHEN maintenance_mode = 1 THEN 'maintenance' WHEN status = 'disabled' THEN 'disabled' ELSE ? END,
		    version = CASE WHEN ? != '' THEN ? ELSE version END,
		    storage_used_bytes = CASE WHEN ? >= 0 THEN ? ELSE storage_used_bytes END,
		    last_heartbeat_at = ?,
		    updated_at = ?
		WHERE id = ?`,
		string(status), version, version, usedBytes, usedBytes, now, now, nodeID)
	return err
}

func (s *Store) CompleteNodeEnrollment(ctx context.Context, nodeID string, secretHash string, publicURL string, version string, at time.Time) error {
	now := at.UTC().Format(time.RFC3339)
	// Panel 為單一真相來源：僅在 Panel 尚未設定 public_url 時，才補上 Node 回報的 public_url。
	_, err := s.db.SQL.ExecContext(ctx, `
		UPDATE nodes
		SET node_secret_hash = ?,
		    enrollment_token_hash = '',
		    enrollment_expires_at = NULL,
		    public_url = CASE WHEN public_url = '' AND ? != '' THEN ? ELSE public_url END,
		    version = ?,
		    status = 'online',
		    last_heartbeat_at = ?,
		    updated_at = ?
		WHERE id = ?`,
		secretHash, publicURL, publicURL, version, now, now, nodeID)
	return err
}

// DeleteNode 安全刪除外部節點：
// 禁止刪除內建節點，並攔截仍有硬碟、活躍上傳或備援配對關聯的節點，避免產生孤兒資料或違反外鍵約束。
func (s *Store) DeleteNode(ctx context.Context, id string) error {
	tx, err := s.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var isLocal int
	if err := tx.QueryRowContext(ctx, `SELECT is_local FROM nodes WHERE id = ?`, id).Scan(&isLocal); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		return err
	}
	if isLocal != 0 {
		return fmt.Errorf("%w: 無法刪除內建本機節點", domain.ErrForbidden)
	}

	var driveCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM drives WHERE node_id = ?`, id).Scan(&driveCount); err != nil {
		return err
	}
	if driveCount > 0 {
		return fmt.Errorf("%w: 此節點仍有 %d 個硬碟，請先遷移（排空）或刪除硬碟後再刪除節點", domain.ErrConflict, driveCount)
	}

	var activeUploads int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM uploads WHERE node_id = ? AND status IN ('uploading', 'verifying')`, id).Scan(&activeUploads); err == nil && activeUploads > 0 {
		return fmt.Errorf("%w: 此節點尚有 %d 個進行中的上傳任務，請待完成或取消後再刪除", domain.ErrConflict, activeUploads)
	}

	var pairCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM protection_pairs WHERE source = ? OR target = ?`, id, id).Scan(&pairCount); err == nil && pairCount > 0 {
		return fmt.Errorf("%w: 此節點已綁定於節點備援配對中，請先解除備援配對後再刪除", domain.ErrConflict)
	}

	// 清理已結束或不再使用的歷史輔助紀錄（若特定擴充表尚未建立則略過）
	for _, stmt := range []struct {
		query string
		args  []any
	}{
		{`DELETE FROM quota_reservations WHERE node_id = ?`, []any{id}},
		{`DELETE FROM uploads WHERE node_id = ?`, []any{id}},
		{`DELETE FROM integrity_runs WHERE node_id = ?`, []any{id}},
		{`DELETE FROM object_replicas WHERE source_node_id = ? OR target_node_id = ?`, []any{id, id}},
	} {
		if _, execErr := tx.ExecContext(ctx, stmt.query, stmt.args...); execErr != nil && !strings.Contains(execErr.Error(), "no such table") {
			return execErr
		}
	}

	res, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return domain.ErrNotFound
	}
	return tx.Commit()
}

func (s *Store) CreateDrive(ctx context.Context, d *domain.Drive) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error { return insertDrive(ctx, tx, d) })
}
func insertDrive(ctx context.Context, tx *sql.Tx, d *domain.Drive) error {
	_, err := tx.ExecContext(ctx, `
			INSERT INTO drives (id, owner_user_id, node_id, name, is_shared, quota_bytes, used_bytes, reserved_bytes, trash_bytes, version_bytes, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.OwnerUserID, d.NodeID, d.Name, boolToInt(d.IsShared),
		d.QuotaBytes, d.UsedBytes, d.ReservedBytes, d.TrashBytes, d.VersionBytes,
		d.CreatedAt.UTC().Format(time.RFC3339), d.UpdatedAt.UTC().Format(time.RFC3339))
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
			UPDATE nodes SET storage_allocated_bytes = storage_allocated_bytes + ?, updated_at = ? WHERE id = ?`,
		d.QuotaBytes, time.Now().UTC().Format(time.RFC3339), d.NodeID)
	return err
}

func (s *Store) ListDrivesByUser(ctx context.Context, userID string) ([]domain.Drive, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT d.id, d.owner_user_id, COALESCE(u.username, ''), d.node_id, COALESCE(n.name, ''), d.name, d.is_shared,
		       (SELECT COUNT(*) FROM drive_members dm WHERE dm.drive_id = d.id AND dm.user_id != d.owner_user_id) AS member_count,
		       d.quota_bytes, d.used_bytes, d.reserved_bytes, d.trash_bytes, d.version_bytes, d.created_at, d.updated_at
		FROM drives d
		LEFT JOIN users u ON u.id = d.owner_user_id
		LEFT JOIN nodes n ON n.id = d.node_id
		WHERE d.owner_user_id = ?
		ORDER BY d.created_at ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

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
		d.AccessRole = "owner"
		d.CanDownload = true
		d.CanDelete = true
		d.CanShare = true
		d.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
		d.UpdatedAt, _ = time.Parse(time.RFC3339, updatedStr)
		drives = append(drives, d)
	}
	return drives, rows.Err()
}

func (s *Store) CreateAuditLog(ctx context.Context, l *domain.AuditLog) error {
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO audit_logs (id, user_id, username, action, target_type, target_id, ip_address, detail, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.UserID, l.Username, l.Action, l.TargetType, l.TargetID, l.IPAddress, l.Detail,
		l.CreatedAt.UTC().Format(time.RFC3339))
	return err
}

func (s *Store) ListAuditLogs(ctx context.Context, limit int) ([]domain.AuditLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, user_id, username, action, target_type, target_id, ip_address, detail, created_at
		FROM audit_logs ORDER BY created_at DESC LIMIT ?`, limit)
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

func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error) {
	var val string
	err := s.db.SQL.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

func (s *Store) SetSetting(ctx context.Context, key string, value string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, now)
	return err
}

type scanner interface {
	Scan(dest ...any) error
}

func scanUser(row scanner) (*domain.User, error) {
	var u domain.User
	var roleStr string
	var active int
	var lastLogin sql.NullString
	var createdStr, updatedStr string

	err := row.Scan(&u.ID, &u.Username, &u.Email, &u.PasswordHash, &roleStr, &u.PlanID,
		&u.StorageLimitGB, &u.StorageUsedByte, &active, &lastLogin, &createdStr, &updatedStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.Role = domain.Role(roleStr)
	u.IsActive = active == 1
	if lastLogin.Valid && lastLogin.String != "" {
		if t, err := time.Parse(time.RFC3339, lastLogin.String); err == nil {
			u.LastLoginAt = &t
		}
	}
	u.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
	u.UpdatedAt, _ = time.Parse(time.RFC3339, updatedStr)
	return &u, nil
}

func scanNode(row scanner) (*domain.Node, error) {
	var n domain.Node
	var isLocal, allowNew, maint int
	var statusStr string
	var enrollExp, lastHB sql.NullString
	var createdStr, updatedStr string

	err := row.Scan(&n.ID, &n.Name, &n.Region, &isLocal, &n.PublicURL, &n.TransferMode, &statusStr,
		&allowNew, &maint, &n.StorageLimitBytes, &n.StorageReservedBytes, &n.StorageUsedBytes, &n.StorageAllocBytes,
		&n.ConfigVersion, &n.Version, &n.EnrollmentTokenHash, &enrollExp, &n.NodeSecretHash, &lastHB, &createdStr, &updatedStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if n.TransferMode == "" {
		n.TransferMode = "inherit"
	}
	if n.ConfigVersion <= 0 {
		n.ConfigVersion = 1
	}
	n.IsLocal = isLocal == 1
	n.AllowNewDrives = allowNew == 1
	n.MaintenanceMode = maint == 1
	n.Status = domain.NodeStatus(statusStr)
	if enrollExp.Valid && enrollExp.String != "" {
		if t, err := time.Parse(time.RFC3339, enrollExp.String); err == nil {
			n.EnrollmentExpiresAt = &t
		}
	}
	if lastHB.Valid && lastHB.String != "" {
		if t, err := time.Parse(time.RFC3339, lastHB.String); err == nil {
			n.LastHeartbeatAt = &t
		}
	}
	uTime, _ := time.Parse(time.RFC3339, updatedStr)
	cTime, _ := time.Parse(time.RFC3339, createdStr)
	n.CreatedAt = cTime
	n.UpdatedAt = uTime
	return &n, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Store) SaveBranding(ctx context.Context, name, value string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.SQL.ExecContext(ctx, `INSERT INTO settings (key,value,updated_at)
 VALUES ('site_name',?,?), ('branding',?,?)
 ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, name, now, value, now)
	return err
}

func policyJSON(p domain.Policy) string { b, _ := json.Marshal(p); return string(b) }
