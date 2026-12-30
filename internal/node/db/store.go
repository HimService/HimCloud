package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mycloud/mycloud/internal/shared/database"
)

// Store 管理 Node 本機獨立 SQLite (node.db)，與 Panel 資料庫完全分離。
type Store struct {
	db *database.DB
}

// UploadRecord 代表 Node 本機追蹤中的分片上傳工作。
type UploadRecord struct {
	MirrorURL    string `json:"-"`
	UploadID     string
	DriveID      string
	FileName     string
	TotalBytes   int64
	ChunkSize    int64
	TotalChunks  int
	Status       string // pending | uploading | paused | verifying | completed | failed | cancelled | expired
	ObjectID     string
	FinalSHA256  string
	ErrorMessage string
	ExpiresAt    time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ChunkRecord 代表已成功寫入磁碟並通過雜湊校驗的單一分片。
type ChunkRecord struct {
	UploadID   string `json:"upload_id"`
	ChunkIndex int    `json:"chunk_index"`
	SizeBytes  int64  `json:"size_bytes"`
	SHA256     string `json:"sha256"`
	UploadedAt string `json:"uploaded_at"`
}

// ObjectRecord 代表 Node 實體儲存的正式物件。
type ObjectRecord struct {
	ObjectID  string
	DriveID   string
	SizeBytes int64
	SHA256    string
	State     string // active | trash | version | deleted
	CreatedAt time.Time
	UpdatedAt time.Time
}

func init() {
	nodeMigrations = append(nodeMigrations, database.Migration{Version: 3, Name: "mirror_upload", SQL: "ALTER TABLE node_uploads ADD COLUMN mirror_url TEXT NOT NULL DEFAULT '';"})
}

var nodeMigrations = []database.Migration{
	{
		Version: 1,
		Name:    "init_node_schema",
		SQL: `
CREATE TABLE IF NOT EXISTS node_meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS node_commands (
	command_id TEXT PRIMARY KEY,
	action TEXT NOT NULL,
	status TEXT NOT NULL,
	result_json TEXT,
	error_message TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS node_objects (
	object_id TEXT PRIMARY KEY,
	drive_id TEXT NOT NULL,
	size_bytes INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	state TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS node_uploads (
	upload_id TEXT PRIMARY KEY,
	drive_id TEXT NOT NULL,
	file_name TEXT NOT NULL,
	total_bytes INTEGER NOT NULL,
	chunk_size INTEGER NOT NULL,
	status TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS node_jobs (
	job_id TEXT PRIMARY KEY,
	job_type TEXT NOT NULL,
	target_id TEXT NOT NULL,
	status TEXT NOT NULL,
	progress REAL NOT NULL DEFAULT 0,
	error_message TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
`,
	},
	{
		Version: 2,
		Name:    "v02_chunk_tracking_and_verify",
		SQL: `
ALTER TABLE node_uploads ADD COLUMN total_chunks INTEGER NOT NULL DEFAULT 0;
ALTER TABLE node_uploads ADD COLUMN object_id TEXT NOT NULL DEFAULT '';
ALTER TABLE node_uploads ADD COLUMN final_sha256 TEXT NOT NULL DEFAULT '';
ALTER TABLE node_uploads ADD COLUMN error_message TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS node_upload_chunks (
	upload_id TEXT NOT NULL,
	chunk_index INTEGER NOT NULL,
	size_bytes INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	uploaded_at TEXT NOT NULL,
	PRIMARY KEY (upload_id, chunk_index),
	FOREIGN KEY (upload_id) REFERENCES node_uploads(upload_id) ON DELETE CASCADE
);
`,
	},
}

// Open 開啟並遷移 Node 獨立 SQLite 資料庫。
func Open(ctx context.Context, dbPath string, busyTimeoutMS int) (*Store, error) {
	conn, err := database.OpenSQLite(dbPath, busyTimeoutMS)
	if err != nil {
		return nil, err
	}
	if err := conn.Migrate(ctx, nodeMigrations); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("遷移 Node 資料庫失敗: %w", err)
	}
	return &Store{db: conn}, nil
}

// Close 關閉資料庫連線。
func (s *Store) Close() error {
	return s.db.Close()
}

