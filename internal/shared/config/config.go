package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// AppMode 定義 MyCloud 的三種執行模式。
type AppMode string

const (
	ModeAllInOne AppMode = "all-in-one"
	ModePanel    AppMode = "panel"
	ModeNode     AppMode = "node"
)

// TransferMode 定義檔案傳輸模式，避免系統與單一傳輸通道過度綁定。
type TransferMode string

const (
	TransferModeCloudflare TransferMode = "cloudflare"
	TransferModeDirect     TransferMode = "direct"
	TransferModeCustom     TransferMode = "custom"
)

// 預設系統常數，集中管理以避免程式碼中出現魔法數字。
const (
	DefaultAppName            = "MyCloud"
	DefaultAppPort            = 8080
	DefaultAppHost            = "0.0.0.0"
	DefaultLocale             = "zh-TW"
	DefaultTimezone           = "Asia/Taipei"
	DefaultStorageLimitGB     = 100
	DefaultStorageReservedGB  = 5
	DefaultUploadChunkSizeMB  = 16
	DefaultUploadConcurrency  = 4
	DefaultUploadSessionHours = 48
	DefaultSessionTTLHours    = 168 // 7 天
	DefaultSQLiteBusyMS       = 5000
	DefaultNodeName           = "local-node"
	DefaultNodeRegion         = "Default"
	DefaultPluginsDir         = "plugins"
	DefaultPluginTimeoutSec   = 15
	DefaultPluginMaxRestarts  = 5
)

// Config 為 MyCloud 全域設定結構，支援 YAML 設定檔與環境變數覆寫。
type Config struct {
	App      AppConfig      `yaml:"app"`
	Database DatabaseConfig `yaml:"database"`
	Security SecurityConfig `yaml:"security"`
	Transfer TransferConfig `yaml:"transfer"`
	Node     NodeConfig     `yaml:"node"`
	Plugins  PluginsConfig  `yaml:"plugins"`
	Log      LogConfig      `yaml:"log"`
}

// PluginsConfig Panel 插件系統設定（支援 Config 驅動與環境變數覆寫）。
type PluginsConfig struct {
	Enabled        bool   `yaml:"enabled"`          // 是否啟用 Panel 插件子系統
	Dir            string `yaml:"dir"`              // 插件掃描根目錄（預設 plugins）
	CallTimeoutSec int    `yaml:"call_timeout_sec"` // 單次 RPC 呼叫逾時秒數
	MaxRestarts    int    `yaml:"max_restarts"`     // 連續崩潰熔斷上限
}

// AppConfig 應用程式基本設定。
type AppConfig struct {
	Name        string  `yaml:"name"`
	Mode        AppMode `yaml:"mode"`
	Host        string  `yaml:"host"`
	Port        int     `yaml:"port"`
	PublicURL   string  `yaml:"public_url"`
	Timezone    string  `yaml:"timezone"`
	Locale      string  `yaml:"locale"`
	WebDistDir  string  `yaml:"web_dist_dir"`
	DataDir     string  `yaml:"data_dir"`
	AllowSignUp bool    `yaml:"allow_sign_up"`
}

// DatabaseConfig Panel 資料庫設定，預留未來 PostgreSQL 擴充欄位。
type DatabaseConfig struct {
	Driver       string `yaml:"driver"` // sqlite | postgres
	PanelDBPath  string `yaml:"panel_db_path"`
	DSN          string `yaml:"dsn"`
	BusyTimeoutM int    `yaml:"busy_timeout_ms"`
}

// SecurityConfig 認證、Session 與傳輸憑證安全設定。
type SecurityConfig struct {
	SigningSecret    string   `yaml:"signing_secret"`
	SessionTTLHours  int      `yaml:"session_ttl_hours"`
	CookieSecure     bool     `yaml:"cookie_secure"`
	DefaultQuotaGB   int64    `yaml:"default_quota_gb"`
	LoginMaxAttempts int      `yaml:"login_max_attempts"`
	LoginWindowSec   int      `yaml:"login_window_sec"`
	TrustedProxies   []string `yaml:"trusted_proxies"`
	SetupToken       string   `yaml:"setup_token"`
	AllowedOrigins   []string `yaml:"allowed_origins"`
}

