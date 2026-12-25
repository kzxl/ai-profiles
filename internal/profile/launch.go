package profile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"aip/internal/adapter"
	"aip/internal/platform"
)

// RunInteractive runs the tool in the current console as profile p.
func RunInteractive(a *adapter.Adapter, p Profile, args []string) (int, error) {
	if _, err := os.Stat(p.Home); err != nil {
		return 1, fmt.Errorf("profile home %s does not exist", p.Home)
	}
	if err := CheckIsolation(a, p); err != nil {
		return 1, err
	}
	exe, err := exec.LookPath(a.Executable)
	if err != nil {
		return 1, fmt.Errorf("%s not found on PATH", a.Executable)
	}
	if err := platform.CheckBatchArgs(exe, args); err != nil {
		return 1, err
	}
	cmd := platform.Command(context.Background(), exe, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = platform.MergeEnv(a.ProfileEnv(p.Home, p.IsDefault))
	err = cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}

// OpenWindow starts `aip run <tool> <name> [args]` in a new console window.
func OpenWindow(p Profile, args ...string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return platform.StartWindow(p.Tool+":"+p.Name, self, append([]string{"run", p.Tool, p.Name}, args...)...)
}

// WriteShim creates <bin>/<tool>-<name>.cmd that sets the profile env and calls the tool directly.
func WriteShim(a *adapter.Adapter, p Profile, binDir string) (string, error) {
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", err
	}
	lines := []string{"@echo off", "setlocal"}
	for k, v := range a.ProfileEnv(p.Home, p.IsDefault) {
		lines = append(lines, fmt.Sprintf(`set "%s=%s"`, k, v))
	}
	lines = append(lines, a.Executable+" %*")
	path := filepath.Join(binDir, p.Tool+"-"+p.Name+".cmd")
	return path, os.WriteFile(path, []byte(strings.Join(lines, "\r\n")+"\r\n"), 0o755)
}

// WriteTerminalFragment writes a Windows Terminal fragment with one profile per account.
func WriteTerminalFragment(path string, views []View) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if path == "" {
		path = filepath.Join(os.Getenv("LOCALAPPDATA"), `Microsoft\Windows Terminal\Fragments\ai-profiles\ai-profiles.json`)
	}
	type wtProfile struct {
		Name              string `json:"name"`
		Commandline       string `json:"commandline"`
		StartingDirectory string `json:"startingDirectory"`
		TabTitle          string `json:"tabTitle"`
		SuppressTitle     bool   `json:"suppressApplicationTitle"`
	}
	list := []wtProfile{}
	for _, v := range views {
		list = append(list, wtProfile{
			Name:              fmt.Sprintf("%s (%s)", v.Tool, v.Name),
			Commandline:       fmt.Sprintf(`"%s" run %s %s`, self, v.Tool, v.Name),
			StartingDirectory: "%USERPROFILE%",
			TabTitle:          v.Tool + ":" + v.Name,
			SuppressTitle:     true,
		})
	}
	data, _ := json.MarshalIndent(map[string]any{"profiles": list}, "", "  ")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, data, 0o644)
}