// GetMeta 讀取 Node 本機中繼設定。
func (s *Store) GetMeta(ctx context.Context, key string) (string, bool, error) {
	var val string
	err := s.db.SQL.QueryRowContext(ctx, `SELECT value FROM node_meta WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

// SetMeta 寫入或更新 Node 本機中繼設定。
func (s *Store) SetMeta(ctx context.Context, key string, value string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.SQL.ExecContext(ctx,
		`INSERT INTO node_meta (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, now)
	return err
}

// RecordCommandIfNew 嘗試記錄管理指令以防止重複執行；若已存在回傳 isNew=false。
func (s *Store) RecordCommandIfNew(ctx context.Context, commandID string, action string) (bool, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.SQL.ExecContext(ctx,
		`INSERT OR IGNORE INTO node_commands (command_id, action, status, created_at, updated_at)
		 VALUES (?, ?, 'accepted', ?, ?)`,
		commandID, action, now, now)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// UpdateCommandStatus 更新管理指令執行狀態與結果。
func (s *Store) UpdateCommandStatus(ctx context.Context, commandID string, status string, resultJSON string, errMsg string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.SQL.ExecContext(ctx,
		`UPDATE node_commands SET status = ?, result_json = ?, error_message = ?, updated_at = ? WHERE command_id = ?`,
		status, resultJSON, errMsg, now, commandID)
	return err
}

// CreateUpload 建立本機分片上傳工作紀錄。
func (s *Store) CreateUpload(ctx context.Context, u *UploadRecord) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO node_uploads (upload_id, drive_id, file_name, total_bytes, chunk_size, total_chunks, status, object_id, final_sha256, error_message, expires_at, created_at, updated_at,mirror_url)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,?)
		ON CONFLICT(upload_id) DO NOTHING`,
		u.UploadID, u.DriveID, u.FileName, u.TotalBytes, u.ChunkSize, u.TotalChunks,
		u.Status, u.ObjectID, u.FinalSHA256, u.ErrorMessage,
		u.ExpiresAt.UTC().Format(time.RFC3339), now, now, u.MirrorURL)
	return err
}

// GetUpload 查詢上傳工作狀態。
func (s *Store) GetUpload(ctx context.Context, uploadID string) (*UploadRecord, error) {
	var u UploadRecord
	var expStr, createdStr, updatedStr string
	err := s.db.SQL.QueryRowContext(ctx, `
		SELECT upload_id, drive_id, file_name, total_bytes, chunk_size, total_chunks, status, object_id, final_sha256, error_message, expires_at, created_at, updated_at,mirror_url
		FROM node_uploads WHERE upload_id = ?`, uploadID).Scan(
		&u.UploadID, &u.DriveID, &u.FileName, &u.TotalBytes, &u.ChunkSize, &u.TotalChunks,
		&u.Status, &u.ObjectID, &u.FinalSHA256, &u.ErrorMessage, &expStr, &createdStr, &updatedStr, &u.MirrorURL)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, sql.ErrNoRows
	}
	if err != nil {
		return nil, err
	}
	u.ExpiresAt, _ = time.Parse(time.RFC3339, expStr)
	u.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
	u.UpdatedAt, _ = time.Parse(time.RFC3339, updatedStr)
	return &u, nil
}

// UpdateUploadStatus 更新上傳工作狀態、正式物件 ID、整檔 SHA-256 或錯誤訊息。
func (s *Store) UpdateUploadStatus(ctx context.Context, uploadID, status, objectID, finalSHA256, errMsg string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.SQL.ExecContext(ctx, `
		UPDATE node_uploads
		SET status = ?,
		    object_id = CASE WHEN ? != '' THEN ? ELSE object_id END,
		    final_sha256 = CASE WHEN ? != '' THEN ? ELSE final_sha256 END,
		    error_message = ?,
		    updated_at = ?
		WHERE upload_id = ?`,
		status, objectID, objectID, finalSHA256, finalSHA256, errMsg, now, uploadID)
	return err
}

// ListPendingVerifications 列出重啟後尚未完成的校驗工作，確保 Node 重啟可自動續跑。
func (s *Store) ListPendingVerifications(ctx context.Context) ([]UploadRecord, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT upload_id, drive_id, file_name, total_bytes, chunk_size, total_chunks, status, object_id, final_sha256, error_message, expires_at, created_at, updated_at
		FROM node_uploads WHERE status = 'verifying'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]UploadRecord, 0)
	for rows.Next() {
		var u UploadRecord
		var expStr, createdStr, updatedStr string
		if err := rows.Scan(&u.UploadID, &u.DriveID, &u.FileName, &u.TotalBytes, &u.ChunkSize, &u.TotalChunks,
			&u.Status, &u.ObjectID, &u.FinalSHA256, &u.ErrorMessage, &expStr, &createdStr, &updatedStr); err != nil {
			return nil, err
		}
		u.ExpiresAt, _ = time.Parse(time.RFC3339, expStr)
		u.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
		u.UpdatedAt, _ = time.Parse(time.RFC3339, updatedStr)
		list = append(list, u)
	}
	return list, rows.Err()
}

// RecordChunk 記錄單一分片的完成狀態與 SHA-256（重複上傳同分片時安全覆寫）。
func (s *Store) RecordChunk(ctx context.Context, uploadID string, chunkIndex int, sizeBytes int64, sha256Hex string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO node_upload_chunks (upload_id, chunk_index, size_bytes, sha256, uploaded_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(upload_id, chunk_index) DO UPDATE SET size_bytes = excluded.size_bytes, sha256 = excluded.sha256, uploaded_at = excluded.uploaded_at`,
		uploadID, chunkIndex, sizeBytes, sha256Hex, now)
	return err
}

