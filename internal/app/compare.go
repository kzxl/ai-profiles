package app

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"aip/internal/task"
)

// MaxCompare is the most profiles one comparison may run on.
const MaxCompare = 6

// CompareRun is one profile of a comparison: the task started there, or why it was not.
type CompareRun struct {
	Tool    string     `json:"tool"`
	Profile string     `json:"profile"`
	Task    *task.Task `json:"task,omitempty"`
	Error   string     `json:"error,omitempty"`
}

type CompareResult struct {
	Group string       `json:"group"`
	Runs  []CompareRun `json:"runs"`
}

// Compare starts the same request on each profile the user picked ("tool/name").
// A profile that cannot run (cooldown, busy, missing) is reported, never replaced.
// Without a worktree the runs share cwd, so they are read-only.
func (s *Service) Compare(req task.Request, profiles []string) (CompareResult, error) {
	if len(profiles) < 2 || len(profiles) > MaxCompare {
		return CompareResult{}, fmt.Errorf("pick between 2 and %d profiles to compare", MaxCompare)
	}
	if req.ResumeTask != "" {
		return CompareResult{}, errors.New("a comparison cannot resume a task")
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return CompareResult{}, errors.New("prompt is required")
	}
	if !req.Worktree {
		if req.Sandbox != "" && req.Sandbox != "read-only" {
			return CompareResult{}, errors.New("runs without a worktree share the folder, so a comparison must be read-only; enable worktree to let each run write")
		}
		req.Sandbox = "read-only"
	}
	req.IgnoreCooldown, req.WaitCooldown = false, false
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	req.Group = "cmp-" + time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(b)

	res := CompareResult{Group: req.Group}
	var seen []string
	for _, key := range profiles {
		tool, name, ok := strings.Cut(key, "/")
		if !ok || tool == "" || name == "" {
			return CompareResult{}, fmt.Errorf("profile %q must look like tool/name", key)
		}
		if slices.Contains(seen, key) {
			return CompareResult{}, fmt.Errorf("profile %s is listed twice", key)
		}
		seen = append(seen, key)
	}
	for _, key := range seen {
		tool, name, _ := strings.Cut(key, "/")
		r := req
		r.Tool, r.Profile = tool, name
		run := CompareRun{Tool: tool, Profile: name}
		if t, err := s.StartTask(r, false); err != nil {
			run.Error = err.Error()
		} else {
			run.Task = &t
		}
		res.Runs = append(res.Runs, run)
	}
	return res, nil
}
