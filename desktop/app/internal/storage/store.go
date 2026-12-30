package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/mycloud/mycloud/desktop/app/internal/config"
	_ "modernc.org/sqlite"
)

// AccountRecord 記錄已連線的 MyCloud 伺服器帳號（不含明文金鑰，金鑰存於系統 Credential Manager）。
type AccountRecord struct {
	ID         string    `json:"id"`
	Label      string    `json:"label"`
	ServerURL  string    `json:"server_url"`
	Username   string    `json:"username"`
	Email      string    `json:"email"`
	Role       string    `json:"role"`
	KeyPrefix  string    `json:"key_prefix"`
	IsActive   bool      `json:"is_active"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// SyncPairRecord 記錄單一「本機資料夾 ↔ 雲端硬碟」雙向同步配對設定與最後狀態。
type SyncPairRecord struct {
	ID             string     `json:"id"`
	AccountID      string     `json:"account_id"`
	DriveID        string     `json:"drive_id"`
	DriveName      string     `json:"drive_name"`
	LocalDir       string     `json:"local_dir"`
	ConflictPolicy string     `json:"conflict_policy"` // keep-both | local-wins | remote-wins
	WatchMode      bool       `json:"watch_mode"`
	Enabled        bool       `json:"enabled"`
	Status         string     `json:"status"` // idle | syncing | paused | error | conflict
	LastError      string     `json:"last_error"`
	LastUploaded   int        `json:"last_uploaded"`
	LastDownloaded int        `json:"last_downloaded"`
	LastConflicts  int        `json:"last_conflicts"`
	LastSyncAt     *time.Time `json:"last_sync_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// SyncActivityRecord 記錄同步執行歷史與衝突摘要，供離線檢視與稽核。
type SyncActivityRecord struct {
	ID         string    `json:"id"`
	PairID     string    `json:"pair_id"`
	PairName   string    `json:"pair_name"`
	Level      string    `json:"level"` // info | warning | error
	Message    string    `json:"message"`
	Uploaded   int       `json:"uploaded"`
	Downloaded int       `json:"downloaded"`
	Conflicts  int       `json:"conflicts"`
	CreatedAt  time.Time `json:"created_at"`
}

// TransferRecord 記錄原生上傳／下載傳輸任務與斷點狀態。
type TransferRecord struct {
	ID           string    `json:"id"`
	AccountID    string    `json:"account_id"`
	Direction    string    `json:"direction"` // upload | download
	DriveID      string    `json:"drive_id"`
	ParentID     string    `json:"parent_id"`
	FileID       string    `json:"file_id"`
	FileName     string    `json:"file_name"`
	LocalPath    string    `json:"local_path"`
	TotalBytes   int64     `json:"total_bytes"`
	DoneBytes    int64     `json:"done_bytes"`
	SpeedBps     int64     `json:"speed_bps"`
	Status       string    `json:"status"` // queued | running | paused | completed | failed | cancelled
	InstantHit   bool      `json:"instant_hit"`
	ErrorMessage string    `json:"error_message"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Store 封裝本地 SQLite 資料庫操作。
type Store struct {
	db *sql.DB
}

// Open 開啟或建立本地 SQLite 資料庫並套用資料表遷移。
func Open(dbPath string) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close 關閉資料庫連線。
func (s *Store) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS kv_settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS accounts (
	id TEXT PRIMARY KEY,
	label TEXT NOT NULL,
	server_url TEXT NOT NULL,
	username TEXT NOT NULL,
	email TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL DEFAULT 'user',
	key_prefix TEXT NOT NULL DEFAULT '',
	is_active INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS sync_pairs (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL,
	drive_id TEXT NOT NULL,
	drive_name TEXT NOT NULL,
	local_dir TEXT NOT NULL,
	conflict_policy TEXT NOT NULL DEFAULT 'keep-both',
	watch_mode INTEGER NOT NULL DEFAULT 1,
	enabled INTEGER NOT NULL DEFAULT 1,
	status TEXT NOT NULL DEFAULT 'idle',
	last_error TEXT NOT NULL DEFAULT '',
	last_uploaded INTEGER NOT NULL DEFAULT 0,
	last_downloaded INTEGER NOT NULL DEFAULT 0,
	last_conflicts INTEGER NOT NULL DEFAULT 0,
	last_sync_at DATETIME,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	FOREIGN KEY(account_id) REFERENCES accounts(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS sync_activities (
	id TEXT PRIMARY KEY,
	pair_id TEXT NOT NULL,
	pair_name TEXT NOT NULL,
	level TEXT NOT NULL,
	message TEXT NOT NULL,
	uploaded INTEGER NOT NULL DEFAULT 0,
	downloaded INTEGER NOT NULL DEFAULT 0,
	conflicts INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS transfers (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL,
	direction TEXT NOT NULL,
	drive_id TEXT NOT NULL,
	parent_id TEXT NOT NULL DEFAULT '',
	file_id TEXT NOT NULL DEFAULT '',
	file_name TEXT NOT NULL,
	local_path TEXT NOT NULL,
	total_bytes INTEGER NOT NULL DEFAULT 0,
	done_bytes INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL,
	instant_hit INTEGER NOT NULL DEFAULT 0,
	error_message TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);
`
	_, err := s.db.Exec(schema)
	return err
}

// GetSettings 讀取應用程式偏好設定，不存在時自動補齊預設值。
func (s *Store) GetSettings(defaultDownloadDir string) (config.AppSettings, error) {
	def := config.DefaultSettings(defaultDownloadDir)
	var raw string
	err := s.db.QueryRow(`SELECT value FROM kv_settings WHERE key = 'app_settings'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	if uErr := json.Unmarshal([]byte(raw), &def); uErr != nil {
		return config.DefaultSettings(defaultDownloadDir), nil
	}
	if def.DownloadDir == "" {
		def.DownloadDir = defaultDownloadDir
	}
	if def.MaxConcurrentUploads <= 0 {
		def.MaxConcurrentUploads = config.DefaultMaxConcurrentUploads
	}
	if def.MaxConcurrentDownloads <= 0 {
		def.MaxConcurrentDownloads = config.DefaultMaxConcurrentDownloads
	}
	return def, nil
}

// SaveSettings 儲存應用程式偏好設定。
func (s *Store) SaveSettings(settings config.AppSettings) error {
	b, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
INSERT INTO kv_settings(key, value, updated_at) VALUES('app_settings', ?, ?)
ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at
`, string(b), time.Now().UTC())
	return err
}

// UpsertAccount 新增或更新伺服器帳號，若設為啟用則自動取消其他帳號的啟用標記。
func (s *Store) UpsertAccount(acc AccountRecord) error {
	now := time.Now().UTC()
	if acc.CreatedAt.IsZero() {
		acc.CreatedAt = now
	}
	acc.UpdatedAt = now
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if acc.IsActive {
		if _, err := tx.Exec(`UPDATE accounts SET is_active = 0`); err != nil {
			return err
		}
	}
	activeInt := 0
	if acc.IsActive {
		activeInt = 1
	}
	_, err = tx.Exec(`
INSERT INTO accounts(id, label, server_url, username, email, role, key_prefix, is_active, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	label=excluded.label,
	server_url=excluded.server_url,
	username=excluded.username,
	email=excluded.email,
	role=excluded.role,
	key_prefix=excluded.key_prefix,
	is_active=excluded.is_active,
	updated_at=excluded.updated_at
`, acc.ID, acc.Label, acc.ServerURL, acc.Username, acc.Email, acc.Role, acc.KeyPrefix, activeInt, acc.CreatedAt, acc.UpdatedAt)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// ListAccounts 列出所有已儲存的伺服器帳號。
func (s *Store) ListAccounts() ([]AccountRecord, error) {
	rows, err := s.db.Query(`
SELECT id, label, server_url, username, email, role, key_prefix, is_active, created_at, updated_at
FROM accounts ORDER BY is_active DESC, updated_at DESC
`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []AccountRecord
	for rows.Next() {
		var a AccountRecord
		var activeInt int
		if err := rows.Scan(&a.ID, &a.Label, &a.ServerURL, &a.Username, &a.Email, &a.Role, &a.KeyPrefix, &activeInt, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		a.IsActive = activeInt == 1
		list = append(list, a)
	}
	return list, rows.Err()
}

// GetAccount 依 ID 查詢單一帳號。
func (s *Store) GetAccount(id string) (*AccountRecord, error) {
	var a AccountRecord
	var activeInt int
	err := s.db.QueryRow(`
SELECT id, label, server_url, username, email, role, key_prefix, is_active, created_at, updated_at
FROM accounts WHERE id = ?
`, id).Scan(&a.ID, &a.Label, &a.ServerURL, &a.Username, &a.Email, &a.Role, &a.KeyPrefix, &activeInt, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a.IsActive = activeInt == 1
	return &a, nil
}

// SetActiveAccount 切換目前作用中的帳號。
func (s *Store) SetActiveAccount(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE accounts SET is_active = 0`); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE accounts SET is_active = 1, updated_at = ? WHERE id = ?`, time.Now().UTC(), id); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteAccount 刪除帳號及其相關同步配對。
func (s *Store) DeleteAccount(id string) error {
	_, err := s.db.Exec(`DELETE FROM accounts WHERE id = ?`, id)
	return err
}

// UpsertSyncPair 新增或更新雙向同步配對。
func (s *Store) UpsertSyncPair(pair SyncPairRecord) error {
	now := time.Now().UTC()
	if pair.CreatedAt.IsZero() {
		pair.CreatedAt = now
	}
	pair.UpdatedAt = now
	watchInt, enabledInt := 0, 0
	if pair.WatchMode {
		watchInt = 1
	}
	if pair.Enabled {
		enabledInt = 1
	}
	_, err := s.db.Exec(`
INSERT INTO sync_pairs(
	id, account_id, drive_id, drive_name, local_dir, conflict_policy,
	watch_mode, enabled, status, last_error, last_uploaded, last_downloaded,
	last_conflicts, last_sync_at, created_at, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	drive_name=excluded.drive_name,
	local_dir=excluded.local_dir,
	conflict_policy=excluded.conflict_policy,
	watch_mode=excluded.watch_mode,
	enabled=excluded.enabled,
	status=excluded.status,
	last_error=excluded.last_error,
	last_uploaded=excluded.last_uploaded,
	last_downloaded=excluded.last_downloaded,
	last_conflicts=excluded.last_conflicts,
	last_sync_at=excluded.last_sync_at,
	updated_at=excluded.updated_at
`, pair.ID, pair.AccountID, pair.DriveID, pair.DriveName, pair.LocalDir, pair.ConflictPolicy,
		watchInt, enabledInt, pair.Status, pair.LastError, pair.LastUploaded, pair.LastDownloaded,
		pair.LastConflicts, pair.LastSyncAt, pair.CreatedAt, pair.UpdatedAt)
	return err
}

// ListSyncPairs 列出所有同步配對（可依 accountID 過濾，空字串代表全部）。
func (s *Store) ListSyncPairs(accountID string) ([]SyncPairRecord, error) {
	query := `
SELECT id, account_id, drive_id, drive_name, local_dir, conflict_policy,
       watch_mode, enabled, status, last_error, last_uploaded, last_downloaded,
       last_conflicts, last_sync_at, created_at, updated_at
FROM sync_pairs`
	var args []any
	if accountID != "" {
		query += ` WHERE account_id = ?`
		args = append(args, accountID)
	}
	query += ` ORDER BY created_at DESC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []SyncPairRecord
	for rows.Next() {
		var p SyncPairRecord
		var watchInt, enabledInt int
		var lastSync sql.NullTime
		if err := rows.Scan(
			&p.ID, &p.AccountID, &p.DriveID, &p.DriveName, &p.LocalDir, &p.ConflictPolicy,
			&watchInt, &enabledInt, &p.Status, &p.LastError, &p.LastUploaded, &p.LastDownloaded,
			&p.LastConflicts, &lastSync, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		p.WatchMode = watchInt == 1
		p.Enabled = enabledInt == 1
		if lastSync.Valid {
			t := lastSync.Time
			p.LastSyncAt = &t
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

// DeleteSyncPair 移除指定同步配對。
func (s *Store) DeleteSyncPair(id string) error {
	_, err := s.db.Exec(`DELETE FROM sync_pairs WHERE id = ?`, id)
	return err
}

// AddSyncActivity 寫入一筆同步活動紀錄，並自動維持最近 200 筆防止無限膨脹。
func (s *Store) AddSyncActivity(rec SyncActivityRecord) error {
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.Exec(`
INSERT INTO sync_activities(id, pair_id, pair_name, level, message, uploaded, downloaded, conflicts, created_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
`, rec.ID, rec.PairID, rec.PairName, rec.Level, rec.Message, rec.Uploaded, rec.Downloaded, rec.Conflicts, rec.CreatedAt)
	if err != nil {
		return err
	}
	_, _ = s.db.Exec(`
DELETE FROM sync_activities WHERE id NOT IN (
	SELECT id FROM sync_activities ORDER BY created_at DESC LIMIT 200
)`)
	return nil
}

// ListSyncActivities 列出最近同步活動紀錄。
func (s *Store) ListSyncActivities(limit int) ([]SyncActivityRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`
SELECT id, pair_id, pair_name, level, message, uploaded, downloaded, conflicts, created_at
FROM sync_activities ORDER BY created_at DESC LIMIT ?
`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []SyncActivityRecord
	for rows.Next() {
		var r SyncActivityRecord
		if err := rows.Scan(&r.ID, &r.PairID, &r.PairName, &r.Level, &r.Message, &r.Uploaded, &r.Downloaded, &r.Conflicts, &r.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

// UpsertTransfer 寫入或更新傳輸任務狀態。
func (s *Store) UpsertTransfer(tr TransferRecord) error {
	now := time.Now().UTC()
	if tr.CreatedAt.IsZero() {
		tr.CreatedAt = now
	}
	tr.UpdatedAt = now
	instantInt := 0
	if tr.InstantHit {
		instantInt = 1
	}
	_, err := s.db.Exec(`
INSERT INTO transfers(
	id, account_id, direction, drive_id, parent_id, file_id, file_name,
	local_path, total_bytes, done_bytes, status, instant_hit, error_message,
	created_at, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	file_id=excluded.file_id,
	total_bytes=excluded.total_bytes,
	done_bytes=excluded.done_bytes,
	status=excluded.status,
	instant_hit=excluded.instant_hit,
	error_message=excluded.error_message,
	updated_at=excluded.updated_at
`, tr.ID, tr.AccountID, tr.Direction, tr.DriveID, tr.ParentID, tr.FileID, tr.FileName,
		tr.LocalPath, tr.TotalBytes, tr.DoneBytes, tr.Status, instantInt, tr.ErrorMessage,
		tr.CreatedAt, tr.UpdatedAt)
	return err
}

// ListTransfers 列出所有傳輸任務（依建立時間倒序）。
func (s *Store) ListTransfers(limit int) ([]TransferRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`
SELECT id, account_id, direction, drive_id, parent_id, file_id, file_name,
       local_path, total_bytes, done_bytes, status, instant_hit, error_message,
       created_at, updated_at
FROM transfers ORDER BY created_at DESC LIMIT ?
`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []TransferRecord
	for rows.Next() {
		var t TransferRecord
		var instantInt int
		if err := rows.Scan(
			&t.ID, &t.AccountID, &t.Direction, &t.DriveID, &t.ParentID, &t.FileID, &t.FileName,
			&t.LocalPath, &t.TotalBytes, &t.DoneBytes, &t.Status, &instantInt, &t.ErrorMessage,
			&t.CreatedAt, &t.UpdatedAt,
		); err != nil {
			return nil, err
		}
		t.InstantHit = instantInt == 1
		list = append(list, t)
	}
	return list, rows.Err()
}

// ClearFinishedTransfers 清除已完成與已取消的傳輸紀錄。
func (s *Store) ClearFinishedTransfers() error {
	_, err := s.db.Exec(`DELETE FROM transfers WHERE status IN ('completed', 'cancelled')`)
	return err
}
