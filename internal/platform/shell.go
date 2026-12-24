package platform

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// MergeEnv returns the current environment with overrides applied
// (keys compared case-insensitively, as on Windows).
func MergeEnv(overrides map[string]string) []string {
	var env []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		drop := false
		for k := range overrides {
			if strings.EqualFold(k, key) {
				drop = true
				break
			}
		}
		if !drop {
			env = append(env, kv)
		}
	}
	for k, v := range overrides {
		env = append(env, k+"="+v)
	}
	return env
}

// KillTree kills p and, on Windows, every process it started.
func KillTree(p *os.Process) error {
	if p == nil {
		return nil
	}
	if runtime.GOOS == "windows" {
		if err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(p.Pid)).Run(); err == nil {
			return nil
		}
	}
	return p.Kill()
}

// StartWindow starts exe with args in a new console window titled title.
func StartWindow(title, exe string, args ...string) error {
	if runtime.GOOS != "windows" {
		return errors.New("opening a new window is only supported on Windows")
	}
	cmd := exec.Command("cmd", append([]string{"/c", "start", title, exe}, args...)...)
	HideWindow(cmd) // hides only the helper cmd.exe; start still opens the new console
	return cmd.Start()
}

// AddToUserPath appends dir to the user PATH if it is not there yet.
func AddToUserPath(dir string) (bool, error) {
	if runtime.GOOS != "windows" {
		return false, errors.New("only supported on Windows")
	}
	script := `$d=$env:AIP_BIN; $p=[Environment]::GetEnvironmentVariable('Path','User'); ` +
		`$parts=@($p -split ';' | Where-Object { $_ }); if ($parts -contains $d) { 'present' } else { ` +
		`[Environment]::SetEnvironmentVariable('Path', (@($parts)+$d) -join ';', 'User'); 'added' }`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "AIP_BIN="+dir)
	out, err := cmd.Output()
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(out)) == "added", nil
}
