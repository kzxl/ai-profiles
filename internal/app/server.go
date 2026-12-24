package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"aip/internal/platform"
)

// ServerState describes the running `aip serve` process (<root>/serve.json).
type ServerState struct {
	PID     int       `json:"pid"`
	Addr    string    `json:"addr"`
	URL     string    `json:"url"` // without token
	Started time.Time `json:"started"`
}

func serverStatePath() string { return filepath.Join(platform.Root(), "serve.json") }

// ServeLog is where a background server writes its output.
func ServeLog() string { return filepath.Join(platform.Root(), "serve.log") }

func WriteServerState(st ServerState) error {
	data, _ := json.Marshal(st)
	return os.WriteFile(serverStatePath(), data, 0o600)
}

// ClearServerState removes serve.json if it belongs to this process.
func ClearServerState() {
	if st, err := RunningServer(); err == nil && st.PID == os.Getpid() {
		_ = os.Remove(serverStatePath())
	}
}

// RunningServer returns the live server state, or an error if none runs.
func RunningServer() (ServerState, error) {
	var st ServerState
	data, err := os.ReadFile(serverStatePath())
	if err != nil {
		return st, errors.New("no server running")
	}
	if json.Unmarshal(data, &st) != nil || !platform.ProcessAlive(st.PID) {
		_ = os.Remove(serverStatePath())
		return st, errors.New("no server running")
	}
	return st, nil
}

const autostartName = "aip"

func (s *Service) Autostart() (bool, error) { return platform.AutostartEnabled(autostartName) }

// SetAutostart starts the background server at login.
func (s *Service) SetAutostart(on bool) error {
	if !on {
		return platform.DisableAutostart(autostartName)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return platform.EnableAutostart(autostartName, exe, "serve", "--background")
}
