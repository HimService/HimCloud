package features

import (
	"context"
	"encoding/json"
	"errors"
	"net/mail"
	"strings"
	"sync"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/netutil"
)

const SettingKey = "feature_settings_v1"

// RegistrationSettings 控制自助註冊與邀請碼政策。
type RegistrationSettings struct {
	Enabled             bool     `json:"enabled"`
	RequireInvite       bool     `json:"require_invite"`
	DefaultPlanID       string   `json:"default_plan_id"`
	AutoCreateDrive     bool     `json:"auto_create_drive"`
	AllowedEmailDomains []string `json:"allowed_email_domains"`
	BlockedEmailDomains []string `json:"blocked_email_domains"`
}

// RemoteDownloadSettings 控制離線下載功能開關與安全限制。
type RemoteDownloadSettings struct {
	Enabled              bool     `json:"enabled"`
	MaxFileSizeMB        int64    `json:"max_file_size_mb"`        // 單檔上限（MiB），0 代表不額外限制（仍受方案單檔上限約束）
	MaxConcurrentPerUser int      `json:"max_concurrent_per_user"` // 每位使用者同時進行數上限
	TimeoutSeconds       int      `json:"timeout_seconds"`         // 單次下載逾時（秒）
	AllowedDomains       []string `json:"allowed_domains"`         // 允許下載網域白名單（空代表不限）
	BlockedDomains       []string `json:"blocked_domains"`         // 封鎖下載網域黑名單
	BlockPrivateIP       bool     `json:"block_private_ip"`        // SSRF 防護：封鎖私網／迴路 IP
	BatchEnabled         bool     `json:"batch_enabled"`           // 允許批次貼上多個連結
	AllowCustomHeaders   bool     `json:"allow_custom_headers"`    // 允許使用者自訂 HTTP Request Header（如 Authorization/Referer）
}

