//go:build !windows

package platform

import (
	"os/exec"
	"syscall"
)

func HideWindow(*exec.Cmd) {}

func Detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
