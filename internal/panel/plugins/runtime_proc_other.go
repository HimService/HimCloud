//go:build !windows

package plugins

import "os/exec"

func configureProcessAttrs(_ *exec.Cmd) {}
