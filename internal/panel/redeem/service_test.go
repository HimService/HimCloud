package redeem_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/panel/redeem"
	"github.com/mycloud/mycloud/internal/panel/repository/sqlite"
)

func TestRedeemQuotaBonusAndSingleUsePerUser(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "panel.db"), 5000)
	if err != nil {
		t.Fatalf("開啟資料庫失敗: %v", err)
	}
	defer store.Close()

	now := time.Now().UTC()
	user := &domain.User{
		ID:             "u-1",
		Username:       "alice",
		Email:          "alice@example.com",
		PasswordHash:   "hash",
		Role:           domain.RoleUser,
		PlanID:         "plan-free",
		StorageLimitGB: 10,
		IsActive:       true,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := store.CreateUser(ctx, user); err != nil {
		t.Fatalf("建立使用者失敗: %v", err)
	}
	if err := store.CreateNode(ctx, &domain.Node{
		ID: "node-1", Name: "local", Status: domain.NodeStatusOnline, IsLocal: true, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("建立節點失敗: %v", err)
	}
	if err := store.CreateDrive(ctx, &domain.Drive{
		ID: "drv-1", OwnerUserID: user.ID, NodeID: "node-1", Name: "我的硬碟",
		QuotaBytes: 10 << 30, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("建立硬碟失敗: %v", err)
	}

	featMgr := features.NewManager(store)
	svc := redeem.NewService(store, featMgr)

	rc, err := svc.Create(ctx, "admin", redeem.CreateRequest{
		Code:    "BONUS50",
		Kind:    redeem.KindQuotaBonusGB,
		BonusGB: 50,
		MaxUses: 5,
	})
	if err != nil {
		t.Fatalf("建立兌換碼失敗: %v", err)
	}

	// 預設開關關閉時應拒絕兌換
	if _, err := svc.Redeem(ctx, user, rc.Code); err == nil {
		t.Fatal("兌換碼開關關閉時不應允許兌換")
	}

	// 開啟兌換碼開關
	s := featMgr.Get(ctx)
	s.Redeem.Enabled = true
	if _, err := featMgr.Save(ctx, s, false, false); err != nil {
		t.Fatalf("儲存開關失敗: %v", err)
	}

	msg, err := svc.Redeem(ctx, user, "bonus50")
	if err != nil {
		t.Fatalf("兌換失敗: %v", err)
	}
	if msg == "" {
		t.Fatal("應回傳兌換成功訊息")
	}

	drv, err := store.GetDriveByID(ctx, "drv-1")
	if err != nil {
		t.Fatalf("查詢硬碟失敗: %v", err)
	}
	wantQuota := int64(60) << 30
	if drv.QuotaBytes != wantQuota {
		t.Fatalf("硬碟配額應為 %d，實際為 %d", wantQuota, drv.QuotaBytes)
	}

	// 同帳號重複兌換同一序號必須被拒絕
	if _, err := svc.Redeem(ctx, user, "BONUS50"); err == nil {
		t.Fatal("同帳號不可重複兌換同一序號")
	}
}
