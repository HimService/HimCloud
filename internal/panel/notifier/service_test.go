package notifier_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/panel/mailer"
	"github.com/mycloud/mycloud/internal/panel/notifier"
	"github.com/mycloud/mycloud/internal/panel/repository/sqlite"
)

type stubMailer struct {
	sent []mailer.Message
}

func (m *stubMailer) Send(_ context.Context, _ features.SMTPSettings, msg mailer.Message) error {
	m.sent = append(m.sent, msg)
	return nil
}

func TestCheckQuotaAlertsDeduplication(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "panel.db"), 5000)
	if err != nil {
		t.Fatalf("開啟資料庫失敗: %v", err)
	}
	defer store.Close()

	now := time.Now().UTC()
	_ = store.CreateUser(ctx, &domain.User{
		ID: "u-1", Username: "carol", Email: "carol@example.com", PasswordHash: "x", Role: domain.RoleUser, PlanID: "plan-free", IsActive: true, CreatedAt: now, UpdatedAt: now,
	})
	_ = store.CreateNode(ctx, &domain.Node{ID: "node-1", Name: "local", Status: domain.NodeStatusOnline, IsLocal: true, CreatedAt: now, UpdatedAt: now})
	_ = store.CreateDrive(ctx, &domain.Drive{
		ID: "drv-1", OwnerUserID: "u-1", NodeID: "node-1", Name: "主硬碟",
		QuotaBytes: 1000, UsedBytes: 850, CreatedAt: now, UpdatedAt: now,
	})

	featMgr := features.NewManager(store)
	s := featMgr.Get(ctx)
	s.Notifications.QuotaAlertEnabled = true
	s.Notifications.QuotaWarnPercent = 80
	s.Notifications.QuotaCritPercent = 95
	s.SMTP.Enabled = true
	s.SMTP.Host = "smtp.example.com"
	s.SMTP.From = "MyCloud <noreply@example.com>"
	if _, err := featMgr.Save(ctx, s, false, false); err != nil {
		t.Fatalf("儲存設定失敗: %v", err)
	}

	sm := &stubMailer{}
	svc := notifier.NewService(store, featMgr, sm, nil)

	if n := svc.CheckQuotaAlerts(ctx); n != 1 {
		t.Fatalf("首次檢查應發送 1 則配額預警，實際為 %d", n)
	}
	if len(sm.sent) != 1 {
		t.Fatalf("應寄出 1 封警告信，實際為 %d", len(sm.sent))
	}
	// 同日再次檢查應被去重，不可重複寄信
	if n := svc.CheckQuotaAlerts(ctx); n != 0 {
		t.Fatalf("同日重複檢查不應再寄送預警，實際為 %d", n)
	}
}
