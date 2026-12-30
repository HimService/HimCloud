//go:build windows

package platform

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	runRegistryPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	runRegistryName = "MyCloudDesktop"
)

// WindowsShell 實作 Windows 原生系統整合（檔案總管、開機自啟、系統通知與 WebDAV 磁碟掛載）。
type WindowsShell struct{}

// NewPlatformShell 建立 Windows 原生 Shell 整合器。
func NewPlatformShell() PlatformShell {
	return &WindowsShell{}
}

// NewMountProvider 建立 Windows 網路磁碟掛載實作（WebDAV）。
func NewMountProvider() MountProvider {
	return &WindowsShell{}
}

// OpenInFileManager 在 Windows 檔案總管中開啟資料夾或選取特定檔案。
func (s *WindowsShell) OpenInFileManager(targetPath string) error {
	clean := filepath.Clean(strings.TrimSpace(targetPath))
	if clean == "" {
		return errors.New("路徑不可為空")
	}
	info, err := os.Stat(clean)
	if err != nil {
		return fmt.Errorf("找不到目標路徑: %w", err)
	}
	var cmd *exec.Cmd
	if info.IsDir() {
		cmd = exec.Command("explorer.exe", clean)
	} else {
		cmd = exec.Command("explorer.exe", "/select,"+clean)
	}
	return cmd.Start()
}

// OpenWithDefaultApp 使用 Windows 預設關聯程式開啟本機檔案。
func (s *WindowsShell) OpenWithDefaultApp(targetPath string) error {
	clean := filepath.Clean(strings.TrimSpace(targetPath))
	if clean == "" {
		return errors.New("檔案路徑不可為空")
	}
	if _, err := os.Stat(clean); err != nil {
		return fmt.Errorf("找不到目標檔案: %w", err)
	}
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", clean)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

// SetAutoStart 透過目前使用者登錄檔（HKCU Run）設定或取消開機自動啟動。
func (s *WindowsShell) SetAutoStart(enabled bool, minimized bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runRegistryPath, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return fmt.Errorf("無法開啟 Windows 開機啟動登錄檔: %w", err)
	}
	defer key.Close()

	if !enabled {
		err = key.DeleteValue(runRegistryName)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}

	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	val := fmt.Sprintf(`"%s"`, exePath)
	if minimized {
		val += " --minimized"
	}
	return key.SetStringValue(runRegistryName, val)
}

