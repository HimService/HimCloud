//go:build windows

package platform

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

// 純 Go 零 CGO Windows 原生系統匣（Shell_NotifyIconW + 隱藏訊息視窗 + 原生右鍵彈出選單）。
const (
	wmApp              = 0x8000
	wmTrayCallback     = wmApp + 1
	wmDestroy          = 0x0002
	wmCommand          = 0x0111
	wmLButtonUp        = 0x0202
	wmLButtonDblClk    = 0x0203
	wmRButtonUp        = 0x0205
	wmContextMenu      = 0x007B
	nimAdd             = 0x00000000
	nimModify          = 0x00000001
	nimDelete          = 0x00000002
	nifMessage         = 0x00000001
	nifIcon            = 0x00000002
	nifTip             = 0x00000004
	mfString           = 0x00000000
	mfSeparator        = 0x00000800
	tpmBottomAlign     = 0x0020
	tpmLeftAlign       = 0x0000
	tpmReturnCmd       = 0x0100
	idiApplication     = 32512
	idiShield          = 32518
	idiWarning         = 32515
	idiError           = 32513
	cmdShowWindow      = 1001
	cmdSyncNow         = 1002
	cmdTogglePause     = 1003
	cmdOpenSyncRoot    = 1004
	cmdQuit            = 1005
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	shell32                 = syscall.NewLazyDLL("shell32.dll")
	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procLoadIconW           = user32.NewProc("LoadIconW")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
)

type wndClassExW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type winPoint struct {
	X int32
	Y int32
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

type notifyIconDataW struct {
	CbSize           uint32
	Hwnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

// WindowsTrayController 管理 Windows 原生工作列系統匣圖示與選單。
type WindowsTrayController struct {
	mu      sync.Mutex
	hwnd    uintptr
	cb      TrayCallbacks
	paused  bool
	tooltip string
	state   TrayState
	stopped bool
}

var (
	activeTrayMu sync.Mutex
	activeTray   *WindowsTrayController
)

// NewTrayController 建立 Windows 原生系統匣控制器。
func NewTrayController() TrayController {
	return &WindowsTrayController{
		tooltip: "MyCloud Desktop — 就緒",
		state:   TrayStateIdle,
	}
}

// Start 在專屬 OS 執行緒上啟動系統匣訊息迴圈。
func (t *WindowsTrayController) Start(cb TrayCallbacks) error {
	t.mu.Lock()
	t.cb = cb
	t.stopped = false
	t.mu.Unlock()

	activeTrayMu.Lock()
	activeTray = t
	activeTrayMu.Unlock()

	ready := make(chan error, 1)
	go t.runLoop(ready)
	return <-ready
}

func (t *WindowsTrayController) runLoop(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("MyCloudDesktopTrayWnd")

	wc := wndClassExW{
		Size:      uint32(unsafe.Sizeof(wndClassExW{})),
		WndProc:   syscall.NewCallback(trayWndProc),
		Instance:  hInst,
		ClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, callErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(className)),
		0, 0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		ready <- callErr
		return
	}

	t.mu.Lock()
	t.hwnd = hwnd
	t.mu.Unlock()

	t.updateIcon(nimAdd)
	ready <- nil

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

// SetState 動態更新系統匣狀態圖示與滑鼠懸停提示文字。
func (t *WindowsTrayController) SetState(state TrayState, tooltip string, paused bool) {
	t.mu.Lock()
	t.state = state
	t.paused = paused
	if tooltip != "" {
		t.tooltip = tooltip
	}
	hwnd := t.hwnd
	stopped := t.stopped
	t.mu.Unlock()

	if hwnd != 0 && !stopped {
		t.updateIcon(nimModify)
	}
}

// Stop 移除系統匣圖示並結束訊息迴圈。
func (t *WindowsTrayController) Stop() {
	t.mu.Lock()
	if t.stopped {
		t.mu.Unlock()
		return
	}
	t.stopped = true
	hwnd := t.hwnd
	t.mu.Unlock()

	if hwnd != 0 {
		nid := notifyIconDataW{
			CbSize: uint32(unsafe.Sizeof(notifyIconDataW{})),
			Hwnd:   hwnd,
			UID:    1,
		}
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		procPostMessageW.Call(hwnd, wmDestroy, 0, 0)
	}
}

func (t *WindowsTrayController) updateIcon(action uintptr) {
	t.mu.Lock()
	hwnd := t.hwnd
	tip := t.tooltip
	state := t.state
	t.mu.Unlock()

	if hwnd == 0 {
		return
	}

	iconRes := uintptr(idiApplication)
	switch state {
	case TrayStateConflict:
		iconRes = idiWarning
	case TrayStateError:
		iconRes = idiError
	case TrayStateSyncing:
		iconRes = idiShield
	}
	hIcon, _, _ := procLoadIconW.Call(0, iconRes)

	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = hwnd
	nid.UID = 1
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmTrayCallback
	nid.HIcon = hIcon
	tipUTF16, _ := syscall.UTF16FromString(tip)
	copy(nid.SzTip[:len(nid.SzTip)-1], tipUTF16)

	procShellNotifyIconW.Call(action, uintptr(unsafe.Pointer(&nid)))
}

func (t *WindowsTrayController) showContextMenu() {
	t.mu.Lock()
	hwnd := t.hwnd
	paused := t.paused
	cb := t.cb
	t.mu.Unlock()

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	appendItem := func(flags uintptr, id uintptr, label string) {
		if label == "" {
			procAppendMenuW.Call(hMenu, flags, id, 0)
			return
		}
		ptr, _ := syscall.UTF16PtrFromString(label)
		procAppendMenuW.Call(hMenu, flags, id, uintptr(unsafe.Pointer(ptr)))
	}

	appendItem(mfString, cmdShowWindow, "開啟 MyCloud 桌面版")
	appendItem(mfSeparator, 0, "")
	appendItem(mfString, cmdSyncNow, "立即同步全部資料夾")
	if paused {
		appendItem(mfString, cmdTogglePause, "繼續背景同步")
	} else {
		appendItem(mfString, cmdTogglePause, "暫停背景同步")
	}
	appendItem(mfString, cmdOpenSyncRoot, "開啟本機同步資料夾")
	appendItem(mfSeparator, 0, "")
	appendItem(mfString, cmdQuit, "結束 MyCloud Desktop")

	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(
		hMenu,
		tpmLeftAlign|tpmBottomAlign|tpmReturnCmd,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		hwnd,
		0,
	)

	switch cmd {
	case cmdShowWindow:
		if cb.OnShowWindow != nil {
			go cb.OnShowWindow()
		}
	case cmdSyncNow:
		if cb.OnSyncNow != nil {
			go cb.OnSyncNow()
		}
	case cmdTogglePause:
		if cb.OnTogglePause != nil {
			go cb.OnTogglePause()
		}
	case cmdOpenSyncRoot:
		if cb.OnOpenSyncRoot != nil {
			go cb.OnOpenSyncRoot()
		}
	case cmdQuit:
		if cb.OnQuit != nil {
			go cb.OnQuit()
		}
	}
}

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	activeTrayMu.Lock()
	t := activeTray
	activeTrayMu.Unlock()

	switch msg {
	case wmTrayCallback:
		switch lParam {
		case wmLButtonUp, wmLButtonDblClk:
			if t != nil && t.cb.OnShowWindow != nil {
				go t.cb.OnShowWindow()
			}
		case wmRButtonUp, wmContextMenu:
			if t != nil {
				t.showContextMenu()
			}
		}
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}
