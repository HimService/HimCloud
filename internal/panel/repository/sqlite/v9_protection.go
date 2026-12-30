package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/database"
	"strconv"
	"time"
)

func init() {
	panelMigrations = append(panelMigrations, database.Migration{Version: 11, Name: "protection", SQL: `
CREATE TABLE protection (
 source TEXT NOT NULL REFERENCES nodes(id),
 target TEXT NOT NULL REFERENCES nodes(id),
 kind TEXT NOT NULL CHECK(kind IN ('backup','standby')),
 mode TEXT NOT NULL CHECK(mode IN ('performance','strict')),
 degrade INTEGER NOT NULL,
 snapshot_bytes INTEGER NOT NULL CHECK(snapshot_bytes>=0),
 retention INTEGER NOT NULL CHECK(retention BETWEEN 1 AND 3650),
 interval_sec INTEGER NOT NULL CHECK(interval_sec BETWEEN 5 AND 31536000),
 encrypted INTEGER NOT NULL,
 mbps INTEGER NOT NULL CHECK(mbps BETWEEN 0 AND 1000000),
 pool TEXT NOT NULL,
 drill_days INTEGER NOT NULL CHECK(drill_days BETWEEN 0 AND 365),
 priority INTEGER NOT NULL CHECK(priority BETWEEN 0 AND 100),
 start_hour INTEGER NOT NULL CHECK(start_hour BETWEEN 0 AND 23),
 end_hour INTEGER NOT NULL CHECK(end_hour BETWEEN 0 AND 23),
 window_mbps INTEGER NOT NULL CHECK(window_mbps BETWEEN 0 AND 1000000),
 original_allow INTEGER NOT NULL,
 PRIMARY KEY(source,target), CHECK(source<>target)
);
CREATE UNIQUE INDEX one_standby ON protection(source) WHERE kind='standby';
CREATE VIEW protection_capacity AS SELECT p.target, sum(n.storage_limit_bytes+p.snapshot_bytes) required
 FROM protection p JOIN nodes n ON n.id=p.source GROUP BY p.target;
CREATE TRIGGER protect_bind BEFORE INSERT ON protection BEGIN
 SELECT CASE WHEN EXISTS(SELECT 1 FROM protection WHERE target=NEW.source OR source=NEW.target
 OR (target=NEW.target AND (kind='standby' OR NEW.kind='standby')))
 OR EXISTS(SELECT 1 FROM drives WHERE node_id=NEW.target)
 OR EXISTS(SELECT 1 FROM object_replicas WHERE target_node_id=NEW.target)
 OR EXISTS(SELECT 1 FROM nodes WHERE id=NEW.target AND (is_local OR storage_used_bytes>0 OR storage_allocated_bytes>0))
 THEN RAISE(ABORT,'protection: target busy or incompatible') END;
END;
CREATE TRIGGER protect_reserve AFTER INSERT ON protection BEGIN
 UPDATE nodes SET allow_new_drives=0,storage_limit_bytes=storage_limit_bytes WHERE id=NEW.target;
END;
CREATE TRIGGER protect_resize BEFORE UPDATE OF storage_limit_bytes,storage_reserved_bytes,allow_new_drives ON nodes BEGIN
 SELECT CASE WHEN EXISTS(SELECT 1 FROM protection WHERE target=NEW.id AND NEW.allow_new_drives<>0)
 THEN RAISE(ABORT,'protection: dedicated node') END;
 SELECT CASE WHEN EXISTS(SELECT 1 FROM protection p WHERE p.source=NEW.id AND NEW.storage_limit_bytes+p.snapshot_bytes<(SELECT coalesce(sum(o.size),0) FROM protection_objects o WHERE o.source=p.source AND o.target=p.target)) THEN RAISE(ABORT,'protection: retained data exceeds capacity') END;
 SELECT CASE WHEN EXISTS(SELECT 1 FROM protection_capacity WHERE target=NEW.id AND required>NEW.storage_limit_bytes-NEW.storage_reserved_bytes)
 OR EXISTS(SELECT 1 FROM protection p JOIN protection_capacity c ON p.target=c.target JOIN nodes n ON n.id=p.target
 WHERE p.source=NEW.id AND c.required-OLD.storage_limit_bytes+NEW.storage_limit_bytes>n.storage_limit_bytes-n.storage_reserved_bytes)
 THEN RAISE(ABORT,'protection: insufficient reserved capacity') END;
END;
CREATE TRIGGER protect_policy AFTER UPDATE OF snapshot_bytes ON protection BEGIN
 UPDATE nodes SET storage_limit_bytes=storage_limit_bytes WHERE id=NEW.target OR id=NEW.source;
END;
CREATE TRIGGER protect_drive BEFORE INSERT ON drives WHEN EXISTS(SELECT 1 FROM protection WHERE target=NEW.node_id)
 BEGIN SELECT RAISE(ABORT,'protection: dedicated node'); END;
CREATE TRIGGER protect_move BEFORE UPDATE OF node_id ON drives WHEN EXISTS(SELECT 1 FROM protection WHERE target=NEW.node_id)
 BEGIN SELECT RAISE(ABORT,'protection: dedicated node'); END;
CREATE TRIGGER protect_replica BEFORE INSERT ON object_replicas WHEN EXISTS(SELECT 1 FROM protection WHERE target=NEW.target_node_id)
 BEGIN SELECT RAISE(ABORT,'protection: dedicated node'); END;
CREATE TABLE protection_objects(source TEXT,target TEXT,digest TEXT,size INTEGER NOT NULL CHECK(size>=0),PRIMARY KEY(source,target,digest),FOREIGN KEY(source,target) REFERENCES protection(source,target));
CREATE TABLE protection_events(source TEXT,target TEXT,action TEXT,state TEXT,detail TEXT,started INTEGER,finished INTEGER,bytes INTEGER);
CREATE TABLE protection_runs(dirty INTEGER DEFAULT 0,last_drill INTEGER DEFAULT 0,last_copy INTEGER DEFAULT 0,source TEXT,target TEXT,started INTEGER,finished INTEGER,state TEXT,detail TEXT,bytes INTEGER DEFAULT 0,
 PRIMARY KEY(source,target),FOREIGN KEY(source,target) REFERENCES protection(source,target) ON DELETE CASCADE);
CREATE TABLE protection_snapshots(id TEXT PRIMARY KEY,source TEXT,target TEXT,created INTEGER,manifest BLOB,
 FOREIGN KEY(source,target) REFERENCES protection(source,target));
CREATE INDEX protection_history ON protection_snapshots(source,target,created);
`})
}

