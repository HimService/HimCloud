package config

import (
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	// AppName 桌面應用程式識別名稱。
	AppName = "MyCloudDesktop"
	// AppVersion 目前正式版版本號。
	AppVersion = "2.0.0"

	DefaultMaxConcurrentUploads   = 3
	DefaultMaxConcurrentDownloads = 3
	DefaultChunkSizeBytes         = 16 * 1024 * 1024 // 16 MiB
	DefaultPollIntervalSec        = 3
	DefaultFullSyncIntervalSec    = 45
)

// AppSettings 儲存於本地 SQLite 的使用者偏好設定，支援設定檔驅動與動態調整。
type AppSettings struct {
	Theme                  string `json:"theme"`                    // system | light | dark
	DownloadDir            string `json:"download_dir"`             // 預設下載資料夾
	LaunchAtStartup        bool   `json:"launch_at_startup"`        // 開機自動啟動
	StartMinimized         bool   `json:"start_minimized"`          // 啟動時最小化至系統匣
	CloseToTray            bool   `json:"close_to_tray"`            // 點擊關閉按鈕時縮小至系統匣
	NotifyOnSync           bool   `json:"notify_on_sync"`           // 同步完成或衝突時顯示原生通知
	NotifyOnTransfer       bool   `json:"notify_on_transfer"`       // 傳輸完成時顯示原生通知
	MaxConcurrentUploads   int    `json:"max_concurrent_uploads"`   // 同時上傳數上限
	MaxConcurrentDownloads int    `json:"max_concurrent_downloads"` // 同時下載數上限
	UploadLimitKBps        int    `json:"upload_limit_kbps"`        // 上傳限速（0 代表不限速）
	DownloadLimitKBps      int    `json:"download_limit_kbps"`      // 下載限速（0 代表不限速）
	LogLevel               string `json:"log_level"`                // info | debug | warn | error
}

// Paths 集中管理應用程式資料、日誌與暫存目錄，避免在程式碼各處硬編碼路徑。
type Paths struct {
	DataDir     string
	DBPath      string
	LogDir      string
	TempDir     string
	DefaultDown string
}

// ResolvePaths 依據作業系統慣例（Windows 為 %LOCALAPPDATA%\MyCloudDesktop）解析資料目錄。
// 可透過環境變數 MYCLOUD_DESKTOP_DATA_DIR 覆寫，方便自動化測試與攜帶版部署。
func ResolvePaths() (Paths, error) {
	base := strings.TrimSpace(os.Getenv("MYCLOUD_DESKTOP_DATA_DIR"))
	if base == "" {
		cfgDir, err := os.UserConfigDir()
		if err != nil {
			home, hErr := os.UserHomeDir()
			if hErr != nil {
				return Paths{}, err
			}
			cfgDir = home
		}
		base = filepath.Join(cfgDir, AppName)
	}

	homeDir, _ := os.UserHomeDir()
	defaultDown := filepath.Join(homeDir, "Downloads", "MyCloud")
	if homeDir == "" {
		defaultDown = filepath.Join(base, "Downloads")
	}

	p := Paths{
		DataDir:     base,
		DBPath:      filepath.Join(base, "desktop.db"),
		LogDir:      filepath.Join(base, "logs"),
		TempDir:     filepath.Join(base, "tmp"),
		DefaultDown: defaultDown,
	}

	for _, dir := range []string{p.DataDir, p.LogDir, p.TempDir} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return Paths{}, err
		}
	}
	return p, nil
}

// DefaultSettings 回傳開箱即用的預設偏好設定。
func DefaultSettings(defaultDownloadDir string) AppSettings {
	return AppSettings{
		Theme:                  "system",
		DownloadDir:            defaultDownloadDir,
		LaunchAtStartup:        false,
		StartMinimized:         false,
		CloseToTray:            true,
		NotifyOnSync:           true,
		NotifyOnTransfer:       true,
		MaxConcurrentUploads:   DefaultMaxConcurrentUploads,
		MaxConcurrentDownloads: DefaultMaxConcurrentDownloads,
		UploadLimitKBps:        0,
		DownloadLimitKBps:      0,
		LogLevel:               "info",
	}
}

// NormalizeAndValidateServerURL 驗證伺服器根網址，遠端強制 HTTPS，本機（localhost / 127.0.0.1 / ::1）允許 HTTP。
func NormalizeAndValidateServerURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("請輸入 MyCloud 伺服器網址")
	}
	u, err := url.Parse(trimmed)
	if err != nil || !u.IsAbs() || u.Host == "" {
		return "", errors.New("伺服器網址格式不正確，請輸入完整網址（例如 https://drive.example.com）")
	}
	if u.User != nil {
		return "", errors.New("伺服器網址不可包含帳號或密碼")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("請輸入伺服器根網址，勿包含查詢參數或錨點")
	}
	scheme := strings.ToLower(u.Scheme)
	host := u.Hostname()
	isLoopback := strings.EqualFold(host, "localhost")
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		isLoopback = true
	}
	switch scheme {
	case "https":
		// 合法安全連線
	case "http":
		if !isLoopback {
			return "", errors.New("遠端伺服器必須使用 HTTPS；僅本機（127.0.0.1 / localhost）允許 HTTP")
		}
	default:
		return "", errors.New("僅支援 https:// 或本機 http:// 協定")
	}
	cleanPath := strings.TrimRight(u.Path, "/")
	if cleanPath != "" {
		return "", errors.New("請輸入伺服器根網址，勿包含子路徑（例如 /login 或 /drives）")
	}
	return scheme + "://" + u.Host, nil
}