// TransferConfig 傳輸策略設定。
type TransferConfig struct {
	Mode              TransferMode `yaml:"mode"`
	ChunkSizeMB       int          `yaml:"chunk_size_mb"`
	Concurrency       int          `yaml:"concurrency"`
	UploadSessionHrs  int          `yaml:"upload_session_hours"`
	DownloadTicketSec int          `yaml:"download_ticket_sec"`
	PreviewImageSec   int          `yaml:"preview_image_sec"`
	PreviewMediaSec   int          `yaml:"preview_media_sec"`
	UploadTicketSec   int          `yaml:"upload_ticket_sec"`
}

// NodeConfig 儲存節點相關設定（All-in-One 內建節點與獨立 Node 啟動 Bootstrap 皆使用）。
// 獨立 Node 的業務設定（名稱、地區、對外網址、容量上限、傳輸模式）由 Panel 資料庫統一管理並透過 WSS 下發至 node.db。
type NodeConfig struct {
	ID                 string            `yaml:"id"`
	Name               string            `yaml:"name"`
	Region             string            `yaml:"region"`
	PanelURL           string            `yaml:"panel_url"`
	PanelViaCloudflare bool              `yaml:"panel_via_cloudflare"`
	PanelProxyURL      string            `yaml:"panel_proxy_url"`
	PanelTLSInsecure   bool              `yaml:"panel_tls_insecure"`
	PanelCACert        string            `yaml:"panel_ca_cert"`
	PanelExtraHeaders  map[string]string `yaml:"panel_extra_headers"`
	PublicURL          string            `yaml:"public_url"`
	EnrollmentToken    string            `yaml:"enrollment_token"`
	ReEnroll           bool              `yaml:"re_enroll"`
	Secret             string            `yaml:"secret"`
	DBPath             string            `yaml:"db_path"`
	StoragePath        string            `yaml:"storage_path"`
	StorageLimitGB     int64             `yaml:"storage_limit_gb"`
	StorageReservedGB  int64             `yaml:"storage_reserved_gb"`
	MaxUploadWorkers   int               `yaml:"max_upload_workers"`
	MaxDownloadWorker  int               `yaml:"max_download_workers"`
}

// LogConfig 日誌輸出設定。
type LogConfig struct {
	Level  string `yaml:"level"`  // debug | info | warn | error
	Format string `yaml:"format"` // text | json
}

// Default 回傳一套安全且可直接於單機啟動的預設設定。
func Default() *Config {
	return &Config{
		App: AppConfig{
			Name:        DefaultAppName,
			Mode:        ModeAllInOne,
			Host:        DefaultAppHost,
			Port:        DefaultAppPort,
			PublicURL:   fmt.Sprintf("http://localhost:%d", DefaultAppPort),
			Timezone:    DefaultTimezone,
			Locale:      DefaultLocale,
			WebDistDir:  "web/dist",
			DataDir:     "data",
			AllowSignUp: false,
		},
		Database: DatabaseConfig{
			Driver:       "sqlite",
			PanelDBPath:  filepath.Join("data", "panel.db"),
			BusyTimeoutM: DefaultSQLiteBusyMS,
		},
		Security: SecurityConfig{
			SessionTTLHours:  DefaultSessionTTLHours,
			CookieSecure:     false,
			DefaultQuotaGB:   10,
			LoginMaxAttempts: 10,
			LoginWindowSec:   300,
		},
		Transfer: TransferConfig{
			Mode:              TransferModeCloudflare,
			ChunkSizeMB:       DefaultUploadChunkSizeMB,
			Concurrency:       DefaultUploadConcurrency,
			UploadSessionHrs:  DefaultUploadSessionHours,
			DownloadTicketSec: 300,  // 5 分鐘
			PreviewImageSec:   600,  // 10 分鐘
			PreviewMediaSec:   1800, // 30 分鐘
			UploadTicketSec:   300,  // 5 分鐘
		},
		Node: NodeConfig{
			Name:              DefaultNodeName,
			Region:            DefaultNodeRegion,
			DBPath:            filepath.Join("data", "node.db"),
			StoragePath:       "storage",
			StorageLimitGB:    DefaultStorageLimitGB,
			StorageReservedGB: DefaultStorageReservedGB,
			MaxUploadWorkers:  16,
			MaxDownloadWorker: 16,
		},
		Plugins: PluginsConfig{
			Enabled:        true,
			Dir:            DefaultPluginsDir,
			CallTimeoutSec: DefaultPluginTimeoutSec,
			MaxRestarts:    DefaultPluginMaxRestarts,
		},
		Log: LogConfig{
			Level:  "info",
			Format: "text",
		},
	}
}

