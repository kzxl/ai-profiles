//go:build windows

package platform

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	createNoWindow        = 0x08000000
	createNewProcessGroup = 0x00000200
	detachedProcess       = 0x00000008
)

func sysAttr(cmd *exec.Cmd) *syscall.SysProcAttr {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	return cmd.SysProcAttr
}

// HideWindow keeps a console child from flashing a window when aip itself
// runs without a console (background server).
func HideWindow(cmd *exec.Cmd) {
	a := sysAttr(cmd)
	a.HideWindow = true
	a.CreationFlags |= createNoWindow
}

// Detach makes cmd outlive the current process without a console window.
func Detach(cmd *exec.Cmd) {
	a := sysAttr(cmd)
	a.HideWindow = true
	a.CreationFlags |= createNoWindow | createNewProcessGroup | detachedProcess
}

// Command is exec.CommandContext that also runs .cmd/.bat scripts whose path
// contains spaces. Windows starts batch files as `cmd /c <line>`, and cmd's
// quote stripping breaks a quoted path followed by quoted arguments; /s keeps
// everything inside the outer quotes literal. Callers must still validate
// arguments with CheckBatchArgs.
func Command(ctx context.Context, exe string, args ...string) *exec.Cmd {
	path := exe
	if filepath.Ext(path) == "" || !filepath.IsAbs(path) {
		if p, err := exec.LookPath(exe); err == nil {
			path = p
		}
	}
	if !IsBatch(path) {
		return exec.CommandContext(ctx, path, args...)
	}
	comspec := os.Getenv("ComSpec")
	if comspec == "" {
		comspec = "cmd.exe"
	}
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, syscall.EscapeArg(path))
	for _, a := range args {
		parts = append(parts, syscall.EscapeArg(a))
	}
	cmd := exec.CommandContext(ctx, comspec)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: syscall.EscapeArg(comspec) + ` /d /s /c "` + strings.Join(parts, " ") + `"`}
	return cmd
}