// IsAutoStartEnabled 檢查目前是否已啟用開機自動啟動。
func (s *WindowsShell) IsAutoStartEnabled() (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, runRegistryPath, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	defer key.Close()
	_, _, err = key.GetStringValue(runRegistryName)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// ShowNotification 發送 Windows 原生系統通知（非同步背景執行，不阻塞主執行緒）。
func (s *WindowsShell) ShowNotification(title, message string) error {
	// 以純淨 PowerShell WinRT Toast 腳本觸發，對輸入進行單引號跳脫避免注入。
	esc := func(v string) string {
		v = strings.ReplaceAll(v, "&", "&amp;")
		v = strings.ReplaceAll(v, "<", "&lt;")
		v = strings.ReplaceAll(v, ">", "&gt;")
		return strings.ReplaceAll(v, "'", "''")
	}
	script := fmt.Sprintf(`
try {
  [Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
  [Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
  $xml = New-Object Windows.Data.Xml.Dom.XmlDocument
  $xml.LoadXml('<toast><visual><binding template="ToastText02"><text id="1">%s</text><text id="2">%s</text></binding></visual></toast>')
  $toast = [Windows.UI.Notifications.ToastNotification]::new($xml)
  [Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('MyCloud Desktop').Show($toast)
} catch {}
`, esc(title), esc(message))

	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

var (
	driveLetterRe             = regexp.MustCompile(`^[D-Z]:$`)
	mprDLL                    = syscall.NewLazyDLL("mpr.dll")
	procWNetAddConnection2W   = mprDLL.NewProc("WNetAddConnection2W")
	procWNetCancelConnection2 = mprDLL.NewProc("WNetCancelConnection2W")
	procWNetGetConnectionW    = mprDLL.NewProc("WNetGetConnectionW")
)

const (
	resTypeDisk          = 0x00000001
	winErrBadNetName     = 67
	winErrBadNetPath     = 53
	winErrAlreadyAssign  = 85
	winErrInvalidPass    = 86
	winErrLogonFailure   = 1326
	winErrNotAuth        = 1244
	webClientParamsPath  = `SYSTEM\CurrentControlSet\Services\WebClient\Parameters`
)

type netResourceW struct {
	Scope       uint32
	Type        uint32
	DisplayType uint32
	Usage       uint32
	LocalName   *uint16
	RemoteName  *uint16
	Comment     *uint16
	Provider    *uint16
}

// toWebDAVUNC 將 http(s)://host:port/webdav/<id>/ 轉換為 Windows WebClient 最相容的 UNC 路徑。
func toWebDAVUNC(rawURL string) (string, bool, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return "", false, errors.New("無效的 WebDAV 網址")
	}
	isHTTPS := strings.EqualFold(u.Scheme, "https")
	host := u.Hostname()
	port := u.Port()

	hostPart := host
	if isHTTPS {
		hostPart += "@SSL"
	}
	if port != "" {
		hostPart += "@" + port
	}
	cleanPath := strings.Trim(u.Path, "/")
	cleanPath = strings.ReplaceAll(cleanPath, "/", `\`)
	unc := fmt.Sprintf(`\\%s\DavWWWRoot`, hostPart)
	if cleanPath != "" {
		unc += `\` + cleanPath
	}
	return unc, isHTTPS, nil
}

// DiagnoseWebDAV 檢查本機 Windows WebClient 服務狀態與 BasicAuthLevel 設定。
func (s *WindowsShell) DiagnoseWebDAV() WebDAVDiagnostics {
	diag := WebDAVDiagnostics{}

	// 1. 檢查 WebClient 服務是否運行
	cmd := exec.Command("sc.exe", "query", "WebClient")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.Output(); err == nil && strings.Contains(string(out), "RUNNING") {
		diag.WebClientRunning = true
	}

	// 2. 讀取 BasicAuthLevel（0=停用, 1=僅HTTPS, 2=允許HTTP與HTTPS）
	if key, err := registry.OpenKey(registry.LOCAL_MACHINE, webClientParamsPath, registry.QUERY_VALUE); err == nil {
		if val, _, qErr := key.GetIntegerValue("BasicAuthLevel"); qErr == nil {
			diag.BasicAuthLevel = int(val)
		}
		key.Close()
	}
	diag.SupportsHTTP = diag.BasicAuthLevel >= 2

	switch {
	case !diag.WebClientRunning:
		diag.Summary = "Windows WebClient 服務尚未啟動，請點擊下方按鈕以系統管理員權限啟用。"
	case !diag.SupportsHTTP:
		diag.Summary = fmt.Sprintf("WebClient 運行中，但目前 BasicAuthLevel = %d（僅允許 HTTPS）。若要掛載本機 HTTP 伺服器，請點擊啟用 HTTP 支援。", diag.BasicAuthLevel)
	default:
		diag.Summary = "Windows WebClient 服務正常，同時支援 HTTPS 與 HTTP 掛載。"
	}
	return diag
}

// EnableHTTPWebDAV 透過 Windows UAC 提權將 BasicAuthLevel 設為 2 並啟動/重啟 WebClient 服務。
func (s *WindowsShell) EnableHTTPWebDAV() error {
	inner := `Set-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Services\WebClient\Parameters' -Name 'BasicAuthLevel' -Value 2 -Type DWord; Set-Service -Name WebClient -StartupType Automatic; Restart-Service -Name WebClient -Force`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-WindowStyle", "Hidden", "-Command",
		fmt.Sprintf(`Start-Process powershell.exe -Verb RunAs -Wait -WindowStyle Hidden -ArgumentList '-NoProfile','-Command',"%s"`, inner))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("未完成系統管理員授權或設定失敗: %w", err)
	}
	return nil
}