// Load 依序載入預設值 -> YAML 設定檔（若存在）-> 環境變數覆寫。
func Load(configPath string, modeOverride AppMode) (*Config, error) {
	cfg := Default()

	if configPath != "" {
		raw, err := os.ReadFile(configPath)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("讀取設定檔失敗 (%s): %w", configPath, err)
			}
		} else {
			if err := yaml.Unmarshal(raw, cfg); err != nil {
				return nil, fmt.Errorf("解析設定檔失敗 (%s): %w", configPath, err)
			}
		}
	}

	applyEnvOverrides(cfg)

	if modeOverride != "" {
		cfg.App.Mode = modeOverride
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

// ResolveConfigPath 在使用者未顯式指定 -config 時，依執行模式自動偵測工作目錄下的預設 YAML 設定檔。
// 若使用者已提供 explicitPath，則一律尊重該路徑不進行覆寫。
func ResolveConfigPath(explicitPath string, mode AppMode) string {
	if trimmed := strings.TrimSpace(explicitPath); trimmed != "" {
		return trimmed
	}
	var candidates []string
	switch mode {
	case ModePanel:
		candidates = []string{"config.panel.yaml", "config.panel.yml", "config.yaml", "config.yml"}
	case ModeNode:
		candidates = []string{"config.node.yaml", "config.node.yml", "node.yaml", "node.yml", "config.yaml", "config.yml"}
	default:
		candidates = []string{"config.yaml", "config.yml", "config.panel.yaml", "config.panel.yml"}
	}
	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}

// Validate 檢查設定值合法性，提早攔截錯誤配置。
func (c *Config) Validate() error {
	switch c.App.Mode {
	case ModeAllInOne, ModePanel, ModeNode:
	default:
		return fmt.Errorf("無效的執行模式 APP_MODE=%q，必須為 all-in-one、panel 或 node", c.App.Mode)
	}

	if c.App.Port <= 0 || c.App.Port > 65535 {
		return fmt.Errorf("無效的連接埠 APP_PORT=%d", c.App.Port)
	}

	switch c.Transfer.Mode {
	case TransferModeCloudflare, TransferModeDirect, TransferModeCustom:
	default:
		return fmt.Errorf("無效的傳輸模式 TRANSFER_MODE=%q", c.Transfer.Mode)
	}

	if c.App.Mode == ModeNode && strings.TrimSpace(c.Node.PanelURL) == "" {
		return errors.New("獨立 Node 模式必須設定 PANEL_URL")
	}

	if secret := strings.TrimSpace(c.Security.SigningSecret); secret != "" && len(secret) < 32 {
		return errors.New("SIGNING_SECRET 長度不得少於 32 個字元")
	}

	return nil
}

// ListenAddr 回傳 HTTP 伺服器監聽位址。
func (c *Config) ListenAddr() string {
	return fmt.Sprintf("%s:%d", c.App.Host, c.App.Port)
}

// SessionTTL 回傳 Session 存活時間。
func (c *Config) SessionTTL() time.Duration {
	return time.Duration(c.Security.SessionTTLHours) * time.Hour
}

func applyEnvOverrides(cfg *Config) {
	if v := os.Getenv("APP_NAME"); v != "" {
		cfg.App.Name = v
	}
	if v := os.Getenv("APP_MODE"); v != "" {
		cfg.App.Mode = AppMode(strings.ToLower(strings.TrimSpace(v)))
	}
	if v := os.Getenv("APP_HOST"); v != "" {
		cfg.App.Host = v
	}
	if v := getEnvInt("APP_PORT"); v > 0 {
		cfg.App.Port = v
	}
	if v := os.Getenv("APP_URL"); v != "" {
		cfg.App.PublicURL = strings.TrimRight(v, "/")
	}
	if v := os.Getenv("APP_TIMEZONE"); v != "" {
		cfg.App.Timezone = v
	}
	if v := os.Getenv("APP_LOCALE"); v != "" {
		cfg.App.Locale = v
	}
	if v := os.Getenv("WEB_DIST_DIR"); v != "" {
		cfg.App.WebDistDir = v
	}
	if v := os.Getenv("DATA_DIR"); v != "" {
		cfg.App.DataDir = v
		if os.Getenv("DATABASE_PATH") == "" {
			cfg.Database.PanelDBPath = filepath.Join(v, "panel.db")
		}
		if os.Getenv("NODE_DB_PATH") == "" {
			cfg.Node.DBPath = filepath.Join(v, "node.db")
		}
	}
	if v, ok := getEnvBool("REGISTRATION_ENABLED"); ok {
		cfg.App.AllowSignUp = v
	}

	if v := os.Getenv("DATABASE_DRIVER"); v != "" {
		cfg.Database.Driver = strings.ToLower(v)
	}
	if v := os.Getenv("DATABASE_PATH"); v != "" {
		cfg.Database.PanelDBPath = v
	}
	if v := os.Getenv("DATABASE_DSN"); v != "" {
		cfg.Database.DSN = v
	}

	if v := os.Getenv("SIGNING_SECRET"); v != "" {
		cfg.Security.SigningSecret = v
	}
	if v, ok := getEnvBool("COOKIE_SECURE"); ok {
		cfg.Security.CookieSecure = v
	} else if strings.HasPrefix(strings.ToLower(strings.TrimSpace(cfg.App.PublicURL)), "https://") {
		// HTTPS 正式環境若未顯式覆寫 COOKIE_SECURE，預設自動啟用 Secure 旗標
		cfg.Security.CookieSecure = true
	}
	if v := os.Getenv("TRUSTED_PROXIES"); strings.TrimSpace(v) != "" {
		var list []string
		for _, item := range strings.Split(v, ",") {
			if s := strings.TrimSpace(item); s != "" {
				list = append(list, s)
			}
		}
		cfg.Security.TrustedProxies = list
	}
	if v := os.Getenv("SETUP_TOKEN"); strings.TrimSpace(v) != "" {
		cfg.Security.SetupToken = strings.TrimSpace(v)
	}
	if v := os.Getenv("ALLOWED_ORIGINS"); strings.TrimSpace(v) != "" {
		var list []string
		for _, item := range strings.Split(v, ",") {
			if s := strings.TrimSpace(item); s != "" {
				list = append(list, s)
			}
		}
		cfg.Security.AllowedOrigins = list
	}
	if v := getEnvInt64("DEFAULT_STORAGE_GB"); v > 0 {
		cfg.Security.DefaultQuotaGB = v
	}

	if v := os.Getenv("TRANSFER_MODE"); v != "" {
		cfg.Transfer.Mode = TransferMode(strings.ToLower(strings.TrimSpace(v)))
	}
	if v := getEnvInt("UPLOAD_CHUNK_SIZE_MB"); v > 0 {
		cfg.Transfer.ChunkSizeMB = v
	}
	if v := getEnvInt("UPLOAD_CONCURRENCY"); v > 0 {
		cfg.Transfer.Concurrency = v
	}
	if v := getEnvInt("UPLOAD_SESSION_HOURS"); v > 0 {
		cfg.Transfer.UploadSessionHrs = v
	}

	if v := os.Getenv("NODE_ID"); v != "" {
		cfg.Node.ID = v
	}
	if v := os.Getenv("NODE_NAME"); v != "" {
		cfg.Node.Name = v
	}
	if v := os.Getenv("NODE_REGION"); v != "" {
		cfg.Node.Region = v
	}
	if v := os.Getenv("PANEL_URL"); v != "" {
		cfg.Node.PanelURL = strings.TrimRight(v, "/")
	}
	if v, ok := getEnvBool("PANEL_VIA_CLOUDFLARE"); ok {
		cfg.Node.PanelViaCloudflare = v
	}
	if v := os.Getenv("PANEL_PROXY_URL"); v != "" {
		cfg.Node.PanelProxyURL = strings.TrimSpace(v)
	}
	if v, ok := getEnvBool("PANEL_TLS_INSECURE"); ok {
		cfg.Node.PanelTLSInsecure = v
	}
	if v := os.Getenv("PANEL_CA_CERT"); v != "" {
		cfg.Node.PanelCACert = strings.TrimSpace(v)
	}
	if v := strings.TrimSpace(os.Getenv("PANEL_EXTRA_HEADERS")); v != "" {
		if parsed := parseExtraHeaders(v); len(parsed) > 0 {
			if cfg.Node.PanelExtraHeaders == nil {
				cfg.Node.PanelExtraHeaders = make(map[string]string, len(parsed))
			}
			for hk, hv := range parsed {
				cfg.Node.PanelExtraHeaders[hk] = hv
			}
		}
	}
	if v := os.Getenv("NODE_PUBLIC_URL"); v != "" {
		cfg.Node.PublicURL = strings.TrimRight(v, "/")
	}
	if v := os.Getenv("NODE_ENROLLMENT_TOKEN"); v != "" {
		cfg.Node.EnrollmentToken = strings.TrimSpace(v)
	}
	if v, ok := getEnvBool("NODE_RE_ENROLL"); ok {
		cfg.Node.ReEnroll = v
	}
	if v := os.Getenv("NODE_SECRET"); v != "" {
		cfg.Node.Secret = v
	}
	if v := os.Getenv("NODE_DB_PATH"); v != "" {
		cfg.Node.DBPath = v
	}
	if v := os.Getenv("STORAGE_PATH"); v != "" {
		cfg.Node.StoragePath = v
	}
	if v := getEnvInt64("STORAGE_LIMIT_GB"); v > 0 {
		cfg.Node.StorageLimitGB = v
	}
	if v := getEnvInt64("STORAGE_RESERVED_GB"); v >= 0 {
		if os.Getenv("STORAGE_RESERVED_GB") != "" {
			cfg.Node.StorageReservedGB = v
		}
	}
	if v := getEnvInt("NODE_PORT"); v > 0 && cfg.App.Mode == ModeNode {
		cfg.App.Port = v
	}

	if v := os.Getenv("LOG_LEVEL"); v != "" {
		cfg.Log.Level = strings.ToLower(v)
	}
	if v := os.Getenv("LOG_FORMAT"); v != "" {
		cfg.Log.Format = strings.ToLower(v)
	}

	if v, ok := getEnvBool("PLUGINS_ENABLED"); ok {
		cfg.Plugins.Enabled = v
	}
	if v := strings.TrimSpace(os.Getenv("PLUGINS_DIR")); v != "" {
		cfg.Plugins.Dir = v
	}
	if v := getEnvInt("PLUGINS_CALL_TIMEOUT_SEC"); v > 0 {
		cfg.Plugins.CallTimeoutSec = v
	}
	if v := getEnvInt("PLUGINS_MAX_RESTARTS"); v > 0 {
		cfg.Plugins.MaxRestarts = v
	}
}

func getEnvInt(key string) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return 0
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return v
}

