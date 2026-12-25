package httpapi

import (
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"aip/internal/app"
	"aip/internal/profile"
	"aip/internal/settings"
	"aip/internal/task"
)

func (s *Server) info(*http.Request) (any, error) {
	exe, _ := os.Executable()
	auto, _ := s.svc.Autostart()
	return map[string]any{"version": app.Version, "dataRoot": s.svc.DataRoot(), "executable": exe,
		"port": s.port, "pid": os.Getpid(), "autostart": auto}, nil
}

func (s *Server) addProfile(r *http.Request) (any, error) {
	in, err := body[struct {
		Tool       string `json:"tool"`
		Name       string `json:"name"`
		Login      bool   `json:"login"`
		DeviceAuth bool   `json:"deviceAuth"`
		profile.AddOptions
	}](r)
	if err != nil {
		return nil, err
	}
	p, err := s.svc.AddProfile(in.Tool, in.Name, in.AddOptions)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"profile": p}
	if in.Login {
		if ls, err := s.svc.StartLogin(in.Tool, in.Name, in.DeviceAuth); err != nil {
			out["loginError"] = err.Error()
		} else {
			out["login"] = ls
		}
	}
	return out, nil
}

func (s *Server) discoverProfiles(r *http.Request) (any, error) {
	var paths []string
	for _, p := range r.URL.Query()["path"] {
		if p = strings.TrimSpace(p); p != "" {
			paths = append(paths, p)
		}
	}
	found, err := s.svc.DiscoverProfiles(paths)
	if found == nil {
		found = []profile.Found{}
	}
	return found, err
}

func (s *Server) importProfile(r *http.Request) (any, error) {
	in, err := body[struct {
		Tool string `json:"tool"`
		Name string `json:"name"`
		Home string `json:"home"`
		profile.AddOptions
	}](r)
	if err != nil {
		return nil, err
	}
	p, warn, err := s.svc.ImportProfile(in.Tool, in.Name, in.Home, in.AddOptions)
	if err != nil {
		return nil, err
	}
	if warn == nil {
		warn = []profile.Check{}
	}
	return map[string]any{"profile": p, "checks": warn}, nil
}

func (s *Server) restoreBackup(r *http.Request) (any, error) {
	in, err := body[struct {
		Backup app.Backup `json:"backup"`
		app.RestoreOptions
	}](r)
	if err != nil {
		return nil, err
	}
	return s.svc.RestoreBackup(in.Backup, in.RestoreOptions)
}

func (s *Server) updateProfile(r *http.Request) (any, error) {
	in, err := body[profile.UpdateOptions](r)
	if err != nil {
		return nil, err
	}
	return ok(s.svc.UpdateProfile(r.PathValue("tool"), r.PathValue("name"), in))
}

func (s *Server) removeProfile(r *http.Request) (any, error) {
	purge := r.URL.Query().Get("purge") == "1"
	home, err := s.svc.RemoveProfile(r.PathValue("tool"), r.PathValue("name"), purge)
	return map[string]any{"home": home, "purged": purge}, err
}

// login starts a captured login session; with window it opens a console instead.
func (s *Server) login(r *http.Request) (any, error) {
	in, _ := body[struct {
		DeviceAuth bool `json:"deviceAuth"`
		Window     bool `json:"window"`
	}](r)
	tool, name := r.PathValue("tool"), r.PathValue("name")
	if in.Window || s.svc.LoginNeedsConsole(tool) {
		args, err := s.svc.LoginArgs(tool, name, in.DeviceAuth)
		if err != nil {
			return ok(s.svc.OpenWindow(tool, name))
		}
		return ok(s.svc.OpenWindow(tool, name, args...))
	}
	return s.svc.StartLogin(tool, name, in.DeviceAuth)
}

func (s *Server) suggest(r *http.Request) (any, error) {
	q := r.URL.Query()
	var tags []string
	if v := strings.TrimSpace(q.Get("tags")); v != "" {
		tags = strings.Split(v, ",")
	}
	return s.svc.SuggestProfiles(q.Get("tool"), tags)
}

func (s *Server) terminal(r *http.Request) (any, error) {
	return ok(s.svc.OpenWindow(r.PathValue("tool"), r.PathValue("name")))
}

func (s *Server) doctorFix(r *http.Request) (any, error) {
	in, err := body[profile.Fix](r)
	if err != nil {
		return nil, err
	}
	return ok(s.svc.FixDoctor(in))
}

func (s *Server) listTasks(r *http.Request) (any, error) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	return s.svc.Tasks(task.Filter{Tool: q.Get("tool"), Profile: q.Get("profile"), Status: task.Status(q.Get("status")),
		Source: q.Get("source"), Group: q.Get("group"), Query: q.Get("q"), Offset: offset, Limit: limit})
}

func (s *Server) compareTasks(r *http.Request) (any, error) {
	in, err := body[struct {
		task.Request
		Profiles []string `json:"profiles"`
	}](r)
	if err != nil {
		return nil, err
	}
	in.Request.Source = "http"
	return s.svc.Compare(in.Request, in.Profiles)
}

func (s *Server) startTask(r *http.Request) (any, error) {
	in, err := body[struct {
		task.Request
		Wait bool `json:"wait"`
	}](r)
	if err != nil {
		return nil, err
	}
	in.Request.Source = "http"
	in.Request.Group = ""
	return s.svc.StartTask(in.Request, in.Wait)
}

func (s *Server) pruneTasks(r *http.Request) (any, error) {
	in, err := body[struct {
		Days int `json:"days"`
	}](r)
	if err != nil {
		return nil, err
	}
	n, err := s.svc.PruneTasks(in.Days)
	return map[string]int{"deleted": n}, err
}

func (s *Server) getTask(r *http.Request) (any, error) {
	id := r.PathValue("id")
	t, err := s.svc.Task(id)
	if err != nil {
		return nil, err
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("events"))
	if n <= 0 {
		return t, nil
	}
	events, err := s.svc.TaskEvents(id, n)
	prompt, _ := task.Prompt(id)
	return map[string]any{"task": t, "events": events, "stderr": s.svc.TaskStderr(id), "prompt": prompt,
		"instructions": s.svc.TaskInstructions(id)}, err
}

func (s *Server) installIntegration(r *http.Request) (any, error) {
	msg, err := s.svc.InstallIntegration(r.PathValue("id"))
	return map[string]string{"result": msg}, err
}

func (s *Server) saveSettings(r *http.Request) (any, error) {
	in, err := body[settings.Settings](r)
	if err != nil {
		return nil, err
	}
	return ok(s.svc.SaveSettings(in))
}

func (s *Server) autostart() (any, error) {
	on, err := s.svc.Autostart()
	return map[string]bool{"enabled": on}, err
}

func (s *Server) setAutostart(r *http.Request) (any, error) {
	in, err := body[struct {
		Enabled bool `json:"enabled"`
	}](r)
	if err != nil {
		return nil, err
	}
	if err := s.svc.SetAutostart(in.Enabled); err != nil {
		return nil, err
	}
	return s.autostart()
}

// regenerateToken invalidates the old token; the response carries the new one.
func (s *Server) regenerateToken(*http.Request) (any, error) {
	tok, err := newToken()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.token = tok
	s.mu.Unlock()
	return map[string]string{"token": tok}, nil
}

func (s *Server) stopServer(*http.Request) (any, error) {
	if s.stop == nil {
		return nil, errors.New("server cannot be stopped from here")
	}
	time.AfterFunc(300*time.Millisecond, s.stop)
	return map[string]bool{"stopping": true}, nil
}
