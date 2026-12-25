package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"aip/internal/adapter"
	"aip/internal/notify"
	"aip/internal/platform"
	"aip/internal/settings"
	"aip/internal/task"
	"aip/internal/toolver"
)

// notifyTask sends the configured notification for a finished task.
func (s *Service) notifyTask(t task.Task) {
	var ev string
	switch t.Status {
	case task.Succeeded:
		ev = settings.EventSucceeded
	case task.Failed, task.Lost:
		ev = settings.EventFailed
	default:
		return
	}
	st, err := settings.Load()
	if err != nil || !st.Notify.Wants(ev) {
		return
	}
	msg := t.Error
	if ev == settings.EventSucceeded || msg == "" {
		msg = firstLine(t.LastMessage)
	}
	if msg == "" {
		msg = t.PromptPreview
	}
	_ = notify.Send(st.Notify, notify.Event{Event: ev, Tool: t.Tool, Profile: t.Profile, TaskID: t.ID, Kind: t.ErrorKind,
		Title: fmt.Sprintf("aip · %s/%s %s", t.Tool, t.Profile, t.Status), Message: firstLine(msg)})
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}

// usageAlerts returns a usage_high event for each usage window at or above
// threshold percent that has not been reported in its current period.
func usageAlerts(ps []ProfileStatus, threshold int, sent map[string]bool) []notify.Event {
	var out []notify.Event
	if threshold <= 0 {
		return nil
	}
	for _, p := range ps {
		if p.Usage == nil {
			continue
		}
		for _, w := range p.Usage.Windows {
			if w.UsedPercent < float64(threshold) || w.Status == "reset" {
				continue
			}
			period, resets := "", ""
			if w.ResetsAt != nil {
				period, resets = w.ResetsAt.UTC().Format(time.RFC3339), " · resets "+w.ResetsAt.Local().Format("Jan 2 15:04")
			}
			k := p.Tool + "/" + p.Name + "|" + w.Name + "|" + period
			if sent[k] {
				continue
			}
			sent[k] = true
			out = append(out, notify.Event{Event: settings.EventUsageHigh, Tool: p.Tool, Profile: p.Name,
				Title:   fmt.Sprintf("aip · %s/%s at %.0f%% of its %s limit", p.Tool, p.Name, w.UsedPercent, w.Name),
				Message: fmt.Sprintf("%s usage window %s is %.0f%% used%s.", p.Tool, w.Name, w.UsedPercent, resets)})
		}
	}
	return out
}

// WatchCooldowns notifies when a profile's cooldown runs out by itself (not
// when it is cleared or replaced) and when a profile's usage crosses the
// configured threshold. Runs in the long-lived server process.
func (s *Service) WatchCooldowns(ctx context.Context) {
	active := map[string]time.Time{}
	sentUsage := map[string]bool{}
	scan := func(first bool) {
		ps, err := s.ProfileStatuses("")
		if err != nil {
			return
		}
		if st, err := settings.Load(); err == nil {
			// Windows already high when the server starts are not reported again at every start.
			for _, e := range usageAlerts(ps, st.Notify.UsageThreshold, sentUsage) {
				if !first {
					_ = notify.Send(st.Notify, e)
				}
			}
		}
		now := time.Now()
		seen := map[string]bool{}
		for _, p := range ps {
			key := p.Tool + "/" + p.Name
			if p.Cooldown != nil && p.Cooldown.Until != nil {
				active[key] = *p.Cooldown.Until
				seen[key] = true
			}
		}
		for key, until := range active {
			if seen[key] {
				continue
			}
			delete(active, key)
			if first || now.Before(until) || now.Sub(until) > 10*time.Minute {
				continue // cleared early, or expired long ago
			}
			tool, name, _ := strings.Cut(key, "/")
			st, err := settings.Load()
			if err != nil {
				continue
			}
			_ = notify.Send(st.Notify, notify.Event{Event: settings.EventCooldownReset, Tool: tool, Profile: name,
				Title: "aip · " + key + " is available again", Message: "The usage limit reported by " + tool + " has reset."})
		}
	}
	scan(true)
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			scan(false)
		}
	}
}

// TestNotify sends a test notification with the saved settings.
func (s *Service) TestNotify() error {
	st, err := settings.Load()
	if err != nil {
		return err
	}
	if !st.Notify.Toast && st.Notify.Webhook == "" {
		return errors.New("enable the Windows notification or set a webhook first")
	}
	cfg := st.Notify
	cfg.On = settings.AllEvents
	return notify.Send(cfg, notify.Event{Event: settings.EventSucceeded, Tool: "aip", Profile: "test",
		Title: "aip · test notification", Message: "Notifications are working."})
}

// ---- task changes

