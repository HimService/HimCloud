package sqlite

import (
	"context"
	"database/sql"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"time"
)

// DAVTransfer publishes the entire tree and quota counters in one commit.
func (s *Store) DAVTransfer(ctx context.Context, src domain.FileNode, parent, name, user string, copyTree, shallow, overwrite bool) (bool, error) {
	var replaced bool
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		d := src.DriveID
		now := time.Now().UTC().Format(time.RFC3339)
		var quota int64
		if err := tx.QueryRowContext(ctx, "SELECT quota_bytes FROM drives WHERE id=?", d).Scan(&quota); err != nil {
			return err
		}
		var dest string
		err := tx.QueryRowContext(ctx, "SELECT id FROM files WHERE drive_id=? AND parent_id=? AND name=? AND is_trashed=0", d, parent, name).Scan(&dest)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		replaced = dest != ""
		if replaced && !overwrite {
			return domain.ErrDAVPrecondition
		}
		// Reject overlap in either direction, even for a shallow copy.
		for _, start := range []string{src.ID, parent} {
			seen := map[string]bool{}
			for id := start; id != ""; {
				if seen[id] || id == dest || (start == parent && id == src.ID) {
					return domain.ErrConflict
				}
				seen[id] = true
				var p, n string
				var dir bool
				if err := tx.QueryRowContext(ctx, "SELECT parent_id,name,is_dir FROM files WHERE drive_id=? AND id=? AND is_trashed=0", d, id).Scan(&p, &n, &dir); err != nil {
					return err
				}
				if id == src.ID {
					if n != src.Name || p != src.ParentID {
						return domain.ErrConflict
					}
				} else if !dir {
					return domain.ErrConflict
				}
				id = p
			}
		}
		if parent == src.ID {
			return domain.ErrConflict
		}
		if replaced {
			_, err = tx.ExecContext(ctx, `WITH RECURSIVE tree(id) AS (SELECT ? UNION SELECT f.id FROM files f JOIN tree t ON f.parent_id=t.id WHERE f.drive_id=? AND f.is_trashed=0)
 UPDATE files SET is_trashed=1,trashed_at=?,updated_at=? WHERE id IN (SELECT id FROM tree)`, dest, d, now, now)
			if err != nil {
				return err
			}
		}
		if !copyTree {
			if _, err = tx.ExecContext(ctx, "UPDATE files SET parent_id=?,name=?,updated_at=? WHERE id=?", parent, name, now, src.ID); err != nil {
				return err
			}
		} else {
			rows, e := tx.QueryContext(ctx, `WITH RECURSIVE tree(id) AS (SELECT ? UNION SELECT f.id FROM files f JOIN tree t ON f.parent_id=t.id WHERE f.drive_id=? AND f.is_trashed=0 AND ?=0)
 SELECT id,parent_id,name FROM files WHERE id IN (SELECT id FROM tree)`, src.ID, d, boolToInt(shallow))
			if e != nil {
				return e
			}
			type item struct{ id, p, n string }
			var list []item
			ids := map[string]string{}
			for rows.Next() {
				var f item
				if e = rows.Scan(&f.id, &f.p, &f.n); e != nil {
					rows.Close()
					return e
				}
				ids[f.id] = uuid.NewString()
				list = append(list, f)
			}
			rows.Close()
			if e = rows.Err(); e != nil {
				return e
			}
			for _, f := range list {
				p, n := ids[f.p], f.n
				if f.id == src.ID {
					p, n = parent, name
				}
				if _, e = tx.ExecContext(ctx, `INSERT INTO files(id,drive_id,parent_id,name,is_dir,mime_type,size_bytes,object_id,sha256,version_count,is_starred,is_trashed,created_by,created_at,updated_at)
 SELECT ?,drive_id,?,?,is_dir,mime_type,size_bytes,object_id,sha256,1,0,0,?,?,? FROM files WHERE id=?`, ids[f.id], p, n, user, now, now, f.id); e != nil {
					return e
				}
			}
		}
		u, e := recalculateDriveUsageTx(ctx, tx, d)
		if e != nil {
			return e
		}
		if copyTree && u.UsedBytes > quota-u.ReservedBytes-u.TrashBytes-u.VersionBytes {
			return domain.ErrDAVQuota
		}
		return nil
	})
	return replaced, err
}
