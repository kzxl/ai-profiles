package integration

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"aip/internal/platform"
)

// RuntimePath is the copy of aip that MCP clients start. Clients keep their
// server running, so pointing them at the real executable would lock it
// against rebuilds and updates.
func RuntimePath() string {
	name := "aip"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(platform.Root(), "runtime", name)
}

// IsRuntime reports whether exe is the runtime copy itself.
func IsRuntime(exe string) bool { return samePath(exe, RuntimePath()) }

// SyncRuntime makes the runtime copy match exe and returns its path. A copy
// that is running is moved aside first (Windows allows renaming, not
// overwriting, a running executable); clients pick up the new one on restart.
func SyncRuntime(exe string) (string, error) {
	dst := RuntimePath()
	if exe == "" || samePath(exe, dst) {
		return dst, nil
	}
	si, err := os.Stat(exe)
	if err != nil {
		return "", err
	}
	if di, err := os.Stat(dst); err == nil && di.Size() == si.Size() && di.ModTime().Equal(si.ModTime()) {
		return dst, nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	tmp := dst + ".new"
	if err := copyFile(exe, tmp); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	_ = os.Chtimes(tmp, si.ModTime(), si.ModTime())
	if err := os.Rename(tmp, dst); err != nil {
		old := fmt.Sprintf("%s.old-%d", dst, time.Now().UnixNano())
		if err2 := os.Rename(dst, old); err2 != nil {
			_ = os.Remove(tmp)
			return "", err
		}
		if err := os.Rename(tmp, dst); err != nil {
			return "", err
		}
	}
	olds, _ := filepath.Glob(dst + ".old-*")
	for _, o := range olds {
		_ = os.Remove(o) // still running ones stay until the next sync
	}
	return dst, nil
}

// RefreshRuntime updates an existing runtime copy; it never creates one.
func RefreshRuntime(exe string) {
	if _, err := os.Stat(RuntimePath()); err == nil {
		_, _ = SyncRuntime(exe)
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