func (s *Store) ProtectionList(ctx context.Context) ([]domain.Protection, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `SELECT p.source,p.target,p.kind,p.mode,p.degrade,p.snapshot_bytes,p.retention,p.interval_sec,p.encrypted,p.mbps,p.pool,p.drill_days,p.priority,p.start_hour,p.end_hour,p.window_mbps,coalesce(r.last_drill,0),CASE WHEN r.dirty=1 THEN 0 ELSE coalesce(r.last_copy,0) END,
 coalesce(r.state,'pending'),coalesce(r.detail,''),coalesce(r.finished,0),coalesce(r.bytes,0),c.required
 FROM protection p JOIN protection_capacity c ON c.target=p.target LEFT JOIN protection_runs r ON r.source=p.source AND r.target=p.target ORDER BY p.source,p.target`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Protection{}
	for rows.Next() {
		var p domain.Protection
		if err = rows.Scan(&p.Source, &p.Target, &p.Kind, &p.Mode, &p.Degrade, &p.SnapshotBytes, &p.Retention, &p.Interval, &p.Encrypted, &p.Mbps, &p.Pool, &p.DrillDays, &p.Priority, &p.StartHour, &p.EndHour, &p.WindowMbps, &p.LastDrill, &p.LastCopy, &p.State, &p.Detail, &p.Finished, &p.Bytes, &p.Required); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) ProtectionBind(ctx context.Context, p domain.Protection) error {
	if p.Pool != "" && p.Pool != "auto" {
		if _, e := strconv.ParseUint(p.Pool, 10, 16); e != nil {
			return e
		}
	}
	if p.SnapshotBytes < 0 || p.SnapshotBytes > 1<<60 || p.Source == p.Target || p.Source == "" || p.Target == "" {
		return errors.New("invalid relationship")
	}
	r, err := s.db.SQL.ExecContext(ctx, `INSERT INTO protection SELECT a.id,b.id,?,?,?,?,?,?,?,?,?,?,?,?,?,?,coalesce((SELECT original_allow FROM protection WHERE target=b.id LIMIT 1),b.allow_new_drives)
 FROM nodes a,nodes b WHERE a.id=? AND b.id=? AND a.storage_limit_bytes>0 AND b.storage_limit_bytes>0`,
		p.Kind, p.Mode, p.Degrade, p.SnapshotBytes, p.Retention, p.Interval, p.Encrypted, p.Mbps, p.Pool, p.DrillDays, p.Priority, p.StartHour, p.EndHour, p.WindowMbps, p.Source, p.Target)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return errors.New("unknown node")
	}
	return nil
}
func (s *Store) ProtectionRemove(ctx context.Context, a, b string) error {
	tx, e := s.db.SQL.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var allow int
	e = tx.QueryRowContext(ctx, `DELETE FROM protection WHERE source=? AND target=? AND NOT EXISTS(SELECT 1 FROM protection_runs WHERE source=? AND target=? AND state='running') AND NOT EXISTS(SELECT 1 FROM protection_snapshots h WHERE h.source=protection.source AND h.target=protection.target) RETURNING original_allow`, a, b, a, b).Scan(&allow)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `UPDATE nodes SET allow_new_drives=? WHERE id=? AND NOT EXISTS(SELECT 1 FROM protection WHERE target=?)`, allow, b, b)
	if e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) ProtectionStart(ctx context.Context, p domain.Protection) error {
	r, e := s.db.SQL.ExecContext(ctx, `INSERT INTO protection_runs(source,target,started,state) VALUES(?,?,unixepoch(),'running')
 ON CONFLICT(source,target) DO UPDATE SET state='running',started=unixepoch(),detail='',dirty=0 WHERE state NOT IN ('running','promoted')`, p.Source, p.Target)
	if e != nil {
		return e
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return errors.New("already running")
	}
	return nil
}
func (s *Store) ProtectionFiles(ctx context.Context, id string) ([]domain.ProtectedFile, error) {
	rows, e := s.db.SQL.QueryContext(ctx, `SELECT d.owner_user_id,d.is_shared,f.drive_id,f.id,f.parent_id,f.name,f.object_id,f.sha256,f.mime_type,f.size_bytes,f.is_dir,f.is_trashed
 FROM files f JOIN drives d ON d.id=f.drive_id WHERE d.node_id=? ORDER BY f.id`, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []domain.ProtectedFile{}
	for rows.Next() {
		var f domain.ProtectedFile
		if e = rows.Scan(&f.Owner, &f.Shared, &f.Drive, &f.ID, &f.Parent, &f.Name, &f.Object, &f.SHA, &f.Mime, &f.Size, &f.Folder, &f.Trashed); e != nil {
			return nil, e
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
func (s *Store) ProtectionHistory(ctx context.Context, p domain.Protection) ([]domain.ProtectedFile, error) {
	var b []byte
	e := s.db.SQL.QueryRowContext(ctx, `SELECT manifest FROM protection_snapshots WHERE source=? AND target=? ORDER BY created DESC,rowid DESC LIMIT 1`, p.Source, p.Target).Scan(&b)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var files []domain.ProtectedFile
	e = json.Unmarshal(b, &files)
	return files, e
}
func (s *Store) ProtectionFinish(ctx context.Context, p domain.Protection, files []domain.ProtectedFile, detail string, n int64) error {
	tx, e := s.db.SQL.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	state := "failed"
	if detail == "" {
		state = "verified"
		if p.State == "drill" {
			state = "drilled"
		}
		if files != nil {
			b, e := json.Marshal(files)
			if e != nil {
				return e
			}
			_, e = tx.ExecContext(ctx, `INSERT INTO protection_snapshots VALUES(?,?,?,?,?)`, uuid.NewString(), p.Source, p.Target, now, b)
			if e != nil {
				return e
			}
			_, e = tx.ExecContext(ctx, `DELETE FROM protection_snapshots WHERE source=? AND target=? AND created<?`, p.Source, p.Target, now-int64(p.Retention)*86400)
			if e != nil {
				return e
			}
			state = "copied"
		}
	}
	action := "sync"
	if p.State == "verify" || p.State == "drill" {
		action = p.State
	}
	_, e = tx.ExecContext(ctx, "INSERT INTO protection_events SELECT source,target,?,?,?,started,?,? FROM protection_runs WHERE source=? AND target=? AND state='running'", action, state, detail, now, n, p.Source, p.Target)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `UPDATE protection_runs SET last_copy=CASE WHEN ?='copied' THEN unixepoch() ELSE last_copy END,last_drill=CASE WHEN ?='drilled' THEN unixepoch() ELSE last_drill END,state=?,detail=?,finished=?,bytes=bytes+? WHERE source=? AND target=? AND state='running'`, state, state, state, detail, now, n, p.Source, p.Target)
	if e != nil {
		return e
	}
	return tx.Commit()
}

func (s *Store) ProtectionSnapshots(ctx context.Context, p domain.Protection) ([]domain.ProtectionSnapshot, error) {
	rows, e := s.db.SQL.QueryContext(ctx, "SELECT id,created FROM protection_snapshots WHERE source=? AND target=? ORDER BY created DESC,rowid DESC LIMIT 500", p.Source, p.Target)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []domain.ProtectionSnapshot{}
	for rows.Next() {
		var snap domain.ProtectionSnapshot
		if e = rows.Scan(&snap.ID, &snap.Created); e != nil {
			return nil, e
		}
		out = append(out, snap)
	}
	return out, rows.Err()
}
func (s *Store) ProtectionRead(ctx context.Context, p domain.Protection, id string) ([]domain.ProtectedFile, error) {
	var b []byte
	e := s.db.SQL.QueryRowContext(ctx, "SELECT manifest FROM protection_snapshots WHERE source=? AND target=? AND id=?", p.Source, p.Target, id).Scan(&b)
	if e != nil {
		return nil, e
	}
	var files []domain.ProtectedFile
	e = json.Unmarshal(b, &files)
	return files, e
}

func (s *Store) ProtectionReserve(ctx context.Context, p domain.Protection, f domain.ProtectedFile) error {
	res, e := s.db.SQL.ExecContext(ctx, `INSERT INTO protection_objects SELECT p.source,p.target,?,? FROM protection p JOIN nodes n ON n.id=p.source
 WHERE p.source=? AND p.target=? AND (?<=n.storage_limit_bytes+p.snapshot_bytes-coalesce((SELECT sum(size) FROM protection_objects WHERE source=p.source AND target=p.target),0)
 OR EXISTS(SELECT 1 FROM protection_objects WHERE source=p.source AND target=p.target AND digest=? AND size=?))
 ON CONFLICT(source,target,digest) DO UPDATE SET size=excluded.size WHERE protection_objects.size=excluded.size`, f.SHA, f.Size, p.Source, p.Target, f.Size, f.SHA, f.Size)
	if e != nil {
		return e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("snapshot reservation exhausted")
	}
	return nil
}

func (s *Store) PersonalVersions(ctx context.Context, user string) ([]domain.PersonalVersion, error) {
	rows, e := s.db.SQL.QueryContext(ctx, `SELECT h.id,j.value->>'ID',j.value->>'Name',h.created,j.value->>'Size'
 FROM protection_snapshots h,json_each(CAST(h.manifest AS TEXT)) j JOIN drives d ON d.id=j.value->>'Drive'
 WHERE d.owner_user_id=? AND d.is_shared=0 AND d.node_id=h.source AND j.value->>'Owner'=? AND j.value->>'Shared'=0 AND j.value->>'Folder'=0
 ORDER BY h.created DESC LIMIT 500`, user, user)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	items := []domain.PersonalVersion{}
	for rows.Next() {
		var v domain.PersonalVersion
		if e = rows.Scan(&v.Snapshot, &v.File, &v.Name, &v.Created, &v.Size); e != nil {
			return nil, e
		}
		items = append(items, v)
	}
	return items, rows.Err()
}
func (s *Store) ProtectionPairForSnapshot(ctx context.Context, id string) (string, string, error) {
	var a, b string
	e := s.db.SQL.QueryRowContext(ctx, "SELECT source,target FROM protection_snapshots WHERE id=?", id).Scan(&a, &b)
	return a, b, e
}

// Expire only older snapshots. Keep the most recent successful recovery point
// until its replacement has committed, even when a node was offline for days.
func (s *Store) ProtectionExpired(ctx context.Context, p domain.Protection, current []domain.ProtectedFile) ([]string, error) {
	tx, e := s.db.SQL.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	_, e = tx.ExecContext(ctx, `DELETE FROM protection_snapshots WHERE source=? AND target=? AND created<? AND id<>(SELECT id FROM protection_snapshots WHERE source=? AND target=? ORDER BY created DESC,rowid DESC LIMIT 1)`, p.Source, p.Target, time.Now().Unix()-int64(p.Retention)*86400, p.Source, p.Target)
	if e != nil {
		return nil, e
	}
	keep := map[string]bool{}
	for _, f := range current {
		keep[f.SHA] = true
	}
	rows, e := tx.QueryContext(ctx, `SELECT digest FROM protection_objects WHERE source=? AND target=? EXCEPT SELECT j.value->>'SHA' FROM protection_snapshots h,json_each(CAST(h.manifest AS TEXT)) j WHERE h.source=? AND h.target=?`, p.Source, p.Target, p.Source, p.Target)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var stale []string
	for rows.Next() {
		var digest string
		if e = rows.Scan(&digest); e != nil {
			return nil, e
		}
		if !keep[digest] {
			stale = append(stale, digest)
		}
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	return stale, tx.Commit()
}
func (s *Store) ProtectionRelease(ctx context.Context, p domain.Protection, digest string) error {
	_, e := s.db.SQL.ExecContext(ctx, `DELETE FROM protection_objects WHERE source=? AND target=? AND digest=? AND NOT EXISTS(SELECT 1 FROM protection_snapshots h,json_each(CAST(h.manifest AS TEXT)) j WHERE h.source=? AND h.target=? AND j.value->>'SHA'=?)`, p.Source, p.Target, digest, p.Source, p.Target, digest)
	return e
}

func (s *Store) ProtectionUpdate(ctx context.Context, p domain.Protection) error {
	if p.SnapshotBytes < 0 || p.SnapshotBytes > 1<<60 {
		return errors.New("invalid capacity")
	}
	result, e := s.db.SQL.ExecContext(ctx, `UPDATE protection SET mode=?,degrade=?,snapshot_bytes=?,retention=?,interval_sec=?,mbps=?,drill_days=?,priority=?,start_hour=?,end_hour=?,window_mbps=?
 WHERE source=? AND target=? AND kind=? AND pool=? AND encrypted=? AND NOT EXISTS(SELECT 1 FROM protection_runs WHERE source=? AND target=? AND state='running')`,
		p.Mode, p.Degrade, p.SnapshotBytes, p.Retention, p.Interval, p.Mbps, p.DrillDays, p.Priority, p.StartHour, p.EndHour, p.WindowMbps, p.Source, p.Target, p.Kind, p.Pool, p.Encrypted, p.Source, p.Target)
	if e != nil {
		return e
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errors.New("pair in use or unavailable")
	}
	return nil
}

func (s *Store) ProtectionEvents(ctx context.Context) ([]domain.ProtectionEvent, error) {
	rows, e := s.db.SQL.QueryContext(ctx, "SELECT source,target,action,state,detail,started,finished,bytes FROM protection_events ORDER BY rowid DESC LIMIT 100")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	events := []domain.ProtectionEvent{}
	for rows.Next() {
		var v domain.ProtectionEvent
		if e = rows.Scan(&v.Source, &v.Target, &v.Action, &v.State, &v.Detail, &v.Started, &v.Finished, &v.Bytes); e != nil {
			return nil, e
		}
		events = append(events, v)
	}
	return events, rows.Err()
}
func (s *Store) ProtectionChanged(ctx context.Context, drive string) error {
	_, e := s.db.SQL.ExecContext(ctx, `UPDATE protection_runs SET dirty=1 WHERE source=(SELECT node_id FROM drives WHERE id=?) AND EXISTS(SELECT 1 FROM protection p WHERE p.source=protection_runs.source AND p.target=protection_runs.target AND p.kind='standby')`, drive)
	return e
}
