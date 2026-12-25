package app

import (
	"os"
	"path/filepath"

	"aip/internal/platform"
	"aip/internal/task"
)

const (
	probePrompt  = "This is a connection check. Do not use any tools. Reply with exactly: OK"
	probeTimeout = 180
)

// Probe sends a tiny prompt to check that the login really works; only ever
// started by the user for one chosen profile. It runs despite a cooldown so a
// fixed login can be confirmed, and a success clears that cooldown.
func (s *Service) Probe(tool, name string, wait bool) (task.Task, error) {
	dir := filepath.Join(platform.Root(), "probe")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return task.Task{}, err
	}
	return s.StartTask(task.Request{Tool: tool, Profile: name, Prompt: probePrompt, Cwd: dir, Sandbox: "read-only",
		TimeoutSec: probeTimeout, Source: "probe", IgnoreCooldown: true}, wait)
}
