package app

import (
	"context"
	"errors"
	"time"

	"aip/internal/task"
	"aip/internal/templates"
)

func (s *Service) Templates() ([]templates.Template, error) { return templates.List() }

func (s *Service) SaveTemplate(t templates.Template) (templates.Template, error) {
	if t.Request.Tool != "" {
		if _, _, err := s.find(t.Request.Tool, t.Request.Profile); err != nil {
			return t, err
		}
	}
	return templates.Save(t)
}

func (s *Service) DeleteTemplate(name string) error { return templates.Delete(name) }

// RunTemplate starts a template's task now on its own profile.
func (s *Service) RunTemplate(name, source string) (task.Task, error) {
	t, err := templates.Get(name)
	if err != nil {
		return task.Task{}, err
	}
	if t.Request.Tool == "" || t.Request.Cwd == "" {
		return task.Task{}, errors.New("this template has no profile or folder; open it in the Run form instead")
	}
	req := t.Request
	req.Source = source
	return s.StartTask(req, false)
}

// RunSchedules starts due scheduled templates. Runs in the long-lived server
// process. A run is skipped (and the reason recorded) while the previous run
// of the same template is still going or its profile cannot take it; it is
// never moved to another profile.
func (s *Service) RunSchedules(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		list, err := templates.List()
		if err != nil {
			continue
		}
		now := time.Now()
		for _, t := range list {
			if !templates.Due(t, now) {
				continue
			}
			if t.LastTask != "" {
				if prev, err := task.Get(t.LastTask); err == nil && !prev.Status.Done() {
					_ = templates.MarkRun(t.Name, now, t.LastTask, "skipped: the previous run is still going")
					continue
				}
			}
			tk, err := s.RunTemplate(t.Name, "schedule")
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			_ = templates.MarkRun(t.Name, now, tk.ID, msg)
		}
	}
}
