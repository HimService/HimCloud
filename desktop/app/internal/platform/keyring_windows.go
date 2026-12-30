//go:build windows

package platform

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

const (
	credTypeGeneric          = 1
	credPersistLocalMachine  = 2
	credTargetPrefix         = "MyCloudDesktop:Account:"
	errWinElementNotFound    = syscall.Errno(1168)
)

var (
	advapi32       = syscall.NewLazyDLL("advapi32.dll")
	procCredWriteW = advapi32.NewProc("CredWriteW")
	procCredReadW  = advapi32.NewProc("CredReadW")
	procCredDelete = advapi32.NewProc("CredDeleteW")
	procCredFree   = advapi32.NewProc("CredFree")
)

type winCredential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        syscall.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

// WindowsCredentialStore 使用 Windows 原生 Credential Manager（DPAPI 保護）安全保存 API Key。
type WindowsCredentialStore struct{}

// NewCredentialStore 建立 Windows 原生憑證儲存實例。
func NewCredentialStore() CredentialStore {
	return &WindowsCredentialStore{}
}

func (s *WindowsCredentialStore) targetName(accountID string) string {
	return credTargetPrefix + accountID
}

// Set 將帳號金鑰加密寫入 Windows 憑證管理員。
func (s *WindowsCredentialStore) Set(accountID, secret string) error {
	if accountID == "" {
		return errors.New("帳號識別碼不可為空")
	}
	targetUTF16, err := syscall.UTF16PtrFromString(s.targetName(accountID))
	if err != nil {
		return err
	}
	userUTF16, err := syscall.UTF16PtrFromString(accountID)
	if err != nil {
		return err
	}
	blob := []byte(secret)
	var blobPtr *byte
	if len(blob) > 0 {
		blobPtr = &blob[0]
	}

	cred := winCredential{
		Type:               credTypeGeneric,
		TargetName:         targetUTF16,
		CredentialBlobSize: uint32(len(blob)),
		CredentialBlob:     blobPtr,
		Persist:            credPersistLocalMachine,
		UserName:           userUTF16,
	}

	r1, _, callErr := procCredWriteW.Call(uintptr(unsafe.Pointer(&cred)), 0)
	if r1 == 0 {
		return fmt.Errorf("寫入 Windows 憑證管理員失敗: %w", callErr)
	}
	return nil
}

// Get 從 Windows 憑證管理員讀取帳號金鑰。
func (s *WindowsCredentialStore) Get(accountID string) (string, error) {
	if accountID == "" {
		return "", errors.New("帳號識別碼不可為空")
	}
	targetUTF16, err := syscall.UTF16PtrFromString(s.targetName(accountID))
	if err != nil {
		return "", err
	}
	var credPtr *winCredential
	r1, _, callErr := procCredReadW.Call(
		uintptr(unsafe.Pointer(targetUTF16)),
		uintptr(credTypeGeneric),
		0,
		uintptr(unsafe.Pointer(&credPtr)),
	)
	if r1 == 0 {
		if errors.Is(callErr, errWinElementNotFound) {
			return "", nil
		}
		return "", fmt.Errorf("讀取 Windows 憑證管理員失敗: %w", callErr)
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(credPtr)))

	if credPtr.CredentialBlobSize == 0 || credPtr.CredentialBlob == nil {
		return "", nil
	}
	data := unsafe.Slice(credPtr.CredentialBlob, credPtr.CredentialBlobSize)
	return string(data), nil
}

// Delete 從 Windows 憑證管理員移除帳號金鑰。
func (s *WindowsCredentialStore) Delete(accountID string) error {
	if accountID == "" {
		return nil
	}
	targetUTF16, err := syscall.UTF16PtrFromString(s.targetName(accountID))
	if err != nil {
		return err
	}
	r1, _, callErr := procCredDelete.Call(
		uintptr(unsafe.Pointer(targetUTF16)),
		uintptr(credTypeGeneric),
		0,
	)
	if r1 == 0 && !errors.Is(callErr, errWinElementNotFound) {
		return fmt.Errorf("刪除 Windows 憑證失敗: %w", callErr)
	}
	return nil
}
