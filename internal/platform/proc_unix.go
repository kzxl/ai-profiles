//go:build !windows

package platform

import (
	"context"
	"os/exec"
	"syscall"
)

func HideWindow(*exec.Cmd) {}

func Detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func Command(ctx context.Context, exe string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, exe, args...)
}
