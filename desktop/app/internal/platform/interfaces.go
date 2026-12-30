package platform

// CredentialStore 抽象作業系統安全憑證儲存（Windows Credential Manager / macOS Keychain / Linux Secret Service）。
// 透過介面隔離讓單元測試可注入記憶體實作，且不綁死單一作業系統。
type CredentialStore interface {
	Set(accountID, secret string) error
	Get(accountID string) (string, error)
	Delete(accountID string) error
}

// PlatformShell 抽象作業系統桌面整合能力（檔案總管、預設程式開啟、開機自啟、原生通知）。
type PlatformShell interface {
	OpenInFileManager(targetPath string) error
	OpenWithDefaultApp(targetPath string) error
	SetAutoStart(enabled bool, minimized bool) error
	IsAutoStartEnabled() (bool, error)
	ShowNotification(title, message string) error
}

// WebDAVDiagnostics 回報作業系統 WebDAV 掛載環境檢查結果。
type WebDAVDiagnostics struct {
	WebClientRunning bool   `json:"webclient_running"`
	BasicAuthLevel   int    `json:"basic_auth_level"`
	SupportsHTTP     bool   `json:"supports_http"`
	Summary          string `json:"summary"`
}

// MountProvider 預留磁碟掛載擴充介面（例如 WebDAV 網路磁碟或 Windows Cloud Files API）。
type MountProvider interface {
	MountWebDAV(driveLetter, webdavURL, username, apiKey string) error
	Unmount(driveLetter string) error
	ListMounted() ([]string, error)
	DiagnoseWebDAV() WebDAVDiagnostics
	EnableHTTPWebDAV() error
}

// TrayState 代表系統匣目前的狀態指示。
type TrayState string

const (
	TrayStateIdle     TrayState = "idle"
	TrayStateSyncing  TrayState = "syncing"
	TrayStatePaused   TrayState = "paused"
	TrayStateConflict TrayState = "conflict"
	TrayStateError    TrayState = "error"
)

// TrayCallbacks 定義系統匣互動回呼，由應用程式層注入。
type TrayCallbacks struct {
	OnShowWindow   func()
	OnTogglePause  func()
	OnSyncNow      func()
	OnOpenSyncRoot func()
	OnQuit         func()
}

// TrayController 抽象系統匣控制介面。
type TrayController interface {
	Start(cb TrayCallbacks) error
	SetState(state TrayState, tooltip string, paused bool)
	Stop()
}

// SingleInstanceLock 抽象單一實例鎖定介面，避免同時啟動多個同步背景行程造成檔案衝突。
type SingleInstanceLock interface {
	Acquire() (bool, error)
	Release() error
}
