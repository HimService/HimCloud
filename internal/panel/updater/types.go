package updater

import "time"

const (
	// SettingKey 為系統更新設定在 system_settings 資料表的鍵名。
	SettingKey = "system.updater"

	// DefaultRepo 為預設 GitHub Release 來源儲存庫。
	DefaultRepo = "HimService/HimCloud"

	// DefaultChannel 預設追蹤 main 分支自動建置通道（開發者 push 即自動發布，免手動發 Release）。
	DefaultChannel = "main"

	// RollingReleaseTag 為 CI 自動維護的滾動更新 Release 標籤。
	RollingReleaseTag = "latest"

	// MaxArchiveBytes 限制單次更新壓縮包最大 256 MiB，避免惡意或異常超大檔案耗盡磁碟。
	MaxArchiveBytes = 256 << 20

	// MaxExtractedFileBytes 限制單一解壓縮檔案上限（防解壓炸彈）。
	MaxExtractedFileBytes = 128 << 20

	// MaxLogEntries 保留最近 60 筆更新執行步驟紀錄供前端即時顯示。
	MaxLogEntries = 60

	// ExitCodeRestart 為通知容器入口腳本進行無縫重啟的專用結束碼。
	ExitCodeRestart = 75

	// DefaultMaxRetainedReleases 為自動／一鍵清理時預設保留的最近本機版本數（不含額外受保護的目前／上一版）。
	DefaultMaxRetainedReleases = 5
)

// RunState 描述目前更新管線所處狀態。
type RunState string

const (
	StateIdle             RunState = "idle"
	StateChecking         RunState = "checking"
	StateDownloading      RunState = "downloading"
	StateExtracting       RunState = "extracting"
	StateApplying         RunState = "applying"
	StateRestarting       RunState = "restarting"
	StateWebhookTriggered RunState = "webhook_triggered"
	StateError            RunState = "error"
)

// Settings 為管理員可自訂的更新來源與 Webhook 設定。
type Settings struct {
	Repo                string `json:"repo"`
	Channel             string `json:"channel"` // main（自動主線建置）| release（手動正式 Release）
	AllowPrerelease     bool   `json:"allow_prerelease"`
	GitHubToken         string `json:"github_token,omitempty"`
	HasGitHubToken      bool   `json:"has_github_token"`
	WebhookURL          string `json:"webhook_url"`
	WebhookMethod       string `json:"webhook_method"`
	WebhookAuthHeader   string `json:"webhook_auth_header"`
	WebhookAuthValue    string `json:"webhook_auth_value,omitempty"`
	HasWebhookAuthValue bool   `json:"has_webhook_auth_value"`
	AllowPrivateWebhook bool   `json:"allow_private_webhook"`
}

// DefaultSettings 回傳預設系統更新設定。
func DefaultSettings() Settings {
	return Settings{
		Repo:            DefaultRepo,
		Channel:         DefaultChannel,
		AllowPrerelease: true,
		WebhookMethod:   "POST",
	}
}

// Masked 回傳移除敏感憑證明文、僅保留存在旗標的設定副本，供前端安全顯示。
func (s Settings) Masked() Settings {
	out := s
	out.HasGitHubToken = s.GitHubToken != ""
	out.GitHubToken = ""
	out.HasWebhookAuthValue = s.WebhookAuthValue != ""
	out.WebhookAuthValue = ""
	return out
}

// ReleaseInfo 描述單一 GitHub Release 版本與對應平台的安裝包資訊。
type ReleaseInfo struct {
	TagName      string    `json:"tag_name"`
	InstallKey   string    `json:"install_key"` // 落地於 updates/releases/<install_key> 的唯一目錄名（主線通道為 main-<shortSHA>）
	CommitSHA    string    `json:"commit_sha,omitempty"`
	Name         string    `json:"name"`
	Body         string    `json:"body"`
	HTMLURL      string    `json:"html_url"`
	Prerelease   bool      `json:"prerelease"`
	PublishedAt  time.Time `json:"published_at"`
	AssetName    string    `json:"asset_name"`
	AssetURL     string    `json:"asset_url"`
	AssetSize    int64     `json:"asset_size"`
	Compatible   bool      `json:"compatible"`
	IsNewer      bool      `json:"is_newer"`
	IsCurrent    bool      `json:"is_current"`
	IsInstalled  bool      `json:"is_installed"`
}

// InstalledRelease 描述已下載並解壓於本機 updates/releases 目錄的版本。
type InstalledRelease struct {
	TagName     string    `json:"tag_name"`
	InstalledAt time.Time `json:"installed_at"`
	IsCurrent   bool      `json:"is_current"`
	IsPrevious  bool      `json:"is_previous"`
	BinaryPath  string    `json:"binary_path"`
	SizeBytes   int64     `json:"size_bytes,omitempty"`
}

// PruneResult 描述執行舊版本清理後的統計結果。
type PruneResult struct {
	DeletedTags []string `json:"deleted_tags"`
	KeptCount   int      `json:"kept_count"`
	FreedBytes  int64    `json:"freed_bytes"`
}

// LogEntry 為更新流程的單一時間軸紀錄。
type LogEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Level     string    `json:"level"`
	Message   string    `json:"message"`
}

// EnvironmentInfo 描述目前執行環境的更新能力。
type EnvironmentInfo struct {
	OS                string `json:"os"`
	Arch              string `json:"arch"`
	ExpectedAsset     string `json:"expected_asset"`
	DeploymentMode    string `json:"deployment_mode"` // pterodactyl | docker | host
	UpdateRoot        string `json:"update_root"`
	OverlaySupported  bool   `json:"overlay_supported"`
	OverlayActive     bool   `json:"overlay_active"`
	ActiveReleaseTag  string `json:"active_release_tag"`
	PreviousReleaseTag string `json:"previous_release_tag"`
	CanSelfRestart    bool   `json:"can_self_restart"`
}

// StatusSnapshot 為前端更新中心輪詢使用的完整狀態快照。
type StatusSnapshot struct {
	CurrentVersion    string             `json:"current_version"`
	CurrentCommit     string             `json:"current_commit"`
	CurrentBuildTime  string             `json:"current_build_time,omitempty"`
	State             RunState           `json:"state"`
	ProgressPercent   int                `json:"progress_percent"`
	StageMessage      string             `json:"stage_message"`
	TargetTag         string             `json:"target_tag"`
	LastError         string             `json:"last_error"`
	LastCheckedAt     *time.Time         `json:"last_checked_at,omitempty"`
	HasUpdate         bool               `json:"has_update"`
	LatestRelease     *ReleaseInfo       `json:"latest_release,omitempty"`
	Releases          []ReleaseInfo      `json:"releases"`
	InstalledReleases []InstalledRelease `json:"installed_releases"`
	Environment       EnvironmentInfo    `json:"environment"`
	Settings          Settings           `json:"settings"`
	Logs              []LogEntry         `json:"logs"`
}