func getEnvInt64(key string) int64 {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func getEnvBool(key string) (bool, bool) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return false, false
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, false
	}
	return v, true
}

// CheckPanelConnectionWarnings 檢查獨立 Node 連線至 Panel 的安全性風險，回傳應輸出於啟動日誌的警告訊息。
func CheckPanelConnectionWarnings(panelURL string, tlsInsecure bool) []string {
	var warnings []string
	if tlsInsecure {
		warnings = append(warnings, "已啟用 PANEL_TLS_INSECURE=true（略過 TLS 憑證驗證），僅建議於內網自簽憑證環境使用")
	}
	parsed, err := url.Parse(strings.TrimSpace(panelURL))
	if err == nil && (parsed.Scheme == "http" || parsed.Scheme == "ws") {
		host := parsed.Hostname()
		if !isLocalOrPrivateHost(host) {
			warnings = append(warnings, fmt.Sprintf("PANEL_URL (%s) 使用未加密的 %s 協定連線至非內網位址，註冊密鑰與節點金鑰有外洩風險，強烈建議改用 https://", panelURL, parsed.Scheme))
		}
	}
	return warnings
}

func isLocalOrPrivateHost(host string) bool {
	lower := strings.ToLower(strings.TrimSpace(host))
	if lower == "" || lower == "localhost" || strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") {
		return true
	}
	ip := net.ParseIP(lower)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

// parseExtraHeaders 支援 JSON 物件（{"CF-Access-Client-Id":"xxx"}）或逗號分隔 Key:Value 格式。
func parseExtraHeaders(raw string) map[string]string {
	out := make(map[string]string)
	if strings.HasPrefix(raw, "{") {
		var m map[string]string
		if err := json.Unmarshal([]byte(raw), &m); err == nil {
			for k, v := range m {
				k = strings.TrimSpace(k)
				if k != "" {
					out[k] = strings.TrimSpace(v)
				}
			}
			return out
		}
	}
	for _, pair := range strings.Split(raw, ",") {
		k, v, ok := strings.Cut(pair, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k != "" && v != "" {
			out[k] = v
		}
	}
	return out
}