// ListChunks 依序列出指定上傳工作的所有已完成分片。
func (s *Store) ListChunks(ctx context.Context, uploadID string) ([]ChunkRecord, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT upload_id, chunk_index, size_bytes, sha256, uploaded_at
		FROM node_upload_chunks WHERE upload_id = ? ORDER BY chunk_index ASC`, uploadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]ChunkRecord, 0)
	for rows.Next() {
		var c ChunkRecord
		if err := rows.Scan(&c.UploadID, &c.ChunkIndex, &c.SizeBytes, &c.SHA256, &c.UploadedAt); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// SaveObject 儲存正式物件紀錄。
func (s *Store) SaveObject(ctx context.Context, obj *ObjectRecord) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO node_objects (object_id, drive_id, size_bytes, sha256, state, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(object_id) DO UPDATE SET state = excluded.state, sha256 = excluded.sha256, updated_at = excluded.updated_at`,
		obj.ObjectID, obj.DriveID, obj.SizeBytes, obj.SHA256, obj.State, now, now)
	return err
}

// GetObject 查詢本機物件紀錄。
func (s *Store) GetObject(ctx context.Context, objectID string) (*ObjectRecord, error) {
	var o ObjectRecord
	var createdStr, updatedStr string
	err := s.db.SQL.QueryRowContext(ctx, `
		SELECT object_id, drive_id, size_bytes, sha256, state, created_at, updated_at
		FROM node_objects WHERE object_id = ?`, objectID).Scan(
		&o.ObjectID, &o.DriveID, &o.SizeBytes, &o.SHA256, &o.State, &createdStr, &updatedStr)
	if err != nil {
		return nil, err
	}
	o.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
	o.UpdatedAt, _ = time.Parse(time.RFC3339, updatedStr)
	return &o, nil
}

// DeleteObjectRecord 標記或刪除物件紀錄。
func (s *Store) DeleteObjectRecord(ctx context.Context, objectID string) error {
	_, err := s.db.SQL.ExecContext(ctx, `DELETE FROM node_objects WHERE object_id = ?`, objectID)
	return err
}

// SumObjectStats 彙總本機物件儲存量（供容量監控使用）。
func (s *Store) SumObjectStats(ctx context.Context) (usedBytes int64, trashBytes int64, versionBytes int64, reservedBytes int64, err error) {
	err = s.db.SQL.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN state = 'active' THEN size_bytes ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN state = 'trash' THEN size_bytes ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN state = 'version' THEN size_bytes ELSE 0 END), 0)
		FROM node_objects
	`).Scan(&usedBytes, &trashBytes, &versionBytes)
	if err != nil {
		return 0, 0, 0, 0, err
	}

	err = s.db.SQL.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(total_bytes), 0)
		FROM node_uploads
		WHERE status IN ('pending', 'uploading', 'paused', 'verifying')
	`).Scan(&reservedBytes)
	return usedBytes, trashBytes, versionBytes, reservedBytes, err
}
