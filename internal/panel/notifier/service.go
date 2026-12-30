package notifier

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/panel/mailer"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// Event 代表一筆系統事件通知。
type Event struct {
	Type     string         `json:"type"` // quota_warn | quota_crit | request_upload | node_offline | integrity_error | test
	Title    string         `json:"title"`
	Message  string         `json:"message"`
	UserID   string         `json:"user_id,omitempty"`
	Email    string         `json:"email,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
	SentAt   time.Time      `json:"sent_at"`
}

// Service 統一管理配額預警與事件驅動多通道通知（SMTP / Telegram / 通用 Webhook）。
type Service struct {
	store      domain.FullStore
	featMgr    *features.Manager
	mailSender mailer.Sender
	httpClient *http.Client
	logger     *slog.Logger
}

// NewService 建立通知服務。
func NewService(store domain.FullStore, featMgr *features.Manager, mailSender mailer.Sender, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:      store,
		featMgr:    featMgr,
		mailSender: mailSender,
		httpClient: security.NewSafeHTTPClient(10*time.Second, true),
		logger:     logger,
	}
}

// Notify 根據管理員功能開關將事件派送至已啟用的通知管道（SMTP / Telegram / 通用 Webhook）。
func (s *Service) Notify(ctx context.Context, ev Event) error {
	if ev.SentAt.IsZero() {
		ev.SentAt = time.Now().UTC()
	}
	cfg := s.featMgr.Get(ctx)
	var errs []string

	// 1. SMTP 郵件通知（若提供收件 Email 且 SMTP 已啟用）
	if ev.Email != "" && cfg.SMTP.Enabled && s.mailSender != nil {
		if err := s.mailSender.Send(ctx, cfg.SMTP, mailer.Message{
			To:      ev.Email,
			Subject: "[MyCloud] " + ev.Title,
			Body:    ev.Message + "\n\n時間（UTC）：" + ev.SentAt.Format(time.RFC3339),
		}); err != nil {
			errs = append(errs, "smtp: "+err.Error())
		}
	}

	// 2. 事件 Webhook 與 Telegram（僅在開啟 event_webhook_enabled 或測試事件時發送）
	if cfg.Notifications.EventWebhookEnabled || ev.Type == "test" {
		if cfg.Notifications.TelegramBotToken != "" && cfg.Notifications.TelegramChatID != "" {
			if err := s.sendTelegram(ctx, cfg.Notifications.TelegramBotToken, cfg.Notifications.TelegramChatID, ev); err != nil {
				errs = append(errs, "telegram: "+err.Error())
			}
		}
		if ev.Type == "protection" {
			if endpoint := os.Getenv("MYCLOUD_PROTECTION_DISCORD"); strings.HasPrefix(endpoint, "https://discord.com/api/webhooks/") {
				if e := s.postJSON(ctx, endpoint, map[string]any{"content": ev.Title + "\n" + ev.Message, "allowed_mentions": map[string]any{"parse": []string{}}}, true); e != nil {
					errs = append(errs, "Discord delivery failed")
				}
			}
		}
		if cfg.Notifications.GenericWebhookURL != "" {
			if err := s.sendWebhook(ctx, cfg.Notifications.GenericWebhookURL, ev); err != nil {
				errs = append(errs, "webhook: "+err.Error())
			}
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("部分通知發送失敗: %s", strings.Join(errs, "; "))
	}
	return nil
}

// CheckQuotaAlerts 檢查所有硬碟用量，達警告／嚴重閾值時發送去重預警通知。
func (s *Service) CheckQuotaAlerts(ctx context.Context) int {
	cfg := s.featMgr.Get(ctx)
	if !cfg.Notifications.QuotaAlertEnabled {
		return 0
	}
	drives, err := s.store.ListAllDrives(ctx)
	if err != nil {
		s.logger.Warn("配額預警掃描硬碟失敗", "error", err)
		return 0
	}
	periodKey := time.Now().UTC().Format("2006-01-02")
	sent := 0
	for _, d := range drives {
		if d.QuotaBytes <= 0 {
			continue
		}
		usedTotal := d.UsedBytes + d.ReservedBytes + d.TrashBytes + d.VersionBytes
		pct := int((usedTotal * 100) / d.QuotaBytes)
		level := ""
		if pct >= cfg.Notifications.QuotaCritPercent {
			level = "crit"
		} else if pct >= cfg.Notifications.QuotaWarnPercent {
			level = "warn"
		}
		if level == "" {
			continue
		}
		already, err := s.store.HasQuotaAlertSent(ctx, d.ID, level, periodKey)
		if err != nil || already {
			continue
		}
		user, err := s.store.GetUserByID(ctx, d.OwnerUserID)
		if err != nil {
			continue
		}
		title := fmt.Sprintf("硬碟空間預警：%s 已使用 %d%%", d.Name, pct)
		msg := fmt.Sprintf("您好 %s：\n您的硬碟「%s」目前空間使用率已達 %d%%（警戒門檻 %d%%），請適時清理垃圾桶或升級儲存方案以免影響上傳。",
			user.Username, d.Name, pct, cfg.Notifications.QuotaWarnPercent)
		_ = s.Notify(ctx, Event{
			Type:    "quota_" + level,
			Title:   title,
			Message: msg,
			UserID:  user.ID,
			Email:   user.Email,
			Metadata: map[string]any{
				"drive_id":     d.ID,
				"drive_name":   d.Name,
				"used_percent": pct,
			},
		})
		_ = s.store.RecordQuotaAlertSent(ctx, d.ID, level, periodKey, time.Now().UTC())
		sent++
	}
	return sent
}

func (s *Service) sendTelegram(ctx context.Context, token, chatID string, ev Event) error {
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", token)
	payload := map[string]any{
		"chat_id": chatID,
		"text":    fmt.Sprintf("【MyCloud】%s\n%s", ev.Title, ev.Message),
	}
	return s.postJSON(ctx, endpoint, payload, false)
}

func (s *Service) sendWebhook(ctx context.Context, targetURL string, ev Event) error {
	// 針對使用者自訂 Webhook 套用 SSRF 檢查，防止透過通知設定探測內網
	if err := security.ValidateExternalURL(targetURL, false); err != nil {
		return err
	}
	return s.postJSON(ctx, targetURL, ev, true)
}

func (s *Service) postJSON(ctx context.Context, endpoint string, payload any, _ bool) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}
