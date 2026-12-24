package platform

import (
	"errors"
	"os/exec"
	"runtime"
	"strings"
)

const runKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

var errAutostart = errors.New("autostart is only supported on Windows")

func reg(args ...string) ([]byte, error) {
	cmd := exec.Command("reg", args...)
	HideWindow(cmd)
	return cmd.CombinedOutput()
}

// EnableAutostart runs exe with args at user login (HKCU Run key).
func EnableAutostart(name, exe string, args ...string) error {
	if runtime.GOOS != "windows" {
		return errAutostart
	}
	value := `"` + exe + `" ` + strings.Join(args, " ")
	if out, err := reg("add", runKey, "/v", name, "/t", "REG_SZ", "/d", value, "/f"); err != nil {
		return errors.New(strings.TrimSpace(string(out)))
	}
	return nil
}

func DisableAutostart(name string) error {
	if runtime.GOOS != "windows" {
		return errAutostart
	}
	if on, _ := AutostartEnabled(name); !on {
		return nil
	}
	if out, err := reg("delete", runKey, "/v", name, "/f"); err != nil {
		return errors.New(strings.TrimSpace(string(out)))
	}
	return nil
}

func AutostartEnabled(name string) (bool, error) {
	if runtime.GOOS != "windows" {
		return false, nil
	}
	_, err := reg("query", runKey, "/v", name)
	return err == nil, nil
}
