package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/desktop/app/internal/api"
	"github.com/mycloud/mycloud/desktop/app/internal/config"
	"github.com/mycloud/mycloud/desktop/app/internal/logging"
	"github.com/mycloud/mycloud/desktop/app/internal/platform"
	"github.com/mycloud/mycloud/desktop/app/internal/storage"
	"github.com/mycloud/mycloud/desktop/app/internal/syncmgr"
	"github.com/mycloud/mycloud/desktop/app/internal/transfer"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// BootstrapState 提供前端啟動時一次性初始化所需的狀態，避免多次往返呼叫。
type BootstrapState struct {
	AppVersion    string                       `json:"app_version"`
	Settings      config.AppSettings           `json:"settings"`
	Accounts      []storage.AccountRecord      `json:"accounts"`
	ActiveAccount *storage.AccountRecord       `json:"active_account,omitempty"`
	SyncPairs     []storage.SyncPairRecord     `json:"sync_pairs"`
	SyncPaused    bool                         `json:"sync_paused"`
	Transfers     []storage.TransferRecord     `json:"transfers"`
	Activities    []storage.SyncActivityRecord `json:"activities"`
}

// DesktopApp 為 Wails v2 前端綁定的統一應用服務層控制器。
type DesktopApp struct {
	mu           sync.Mutex
	ctx          context.Context
	paths        config.Paths
	store        *storage.Store
	creds        platform.CredentialStore
	shell        platform.PlatformShell
	mount        platform.MountProvider
	tray         platform.TrayController
	logMgr       *logging.Manager
	logger       *slog.Logger
	syncMgr      *syncmgr.Manager
	transferMgr  *transfer.Manager
	quitting     bool
	startMin     bool
}

// NewDesktopApp 透過依賴注入組裝完整的桌面應用程式控制器。
func NewDesktopApp(
	paths config.Paths,
	store *storage.Store,
	creds platform.CredentialStore,
	shell platform.PlatformShell,
	mount platform.MountProvider,
	tray platform.TrayController,
	logMgr *logging.Manager,
	startMinimized bool,
) *DesktopApp {
	settings, _ := store.GetSettings(paths.DefaultDown)
	a := &DesktopApp{
		paths:    paths,
		store:    store,
		creds:    creds,
		shell:    shell,
		mount:    mount,
		tray:     tray,
		logMgr:   logMgr,
		logger:   logMgr.Logger(),
		startMin: startMinimized,
	}
	a.syncMgr = syncmgr.New(store, creds, a, a.logger)
	a.transferMgr = transfer.New(store, creds, a, a.logger, settings.MaxConcurrentUploads, settings.MaxConcurrentDownloads)
	return a
}

// Startup 由 Wails 生命週期呼叫，負責啟動系統匣、背景同步與傳輸引擎。
func (a *DesktopApp) Startup(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.mu.Unlock()

	a.logger.Info("MyCloud Desktop 啟動", "version", config.AppVersion)
	a.syncMgr.Start(ctx)
	a.transferMgr.Start(ctx)

	if a.tray != nil {
		if err := a.tray.Start(platform.TrayCallbacks{
			OnShowWindow: func() {
				a.ShowMainWindow()
			},
			OnSyncNow: func() {
				a.SyncAllNow()
			},
			OnTogglePause: func() {
				a.TogglePauseAllSync()
			},
			OnOpenSyncRoot: func() {
				a.openFirstSyncDir()
			},
			OnQuit: func() {
				a.QuitApp()
			},
		}); err != nil {
			a.logger.Warn("啟動系統匣失敗", "error", err)
		}
	}

	settings, _ := a.store.GetSettings(a.paths.DefaultDown)
	if a.startMin || settings.StartMinimized {
		wailsRuntime.WindowHide(ctx)
	}
}

// BeforeClose 決定點擊關閉視窗時是縮小至系統匣背景常駐，還是真正退出應用程式。
func (a *DesktopApp) BeforeClose(ctx context.Context) bool {
	a.mu.Lock()
	quitting := a.quitting
	a.mu.Unlock()
	if quitting {
		return false
	}
	settings, _ := a.store.GetSettings(a.paths.DefaultDown)
	if settings.CloseToTray {
		wailsRuntime.WindowHide(ctx)
		return true
	}
	return false
}

