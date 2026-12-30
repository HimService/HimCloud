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
		Version: 9,
		Name:    "v20_phase3_to_6_tags_fts5_oidc_passkey_replicas",
		SQL: `
CREATE TABLE IF NOT EXISTS file_tags (
	file_id TEXT NOT NULL,
	user_id TEXT NOT NULL,
	tag TEXT NOT NULL,
	color TEXT NOT NULL DEFAULT '#3b82f6',
	created_at TEXT NOT NULL,
	PRIMARY KEY (file_id, user_id, tag),
	FOREIGN KEY (file_id) REFERENCES files(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_file_tags_user_tag ON file_tags(user_id, tag);

CREATE VIRTUAL TABLE IF NOT EXISTS file_fts USING fts5(
	file_id UNINDEXED,
	drive_id UNINDEXED,
	file_name,
	content
);

CREATE TABLE IF NOT EXISTS oidc_identities (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	issuer TEXT NOT NULL,
	subject TEXT NOT NULL,
	email TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	UNIQUE(issuer, subject),
	FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS passkey_credentials (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	name TEXT NOT NULL,
	credential_id TEXT NOT NULL UNIQUE,
	public_key_b64 TEXT NOT NULL,
	sign_count INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_passkeys_user ON passkey_credentials(user_id);

CREATE TABLE IF NOT EXISTS object_replicas (
	id TEXT PRIMARY KEY,
	object_id TEXT NOT NULL,
	source_node_id TEXT NOT NULL,
	target_node_id TEXT NOT NULL,
	status TEXT NOT NULL,
	last_error TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	UNIQUE(object_id, target_node_id)
);
CREATE INDEX IF NOT EXISTS idx_replicas_status ON object_replicas(status, updated_at);
`,
	})
}

// --- Phase 3: Tags & FTS5 ---