// SMTPSettings 控制外寄郵件伺服器設定（忘記密碼與系統通知）。
type SMTPSettings struct {
	Enabled       bool   `json:"enabled"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Username      string `json:"username"`
	Password      string `json:"password,omitempty"` // 讀取給前端時會清空，僅透過 HasPassword 提示是否已設定
	HasPassword   bool   `json:"has_password,omitempty"`
	From          string `json:"from"`
	UseTLS        bool   `json:"use_tls"`
	UseSTARTTLS   bool   `json:"use_starttls"`
	PublicBaseURL string `json:"public_base_url"`
}

// SecuritySettings 控制系統層級功能開關。
type SecuritySettings struct {
	PasswordResetEnabled bool `json:"password_reset_enabled"`
	InstantUploadEnabled bool `json:"instant_upload_enabled"`
	WebDAVEnabled        bool `json:"webdav_enabled"`
	S3Enabled            bool `json:"s3_enabled"`
	S3SigV4Enabled       bool `json:"s3_sigv4_enabled"` // 標準 AWS SigV4 + ListObjectsV2 + Multipart Upload
}

// MetricsSettings 控制 Prometheus /metrics 監控端點開關與存取保護。
type MetricsSettings struct {
	Enabled     bool   `json:"enabled"`
	BearerToken string `json:"bearer_token,omitempty"`
	HasToken    bool   `json:"has_token,omitempty"`
}

// IntegritySettings 控制物件完整性巡檢（Bit-Rot Scrubbing）與孤兒物件 GC。
type IntegritySettings struct {
	ScrubEnabled       bool `json:"scrub_enabled"`        // 定期 SHA-256 巡檢實體物件防 Bit-Rot
	ScrubIntervalHours int  `json:"scrub_interval_hours"` // 巡檢間隔小時數（預設 168 = 每週）
	OrphanGCEnabled    bool `json:"orphan_gc_enabled"`    // 自動清理磁碟孤兒物件
	OrphanGCGraceHours int  `json:"orphan_gc_grace_hours"` // 孤兒物件保護期（小時），避免誤刪剛上傳物件
}

// NotificationSettings 控制配額預警與事件驅動多通道通知。
type NotificationSettings struct {
	QuotaAlertEnabled      bool   `json:"quota_alert_enabled"`
	QuotaWarnPercent       int    `json:"quota_warn_percent"`
	QuotaCritPercent       int    `json:"quota_crit_percent"`
	EventWebhookEnabled    bool   `json:"event_webhook_enabled"`
	TelegramBotToken       string `json:"telegram_bot_token,omitempty"`
	HasTelegramToken       bool   `json:"has_telegram_token,omitempty"`
	TelegramChatID         string `json:"telegram_chat_id"`
	GenericWebhookURL      string `json:"generic_webhook_url"`
	NotifyOnRequestUpload  bool   `json:"notify_on_request_upload"`
	NotifyOnNodeOffline    bool   `json:"notify_on_node_offline"`
	NotifyOnIntegrityError bool   `json:"notify_on_integrity_error"`
}

// RedeemSettings 控制空間／方案兌換碼功能開關。
type RedeemSettings struct {
	Enabled bool `json:"enabled"`
}

// SearchSettings 控制檔案標籤與 SQLite FTS5 全文檢索。
type SearchSettings struct {
	TagsEnabled bool `json:"tags_enabled"`
	FTSEnabled  bool `json:"fts_enabled"`
}

// UISettings 控制多語系與 PWA 支援。
type UISettings struct {
	I18nEnabled   bool   `json:"i18n_enabled"`
	DefaultLocale string `json:"default_locale"`
	PWAEnabled    bool   `json:"pwa_enabled"`
}

// AuthExtensionSettings 控制 OIDC 單一登入與 WebAuthn Passkey 無密碼登入。
type AuthExtensionSettings struct {
	OIDCEnabled         bool   `json:"oidc_enabled"`
	OIDCProviderName    string `json:"oidc_provider_name"`
	OIDCIssuerURL       string `json:"oidc_issuer_url"`
	OIDCClientID        string `json:"oidc_client_id"`
	OIDCClientSecret    string `json:"oidc_client_secret,omitempty"`
	HasOIDCClientSecret bool   `json:"has_oidc_client_secret,omitempty"`
	OIDCAutoRegister    bool   `json:"oidc_auto_register"`
	PasskeyEnabled      bool   `json:"passkey_enabled"`
	PasskeyRPID         string `json:"passkey_rp_id"`
	PasskeyRPOrigin     string `json:"passkey_rp_origin"`
}

// ShareExtensionSettings 控制進階分享保護（浮水印與僅檢視禁止下載）。
type ShareExtensionSettings struct {
	WatermarkEnabled     bool   `json:"watermark_enabled"`
	DefaultWatermarkText string `json:"default_watermark_text"`
}

// MediaSettings 控制現代圖片格式與可選 FFmpeg 影片縮圖／轉碼外掛。
type MediaSettings struct {
	WebPEnabled         bool   `json:"webp_enabled"`
	FFmpegEnabled       bool   `json:"ffmpeg_enabled"`
	FFmpegPath          string `json:"ffmpeg_path"`
	HLSTranscodeEnabled bool   `json:"hls_transcode_enabled"`
}

// IntegrationSettings 控制可選外部整合（WOPI Office、ClamAV 掃毒、aria2 RPC）。
type IntegrationSettings struct {
	WOPIEnabled              bool   `json:"wopi_enabled"`
	WOPIServerURL            string `json:"wopi_server_url"`
	ClamAVEnabled            bool   `json:"clamav_enabled"`
	ClamAVAddr               string `json:"clamav_addr"`
	ClamAVQuarantineOnDetect bool   `json:"clamav_quarantine_on_detect"`
	Aria2Enabled             bool   `json:"aria2_enabled"`
	Aria2RPCURL              string `json:"aria2_rpc_url"`
	Aria2Secret              string `json:"aria2_secret,omitempty"`
	HasAria2Secret           bool   `json:"has_aria2_secret,omitempty"`
}

// AdvancedStorageSettings 控制 Node 靜態加密、多節點副本同步與外部 S3/R2 後端。
type AdvancedStorageSettings struct {
	AtRestEncryptionEnabled bool   `json:"at_rest_encryption_enabled"`
	ReplicationEnabled      bool   `json:"replication_enabled"`
	ReplicationFactor       int    `json:"replication_factor"`
	ExternalS3Enabled       bool   `json:"external_s3_enabled"`
	ExternalS3Endpoint      string `json:"external_s3_endpoint"`
	ExternalS3Bucket        string `json:"external_s3_bucket"`
	ExternalS3Region        string `json:"external_s3_region"`
	ExternalS3AccessKey     string `json:"external_s3_access_key"`
	ExternalS3SecretKey     string `json:"external_s3_secret_key,omitempty"`
	HasExternalS3Secret     bool   `json:"has_external_s3_secret,omitempty"`
}

// CloudflareSettings 控制 Cloudflare 免費隧道真實 IP 信任代理與 Turnstile 人機驗證防護。
type CloudflareSettings struct {
	TrustLocalCloudflared    bool     `json:"trust_local_cloudflared"`    // 自動信任本機 cloudflared 迴路 (127.0.0.1/32, ::1/128)
	TrustCloudflareCIDRs     bool     `json:"trust_cloudflare_cidrs"`     // 自動信任 Cloudflare 官方邊緣 IPv4/IPv6 網段
	ExtraTrustedProxies      []string `json:"extra_trusted_proxies"`      // 額外受信任代理 IP / CIDR（例如 Docker bridge 網段）
	TurnstileEnabled         bool     `json:"turnstile_enabled"`          // 啟用 Cloudflare Turnstile 人機驗證
	TurnstileSiteKey         string   `json:"turnstile_site_key"`         // 公開 Site Key
	TurnstileSecretKey       string   `json:"turnstile_secret_key,omitempty"` // 機密 Secret Key（讀取給前端時清空）
	HasTurnstileSecret       bool     `json:"has_turnstile_secret,omitempty"`
	TurnstileProtectLogin    bool     `json:"turnstile_protect_login"`
	TurnstileProtectRegister bool     `json:"turnstile_protect_register"`
	TurnstileProtectForgot   bool     `json:"turnstile_protect_forgot"`
	TurnstileProtectShare    bool     `json:"turnstile_protect_share"`
}

// ApplicationAPISettings 控制對外開發者 Application API 模式開關、公開文件與安全限流。
type ApplicationAPISettings struct {
	Enabled            bool `json:"enabled"`
	PublicDocsEnabled  bool `json:"public_docs_enabled"`
	RateLimitPerMinute int  `json:"rate_limit_per_minute"`
	RequireIPWhitelist bool `json:"require_ip_whitelist"`
}

// Settings 聚合所有可由管理員後台即時開關與限制的功能設定。
type Settings struct {
	Registration   RegistrationSettings    `json:"registration"`
	RemoteDownload RemoteDownloadSettings  `json:"remote_download"`
	SMTP           SMTPSettings            `json:"smtp"`
	Security       SecuritySettings        `json:"security"`
	Metrics        MetricsSettings         `json:"metrics"`
	Integrity      IntegritySettings       `json:"integrity"`
	Notifications  NotificationSettings    `json:"notifications"`
	Redeem         RedeemSettings          `json:"redeem"`
	Search         SearchSettings          `json:"search"`
	UI             UISettings              `json:"ui"`
	Auth           AuthExtensionSettings   `json:"auth"`
	Shares         ShareExtensionSettings  `json:"shares"`
	Media          MediaSettings           `json:"media"`
	Integrations   IntegrationSettings     `json:"integrations"`
	Storage        AdvancedStorageSettings `json:"storage"`
	Cloudflare     CloudflareSettings      `json:"cloudflare"`
	ApplicationAPI ApplicationAPISettings  `json:"application_api"`
}

// PublicSettings 為公開給前端登入／導覽列使用的非敏感功能開關子集。
type PublicSettings struct {
	RegistrationEnabled       bool   `json:"registration_enabled"`
	RegistrationRequireInvite bool   `json:"registration_require_invite"`
	PasswordResetEnabled      bool   `json:"password_reset_enabled"`
	RemoteDownloadEnabled     bool   `json:"remote_download_enabled"`
	RemoteDownloadMaxSizeMB   int64  `json:"remote_download_max_size_mb"`
	RemoteDownloadBatch       bool   `json:"remote_download_batch"`
	InstantUploadEnabled      bool   `json:"instant_upload_enabled"`
	WebDAVEnabled             bool   `json:"webdav_enabled"`
	S3Enabled                 bool   `json:"s3_enabled"`
	S3SigV4Enabled            bool   `json:"s3_sigv4_enabled"`
	RedeemEnabled             bool   `json:"redeem_enabled"`
	TagsEnabled               bool   `json:"tags_enabled"`
	FTSEnabled                bool   `json:"fts_enabled"`
	I18nEnabled               bool   `json:"i18n_enabled"`
	DefaultLocale             string `json:"default_locale"`
	PWAEnabled                bool   `json:"pwa_enabled"`
	OIDCEnabled               bool   `json:"oidc_enabled"`
	OIDCProviderName          string `json:"oidc_provider_name,omitempty"`
	PasskeyEnabled            bool   `json:"passkey_enabled"`
	WatermarkShareEnabled     bool   `json:"watermark_share_enabled"`
	WOPIEnabled               bool   `json:"wopi_enabled"`
	AtRestEncryptionEnabled   bool   `json:"at_rest_encryption_enabled"`
	ReplicationEnabled        bool   `json:"replication_enabled"`
	TurnstileEnabled          bool   `json:"turnstile_enabled"`
	TurnstileSiteKey          string `json:"turnstile_site_key,omitempty"`
	TurnstileProtectLogin     bool   `json:"turnstile_protect_login"`
	TurnstileProtectRegister  bool   `json:"turnstile_protect_register"`
	TurnstileProtectForgot   bool `json:"turnstile_protect_forgot"`
	TurnstileProtectShare    bool `json:"turnstile_protect_share"`
	ApplicationAPIEnabled    bool `json:"application_api_enabled"`
	ApplicationAPIPublicDocs bool `json:"application_api_public_docs"`
}

// DefaultSettings 回傳安全保守的系統預設開關。
func DefaultSettings() Settings {
	return Settings{
		Registration: RegistrationSettings{
			Enabled:             false,
			RequireInvite:       true,
			DefaultPlanID:       "plan-free",
			AutoCreateDrive:     true,
			AllowedEmailDomains: []string{},
			BlockedEmailDomains: []string{},
		},
		RemoteDownload: RemoteDownloadSettings{
			Enabled:              false,
			MaxFileSizeMB:        2048,
			MaxConcurrentPerUser: 2,
			TimeoutSeconds:       600,
			AllowedDomains:       []string{},
			BlockedDomains:       []string{},
			BlockPrivateIP:       true,
			BatchEnabled:         true,
			AllowCustomHeaders:   false,
		},
		SMTP: SMTPSettings{
			Enabled:     false,
			Port:        587,
			UseSTARTTLS: true,
		},
		Security: SecuritySettings{
			PasswordResetEnabled: false,
			InstantUploadEnabled: true,
			WebDAVEnabled:        true,
			S3Enabled:            true,
			S3SigV4Enabled:       false,
		},
		Metrics: MetricsSettings{
			Enabled: false,
		},
		Integrity: IntegritySettings{
			ScrubEnabled:       false,
			ScrubIntervalHours: 168,
			OrphanGCEnabled:    false,
			OrphanGCGraceHours: 24,
		},
		Notifications: NotificationSettings{
			QuotaAlertEnabled:      false,
			QuotaWarnPercent:       80,
			QuotaCritPercent:       95,
			EventWebhookEnabled:    false,
			NotifyOnRequestUpload:  true,
			NotifyOnNodeOffline:    true,
			NotifyOnIntegrityError: true,
		},
		Redeem: RedeemSettings{
			Enabled: false,
		},
		Search: SearchSettings{
			TagsEnabled: true,
			FTSEnabled:  true,
		},
		UI: UISettings{
			I18nEnabled:   true,
			DefaultLocale: "zh-TW",
			PWAEnabled:    true,
		},
		Auth: AuthExtensionSettings{
			OIDCEnabled:      false,
			OIDCProviderName: "SSO 單一登入",
			OIDCAutoRegister: false,
			PasskeyEnabled:   false,
		},
		Shares: ShareExtensionSettings{
			WatermarkEnabled:     false,
			DefaultWatermarkText: "MyCloud 機密預覽",
		},
		Media: MediaSettings{
			WebPEnabled:         true,
			FFmpegEnabled:       false,
			FFmpegPath:          "ffmpeg",
			HLSTranscodeEnabled: false,
		},
		Integrations: IntegrationSettings{
			WOPIEnabled:              false,
			ClamAVEnabled:            false,
			ClamAVAddr:               "127.0.0.1:3310",
			ClamAVQuarantineOnDetect: true,
			Aria2Enabled:             false,
		},
		Storage: AdvancedStorageSettings{
			AtRestEncryptionEnabled: false,
			ReplicationEnabled:      false,
			ReplicationFactor:       2,
			ExternalS3Enabled:       false,
			ExternalS3Region:        "auto",
		},
		Cloudflare: CloudflareSettings{
			TrustLocalCloudflared:    false,
			TrustCloudflareCIDRs:     false,
			ExtraTrustedProxies:      []string{},
			TurnstileEnabled:         false,
			TurnstileProtectLogin:    false,
			TurnstileProtectRegister: true,
			TurnstileProtectForgot:   true,
			TurnstileProtectShare:    false,
		},
		ApplicationAPI: ApplicationAPISettings{
			Enabled:            false,
			PublicDocsEnabled:  false,
			RateLimitPerMinute: 120,
			RequireIPWhitelist: false,
		},
	}
}

// Public 回傳不含任何密鑰的公開功能開關。
func (s Settings) Public() PublicSettings {
	return PublicSettings{
		RegistrationEnabled:       s.Registration.Enabled,
		RegistrationRequireInvite: s.Registration.RequireInvite,
		PasswordResetEnabled:      s.Security.PasswordResetEnabled && s.SMTP.Enabled,
		RemoteDownloadEnabled:     s.RemoteDownload.Enabled,
		RemoteDownloadMaxSizeMB:   s.RemoteDownload.MaxFileSizeMB,
		RemoteDownloadBatch:       s.RemoteDownload.Enabled && s.RemoteDownload.BatchEnabled,
		InstantUploadEnabled:      s.Security.InstantUploadEnabled,
		WebDAVEnabled:             s.Security.WebDAVEnabled,
		S3Enabled:                 s.Security.S3Enabled,
		S3SigV4Enabled:            s.Security.S3Enabled && s.Security.S3SigV4Enabled,
		RedeemEnabled:             s.Redeem.Enabled,
		TagsEnabled:               s.Search.TagsEnabled,
		FTSEnabled:                s.Search.FTSEnabled,
		I18nEnabled:               s.UI.I18nEnabled,
		DefaultLocale:             s.UI.DefaultLocale,
		PWAEnabled:                s.UI.PWAEnabled,
		OIDCEnabled:               s.Auth.OIDCEnabled,
		OIDCProviderName:          s.Auth.OIDCProviderName,
		PasskeyEnabled:            s.Auth.PasskeyEnabled,
		WatermarkShareEnabled:     s.Shares.WatermarkEnabled,
		WOPIEnabled:               s.Integrations.WOPIEnabled,
		AtRestEncryptionEnabled:   s.Storage.AtRestEncryptionEnabled,
		ReplicationEnabled:        s.Storage.ReplicationEnabled,
		TurnstileEnabled:          s.Cloudflare.TurnstileEnabled && strings.TrimSpace(s.Cloudflare.TurnstileSiteKey) != "" && strings.TrimSpace(s.Cloudflare.TurnstileSecretKey) != "",
		TurnstileSiteKey:          strings.TrimSpace(s.Cloudflare.TurnstileSiteKey),
		TurnstileProtectLogin:     s.Cloudflare.TurnstileProtectLogin,
		TurnstileProtectRegister:  s.Cloudflare.TurnstileProtectRegister,
		TurnstileProtectForgot:   s.Cloudflare.TurnstileProtectForgot,
		TurnstileProtectShare:    s.Cloudflare.TurnstileProtectShare,
		ApplicationAPIEnabled:    s.ApplicationAPI.Enabled,
		ApplicationAPIPublicDocs: s.ApplicationAPI.PublicDocsEnabled,
	}
}

// Masked 回傳適合管理員 UI 讀取的版本（隱藏明文密碼與各項第三方密鑰）。
func (s Settings) Masked() Settings {
	out := s
	if out.SMTP.Password != "" {
		out.SMTP.HasPassword = true
		out.SMTP.Password = ""
	}
	if out.Metrics.BearerToken != "" {
		out.Metrics.HasToken = true
		out.Metrics.BearerToken = ""
	}
	if out.Notifications.TelegramBotToken != "" {
		out.Notifications.HasTelegramToken = true
		out.Notifications.TelegramBotToken = ""
	}
	if out.Auth.OIDCClientSecret != "" {
		out.Auth.HasOIDCClientSecret = true
		out.Auth.OIDCClientSecret = ""
	}
	if out.Integrations.Aria2Secret != "" {
		out.Integrations.HasAria2Secret = true
		out.Integrations.Aria2Secret = ""
	}
	if out.Storage.ExternalS3SecretKey != "" {
		out.Storage.HasExternalS3Secret = true
		out.Storage.ExternalS3SecretKey = ""
	}
	if out.Cloudflare.TurnstileSecretKey != "" {
		out.Cloudflare.HasTurnstileSecret = true
		out.Cloudflare.TurnstileSecretKey = ""
	}
	return out
}

// NormalizeAndValidate 正規化欄位並驗證邊界條件。
func (s *Settings) NormalizeAndValidate() error {
	s.Registration.DefaultPlanID = strings.TrimSpace(s.Registration.DefaultPlanID)
	if s.Registration.DefaultPlanID == "" {
		s.Registration.DefaultPlanID = "plan-free"
	}
	s.Registration.AllowedEmailDomains = normalizeDomainList(s.Registration.AllowedEmailDomains)
	s.Registration.BlockedEmailDomains = normalizeDomainList(s.Registration.BlockedEmailDomains)

	if s.RemoteDownload.MaxFileSizeMB < 0 {
		return errors.New("離線下載單檔大小上限不可為負數")
	}
	if s.RemoteDownload.MaxConcurrentPerUser <= 0 {
		s.RemoteDownload.MaxConcurrentPerUser = 1
	}
	if s.RemoteDownload.MaxConcurrentPerUser > 20 {
		return errors.New("每位使用者同時離線下載上限不可超過 20")
	}
	if s.RemoteDownload.TimeoutSeconds < 30 {
		s.RemoteDownload.TimeoutSeconds = 30
	}
	if s.RemoteDownload.TimeoutSeconds > 7200 {
		return errors.New("離線下載逾時秒數不可超過 7200 秒")
	}
	s.RemoteDownload.AllowedDomains = normalizeDomainList(s.RemoteDownload.AllowedDomains)
	s.RemoteDownload.BlockedDomains = normalizeDomainList(s.RemoteDownload.BlockedDomains)

	s.SMTP.Host = strings.TrimSpace(s.SMTP.Host)
	s.SMTP.Username = strings.TrimSpace(s.SMTP.Username)
	s.SMTP.From = strings.TrimSpace(s.SMTP.From)
	s.SMTP.PublicBaseURL = strings.TrimRight(strings.TrimSpace(s.SMTP.PublicBaseURL), "/")
	if s.SMTP.Port <= 0 {
		s.SMTP.Port = 587
	}
	if s.SMTP.Port > 65535 {
		return errors.New("無效的 SMTP 連接埠")
	}
	if s.SMTP.Enabled {
		if s.SMTP.Host == "" || s.SMTP.From == "" {
			return errors.New("啟用 SMTP 時必須填寫伺服器主機與寄件者位址")
		}
		if _, err := mail.ParseAddress(s.SMTP.From); err != nil {
			return errors.New("SMTP 寄件者位址格式不正確")
		}
	}
	s.Metrics.BearerToken = strings.TrimSpace(s.Metrics.BearerToken)

	// Integrity 參數正規化
	if s.Integrity.ScrubIntervalHours <= 0 {
		s.Integrity.ScrubIntervalHours = 168
	}
	if s.Integrity.OrphanGCGraceHours < 0 {
		s.Integrity.OrphanGCGraceHours = 24
	}

	// Notifications 參數正規化
	if s.Notifications.QuotaWarnPercent <= 0 || s.Notifications.QuotaWarnPercent >= 100 {
		s.Notifications.QuotaWarnPercent = 80
	}
	if s.Notifications.QuotaCritPercent <= s.Notifications.QuotaWarnPercent || s.Notifications.QuotaCritPercent > 100 {
		s.Notifications.QuotaCritPercent = 95
	}
	s.Notifications.TelegramBotToken = strings.TrimSpace(s.Notifications.TelegramBotToken)
	s.Notifications.TelegramChatID = strings.TrimSpace(s.Notifications.TelegramChatID)
	s.Notifications.GenericWebhookURL = strings.TrimSpace(s.Notifications.GenericWebhookURL)

	// UI 語系正規化
	s.UI.DefaultLocale = strings.TrimSpace(s.UI.DefaultLocale)
	if s.UI.DefaultLocale != "zh-TW" && s.UI.DefaultLocale != "en-US" {
		s.UI.DefaultLocale = "zh-TW"
	}

	// Auth OIDC / Passkey 正規化
	s.Auth.OIDCProviderName = strings.TrimSpace(s.Auth.OIDCProviderName)
	if s.Auth.OIDCProviderName == "" {
		s.Auth.OIDCProviderName = "SSO 單一登入"
	}
	s.Auth.OIDCIssuerURL = strings.TrimRight(strings.TrimSpace(s.Auth.OIDCIssuerURL), "/")
	s.Auth.OIDCClientID = strings.TrimSpace(s.Auth.OIDCClientID)
	s.Auth.OIDCClientSecret = strings.TrimSpace(s.Auth.OIDCClientSecret)
	if s.Auth.OIDCEnabled && (s.Auth.OIDCIssuerURL == "" || s.Auth.OIDCClientID == "") {
		return errors.New("啟用 OIDC 單一登入時必須填寫 Issuer URL 與 Client ID")
	}
	s.Auth.PasskeyRPID = strings.TrimSpace(s.Auth.PasskeyRPID)
	s.Auth.PasskeyRPOrigin = strings.TrimRight(strings.TrimSpace(s.Auth.PasskeyRPOrigin), "/")

	// Media / Integrations / Storage 正規化
	// 僅允許安全白名單執行檔名，避免透過管理後台設定執行任意系統指令
	s.Media.FFmpegPath = strings.TrimSpace(s.Media.FFmpegPath)
	switch strings.ToLower(s.Media.FFmpegPath) {
	case "", "ffmpeg":
		s.Media.FFmpegPath = "ffmpeg"
	case "ffmpeg.exe":
		s.Media.FFmpegPath = "ffmpeg.exe"
	default:
		return errors.New("FFmpeg 路徑僅允許使用系統 PATH 中的 ffmpeg 或 ffmpeg.exe")
	}
	s.Integrations.WOPIServerURL = strings.TrimRight(strings.TrimSpace(s.Integrations.WOPIServerURL), "/")
	s.Integrations.ClamAVAddr = strings.TrimSpace(s.Integrations.ClamAVAddr)
	if s.Integrations.ClamAVAddr == "" {
		s.Integrations.ClamAVAddr = "127.0.0.1:3310"
	}
	s.Integrations.Aria2RPCURL = strings.TrimSpace(s.Integrations.Aria2RPCURL)
	if s.Storage.ReplicationFactor < 2 {
		s.Storage.ReplicationFactor = 2
	}
	if s.Storage.ReplicationFactor > 5 {
		s.Storage.ReplicationFactor = 5
	}
	s.Storage.ExternalS3Endpoint = strings.TrimRight(strings.TrimSpace(s.Storage.ExternalS3Endpoint), "/")
	s.Storage.ExternalS3Bucket = strings.TrimSpace(s.Storage.ExternalS3Bucket)
	s.Storage.ExternalS3Region = strings.TrimSpace(s.Storage.ExternalS3Region)
	if s.Storage.ExternalS3Region == "" {
		s.Storage.ExternalS3Region = "auto"
	}

	// Cloudflare 代理與 Turnstile 正規化與格式驗證
	s.Cloudflare.TurnstileSiteKey = strings.TrimSpace(s.Cloudflare.TurnstileSiteKey)
	s.Cloudflare.TurnstileSecretKey = strings.TrimSpace(s.Cloudflare.TurnstileSecretKey)
	cleanProxies := make([]string, 0, len(s.Cloudflare.ExtraTrustedProxies))
	seenProxy := make(map[string]struct{}, len(s.Cloudflare.ExtraTrustedProxies))
	for _, raw := range s.Cloudflare.ExtraTrustedProxies {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if _, dup := seenProxy[item]; dup {
			continue
		}
		seenProxy[item] = struct{}{}
		cleanProxies = append(cleanProxies, item)
	}
	if _, err := netutil.ParseCIDRList(cleanProxies); err != nil {
		return err
	}
	s.Cloudflare.ExtraTrustedProxies = cleanProxies
	if s.Cloudflare.TurnstileEnabled && (s.Cloudflare.TurnstileSiteKey == "" || s.Cloudflare.TurnstileSecretKey == "") {
		return errors.New("啟用 Cloudflare Turnstile 時必須填寫 Site Key 與 Secret Key")
	}

	// Application API 限流邊界正規化（0 代表不限流，上限 6000 req/min）
	if s.ApplicationAPI.RateLimitPerMinute < 0 {
		return errors.New("Application API 每分鐘限流不可為負數")
	}
	if s.ApplicationAPI.RateLimitPerMinute > 6000 {
		return errors.New("Application API 每分鐘限流不可超過 6000")
	}
	return nil
}

// IsEmailAllowed 檢查電子郵件網域是否符合註冊白名單與黑名單規範。
func (r RegistrationSettings) IsEmailAllowed(email string) bool {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(email)), "@")
	if len(parts) != 2 || parts[1] == "" {
		return false
	}
	return MatchDomainPolicy(parts[1], r.AllowedEmailDomains, r.BlockedEmailDomains)
}

// MatchDomainPolicy 依據白名單與黑名單判斷目標主機名稱是否允許（支援子網域匹配）。
func MatchDomainPolicy(host string, allowed, blocked []string) bool {
	h := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(host, ".")))
	if h == "" {
		return false
	}
	for _, b := range blocked {
		if domainMatches(h, b) {
			return false
		}
	}
	if len(allowed) == 0 {
		return true
	}
	for _, a := range allowed {
		if domainMatches(h, a) {
			return true
		}
	}
	return false
}

func domainMatches(host, pattern string) bool {
	p := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(pattern, "*.")))
	if p == "" {
		return false
	}
	return host == p || strings.HasSuffix(host, "."+p)
}

func normalizeDomainList(list []string) []string {
	seen := make(map[string]struct{}, len(list))
	out := make([]string, 0, len(list))
	for _, item := range list {
		v := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(item, "@")))
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// Manager 封裝功能開關的讀取、快取與持久化，供所有 Panel 服務共用。
type Manager struct {
	store  domain.Store
	mu     sync.RWMutex
	cached *Settings
}

// NewManager 建立功能開關管理器。
func NewManager(store domain.Store) *Manager {
	return &Manager{store: store}
}

// Get 取得目前生效的功能開關設定（未設定時回傳預設值）。
func (m *Manager) Get(ctx context.Context) Settings {
	m.mu.RLock()
	if m.cached != nil {
		cp := *m.cached
		m.mu.RUnlock()
		return cp
	}
	m.mu.RUnlock()

	s := DefaultSettings()
	if m.store != nil {
		if raw, ok, err := m.store.GetSetting(ctx, SettingKey); err == nil && ok && strings.TrimSpace(raw) != "" {
			_ = json.Unmarshal([]byte(raw), &s)
		}
	}
	_ = s.NormalizeAndValidate()

	m.mu.Lock()
	m.cached = &s
	m.mu.Unlock()
	return s
}

// Save 驗證並持久化功能開關；若未傳入新密碼／Token 則保留原本已儲存的機密值。
// 若對應的外部服務主機或端點 URL 已變更且未提供新密鑰，主動清除舊密鑰以防憑證外洩至新位址。
func (m *Manager) Save(ctx context.Context, next Settings, clearSMTPPassword, clearMetricsToken bool) (Settings, error) {
	prev := m.Get(ctx)
	smtpHostChanged := !strings.EqualFold(strings.TrimSpace(prev.SMTP.Host), strings.TrimSpace(next.SMTP.Host))
	if !clearSMTPPassword && next.SMTP.Password == "" && !smtpHostChanged {
		next.SMTP.Password = prev.SMTP.Password
	}
	if !clearMetricsToken && next.Metrics.BearerToken == "" {
		next.Metrics.BearerToken = prev.Metrics.BearerToken
	}
	if next.Notifications.TelegramBotToken == "" {
		next.Notifications.TelegramBotToken = prev.Notifications.TelegramBotToken
	}
	oidcIssuerChanged := strings.TrimRight(strings.TrimSpace(prev.Auth.OIDCIssuerURL), "/") != strings.TrimRight(strings.TrimSpace(next.Auth.OIDCIssuerURL), "/")
	if next.Auth.OIDCClientSecret == "" && !oidcIssuerChanged {
		next.Auth.OIDCClientSecret = prev.Auth.OIDCClientSecret
	}
	aria2URLChanged := strings.TrimSpace(prev.Integrations.Aria2RPCURL) != strings.TrimSpace(next.Integrations.Aria2RPCURL)
	if next.Integrations.Aria2Secret == "" && !aria2URLChanged {
		next.Integrations.Aria2Secret = prev.Integrations.Aria2Secret
	}
	s3EndpointChanged := strings.TrimRight(strings.TrimSpace(prev.Storage.ExternalS3Endpoint), "/") != strings.TrimRight(strings.TrimSpace(next.Storage.ExternalS3Endpoint), "/")
	if next.Storage.ExternalS3SecretKey == "" && !s3EndpointChanged {
		next.Storage.ExternalS3SecretKey = prev.Storage.ExternalS3SecretKey
	}
	if next.Cloudflare.TurnstileSecretKey == "" {
		next.Cloudflare.TurnstileSecretKey = prev.Cloudflare.TurnstileSecretKey
	}
	next.SMTP.HasPassword = false
	next.Metrics.HasToken = false
	next.Notifications.HasTelegramToken = false
	next.Auth.HasOIDCClientSecret = false
	next.Integrations.HasAria2Secret = false
	next.Storage.HasExternalS3Secret = false
	next.Cloudflare.HasTurnstileSecret = false

	if err := next.NormalizeAndValidate(); err != nil {
		return Settings{}, err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return Settings{}, err
	}
	if m.store != nil {
		if err := m.store.SetSetting(ctx, SettingKey, string(raw)); err != nil {
			return Settings{}, err
		}
	}
	m.mu.Lock()
	cp := next
	m.cached = &cp
	m.mu.Unlock()
	return next, nil
}