// Shutdown 應用程式結束時安全停止背景引擎並釋放資源。
func (a *DesktopApp) Shutdown(ctx context.Context) {
	a.logger.Info("MyCloud Desktop 正在關閉")
	if a.syncMgr != nil {
		a.syncMgr.Stop()
	}
	if a.transferMgr != nil {
		a.transferMgr.Stop()
	}
	if a.tray != nil {
		a.tray.Stop()
	}
	if a.store != nil {
		_ = a.store.Close()
	}
	if a.logMgr != nil {
		_ = a.logMgr.Close()
	}
}

// --- EventSink 實作（推送即時狀態至 Vue 前端與 Windows 系統匣） ---

func (a *DesktopApp) OnSyncPairsChanged(pairs []storage.SyncPairRecord) {
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "sync:pairs", pairs)
	}
}

func (a *DesktopApp) OnSyncActivity(activity storage.SyncActivityRecord) {
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "sync:activity", activity)
	}
}

func (a *DesktopApp) OnTrayStateChanged(state platform.TrayState, tooltip string, paused bool) {
	if a.tray != nil {
		a.tray.SetState(state, tooltip, paused)
	}
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "sync:paused", paused)
	}
}

func (a *DesktopApp) OnTransferUpdated(rec storage.TransferRecord) {
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "transfer:update", rec)
	}
}

func (a *DesktopApp) OnTransfersChanged(list []storage.TransferRecord) {
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "transfer:list", list)
	}
}

func (a *DesktopApp) OnNotify(title, message string) {
	settings, _ := a.store.GetSettings(a.paths.DefaultDown)
	if !settings.NotifyOnSync && !settings.NotifyOnTransfer {
		return
	}
	if a.shell != nil {
		_ = a.shell.ShowNotification(title, message)
	}
}

// --- 視窗控制（無邊框自訂標題列用） ---

func (a *DesktopApp) ShowMainWindow() {
	if a.ctx == nil {
		return
	}
	wailsRuntime.WindowUnminimise(a.ctx)
	wailsRuntime.WindowShow(a.ctx)
}

func (a *DesktopApp) WindowMinimize() {
	if a.ctx != nil {
		wailsRuntime.WindowMinimise(a.ctx)
	}
}

func (a *DesktopApp) WindowToggleMaximize() {
	if a.ctx != nil {
		wailsRuntime.WindowToggleMaximise(a.ctx)
	}
}

func (a *DesktopApp) WindowCloseOrHide() {
	if a.ctx == nil {
		return
	}
	settings, _ := a.store.GetSettings(a.paths.DefaultDown)
	if settings.CloseToTray {
		wailsRuntime.WindowHide(a.ctx)
		return
	}
	a.QuitApp()
}

func (a *DesktopApp) QuitApp() {
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()
	if a.ctx != nil {
		wailsRuntime.Quit(a.ctx)
	}
}

// --- 啟動初始化與設定管理 ---

func (a *DesktopApp) GetBootstrapState() (*BootstrapState, error) {
	settings, err := a.store.GetSettings(a.paths.DefaultDown)
	if err != nil {
		return nil, err
	}
	accounts, _ := a.store.ListAccounts()
	var active *storage.AccountRecord
	for i := range accounts {
		if accounts[i].IsActive {
			copyAcc := accounts[i]
			active = &copyAcc
			break
		}
	}
	if active == nil && len(accounts) > 0 {
		copyAcc := accounts[0]
		active = &copyAcc
	}
	pairs, _ := a.store.ListSyncPairs("")
	transfers, _ := a.store.ListTransfers(100)
	activities, _ := a.store.ListSyncActivities(60)
	return &BootstrapState{
		AppVersion:    config.AppVersion,
		Settings:      settings,
		Accounts:      accounts,
		ActiveAccount: active,
		SyncPairs:     pairs,
		SyncPaused:    a.syncMgr.IsPaused(),
		Transfers:     transfers,
		Activities:    activities,
	}, nil
}

func (a *DesktopApp) SaveSettings(settings config.AppSettings) (config.AppSettings, error) {
	if strings.TrimSpace(settings.DownloadDir) == "" {
		settings.DownloadDir = a.paths.DefaultDown
	}
	if err := os.MkdirAll(settings.DownloadDir, 0o750); err != nil {
		return settings, fmt.Errorf("無法建立下載資料夾: %w", err)
	}
	if err := a.store.SaveSettings(settings); err != nil {
		return settings, err
	}
	if a.logMgr != nil {
		a.logMgr.SetLevel(settings.LogLevel)
	}
	if a.shell != nil {
		if err := a.shell.SetAutoStart(settings.LaunchAtStartup, settings.StartMinimized); err != nil {
			a.logger.Warn("更新開機自啟失敗", "error", err)
		}
	}
	return settings, nil
}