func (s *Store) AddFileTag(ctx context.Context, tag *domain.FileTag) error {
	now := tag.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	t := strings.TrimSpace(tag.Tag)
	if t == "" {
		return errors.New("標籤不可為空")
	}
	color := strings.TrimSpace(tag.Color)
	if color == "" {
		color = "#3b82f6"
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT OR REPLACE INTO file_tags (file_id, user_id, tag, color, created_at) VALUES (?, ?, ?, ?, ?)`,
		tag.FileID, tag.UserID, t, color, now.UTC().Format(time.RFC3339))
	return err
}

func (s *Store) RemoveFileTag(ctx context.Context, fileID, userID, tag string) error {
	_, err := s.db.SQL.ExecContext(ctx, `DELETE FROM file_tags WHERE file_id = ? AND user_id = ? AND tag = ?`, fileID, userID, strings.TrimSpace(tag))
	return err
}

func (s *Store) ListFileTags(ctx context.Context, fileID string) ([]domain.FileTag, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `SELECT file_id, user_id, tag, color, created_at FROM file_tags WHERE file_id = ? ORDER BY tag ASC`, fileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.FileTag, 0)
	for rows.Next() {
		var ft domain.FileTag
		var ts string
		if err := rows.Scan(&ft.FileID, &ft.UserID, &ft.Tag, &ft.Color, &ts); err != nil {
			return nil, err
		}
		ft.CreatedAt, _ = time.Parse(time.RFC3339, ts)
		out = append(out, ft)
	}
	return out, rows.Err()
}

func (s *Store) ListUserTags(ctx context.Context, userID string) ([]string, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `SELECT DISTINCT tag FROM file_tags WHERE user_id = ? ORDER BY tag ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) IndexFileText(ctx context.Context, fileID, driveID, fileName, content string) error {
	// 先刪舊索引再寫入，確保 FTS5 索引不重複
	if _, err := s.db.SQL.ExecContext(ctx, `DELETE FROM file_fts WHERE file_id = ?`, fileID); err != nil {
		return err
	}
	_, err := s.db.SQL.ExecContext(ctx, `INSERT INTO file_fts (file_id, drive_id, file_name, content) VALUES (?, ?, ?, ?)`,
		fileID, driveID, fileName, content)
	return err
}

func (s *Store) SearchFilesFTS(ctx context.Context, userID, query string, limit int) ([]domain.FTSSearchHit, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []domain.FTSSearchHit{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	// 僅回傳使用者擁有或有權限存取的硬碟內檔案，嚴格防止跨租戶資訊洩漏
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT fts.file_id, fts.drive_id, fts.file_name, snippet(file_fts, 3, '[', ']', '...', 16)
		FROM file_fts fts
		INNER JOIN drives d ON d.id = fts.drive_id
		LEFT JOIN drive_members dm ON dm.drive_id = d.id AND dm.user_id = ?
		WHERE file_fts MATCH ? AND (d.owner_user_id = ? OR dm.user_id IS NOT NULL)
		ORDER BY rank
		LIMIT ?`, userID, q, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.FTSSearchHit, 0)
	for rows.Next() {
		var h domain.FTSSearchHit
		if err := rows.Scan(&h.FileID, &h.DriveID, &h.FileName, &h.Snippet); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// --- Phase 4: OIDC & Passkey ---

func (s *Store) BindOIDCIdentity(ctx context.Context, id *domain.OIDCIdentity) error {
	if id.ID == "" {
		id.ID = uuid.NewString()
	}
	now := id.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO oidc_identities (id, user_id, issuer, subject, email, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		id.ID, id.UserID, id.Issuer, id.Subject, id.Email, now.UTC().Format(time.RFC3339))
	return err
}

func (s *Store) FindUserIDByOIDC(ctx context.Context, issuer, subject string) (string, error) {
	var uid string
	err := s.db.SQL.QueryRowContext(ctx, `SELECT user_id FROM oidc_identities WHERE issuer = ? AND subject = ?`, issuer, subject).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domain.ErrNotFound
	}
	return uid, err
}

func (s *Store) SavePasskey(ctx context.Context, cred *domain.PasskeyCredential) error {
	if cred.ID == "" {
		cred.ID = uuid.NewString()
	}
	now := cred.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO passkey_credentials (id, user_id, name, credential_id, public_key_b64, sign_count, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		cred.ID, cred.UserID, cred.Name, cred.CredentialID, cred.PublicKeyB64, cred.SignCount, now.UTC().Format(time.RFC3339))
	return err
}

func (s *Store) ListPasskeysByUser(ctx context.Context, userID string) ([]domain.PasskeyCredential, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, user_id, name, credential_id, public_key_b64, sign_count, created_at
		FROM passkey_credentials WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.PasskeyCredential, 0)
	for rows.Next() {
		var c domain.PasskeyCredential
		var ts string
		if err := rows.Scan(&c.ID, &c.UserID, &c.Name, &c.CredentialID, &c.PublicKeyB64, &c.SignCount, &ts); err != nil {
			return nil, err
		}
		c.CreatedAt, _ = time.Parse(time.RFC3339, ts)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) GetPasskeyByCredentialID(ctx context.Context, credID string) (*domain.PasskeyCredential, error) {
	var c domain.PasskeyCredential
	var ts string
	err := s.db.SQL.QueryRowContext(ctx, `
		SELECT id, user_id, name, credential_id, public_key_b64, sign_count, created_at
		FROM passkey_credentials WHERE credential_id = ?`, credID).
		Scan(&c.ID, &c.UserID, &c.Name, &c.CredentialID, &c.PublicKeyB64, &c.SignCount, &ts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.CreatedAt, _ = time.Parse(time.RFC3339, ts)
	return &c, nil
}

func (s *Store) DeletePasskey(ctx context.Context, id, userID string) error {
	res, err := s.db.SQL.ExecContext(ctx, `DELETE FROM passkey_credentials WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// --- Phase 6: Multi-Node Replication ---

func (s *Store) UpsertReplica(ctx context.Context, rec *domain.ReplicaRecord) error {
	if rec.ID == "" {
		rec.ID = uuid.NewString()
	}
	now := rec.UpdatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO object_replicas (id, object_id, source_node_id, target_node_id, status, last_error, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(object_id, target_node_id) DO UPDATE SET
			status = excluded.status,
			last_error = excluded.last_error,
			updated_at = excluded.updated_at`,
		rec.ID, rec.ObjectID, rec.SourceNodeID, rec.TargetNodeID, rec.Status, rec.LastError, now.UTC().Format(time.RFC3339))
	return err
}

func (s *Store) ListReplicasByObject(ctx context.Context, objectID string) ([]domain.ReplicaRecord, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, object_id, source_node_id, target_node_id, status, last_error, updated_at
		FROM object_replicas WHERE object_id = ? ORDER BY updated_at DESC`, objectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanReplicas(rows)
}

func (s *Store) ListPendingReplicas(ctx context.Context, limit int) ([]domain.ReplicaRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, object_id, source_node_id, target_node_id, status, last_error, updated_at
		FROM object_replicas WHERE status = 'pending' ORDER BY updated_at ASC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanReplicas(rows)
}

func scanReplicas(rows *sql.Rows) ([]domain.ReplicaRecord, error) {
	out := make([]domain.ReplicaRecord, 0)
	for rows.Next() {
		var r domain.ReplicaRecord
		var ts string
		if err := rows.Scan(&r.ID, &r.ObjectID, &r.SourceNodeID, &r.TargetNodeID, &r.Status, &r.LastError, &ts); err != nil {
			return nil, err
		}
		r.UpdatedAt, _ = time.Parse(time.RFC3339, ts)
		out = append(out, r)
	}
	return out, rows.Err()
}
