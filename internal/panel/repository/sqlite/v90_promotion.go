package sqlite

import (
	"context"
	"database/sql"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/database"
	"slices"
)

func init() {
	panelMigrations = append(panelMigrations, database.Migration{Version: 12, Name: "standby promotion", SQL: `
 DROP TRIGGER protect_move;
 CREATE TRIGGER protect_move BEFORE UPDATE OF node_id ON drives WHEN EXISTS(SELECT 1 FROM protection WHERE target=NEW.node_id)
 AND NOT EXISTS(SELECT 1 FROM protection_runs WHERE source=OLD.node_id AND target=NEW.node_id AND state='promoting')
 BEGIN SELECT RAISE(ABORT,'protection: dedicated node'); END;
 CREATE TRIGGER fence_reservations BEFORE INSERT ON quota_reservations WHEN NOT EXISTS(SELECT 1 FROM drives WHERE id=NEW.drive_id AND node_id=NEW.node_id)
 BEGIN SELECT RAISE(ABORT,'stale drive route'); END;
 CREATE TRIGGER fence_old_move BEFORE UPDATE OF node_id ON drives WHEN EXISTS(SELECT 1 FROM protection_runs WHERE source=NEW.node_id AND state='promoted')
 BEGIN SELECT RAISE(ABORT,'retired source'); END;
 CREATE TRIGGER fence_old_create BEFORE INSERT ON drives WHEN EXISTS(SELECT 1 FROM protection_runs WHERE source=NEW.node_id AND state='promoted')
 BEGIN SELECT RAISE(ABORT,'retired source'); END;
 `})
}

type inventoryReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func inventory(ctx context.Context, q inventoryReader, source string) ([]domain.ProtectedFile, error) {
	rows, e := q.QueryContext(ctx, `SELECT f.drive_id,f.object_id,f.sha256,f.size_bytes FROM files f JOIN drives d ON d.id=f.drive_id WHERE d.node_id=? AND NOT f.is_dir
 UNION SELECT f.drive_id,v.object_id,v.sha256,v.size_bytes FROM file_versions v JOIN files f ON f.id=v.file_id JOIN drives d ON d.id=f.drive_id WHERE d.node_id=? ORDER BY 1,2,3,4`, source, source)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var list []domain.ProtectedFile
	for rows.Next() {
		var f domain.ProtectedFile
		if e = rows.Scan(&f.Drive, &f.Object, &f.SHA, &f.Size); e != nil {
			return nil, e
		}
		list = append(list, f)
	}
	return list, rows.Err()
}
func (s *Store) StandbyInventory(ctx context.Context, id string) ([]domain.ProtectedFile, error) {
	return inventory(ctx, s.db.SQL, id)
}
func (s *Store) PromoteStandby(ctx context.Context, p domain.Protection, verified []domain.ProtectedFile) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		a, b := p.Source, p.Target
		r, e := tx.ExecContext(ctx, `UPDATE protection_runs SET state='promoting' WHERE source=? AND target=? AND state NOT IN ('running','promoted') AND last_copy>0 AND dirty=0
 AND EXISTS(SELECT 1 FROM protection WHERE source=? AND target=? AND kind='standby' AND pool=? AND encrypted=?)
 AND NOT EXISTS(SELECT 1 FROM quota_reservations WHERE node_id=?)
 AND NOT EXISTS(SELECT 1 FROM drives WHERE node_id=?)
 AND NOT EXISTS(SELECT 1 FROM nodes WHERE id IN (?,?) AND (maintenance_mode OR status='disabled'))
 AND EXISTS(SELECT 1 FROM drives WHERE node_id=?)`, a, b, a, b, p.Pool, p.Encrypted, a, b, a, b, a)
		if e != nil {
			return e
		}
		if n, _ := r.RowsAffected(); n != 1 {
			return domain.ErrConflict
		}
		latest, e := inventory(ctx, tx, a)
		if e != nil {
			return e
		}
		if !slices.Equal(latest, verified) {
			return domain.ErrConflict
		}
		for _, step := range []struct {
			q    string
			args []any
		}{
			{"UPDATE nodes SET maintenance_mode=1,allow_new_drives=0 WHERE id=?", []any{a}},
			{"UPDATE drives SET node_id=?,updated_at=strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE node_id=?", []any{b, a}},
			{"UPDATE nodes SET storage_allocated_bytes=(SELECT coalesce(sum(quota_bytes),0) FROM drives WHERE node_id=nodes.id) WHERE id IN (?,?)", []any{a, b}},
			{"UPDATE protection_runs SET state='promoted',finished=unixepoch(),detail='Standby now serves drives' WHERE source=? AND target=?", []any{a, b}},
			{"INSERT INTO protection_events VALUES(?,?,'takeover','promoted','Verified inventory',unixepoch(),unixepoch(),0)", []any{a, b}},
		} {
			if _, e = tx.ExecContext(ctx, step.q, step.args...); e != nil {
				return e
			}
		}
		return nil
	})
}
