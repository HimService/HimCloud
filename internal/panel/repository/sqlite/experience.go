package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"time"
)

func (s *Store) Catalog(ctx context.Context, user, cursor string, own bool) ([]domain.FileNode, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `SELECT f.id,f.drive_id,f.parent_id,f.name,f.is_dir,f.mime_type,f.size_bytes,f.object_id,f.sha256,f.version_count,f.is_starred,f.is_trashed,f.trashed_at,f.created_by,f.created_at,f.updated_at
FROM files f JOIN drives d ON d.id=f.drive_id WHERE f.id>? AND f.is_trashed=0 AND (f.parent_id='' OR NOT EXISTS (WITH RECURSIVE parents(id,parent_id,is_trashed) AS (SELECT id,parent_id,is_trashed FROM files WHERE id=f.parent_id UNION SELECT p.id,p.parent_id,p.is_trashed FROM files p JOIN parents c ON p.id=c.parent_id) SELECT 1 FROM parents WHERE is_trashed=1)) AND (d.owner_user_id=? OR (?=0 AND EXISTS(SELECT 1 FROM drive_members dm WHERE dm.drive_id=d.id AND dm.user_id=?))) ORDER BY f.id LIMIT 500`, cursor, user, own, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFiles(rows)
}
func (s *Store) Devices(ctx context.Context, user string) ([]domain.Session, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `SELECT id,ip_address,user_agent,created_at,expires_at FROM sessions WHERE user_id=? AND expires_at>? ORDER BY created_at DESC`, user, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Session{}
	for rows.Next() {
		var d domain.Session
		var a, b string
		if err := rows.Scan(&d.ID, &d.IPAddress, &d.UserAgent, &a, &b); err != nil {
			return nil, err
		}
		d.CreatedAt, _ = time.Parse(time.RFC3339, a)
		d.ExpiresAt, _ = time.Parse(time.RFC3339, b)
		out = append(out, d)
	}
	return out, rows.Err()
}
func (s *Store) RevokeDevice(ctx context.Context, user, id string) error {
	_, err := s.db.SQL.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=? AND id=?", user, id)
	return err
}

func (s *Store) OtherReferences(ctx context.Context, fileID, objectID string) (bool, error) {
	var used bool
	err := s.db.SQL.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM files WHERE id<>? AND object_id=?) OR EXISTS(SELECT 1 FROM file_versions WHERE file_id<>? AND object_id=?)`, fileID, objectID, fileID, objectID).Scan(&used)
	return used, err
}

func (s *Store) UpdateAccount(ctx context.Context, id, oldHash, newHash, email string) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE users SET email=?, password_hash=?,updated_at=? WHERE id=? AND password_hash=? AND NOT EXISTS (SELECT 1 FROM users WHERE id<>? AND (lower(username)=lower(?) OR lower(email)=lower(?)))`, email, newHash, time.Now().UTC().Format(time.RFC3339), id, oldHash, id, email, email)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return domain.ErrNotFound
		}
		return nil
	})
}
func (s *Store) RevokeOtherDevices(ctx context.Context, user, current string) error {
	_, err := s.db.SQL.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=? AND id<>?", user, current)
	return err
}

func (s *Store) BatchTrash(ctx context.Context, drive string, ids []string, trash bool) error {
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var at any
	if trash {
		at = now
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM files WHERE drive_id=? AND is_trashed<>? AND id IN (SELECT value FROM json_each(?))`, drive, trash, string(raw)).Scan(&count); err != nil {
			return err
		}
		if count != len(ids) {
			return domain.ErrNotFound
		}
		_, err := tx.ExecContext(ctx, `WITH RECURSIVE tree(id,is_dir,stamp) AS (
 SELECT id,is_dir,trashed_at FROM files WHERE drive_id=? AND id IN (SELECT value FROM json_each(?))
 UNION SELECT f.id,f.is_dir,f.trashed_at FROM tree t CROSS JOIN files f INDEXED BY idx_files_drive_parent WHERE t.is_dir=1 AND f.parent_id=t.id AND f.drive_id=? AND f.is_trashed<>? AND f.trashed_at IS t.stamp
 ) UPDATE files SET is_trashed=?,trashed_at=?,updated_at=? WHERE drive_id=? AND id IN (SELECT id FROM tree)`, drive, string(raw), drive, trash, trash, at, now, drive)
		if err != nil {
			return err
		}
		_, err = recalculateDriveUsageTx(ctx, tx, drive)
		return err
	})
}
