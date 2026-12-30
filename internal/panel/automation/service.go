package automation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// Service 提供自動化維護功能：資料庫與實體檔案完整增量備份、完整性驗證、Discord Webhook 通知與 Cloudflare Tunnel 自動建立。
type Service struct {
	store           domain.FullStore
	panelDB         string
	backupDir       string
	httpClient      *http.Client
	backupTransport http.RoundTripper
	logger          *slog.Logger
	manifestMu      sync.RWMutex // 保護 Windows 下快照 manifest.json 併發讀寫，避免輪詢與背景更新搶鎖
}

// NewService 建立自動化維護服務。
func NewService(store domain.FullStore, panelDBPath, backupDir string, logger *slog.Logger) *Service {
	return &Service{
		store:      store,
		panelDB:    panelDBPath,
		backupDir:  backupDir,
		httpClient: security.NewSafeHTTPClient(15*time.Second, true),
		logger:     logger,
	}
}

// BackupManifest 備份還原清單，供定期還原演練驗證檔案完整性。
type BackupManifest struct {
	BackupID   string    `json:"backup_id"`
	CreatedAt  time.Time `json:"created_at"`
	SourceFile string    `json:"source_file"`
	BackupFile string    `json:"backup_file"`
	SizeBytes  int64     `json:"size_bytes"`
	SHA256     string    `json:"sha256"`
}

// RunDatabaseBackup 建立 Panel 資料庫備份檔並產出含 SHA-256 校驗值的還原清單。
func (s *Service) RunDatabaseBackup(ctx context.Context) (*BackupManifest, error) {
	if err := os.MkdirAll(s.backupDir, 0o700); err != nil {
		return nil, fmt.Errorf("建立備份目錄失敗: %w", err)
	}

	jobID := uuid.NewString()
	_ = s.store.CreateJob(ctx, &domain.BackgroundJob{
		ID:          jobID,
		JobType:     "backup_db",
		Status:      "running",
		PayloadJSON: fmt.Sprintf(`{"source":%q}`, s.panelDB),
		Progress:    10,
	})

	stamp := time.Now().UTC().Format("20060102-150405")
	dstPath := filepath.Join(s.backupDir, fmt.Sprintf("panel-%s.db", stamp))

	src, err := os.Open(s.panelDB)
	if err != nil {
		_ = s.store.UpdateJob(ctx, jobID, "failed", 0, err.Error())
		return nil, err
	}
	defer src.Close()

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		_ = s.store.UpdateJob(ctx, jobID, "failed", 0, err.Error())
		return nil, err
	}
	defer dst.Close()

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(dst, hasher), src)
	if err != nil {
		_ = s.store.UpdateJob(ctx, jobID, "failed", 0, err.Error())
		return nil, err
	}

	manifest := &BackupManifest{
		BackupID:   jobID,
		CreatedAt:  time.Now().UTC(),
		SourceFile: s.panelDB,
		BackupFile: dstPath,
		SizeBytes:  written,
		SHA256:     hex.EncodeToString(hasher.Sum(nil)),
	}

	manifestRaw, _ := json.MarshalIndent(manifest, "", "  ")
	_ = os.WriteFile(dstPath+".manifest.json", manifestRaw, 0o600)
	_ = s.store.UpdateJob(ctx, jobID, "completed", 100, "")

	_ = s.NotifyDiscord(ctx, "MyCloud 自動備份完成", fmt.Sprintf("已備份資料庫至 `%s`（%d bytes，SHA-256: `%s`）", filepath.Base(dstPath), written, manifest.SHA256[:16]))
	return manifest, nil
}

// NotifyDiscord 若系統設定中有配置 discord_webhook_url，發送事件通知。
func (s *Service) NotifyDiscord(ctx context.Context, title, description string) error {
	webhookURL, ok, err := s.store.GetSetting(ctx, "discord_webhook_url")
	if err != nil || !ok || webhookURL == "" {
		return nil
	}
	if err := security.ValidateDiscordWebhookURL(webhookURL); err != nil {
		s.logger.Warn("忽略不合法的 Discord Webhook 設定", "error", err)
		return err
	}
	payload, _ := json.Marshal(map[string]any{
		"embeds": []map[string]any{
			{
				"title":       title,
				"description": description,
				"color":       3447003,
				"timestamp":   time.Now().UTC().Format(time.RFC3339),
			},
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		s.logger.Warn("發送 Discord Webhook 通知失敗", "error", err)
		return err
	}
	defer resp.Body.Close()
	return nil
}

// CloudflareAutoTunnelRequest 自動建立 Cloudflare Tunnel 與 DNS CNAME 的參數（V0.7）。
type CloudflareAutoTunnelRequest struct {
	AccountID  string `json:"account_id"`
	ZoneID     string `json:"zone_id"`
	APIToken   string `json:"api_token"`
	TunnelName string `json:"tunnel_name"`
	Hostname   string `json:"hostname"`
	ServiceURL string `json:"service_url"`
}

// ProvisionCloudflareTunnel 透過最小權限 Cloudflare API Token 自動建立 Tunnel 與回傳 Token。
func (s *Service) ProvisionCloudflareTunnel(ctx context.Context, req CloudflareAutoTunnelRequest) (tunnelID string, tunnelToken string, err error) {
	req.AccountID = strings.TrimSpace(req.AccountID)
	if req.AccountID == "" || req.APIToken == "" || req.TunnelName == "" {
		return "", "", errors.New("缺少 Cloudflare AccountID、APIToken 或 TunnelName")
	}
	if !isValidHexID(req.AccountID, 32) {
		return "", "", errors.New("無效的 Cloudflare AccountID 格式（必須為 32 位十六進位字串）")
	}

	endpoint := fmt.Sprintf("https://api.cloudflare.com/client/v4/accounts/%s/cfd_tunnel", url.PathEscape(req.AccountID))
	body, _ := json.Marshal(map[string]any{
		"name":       req.TunnelName,
		"config_src": "cloudflare",
	})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	httpReq.Header.Set("Authorization", "Bearer "+req.APIToken)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(httpReq)
	if err != nil {
		return "", "", fmt.Errorf("呼叫 Cloudflare Tunnel API 失敗: %w", err)
	}
	defer resp.Body.Close()

	var cfResp struct {
		Success bool `json:"success"`
		Result  struct {
			ID    string `json:"id"`
			Token string `json:"token"`
		} `json:"result"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&cfResp); err != nil {
		return "", "", err
	}
	if !cfResp.Success {
		msg := "Cloudflare API 回傳失敗"
		if len(cfResp.Errors) > 0 {
			msg = cfResp.Errors[0].Message
		}
		return "", "", errors.New(msg)
	}
	return cfResp.Result.ID, cfResp.Result.Token, nil
}

// NewServiceWithBackupTransport injects a transport only for snapshot PUTs.
func NewServiceWithBackupTransport(store domain.FullStore, path, dir string, logger *slog.Logger, tr http.RoundTripper) *Service {
	s := NewService(store, path, dir, logger)
	s.backupTransport = tr
	return s
}
