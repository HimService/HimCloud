//go:build windows

package platform

import (
	"fmt"
	"syscall"
	"unsafe"
)

const (
	winErrAlreadyExists = syscall.Errno(183)
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW = kernel32.NewProc("CreateMutexW")
)

// WindowsSingleInstanceLock 透過 Windows Named Mutex 確保同一時間僅有一個桌面客戶端運作。
type WindowsSingleInstanceLock struct {
	name   string
	handle syscall.Handle
}

// NewSingleInstanceLock 建立單一實例鎖。
func NewSingleInstanceLock(name string) SingleInstanceLock {
	return &WindowsSingleInstanceLock{name: `Local\` + name}
}

// Acquire 嘗試取得系統鎖；回傳 false 代表已有另一個實例正在執行。
func (l *WindowsSingleInstanceLock) Acquire() (bool, error) {
	namePtr, err := syscall.UTF16PtrFromString(l.name)
	if err != nil {
		return false, err
	}
	r1, _, callErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(namePtr)))
	if r1 == 0 {
		return false, fmt.Errorf("建立單一實例鎖定失敗: %w", callErr)
	}
	l.handle = syscall.Handle(r1)
	if callErr == winErrAlreadyExists {
		_ = syscall.CloseHandle(l.handle)
		l.handle = 0
		return false, nil
	}
	return true, nil
}

// Release 釋放 Named Mutex。
func (l *WindowsSingleInstanceLock) Release() error {
	if l.handle != 0 {
		err := syscall.CloseHandle(l.handle)
		l.handle = 0
		return err
	}
	return nil
}