func (s *Service) TaskPatch(id string) (string, error)           { return task.Patch(id) }
func (s *Service) TaskInstructions(id string) string             { return task.Instructions(id) }
func (s *Service) ApplyTaskChanges(id string) (task.Task, error) { return task.ApplyChanges(id) }
func (s *Service) DiscardTaskChanges(id string) (task.Task, error) {
	return task.DiscardChanges(id)
}
func (s *Service) RevertTaskChanges(id string) (task.Task, error) { return task.RevertChanges(id) }

// ---- CLI updates

const updateTimeout = 10 * time.Minute

// UpdateTool runs the CLI's own updater, or npm for npm-installed CLIs, and
// returns the command output and the new version. User action only.
func (s *Service) UpdateTool(ctx context.Context, tool string) (string, toolver.Info, error) {
	reg, err := adapter.Load()
	if err != nil {
		return "", toolver.Info{}, err
	}
	a, err := reg.Get(tool)
	if err != nil {
		return "", toolver.Info{}, err
	}
	if running, _ := task.List(task.Filter{Tool: tool, Status: task.Running, Limit: 1}); len(running) > 0 {
		return "", toolver.Info{}, fmt.Errorf("a %s task is running; update when it has finished", tool)
	}
	exe, err := exec.LookPath(a.Executable)
	if err != nil {
		return "", toolver.Info{}, fmt.Errorf("%s is not installed", a.Executable)
	}
	var name string
	var args []string
	switch {
	case a.Version != nil && len(a.Version.UpdateArgs) > 0:
		name, args = exe, a.Version.UpdateArgs
	case a.Version != nil && a.Version.NpmPackage != "" && npmInstalled(ctx, exe):
		name, args = "npm", []string{"install", "-g", a.Version.NpmPackage + "@latest"}
	default:
		return "", toolver.Info{}, fmt.Errorf("aip does not know how %s was installed; update it manually", tool)
	}
	ctx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()
	cmd := platform.Command(ctx, name, args...)
	cmd.Env = platform.MergeEnv(map[string]string{"CI": "1"})
	platform.HideWindow(cmd)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	runErr := cmd.Run()
	info := toolver.Refresh(a)
	text := strings.TrimSpace(out.String())
	if len(text) > 8000 {
		text = "…" + text[len(text)-8000:]
	}
	if runErr != nil {
		return text, info, fmt.Errorf("update failed: %w", runErr)
	}
	return text, info, nil
}

func npmInstalled(ctx context.Context, exe string) bool {
	cmd := platform.Command(ctx, "npm", "prefix", "-g")
	platform.HideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return platform.IsUnder(exe, strings.TrimSpace(string(out)))
}

// ---- statistics

// DayStat aggregates one profile's tasks on one day (local time).
type DayStat struct {
	Day         string  `json:"day"` // YYYY-MM-DD
	Profile     string  `json:"profile"`
	Tasks       int     `json:"tasks"`
	Succeeded   int     `json:"succeeded"`
	Failed      int     `json:"failed"`
	Limited     int     `json:"limited"` // failures classified as rate_limited / out_of_credits
	Input       int64   `json:"input"`
	Cached      int64   `json:"cached"`
	Output      int64   `json:"output"`
	CostUSD     float64 `json:"costUsd"`
	DurationSec float64 `json:"durationSec"`
}

// StatsHistory returns per-day, per-profile task statistics for the last days.
func (s *Service) StatsHistory(days int) ([]DayStat, error) {
	days = min(max(days, 1), 365)
	now := time.Now()
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -(days - 1))
	tasks, err := task.List(task.Filter{Since: since, Limit: 100000})
	if err != nil {
		return nil, err
	}
	rows := map[string]*DayStat{}
	for _, t := range tasks {
		key := t.Tool + "/" + t.Profile
		day := t.Created.Local().Format("2006-01-02")
		r := rows[day+"|"+key]
		if r == nil {
			r = &DayStat{Day: day, Profile: key}
			rows[day+"|"+key] = r
		}
		r.Tasks++
		switch t.Status {
		case task.Succeeded:
			r.Succeeded++
		case task.Failed, task.Lost:
			r.Failed++
			if t.ErrorKind == task.KindRateLimited || t.ErrorKind == task.KindOutOfCredits {
				r.Limited++
			}
		}
		if tk := t.Tokens; tk != nil {
			r.Input += tk.Input
			r.Cached += tk.Cached
			r.Output += tk.Output
			r.CostUSD += tk.CostUSD
		}
		if t.Started != nil && t.Finished != nil {
			r.DurationSec += t.Finished.Sub(*t.Started).Seconds()
		}
	}
	out := make([]DayStat, 0, len(rows))
	for _, r := range rows {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Day != out[j].Day {
			return out[i].Day < out[j].Day
		}
		return out[i].Profile < out[j].Profile
	})
	return out, nil
}

// taskCwd is the directory the user asked for (worktree tasks run elsewhere).
func taskCwd(t *task.Task) string {
	if ws := t.Workspace; ws != nil && ws.Mode == task.WorkspaceWorktree {
		return filepath.Join(ws.Repo, ws.Subdir)
	}
	return t.Cwd
}
