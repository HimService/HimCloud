//go:build windows

package plugins

import (
	"os/exec"
	"syscall"
)

// configureProcessAttrs 在 Windows 下為插件子行程設定 CREATE_NO_WINDOW，
// 避免子行程干擾或搶佔父行程終端機（Console）的輸入輸出控制權。
func configureProcessAttrs(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}
