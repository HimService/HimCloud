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

func TestRedeemTargetDriveAndTemporaryBenefitExpiry(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "panel.db"), 5000)
	if err != nil {
		t.Fatalf("開啟資料庫失敗: %v", err)
	}
	defer store.Close()

	now := time.Now().UTC()
	if err := store.CreatePlan(ctx, &domain.Plan{
		ID: "plan-vip-test", Name: "尊榮測試版", StorageLimitGB: 500, MaxFileSizeGB: 20, CreatedAt: now,
	}); err != nil {
		t.Fatalf("建立尊榮方案失敗: %v", err)
	}

	user := &domain.User{
		ID: "u-1", Username: "bob", Email: "bob@example.com", PasswordHash: "hash",
		Role: domain.RoleUser, PlanID: "plan-free", StorageLimitGB: 10, IsActive: true, CreatedAt: now, UpdatedAt: now,
	}
	otherUser := &domain.User{
		ID: "u-2", Username: "carol", Email: "carol@example.com", PasswordHash: "hash",
		Role: domain.RoleUser, PlanID: "plan-free", StorageLimitGB: 10, IsActive: true, CreatedAt: now, UpdatedAt: now,
	}
	_ = store.CreateUser(ctx, user)
	_ = store.CreateUser(ctx, otherUser)
	_ = store.CreateNode(ctx, &domain.Node{ID: "node-1", Name: "local", Status: domain.NodeStatusOnline, IsLocal: true, CreatedAt: now, UpdatedAt: now})
	_ = store.CreateDrive(ctx, &domain.Drive{ID: "drv-1", OwnerUserID: user.ID, NodeID: "node-1", Name: "硬碟 A", QuotaBytes: 10 << 30, CreatedAt: now, UpdatedAt: now})
	_ = store.CreateDrive(ctx, &domain.Drive{ID: "drv-2", OwnerUserID: user.ID, NodeID: "node-1", Name: "硬碟 B", QuotaBytes: 20 << 30, CreatedAt: now, UpdatedAt: now})
	_ = store.CreateDrive(ctx, &domain.Drive{ID: "drv-other", OwnerUserID: otherUser.ID, NodeID: "node-1", Name: "他人硬碟", QuotaBytes: 10 << 30, CreatedAt: now, UpdatedAt: now})

	featMgr := features.NewManager(store)
	s := featMgr.Get(ctx)
	s.Redeem.Enabled = true
	_, _ = featMgr.Save(ctx, s, false, false)

	svc := redeem.NewService(store, featMgr)

	// 建立 7 天限時空間加成 +30 GB 兌換碼
	if _, err := svc.Create(ctx, "admin", redeem.CreateRequest{
		Code: "TEMP30", Kind: redeem.KindQuotaBonusGB, BonusGB: 30, MaxUses: 1, BenefitDays: 7,
	}); err != nil {
		t.Fatalf("建立限時空間兌換碼失敗: %v", err)
	}

	// 指定他人硬碟應失敗，且不得消耗兌換碼次數
	if _, err := svc.RedeemWithOptions(ctx, user, "TEMP30", "drv-other"); err == nil {
		t.Fatal("不應允許套用至他人硬碟")
	}

	// 改指定自己擁有的 drv-2 應成功
	if _, err := svc.RedeemWithOptions(ctx, user, "TEMP30", "drv-2"); err != nil {
		t.Fatalf("指定 drv-2 兌換失敗: %v", err)
	}

	// 驗證 drv-2 配額增加為 50 GB，drv-1 維持 10 GB
	drv1, _ := store.GetDriveByID(ctx, "drv-1")
	drv2, _ := store.GetDriveByID(ctx, "drv-2")
	if drv1.QuotaBytes != 10<<30 || drv2.QuotaBytes != 50<<30 {
		t.Fatalf("硬碟配額不如預期: drv1=%d, drv2=%d", drv1.QuotaBytes, drv2.QuotaBytes)
	}

	// 建立 14 天限時方案升級兌換碼並兌換
	if _, err := svc.Create(ctx, "admin", redeem.CreateRequest{
		Code: "PRO14", Kind: redeem.KindPlanUpgrade, PlanID: "plan-vip-test", MaxUses: 1, BenefitDays: 14,
	}); err != nil {
		t.Fatalf("建立限時方案兌換碼失敗: %v", err)
	}
	if _, err := svc.RedeemWithOptions(ctx, user, "PRO14", ""); err != nil {
		t.Fatalf("兌換限時方案失敗: %v", err)
	}

	// 驗證 GetUserSummary 清楚拆解永久 vs 暫時空間與方案狀態
	summary, err := svc.GetUserSummary(ctx, user)
	if err != nil {
		t.Fatalf("取得摘要失敗: %v", err)
	}
	if !summary.Plan.IsTemporary || summary.Plan.CurrentPlan == nil || summary.Plan.CurrentPlan.ID != "plan-vip-test" {
		t.Fatalf("預期目前為限時尊榮方案，實際: %+v", summary.Plan)
	}
	if summary.Plan.PermanentPlan == nil || summary.Plan.PermanentPlan.ID != "plan-free" {
		t.Fatalf("預期永久基礎方案為 plan-free，實際: %+v", summary.Plan.PermanentPlan)
	}
	if len(summary.Records) != 2 {
		t.Fatalf("預期有 2 筆兌換明細，實際: %d", len(summary.Records))
	}

	// 模擬 8 天後：限時空間應收回，限時方案尚未到期
	reverted, err := svc.RevertExpiredBenefits(ctx, now.Add(8*24*time.Hour))
	if err != nil || reverted != 1 {
		t.Fatalf("預期 8 天後收回 1 筆空間加成，實際 reverted=%d err=%v", reverted, err)
	}
	drv2After, _ := store.GetDriveByID(ctx, "drv-2")
	if drv2After.QuotaBytes != 20<<30 {
		t.Fatalf("限時空間到期後 drv-2 應恢復 20 GB，實際為 %d", drv2After.QuotaBytes)
	}

	// 模擬 15 天後：限時方案應自動恢復為 plan-free
	reverted2, err := svc.RevertExpiredBenefits(ctx, now.Add(15*24*time.Hour))
	if err != nil || reverted2 != 1 {
		t.Fatalf("預期 15 天後收回 1 筆方案升級，實際 reverted=%d err=%v", reverted2, err)
	}
	uAfter, _ := store.GetUserByID(ctx, user.ID)
	if uAfter.PlanID != "plan-free" {
		t.Fatalf("限時方案到期後應恢復為 plan-free，實際為 %s", uAfter.PlanID)
	}
}
