package sqlite

import (
	"context"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"strings"
	"testing"
)

func TestPlanRules(t *testing.T) {
	ctx := context.Background()
	s, u, n, d := setupTestStoreWithDrive(t, 1<<30)
	p, e := s.GetPlanByID(ctx, "plan-free")
	if e != nil {
		t.Fatal(e)
	}
	p.AllowPublicShare = true
	p.AllowSharedDrive = true
	p.Policy = domain.Policy{MaxShares: 1, MaxMembers: 1, MaxShared: 1, Strategy: "load"}
	if e = s.UpdatePlan(ctx, p); e != nil {
		t.Fatal(e)
	}
	p, e = s.GetPlanByID(ctx, p.ID)
	if e != nil || p.Policy.Strategy != "load" {
		t.Fatal(p, e)
	}
	for _, id := range []string{"a", "b"} {
		if e = s.CreateUser(ctx, &domain.User{ID: id, Username: id, Email: id + "@test", PlanID: p.ID, Role: domain.RoleUser}); e != nil {
			t.Fatal(e)
		}
		e = s.UpsertDriveMember(ctx, &domain.DriveMember{UserID: id, DriveID: d, Role: "viewer"})
		if id == "a" && e != nil || id == "b" && (e == nil || !strings.Contains(e.Error(), "plan_member_limit")) {
			t.Fatal(id, e)
		}
		e = s.CreateShare(ctx, &domain.ShareLink{ID: id, Token: id, DriveID: d, CreatedBy: u})
		if id == "a" && e != nil || id == "b" && (e == nil || !strings.Contains(e.Error(), "plan_link_limit")) {
			t.Fatal(id, e)
		}
	}
	if e = s.CreateDrive(ctx, &domain.Drive{ID: "extra", OwnerUserID: u, NodeID: n, IsShared: true}); e == nil || !strings.Contains(e.Error(), "plan_shared_limit") {
		t.Fatal(e)
	}
	if e = s.Provision(ctx, &domain.User{ID: "rollback", Username: "rollback", Email: "rollback@test", PlanID: p.ID, Role: domain.RoleUser}, &domain.Drive{ID: d, NodeID: n, OwnerUserID: "rollback"}); e == nil {
		t.Fatal("expected duplicate")
	}
	if _, e = s.GetUserByID(ctx, "rollback"); e != domain.ErrNotFound {
		t.Fatal(e)
	}
	p.Policy.MonthlyGB = 1
	if e = s.UpdatePlan(ctx, p); e != nil {
		t.Fatal(e)
	}
	if e = s.AddDailyUsage(ctx, u, 0, 1<<30); e != nil {
		t.Fatal(e)
	}
	if e = s.AddDailyUsage(ctx, u, 0, 1); e == nil {
		t.Fatal("monthly limit")
	}
	p.ID = "test"
	p.Name = "Test"
	if e = s.CreatePlan(ctx, p); e != nil {
		t.Fatal(e)
	}
}
