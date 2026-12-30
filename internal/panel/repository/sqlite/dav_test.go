package sqlite

import (
	"context"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"testing"
)

func TestDAVRollbackAndTree(t *testing.T) {
	ctx := context.Background()
	s, u, _, d := setupTestStoreWithDrive(t, 12)
	add := func(id, p string, dir bool, size int64) domain.FileNode {
		f := domain.FileNode{ID: id, Name: id, ParentID: p, IsDir: dir, DriveID: d, CreatedBy: u, SizeBytes: size, ObjectID: id}
		if e := s.CreateFile(ctx, &f); e != nil {
			t.Fatal(e)
		}
		return f
	}
	a := add("a", "", true, 0)
	add("b", "a", true, 0)
	add("c", "b", false, 5)
	add("old", "", false, 2)
	run := func(p, n string, shallow, overwrite bool, want error) {
		t.Helper()
		_, e := s.DAVTransfer(ctx, a, p, n, u, true, shallow, overwrite)
		if e != want {
			t.Fatalf("%s: %v want %v", n, e, want)
		}
	}
	run("b", "cycle", false, true, domain.ErrConflict)
	run("", "old", false, false, domain.ErrDAVPrecondition)
	run("", "empty", true, true, nil)
	assertDriveUsage(t, s, d, 7, 0, 0, 0)
	run("", "copy", false, true, nil)
	assertDriveUsage(t, s, d, 12, 0, 0, 0)
	run("", "old", false, true, domain.ErrDAVQuota)
	assertDriveUsage(t, s, d, 12, 0, 0, 0)
	var n int
	if e := s.db.SQL.QueryRow("SELECT count(*) FROM files WHERE id='old' AND is_trashed=0").Scan(&n); e != nil || n != 1 {
		t.Fatal(e, n)
	}
	run("", "old", true, true, nil)
	assertDriveUsage(t, s, d, 10, 0, 2, 0)
}

func TestStandbyPromotion(t *testing.T) {
	ctx := context.Background()
	s, u, a, d := setupTestStoreWithDrive(t, 100)
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(s.CreateNode(ctx, &domain.Node{ID: "spare", Name: "spare", StorageLimitBytes: 1000, Status: domain.NodeStatusOnline}))
	p := domain.Protection{Source: a, Target: "spare", Kind: "standby", Mode: "strict", Interval: 10, Retention: 1}
	check(s.ProtectionBind(ctx, p))
	check(s.CreateFile(ctx, &domain.FileNode{ID: "doc", DriveID: d, CreatedBy: u, Name: "doc", ObjectID: "obj", SizeBytes: 10}))
	_, e := s.db.SQL.Exec("INSERT INTO protection_runs(source,target,state,last_copy) VALUES(?,?,'copied',unixepoch())", a, p.Target)
	check(e)
	if s.PromoteStandby(ctx, p, nil) == nil {
		t.Fatal("stale inventory accepted")
	}
	files, e := s.StandbyInventory(ctx, a)
	check(e)
	check(s.PromoteStandby(ctx, p, files))
	drive, e := s.GetDriveByID(ctx, d)
	check(e)
	if drive.NodeID != p.Target {
		t.Fatal(drive.NodeID)
	}
	if s.UpdateDriveNode(ctx, d, a) == nil || s.ProtectionStart(ctx, p) == nil {
		t.Fatal("retired source reused")
	}
}