func (a *DesktopApp) ExportDiagnostics() (string, error) {
	settings, _ := a.store.GetSettings(a.paths.DefaultDown)
	zipPath, err := a.logMgr.ExportDiagnostics(settings.DownloadDir)
	if err != nil {
		return "", err
	}
	if a.shell != nil {
		_ = a.shell.OpenInFileManager(zipPath)
	}
	return zipPath, nil
}

// --- 原生檔案與資料夾對話框 ---

func (a *DesktopApp) SelectFolder(title string) (string, error) {
	if a.ctx == nil {
		return "", errors.New("應用程式尚未初始化")
	}
	if title == "" {
		title = "選擇資料夾"
	}
	return wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: title,
	})
}

func (a *DesktopApp) SelectFiles(title string) ([]string, error) {
	if a.ctx == nil {
		return nil, errors.New("應用程式尚未初始化")
	}
	if title == "" {
		title = "選擇要上傳的檔案"
	}
	return wailsRuntime.OpenMultipleFilesDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: title,
	})
}

func (a *DesktopApp) OpenInFileManager(path string) error {
	if a.shell == nil {
		return errors.New("不支援檔案總管整合")
	}
	return a.shell.OpenInFileManager(path)
}

func (a *DesktopApp) OpenWithDefaultApp(path string) error {
	if a.shell == nil {
		return errors.New("不支援預設程式開啟")
	}
	return a.shell.OpenWithDefaultApp(path)
}

// --- 多伺服器與帳號驗證 ---

func (a *DesktopApp) CheckServer(rawURL string) (*api.ServerStatus, error) {
	normalized, err := config.NormalizeAndValidateServerURL(rawURL)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return api.NewClient(normalized, "").CheckStatus(ctx)
}

func (a *DesktopApp) LoginWithPassword(rawURL, identifier, password, label string) (*api.LoginResult, error) {
	normalized, err := config.NormalizeAndValidateServerURL(rawURL)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := api.NewClient(normalized, "").LoginWithPassword(ctx, identifier, password, "")
	if err != nil {
		return nil, err
	}
	if res.Requires2FA {
		return res, nil
	}
	if _, err := a.saveConnectedAccount(normalized, label, res.User, res.APIKey, res.KeyPrefix); err != nil {
		return nil, err
	}
	return res, nil
}

func (a *DesktopApp) Complete2FA(rawURL, challengeToken, totpCode, label string) (*storage.AccountRecord, error) {
	normalized, err := config.NormalizeAndValidateServerURL(rawURL)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := api.NewClient(normalized, "").Complete2FALogin(ctx, challengeToken, totpCode, "")
	if err != nil {
		return nil, err
	}
	return a.saveConnectedAccount(normalized, label, res.User, res.APIKey, res.KeyPrefix)
}

