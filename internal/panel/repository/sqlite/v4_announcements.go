package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/database"
)

func init() {
	panelMigrations = append(panelMigrations, database.Migration{Version: 6, Name: "scheduled_announcements", SQL: `
 CREATE TABLE announcements(id TEXT PRIMARY KEY,revision INTEGER NOT NULL,content TEXT NOT NULL);
 CREATE TABLE announcement_hidden(user_id TEXT REFERENCES users(id) ON DELETE CASCADE,notice TEXT REFERENCES announcements(id) ON DELETE CASCADE,revision INTEGER NOT NULL,PRIMARY KEY(user_id,notice));
 `})
}

// The admin list is requested with an empty user ID. A node audience includes shared drives.
const visibleNotice = `
 json_extract(content,'$.start')<=?2 AND (json_extract(content,'$.end')=0 OR json_extract(content,'$.end')>?2)
 AND NOT EXISTS(SELECT 1 FROM announcement_hidden h WHERE h.user_id=?1 AND h.notice=a.id AND h.revision=a.revision)
 AND (json_extract(content,'$.scope')='all' OR EXISTS(
 SELECT 1 FROM json_each(content,'$.targets') t WHERE CASE json_extract(content,'$.scope')
 WHEN 'user' THEN t.value=?1
 WHEN 'plan' THEN t.value=(SELECT plan_id FROM users WHERE id=?1)
 WHEN 'node' THEN EXISTS(SELECT 1 FROM drives d WHERE d.node_id=t.value AND (d.owner_user_id=?1 OR EXISTS(SELECT 1 FROM drive_members m WHERE m.user_id=?1 AND m.drive_id=d.id)))
 END))`

func (s *Store) Announcements(ctx context.Context, uid string, now int64) ([]domain.Announcement, error) {
	rows, e := s.db.SQL.QueryContext(ctx, `SELECT content,revision FROM announcements a WHERE ?1='' OR (`+visibleNotice+`) ORDER BY json_extract(content,'$.kind')='emergency' DESC,json_extract(content,'$.start') DESC,id`, uid, now)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []domain.Announcement{}
	for rows.Next() {
		var a domain.Announcement
		var raw string
		var rev int64
		if e = rows.Scan(&raw, &rev); e != nil {
			return nil, e
		}
		if e = json.Unmarshal([]byte(raw), &a); e != nil {
			return nil, e
		}
		a.Revision = rev
		if uid != "" {
			a.Targets = nil
			a.Scope = ""
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
func affected(res sql.Result, e error) error {
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e == nil && n == 0 {
		return domain.ErrConflict
	}
	return e
}
func (s *Store) SaveAnnouncement(ctx context.Context, a domain.Announcement) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		table := map[string]string{"user": "users", "plan": "plans", "node": "nodes"}[a.Scope]
		if table != "" {
			for _, id := range a.Targets {
				var one int
				if e := tx.QueryRowContext(ctx, "SELECT 1 FROM "+table+" WHERE id=?", id).Scan(&one); e != nil {
					return domain.ErrNotFound
				}
			}
		}
		raw, e := json.Marshal(a)
		if e != nil {
			return e
		}
		if a.Revision == 0 {
			return affected(tx.ExecContext(ctx, "INSERT INTO announcements VALUES(?,1,?)", a.ID, string(raw)))
		}
		return affected(tx.ExecContext(ctx, "UPDATE announcements SET content=?,revision=revision+1 WHERE id=? AND revision=?", string(raw), a.ID, a.Revision))
	})
}
func (s *Store) DeleteAnnouncement(ctx context.Context, id string, rev int64) error {
	return affected(s.db.SQL.ExecContext(ctx, "DELETE FROM announcements WHERE id=? AND revision=?", id, rev))
}
func (s *Store) DismissAnnouncement(ctx context.Context, uid, id string, rev, now int64) error {
	return affected(s.db.SQL.ExecContext(ctx, `INSERT OR REPLACE INTO announcement_hidden(user_id,notice,revision)
 SELECT ?1,a.id,a.revision FROM announcements a WHERE a.id=?3 AND a.revision=?4 AND json_extract(content,'$.dismissible')=1 AND `+visibleNotice, uid, now, id, rev))
}
