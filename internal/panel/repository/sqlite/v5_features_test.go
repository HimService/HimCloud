package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
)

func TestV5FeaturesStore(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "panel.db"), 5000)
	if err != nil {
		t.Fatalf("開啟 SQLite 失敗: %v", err)
	}
	defer store.Close()

	now := time.Now().UTC()
	user := &domain.User{
		ID: uuid.NewString(), Username: "tester", Email: "tester@example.com",
		PasswordHash: "hash", Role: domain.RoleUser, PlanID: "plan-free",
		StorageLimitGB: 10, IsActive: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateUser(ctx, user); err != nil {
		t.Fatalf("建立使用者失敗: %v", err)
	}

	// 1. 邀請碼建立與消耗（max_uses=1）
	inv := &domain.InviteCode{
		ID: uuid.NewString(), Code: "WELCOME2026", PlanID: "plan-basic", MaxUses: 1,
		Note: "測試邀請", CreatedBy: user.ID, CreatedAt: now,
	}
	if err := store.CreateInviteCode(ctx, inv); err != nil {
		t.Fatalf("建立邀請碼失敗: %v", err)
	}
	gotInv, err := store.ConsumeInviteCode(ctx, "welcome2026", now)
	if err != nil || gotInv.UsedCount != 1 {
		t.Fatalf("消耗邀請碼失敗: inv=%+v err=%v", gotInv, err)
	}
	if _, err := store.ConsumeInviteCode(ctx, "WELCOME2026", now); err == nil {
		t.Fatal("已達使用上限的邀請碼不應能再次消耗")
	}

	// 2. 2FA 救援碼取代與一次性消耗
	if err := store.ReplaceTOTPRecoveryCodes(ctx, user.ID, []string{"h1", "h2"}); err != nil {
		t.Fatalf("寫入救援碼失敗: %v", err)
	}
	if cnt, _ := store.CountTOTPRecoveryCodes(ctx, user.ID); cnt != 2 {
		t.Fatalf("預期 2 組救援碼，實際 %d", cnt)
	}
	ok, err := store.ConsumeTOTPRecoveryCode(ctx, user.ID, "h1")
	if err != nil || !ok {
		t.Fatalf("首次消耗救援碼應成功: ok=%v err=%v", ok, err)
	}
	ok, _ = store.ConsumeTOTPRecoveryCode(ctx, user.ID, "h1")
	if ok {
		t.Fatal("救援碼不可重複消耗")
	}

	// 3. API Key Scopes 與到期日
	exp := now.Add(time.Hour)
	ak := &domain.APIKey{
		ID: uuid.NewString(), UserID: user.ID, Name: "webdav-only",
		Prefix: "mc_test", KeyHash: "hash-key-1", Scopes: []string{"webdav", "read"},
		DriveID: "drive-1", ExpiresAt: &exp, CreatedAt: now,
	}
	if err := store.CreateAPIKey(ctx, ak); err != nil {
		t.Fatalf("建立 API Key 失敗: %v", err)
	}
	gotKey, err := store.GetAPIKeyByHash(ctx, "hash-key-1")
	if err != nil || !gotKey.HasScope("webdav") || gotKey.HasScope("s3") || gotKey.DriveID != "drive-1" {
		t.Fatalf("讀取 API Key 權限不符: %+v err=%v", gotKey, err)
	}

	// 4. 密碼重設 Token 一次性消耗
	rt := &domain.PasswordResetToken{
		ID: uuid.NewString(), UserID: user.ID, TokenHash: "reset-hash",
		ExpiresAt: now.Add(30 * time.Minute), CreatedAt: now,
	}
	if err := store.CreatePasswordReset(ctx, rt); err != nil {
		t.Fatalf("建立重設憑證失敗: %v", err)
	}
	if _, err := store.ConsumePasswordReset(ctx, "reset-hash", now); err != nil {
		t.Fatalf("消耗重設憑證失敗: %v", err)
	}
	if _, err := store.ConsumePasswordReset(ctx, "reset-hash", now); err == nil {
		t.Fatal("重設憑證不可重複使用")
	}
}