func (a *DesktopApp) ConnectWithAPIKey(rawURL, apiKey, label string) (*storage.AccountRecord, error) {
	normalized, err := config.NormalizeAndValidateServerURL(rawURL)
	if err != nil {
		return nil, err
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, errors.New("請輸入個人 API Key（mc_ 開頭）")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	user, _, err := api.NewClient(normalized, apiKey).GetMe(ctx)
	if err != nil {
		return nil, fmt.Errorf("API Key 驗證失敗: %w", err)
	}
	prefix := apiKey
	if len(prefix) > 11 {
		prefix = prefix[:11]
	}
	return a.saveConnectedAccount(normalized, label, *user, apiKey, prefix)
}

func (a *DesktopApp) saveConnectedAccount(serverURL, label string, user api.UserInfo, rawKey, prefix string) (*storage.AccountRecord, error) {
	if strings.TrimSpace(label) == "" {
		label = fmt.Sprintf("%s@%s", user.Username, strings.TrimPrefix(strings.TrimPrefix(serverURL, "https://"), "http://"))
	}
	acc := storage.AccountRecord{
		ID:        uuid.NewString(),
		Label:     strings.TrimSpace(label),
		ServerURL: serverURL,
		Username:  user.Username,
		Email:     user.Email,
		Role:      user.Role,
		KeyPrefix: prefix,
		IsActive:  true,
	}
	if err := a.creds.Set(acc.ID, rawKey); err != nil {
		return nil, fmt.Errorf("寫入 Windows 安全憑證管理員失敗: %w", err)
	}
	if err := a.store.UpsertAccount(acc); err != nil {
		_ = a.creds.Delete(acc.ID)
		return nil, err
	}
	return &acc, nil
}

func (a *DesktopApp) ListAccounts() ([]storage.AccountRecord, error) {
	return a.store.ListAccounts()
}

func (a *DesktopApp) SwitchAccount(accountID string) error {
	return a.store.SetActiveAccount(accountID)
}

func (a *DesktopApp) RemoveAccount(accountID string) error {
	pairs, _ := a.store.ListSyncPairs(accountID)
	for _, p := range pairs {
		_ = a.syncMgr.RemovePair(p.ID)
	}
	_ = a.creds.Delete(accountID)
	return a.store.DeleteAccount(accountID)
}

// --- 雲端硬碟與原生檔案瀏覽 ---

func (a *DesktopApp) activeAPIClient() (*storage.AccountRecord, *api.Client, error) {
	accounts, err := a.store.ListAccounts()
	if err != nil || len(accounts) == 0 {
		return nil, nil, errors.New("尚未連線任何 MyCloud 伺服器")
	}
	target := accounts[0]
	for _, acc := range accounts {
		if acc.IsActive {
			target = acc
			break
		}
	}
	key, err := a.creds.Get(target.ID)
	if err != nil || strings.TrimSpace(key) == "" {
		return nil, nil, errors.New("找不到帳號憑證，請重新登入")
	}
	return &target, api.NewClient(target.ServerURL, key), nil
}

func (a *DesktopApp) ListDrives() ([]api.DriveInfo, error) {
	_, client, err := a.activeAPIClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return client.ListDrives(ctx)
}

func (a *DesktopApp) ListFiles(driveID, parentID string) ([]api.FileItem, error) {
	_, client, err := a.activeAPIClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return client.ListFiles(ctx, driveID, parentID)
}

func (a *DesktopApp) ListSpecialFiles(kind string) ([]api.FileItem, error) {
	_, client, err := a.activeAPIClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return client.ListSpecialFiles(ctx, kind, "")
}

func (a *DesktopApp) SearchFiles(query string) ([]api.FileItem, error) {
	_, client, err := a.activeAPIClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return client.ListSpecialFiles(ctx, "search", query)
}

func (a *DesktopApp) CreateFolder(driveID, parentID, name string) (*api.FileItem, error) {
	_, client, err := a.activeAPIClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return client.CreateFolder(ctx, driveID, parentID, name)
}

func (a *DesktopApp) RenameFile(fileID, newName string) error {
	_, client, err := a.activeAPIClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return client.UpdateFile(ctx, fileID, map[string]any{"name": strings.TrimSpace(newName)})
}

func (a *DesktopApp) ToggleStar(fileID string, starred bool) error {
	_, client, err := a.activeAPIClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return client.UpdateFile(ctx, fileID, map[string]any{"is_starred": starred})
}

func (a *DesktopApp) DeleteFile(fileID string, permanent bool) error {
	_, client, err := a.activeAPIClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return client.DeleteFile(ctx, fileID, permanent)
}

func (a *DesktopApp) RestoreFile(fileID string) error {
	_, client, err := a.activeAPIClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return client.RestoreFile(ctx, fileID)
}

func (a *DesktopApp) GetFilePreview(item api.FileItem) (*api.PreviewPayload, error) {
	_, client, err := a.activeAPIClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return client.GetFilePreview(ctx, item)
}

func (a *DesktopApp) SaveTextFileContent(fileID, content string) (*api.FileItem, error) {
	_, client, err := a.activeAPIClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return client.SaveTextFileContent(ctx, fileID, content)
}

// --- 雙向同步中心 ---

func (a *DesktopApp) ListSyncPairs() ([]storage.SyncPairRecord, error) {
	return a.store.ListSyncPairs("")
}

func (a *DesktopApp) AddSyncPair(driveID, driveName, localDir, conflictPolicy string, watchMode bool) (*storage.SyncPairRecord, error) {
	acc, _, err := a.activeAPIClient()
	if err != nil {
		return nil, err
	}
	return a.syncMgr.AddPair(storage.SyncPairRecord{
		AccountID:      acc.ID,
		DriveID:        driveID,
		DriveName:      driveName,
		LocalDir:       localDir,
		ConflictPolicy: conflictPolicy,
		WatchMode:      watchMode,
		Enabled:        true,
	})
}

func (a *DesktopApp) UpdateSyncPair(pair storage.SyncPairRecord) error {
	return a.syncMgr.UpdatePair(pair)
}

func (a *DesktopApp) RemoveSyncPair(pairID string) error {
	return a.syncMgr.RemovePair(pairID)
}

func (a *DesktopApp) SyncPairNow(pairID string) error {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		_, _ = a.syncMgr.SyncPairNow(ctx, pairID)
	}()
	return nil
}

