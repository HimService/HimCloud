package sqlite

import (
	"github.com/mycloud/mycloud/internal/panel/domain"
	"path/filepath"
	"testing"
)

func TestProtectionReservations(t *testing.T) {
	ctx := t.Context()
	s, e := Open(ctx, filepath.Join(t.TempDir(), "db"), 3000)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	for id, size := range map[string]int64{"a": 10, "b": 10, "c": 20, "d": 10, "e": 15} {
		if e = s.CreateNode(ctx, &domain.Node{ID: id, Name: id, StorageLimitBytes: size, AllowNewDrives: true}); e != nil {
			t.Fatal(e)
		}
	}
	p := domain.Protection{Source: "a", Target: "c", Kind: "backup", Mode: "performance", Interval: 60, Retention: 30, Encrypted: true}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	reject := func(err error) {
		t.Helper()
		if err == nil {
			t.Fatal("accepted invalid change")
		}
	}
	must(s.ProtectionBind(ctx, p))
	p.Source = "b"
	p.SnapshotBytes = 1
	reject(s.ProtectionBind(ctx, p))
	p.SnapshotBytes = 0
	must(s.ProtectionBind(ctx, p))
	p.SnapshotBytes = 1
	reject(s.ProtectionUpdate(ctx, p))
	p.SnapshotBytes = 0
	p.Priority = 80
	must(s.ProtectionUpdate(ctx, p))
	pairs, e := s.ProtectionList(ctx)
	must(e)
	if len(pairs) != 2 || pairs[0].Required != 20 {
		t.Fatal(pairs)
	}
	a, e := s.GetNodeByID(ctx, "a")
	must(e)
	a.StorageLimitBytes = 11
	reject(s.UpdateNode(ctx, a))
	c, e := s.GetNodeByID(ctx, "c")
	must(e)
	if c.AllowNewDrives {
		t.Fatal("placement enabled")
	}
	c.AllowNewDrives = true
	reject(s.UpdateNode(ctx, c))
	p.Kind = "standby"
	p.Source = "a"
	p.Target = "d"
	must(s.ProtectionBind(ctx, p))
	p.Target = "e"
	reject(s.ProtectionBind(ctx, p))
	p.Target = "d"
	p.Source = "b"
	reject(s.ProtectionBind(ctx, p))
	must(s.ProtectionRemove(ctx, "b", "c"))
	must(s.ProtectionRemove(ctx, "a", "c"))
	c, e = s.GetNodeByID(ctx, "c")
	must(e)
	if !c.AllowNewDrives {
		t.Fatal("placement not restored")
	}
	p.Source = "a"
	must(s.ProtectionStart(ctx, p))
	reject(s.ProtectionStart(ctx, p))
	reject(s.ProtectionRemove(ctx, "a", "d"))
	must(s.ProtectionReserve(ctx, p, domain.ProtectedFile{SHA: "abc", Size: 10}))
	must(s.ProtectionReserve(ctx, p, domain.ProtectedFile{SHA: "abc", Size: 10}))
	reject(s.ProtectionReserve(ctx, p, domain.ProtectedFile{SHA: "def", Size: 1}))
	_, e = s.db.SQL.ExecContext(ctx, "INSERT INTO users(id,username,email,password_hash,role,plan_id,storage_limit_gb,created_at,updated_at) VALUES('u','u','u@local','x','user','test',1,'','')")
	must(e)
	_, e = s.db.SQL.ExecContext(ctx, "INSERT INTO drives(id,owner_user_id,node_id,name,quota_bytes,created_at,updated_at) VALUES('drive','u','a','drive',10,'','')")
	must(e)
	_, e = s.db.SQL.ExecContext(ctx, "UPDATE drives SET node_id='d' WHERE id='drive'")
	reject(e)
	must(s.ProtectionFinish(ctx, p, []domain.ProtectedFile{{ID: "file", Drive: "drive", Owner: "u"}}, "", 123))
	events, e := s.ProtectionEvents(ctx)
	must(e)
	if len(events) != 1 || events[0].Bytes != 123 {
		t.Fatal(events)
	}
	must(s.ProtectionChanged(ctx, "drive"))
	list, e := s.ProtectionList(ctx)
	must(e)
	if len(list) != 1 || list[0].LastCopy != 0 {
		t.Fatal(list)
	}
	items, e := s.PersonalVersions(ctx, "u")
	must(e)
	if len(items) != 1 {
		t.Fatal(items)
	}
	items, e = s.PersonalVersions(ctx, "other")
	must(e)
	if len(items) != 0 {
		t.Fatal("owner isolation failed")
	}
	_, e = s.db.SQL.ExecContext(ctx, "UPDATE drives SET is_shared=1 WHERE id='drive'")
	must(e)
	items, e = s.PersonalVersions(ctx, "u")
	must(e)
	if len(items) != 0 {
		t.Fatal("shared drive exposed")
	}

	f, e := s.ProtectionHistory(ctx, p)
	must(e)
	if len(f) != 1 || f[0].ID != "file" {
		t.Fatal(f)
	}
	reject(s.ProtectionRemove(ctx, "a", "d"))
	stale, e := s.ProtectionExpired(ctx, p, []domain.ProtectedFile{{SHA: "abc"}})
	must(e)
	if len(stale) != 0 {
		t.Fatal(stale)
	}
	stale, e = s.ProtectionExpired(ctx, p, nil)
	must(e)
	if len(stale) != 1 || stale[0] != "abc" {
		t.Fatal(stale)
	}
	must(s.ProtectionRelease(ctx, p, "abc"))
	must(s.ProtectionReserve(ctx, p, domain.ProtectedFile{SHA: "def", Size: 10}))
}
