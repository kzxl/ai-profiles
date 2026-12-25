package app

import (
	"context"
	"strings"
	"time"

	"aip/internal/settings"
	"aip/internal/task"
)

// RerunTask starts a new task with the same prompt and options as id.
func (s *Service) RerunTask(id, source string, wait bool) (task.Task, error) {
	req, err := task.FromTask(id)
	if err != nil {
		return task.Task{}, err
	}
	req.Source = source
	return s.StartTask(req, wait)
}

// PruneTasks deletes finished tasks older than days.
func (s *Service) PruneTasks(days int) (int, error) {
	if days < 0 {
		days = 0
	}
	return task.Prune(time.Now().Add(-time.Duration(days)*24*time.Hour), false)
}

// Maintain applies the task retention setting now and then every hour.
// Runs in the long-lived server process.
func (s *Service) Maintain(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if st, err := settings.Load(); err == nil && st.TaskRetentionDays > 0 {
			// Unreviewed worktree changes are only deleted by an explicit prune.
			_, _ = task.Prune(time.Now().Add(-time.Duration(st.TaskRetentionDays)*24*time.Hour), true)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Service) ReadTaskEvents(id string, offset int64) ([]string, int64, error) {
	return task.ReadEvents(id, offset)
}

func (s *Service) Settings() (settings.Settings, error)   { return settings.Load() }
func (s *Service) SaveSettings(v settings.Settings) error { return settings.Save(v) }

// ProfileStats summarizes recent task activity of one profile.
type ProfileStats struct {
	Running   int        `json:"running"`
	Queued    int        `json:"queued"`
	Succeeded int        `json:"succeeded24h"`
	Failed    int        `json:"failed24h"`
	LastTask  *task.Task `json:"lastTask,omitempty"`
	LastError *task.Task `json:"lastError,omitempty"`
}

type Stats struct {
	Profiles   map[string]*ProfileStats `json:"profiles"` // key tool/name
	Running    int                      `json:"running"`
	Queued     int                      `json:"queued"`
	Succeeded  int                      `json:"succeeded24h"`
	Failed     int                      `json:"failed24h"`
	BySource   map[string]int           `json:"bySource24h"`
	RecentCwds []string                 `json:"recentCwds"`
}

// Stats aggregates the most recent tasks for dashboards.
func (s *Service) Stats() (Stats, error) {
	tasks, err := task.List(task.Filter{Limit: 500})
	if err != nil {
		return Stats{}, err
	}
	out := Stats{Profiles: map[string]*ProfileStats{}, BySource: map[string]int{}, RecentCwds: []string{}}
	day := time.Now().Add(-24 * time.Hour)
	seenCwd := map[string]bool{}
	for i := range tasks {
		t := &tasks[i]
		key := t.Tool + "/" + t.Profile
		ps := out.Profiles[key]
		if ps == nil {
			ps = &ProfileStats{}
			out.Profiles[key] = ps
		}
		if ps.LastTask == nil {
			ps.LastTask = t
		}
		recent := t.Created.After(day)
		switch t.Status {
		case task.Running:
			ps.Running++
			out.Running++
		case task.Queued:
			ps.Queued++
			out.Queued++
		case task.Succeeded:
			if recent {
				ps.Succeeded++
				out.Succeeded++
			}
		case task.Failed, task.Lost:
			if recent {
				ps.Failed++
				out.Failed++
			}
			if ps.LastError == nil {
				ps.LastError = t
			}
		}
		if recent {
			src, _, _ := strings.Cut(t.Source, ":")
			if src == "" {
				src = "unknown"
			}
			out.BySource[src]++
		}
		if cwd := taskCwd(t); cwd != "" && !seenCwd[cwd] && len(out.RecentCwds) < 12 {
			seenCwd[cwd] = true
			out.RecentCwds = append(out.RecentCwds, cwd)
		}
	}
	return out, nil
}