func (a *DesktopApp) SyncAllNow() {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	a.syncMgr.SyncAllNow(ctx)
}

func (a *DesktopApp) TogglePauseAllSync() bool {
	next := !a.syncMgr.IsPaused()
	a.syncMgr.SetPaused(next)
	return next
}

func (a *DesktopApp) GetIgnoreRules(localDir string) (string, error) {
	return a.syncMgr.ReadIgnoreFile(localDir)
}

func (a *DesktopApp) SaveIgnoreRules(localDir, content string) error {
	return a.syncMgr.WriteIgnoreFile(localDir, content)
}

func (a *DesktopApp) ListSyncActivities() ([]storage.SyncActivityRecord, error) {
	return a.store.ListSyncActivities(60)
}

// --- 原生背景傳輸中心 ---

func (a *DesktopApp) ListTransfers() ([]storage.TransferRecord, error) {
	return a.store.ListTransfers(100)
}

func (a *DesktopApp) EnqueueUploadFiles(driveID, parentID string, localPaths []string) (int, error) {
	acc, _, err := a.activeAPIClient()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, p := range localPaths {
		if _, err := a.transferMgr.EnqueueUpload(acc.ID, driveID, parentID, p); err == nil {
			count++
		}
	}
	return count, nil
}

func (a *DesktopApp) EnqueueUploadFolder(driveID, parentID, folderPath string) (int, error) {
	acc, _, err := a.activeAPIClient()
	if err != nil {
		return 0, err
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.transferMgr.EnqueueUploadFolder(ctx, acc.ID, driveID, parentID, folderPath)
}

func (a *DesktopApp) EnqueueDownloadFile(driveID, fileID, fileName string, totalBytes int64) (*storage.TransferRecord, error) {
	acc, _, err := a.activeAPIClient()
	if err != nil {
		return nil, err
	}
	settings, _ := a.store.GetSettings(a.paths.DefaultDown)
	return a.transferMgr.EnqueueDownload(acc.ID, driveID, fileID, fileName, totalBytes, settings.DownloadDir)
}

func (a *DesktopApp) CancelTransfer(transferID string) {
	a.transferMgr.Cancel(transferID)
}

func (a *DesktopApp) ClearFinishedTransfers() error {
	return a.transferMgr.ClearFinished()
}

// --- WebDAV 本機磁碟掛載 ---

func (a *DesktopApp) MountDriveWebDAV(driveID, driveLetter string) error {
	if a.mount == nil {
		return errors.New("此作業系統暫不支援一鍵 WebDAV 磁碟掛載")
	}
	acc, _, err := a.activeAPIClient()
	if err != nil {
		return err
	}
	apiKey, err := a.creds.Get(acc.ID)
	if err != nil || apiKey == "" {
		return errors.New("找不到帳號 API Key")
	}
	webdavURL := fmt.Sprintf("%s/webdav/%s/", strings.TrimRight(acc.ServerURL, "/"), driveID)
	return a.mount.MountWebDAV(driveLetter, webdavURL, acc.Username, apiKey)
}

func (a *DesktopApp) UnmountDriveWebDAV(driveLetter string) error {
	if a.mount == nil {
		return errors.New("此作業系統暫不支援卸載")
	}
	return a.mount.Unmount(driveLetter)
}

func (a *DesktopApp) ListMountedDrives() ([]string, error) {
	if a.mount == nil {
		return nil, nil
	}
	return a.mount.ListMounted()
}

func (a *DesktopApp) DiagnoseWebDAV() platform.WebDAVDiagnostics {
	if a.mount == nil {
		return platform.WebDAVDiagnostics{Summary: "此作業系統不支援 WebDAV 磁碟掛載"}
	}
	return a.mount.DiagnoseWebDAV()
}

func (a *DesktopApp) EnableHTTPWebDAV() error {
	if a.mount == nil {
		return errors.New("此作業系統不支援自動設定 WebDAV")
	}
	return a.mount.EnableHTTPWebDAV()
}

func (a *DesktopApp) openFirstSyncDir() {
	pairs, err := a.store.ListSyncPairs("")
	if err == nil && len(pairs) > 0 && a.shell != nil {
		_ = a.shell.OpenInFileManager(pairs[0].LocalDir)
		return
	}
	settings, _ := a.store.GetSettings(a.paths.DefaultDown)
	if a.shell != nil {
		_ = os.MkdirAll(settings.DownloadDir, 0o750)
		_ = a.shell.OpenInFileManager(settings.DownloadDir)
	}
}
