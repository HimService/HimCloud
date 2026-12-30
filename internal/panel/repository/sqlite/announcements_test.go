package sqlite

import (
	"context"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"testing"
)

func TestAnnouncementVisibility(t *testing.T) {
	s, u, node, drive := setupTestStoreWithDrive(t, 1<<30)
	ctx := context.Background()
	if e := s.CreateUser(ctx, &domain.User{ID: "member", Username: "bob", Email: "b@b", Role: domain.RoleUser, PlanID: "plan-basic"}); e != nil {
		t.Fatal(e)
	}
	p, _ := s.GetPlanByID(ctx, "plan-free")
	p.AllowSharedDrive = true
	if e := s.UpdatePlan(ctx, p); e != nil {
		t.Fatal(e)
	}
	if e := s.UpsertDriveMember(ctx, &domain.DriveMember{UserID: "member", DriveID: drive, Role: "viewer"}); e != nil {
		t.Fatal(e)
	}
	for scope, id := range map[string]string{"all": "", "user": u, "plan": "plan-free", "node": node} {
		a := domain.Announcement{ID: scope, Start: 100, End: 200, Scope: scope, Targets: []string{id}, Dismissible: scope != "all"}
		if e := s.SaveAnnouncement(ctx, a); e != nil {
			t.Fatal(e)
		}
	}
	check := func(uid string, now int64, want int) {
		t.Helper()
		rows, e := s.Announcements(ctx, uid, now)
		if e != nil || len(rows) != want {
			t.Fatalf("%s %d got %d %v", uid, now, len(rows), e)
		}
		if uid != "" && want > 0 && len(rows[0].Targets) > 0 {
			t.Fatal("targets visible")
		}
	}
	check(u, 99, 0)
	check(u, 100, 4)
	check("member", 100, 2)
	check(u, 200, 0)
	check("", 300, 4)
	if s.DismissAnnouncement(ctx, u, "all", 1, 101) == nil {
		t.Fatal("fixed notice dismissed")
	}
	if e := s.DismissAnnouncement(ctx, u, "node", 1, 101); e != nil {
		t.Fatal(e)
	}
	check(u, 102, 3)
	check("member", 102, 2)
	a := domain.Announcement{ID: "node", Revision: 1, Scope: "node", Targets: []string{node}, Start: 100}
	if e := s.SaveAnnouncement(ctx, a); e != nil {
		t.Fatal(e)
	}
	check(u, 103, 4)
	if s.DeleteAnnouncement(ctx, "node", 1) == nil {
		t.Fatal("stale edit")
	}
	if e := s.DeleteAnnouncement(ctx, "node", 2); e != nil {
		t.Fatal(e)
	}
	check(u, 104, 3)
}
