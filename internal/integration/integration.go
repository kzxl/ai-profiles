// Package integration registers aip's MCP server with agent tools
// (Cursor, Codex, Claude Code). Installs only run on explicit user action and
// back up the target config file first.
package integration

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const ServerName = "aip"

type Status struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Available   bool   `json:"available"` // the tool seems installed
	Installed   bool   `json:"installed"` // aip is registered with it
	Target      string `json:"target"`    // config file or command it changes
	Detail      string `json:"detail,omitempty"`
	// Command is the aip executable the tool is configured to start.
	Command string `json:"command,omitempty"`
	// Outdated means Command is not the expected executable; installing again fixes it.
	Outdated bool `json:"outdated,omitempty"`
}

// Integration knows how to detect and register aip with one tool.
type Integration interface {
	Status(exe string) Status
	Install(exe string) (string, error) // returns a human-readable result
}

var (
	mu  sync.RWMutex
	all = map[string]Integration{}
)

// Register adds an integration. Call from init().
func Register(id string, i Integration) {
	mu.Lock()
	defer mu.Unlock()
	all[id] = i
}

func List(exe string) []Status {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Status, 0, len(all))
	for id, i := range all {
		st := i.Status(exe)
		st.ID = id
		st.Outdated = st.Installed && st.Command != "" && !samePath(st.Command, exe)
		out = append(out, st)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

func Install(id, exe string) (string, error) {
	mu.RLock()
	i, ok := all[id]
	mu.RUnlock()
	if !ok {
		return "", fmt.Errorf("unknown integration %q", id)
	}
	if exe == "" {
		return "", errors.New("cannot determine the aip executable path")
	}
	return i.Install(exe)
}

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// backup copies path next to itself before it is modified.
func backup(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	dst := path + ".aip-backup-" + time.Now().Format("20060102-150405")
	return dst, os.WriteFile(dst, data, 0o600)
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".aip-tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func installed(backupPath, target string) string {
	if backupPath == "" {
		return "created " + target
	}
	return "updated " + target + " (backup: " + filepath.Base(backupPath) + ")"
}