// MountWebDAV 透過 Windows 原生 Win32 API（WNetAddConnection2W）將 MyCloud WebDAV 掛載為本機磁碟，完全避免字碼頁亂碼。
func (s *WindowsShell) MountWebDAV(driveLetter, webdavURL, username, apiKey string) error {
	letter := strings.ToUpper(strings.TrimSpace(driveLetter))
	if len(letter) == 1 {
		letter += ":"
	}
	if !driveLetterRe.MatchString(letter) {
		return errors.New("磁碟代號格式錯誤，請選擇 D: 至 Z:")
	}
	if strings.TrimSpace(webdavURL) == "" || strings.TrimSpace(apiKey) == "" {
		return errors.New("缺少 WebDAV 網址或 API Key")
	}
	if strings.TrimSpace(username) == "" {
		username = "mycloud"
	}

	uncPath, isHTTPS, err := toWebDAVUNC(webdavURL)
	if err != nil {
		return err
	}

	// 掛載前先做環境檢查，提早給予清楚的中文原因與修復指引
	diag := s.DiagnoseWebDAV()
	if !diag.WebClientRunning {
		return errors.New("Windows WebClient 服務未啟動，請先點擊上方「一鍵啟用 WebDAV 環境」按鈕。")
	}
	if !isHTTPS && !diag.SupportsHTTP {
		return fmt.Errorf("Windows 預設限制 WebDAV 僅允許 HTTPS 連線（目前 BasicAuthLevel = %d），無法直接掛載 HTTP 網址。請點擊上方「一鍵啟用 HTTP WebDAV 支援」或改用 HTTPS 伺服器。", diag.BasicAuthLevel)
	}

	localPtr, err := syscall.UTF16PtrFromString(letter)
	if err != nil {
		return err
	}
	remotePtr, err := syscall.UTF16PtrFromString(uncPath)
	if err != nil {
		return err
	}
	userPtr, err := syscall.UTF16PtrFromString(username)
	if err != nil {
		return err
	}
	passPtr, err := syscall.UTF16PtrFromString(apiKey)
	if err != nil {
		return err
	}

	nr := netResourceW{
		Type:       resTypeDisk,
		LocalName:  localPtr,
		RemoteName: remotePtr,
	}

	r1, _, _ := procWNetAddConnection2W.Call(
		uintptr(unsafe.Pointer(&nr)),
		uintptr(unsafe.Pointer(passPtr)),
		uintptr(unsafe.Pointer(userPtr)),
		0,
	)
	if r1 != 0 {
		return formatWinMountError(r1, isHTTPS)
	}
	return nil
}

func formatWinMountError(code uintptr, isHTTPS bool) error {
	switch code {
	case winErrAlreadyAssign:
		return errors.New("此磁碟機代號已被使用，請選擇其他代號（例如 Y: 或 X:）")
	case winErrInvalidPass, winErrLogonFailure, winErrNotAuth:
		return errors.New("驗證失敗：請確認此帳號的 API Key 具備 webdav 權限，且伺服器管理後台已啟用 WebDAV 功能")
	case winErrBadNetName, winErrBadNetPath:
		if !isHTTPS {
			return fmt.Errorf("找不到網路名稱（錯誤碼 %d）：請確認伺服器已開啟 WebDAV，且已重啟 Windows WebClient 服務套用 BasicAuthLevel=2", code)
		}
		return fmt.Errorf("找不到網路名稱（錯誤碼 %d）：請確認伺服器已開啟 WebDAV、SSL 憑證有效且 Windows WebClient 服務正在執行", code)
	default:
		return fmt.Errorf("掛載 WebDAV 磁碟失敗（Windows 錯誤碼 %d：%s）", code, syscall.Errno(code).Error())
	}
}

// Unmount 透過 Win32 原生 API（WNetCancelConnection2W）卸載已掛載的網路磁碟代號。
func (s *WindowsShell) Unmount(driveLetter string) error {
	letter := strings.ToUpper(strings.TrimSpace(driveLetter))
	if len(letter) == 1 {
		letter += ":"
	}
	if !driveLetterRe.MatchString(letter) {
		return errors.New("無效的磁碟代號")
	}
	localPtr, err := syscall.UTF16PtrFromString(letter)
	if err != nil {
		return err
	}
	r1, _, _ := procWNetCancelConnection2.Call(uintptr(unsafe.Pointer(localPtr)), 0, 1)
	if r1 != 0 {
		return fmt.Errorf("卸載網路磁碟失敗（Windows 錯誤碼 %d）", r1)
	}
	return nil
}

// ListMounted 透過 Win32 WNetGetConnectionW 掃描 D: 至 Z:，列出指向 DavWWWRoot / webdav 的已掛載磁碟（完全無字碼頁問題）。
func (s *WindowsShell) ListMounted() ([]string, error) {
	var mounted []string
	buf := make([]uint16, 1024)
	for ch := 'D'; ch <= 'Z'; ch++ {
		letter := fmt.Sprintf("%c:", ch)
		localPtr, _ := syscall.UTF16PtrFromString(letter)
		bufLen := uint32(len(buf))
		r1, _, _ := procWNetGetConnectionW.Call(
			uintptr(unsafe.Pointer(localPtr)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&bufLen)),
		)
		if r1 == 0 {
			remote := strings.ToLower(syscall.UTF16ToString(buf))
			if strings.Contains(remote, "davwwwroot") || strings.Contains(remote, "webdav") {
				mounted = append(mounted, letter)
			}
		}
	}
	return mounted, nil
}
