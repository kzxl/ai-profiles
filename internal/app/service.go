// Package app is the single entry point for every transport (CLI, HTTP/web,
// MCP). Transports translate their input into Service calls and never touch
// profile or task internals directly, so a new transport only needs this API.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"strconv"
	"sync"

	"aip/internal/adapter"
	"aip/internal/platform"
	"aip/internal/profile"
	"aip/internal/settings"
	"aip/internal/task"
)

const Version = "0.5.0"

type Service struct {
	ctx    context.Context
	jobs   sync.WaitGroup
	logins logins
}

// New creates a service; background tasks are bound to ctx.
func New(ctx context.Context) *Service {
	return &Service{ctx: ctx, logins: logins{byID: map[string]*LoginSession{}}}
}

// Wait blocks until background tasks started by this process finish.
func (s *Service) Wait() { s.jobs.Wait() }

// manager reloads adapters on every call so new adapter files apply without a restart.
func (s *Service) manager() (*profile.Manager, error) {
	reg, err := adapter.Load()
	if err != nil {
		return nil, err
	}
	return &profile.Manager{Adapters: reg}, nil
}

func (s *Service) Profiles(tool string) ([]profile.View, error) {
	m, err := s.manager()
	if err != nil {
		return nil, err
	}
	return m.List(tool)
}

// ProfilesSignature changes when profiles or their login state change.
func (s *Service) ProfilesSignature() string {
	views, err := s.Profiles("")
	if err != nil {
		return err.Error()
	}
	data, _ := json.Marshal(views)
	h := fnv.New64a()
	h.Write(data)
	if entries, err := os.ReadDir(platform.StateRoot()); err == nil {
		for _, e := range entries {
			if info, err := e.Info(); err == nil {
				fmt.Fprintf(h, "%s:%d;", e.Name(), info.ModTime().UnixNano())
			}
		}
	}
	return strconv.FormatUint(h.Sum64(), 36)
}

func (s *Service) AddProfile(tool, name string, opt profile.AddOptions) (profile.Profile, error) {
	m, err := s.manager()
	if err != nil {
		return profile.Profile{}, err
	}
	_, p, err := m.Add(tool, name, opt)
	return p, err
}

// DiscoverProfiles lists existing, unregistered CLI homes on this machine.
func (s *Service) DiscoverProfiles(paths []string) ([]profile.Found, error) {
	m, err := s.manager()
	if err != nil {
		return nil, err
	}
	return m.Discover(profile.DiscoverOptions{Paths: paths})
}

// ImportProfile registers an existing home as is; the checks are Doctor's
// findings for it (fixes stay opt-in).
func (s *Service) ImportProfile(tool, name, home string, opt profile.AddOptions) (profile.Profile, []profile.Check, error) {
	m, err := s.manager()
	if err != nil {
		return profile.Profile{}, nil, err
	}
	_, p, warn, err := m.Import(tool, name, home, opt)
	return p, warn, err
}

func (s *Service) UpdateProfile(tool, name string, opt profile.UpdateOptions) error {
	m, err := s.manager()
	if err != nil {
		return err
	}
	return m.Update(tool, name, opt)
}

func (s *Service) RemoveProfile(tool, name string, purge bool) (string, error) {
	m, err := s.manager()
	if err != nil {
		return "", err
	}
	return m.Remove(tool, name, purge)
}

func (s *Service) Doctor() ([]profile.Check, error) {
	m, err := s.manager()
	if err != nil {
		return nil, err
	}
	return m.Doctor()
}

func (s *Service) find(tool, name string) (*adapter.Adapter, profile.Profile, error) {
	m, err := s.manager()
	if err != nil {
		return nil, profile.Profile{}, err
	}
	return m.Find(tool, name)
}

// LoginArgs returns the adapter's login command for the profile.
func (s *Service) LoginArgs(tool, name string, deviceAuth bool) ([]string, error) {
	a, _, err := s.find(tool, name)
	if err != nil {
		return nil, err
	}
	if deviceAuth && len(a.DeviceAuthArgs) > 0 {
		return a.DeviceAuthArgs, nil
	}
	if len(a.LoginArgs) == 0 {
		return nil, errors.New("this tool logs in from inside its own session; open a terminal for the profile")
	}
	return a.LoginArgs, nil
}

// RunInteractive runs the CLI in the current console.
func (s *Service) RunInteractive(tool, name string, args []string) (int, error) {
	a, p, err := s.find(tool, name)
	if err != nil {
		return 1, err
	}
	return profile.RunInteractive(a, p, args)
}

// OpenWindow opens a new console running the CLI as the profile (optionally with args, e.g. login).
func (s *Service) OpenWindow(tool, name string, args ...string) error {
	a, p, err := s.find(tool, name)
	if err != nil {
		return err
	}
	if err := profile.CheckIsolation(a, p); err != nil {
		return err
	}
	return profile.OpenWindow(p, args...)
}

// LoginNeedsConsole reports whether the tool's login must run in a real console.
func (s *Service) LoginNeedsConsole(tool string) bool {
	reg, err := adapter.Load()
	if err != nil {
		return false
	}
	a, err := reg.Get(tool)
	return err == nil && a.LoginInteractive
}

func (s *Service) Shim(tool, name, binDir string) (string, error) {
	a, p, err := s.find(tool, name)
	if err != nil {
		return "", err
	}
	if binDir == "" {
		binDir = platform.BinRoot()
	}
	return profile.WriteShim(a, p, binDir)
}

func (s *Service) TerminalFragment(path, tool string) (string, error) {
	views, err := s.Profiles(tool)
	if err != nil {
		return "", err
	}
	return profile.WriteTerminalFragment(path, views)
}

func (s *Service) FixDoctor(f profile.Fix) error {
	m, err := s.manager()
	if err != nil {
		return err
	}
	return m.Fix(f)
}

// StartTask validates and records a task. With wait it runs to completion;
// otherwise it runs in the background of this process and returns immediately.
func (s *Service) StartTask(req task.Request, wait bool) (task.Task, error) {
	m, err := s.manager()
	if err != nil {
		return task.Task{}, err
	}
	st, err := settings.Load()
	if err != nil {
		return task.Task{}, err
	}
	r := &task.Runner{Profiles: m, OnFinish: s.notifyTask,
		Defaults: task.Defaults{TimeoutSec: st.DefaultTimeoutSec, Sandbox: st.DefaultSandbox, MCPPresets: st.MCPPresets}}
	job, err := r.Prepare(req)
	if err != nil {
		return task.Task{}, err
	}
	if wait {
		return r.Run(s.ctx, job), nil
	}
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		r.Run(s.ctx, job)
	}()
	return job.Task, nil
}

func (s *Service) Task(id string) (task.Task, error)             { return task.Get(id) }
func (s *Service) Tasks(f task.Filter) ([]task.Task, error)      { return task.List(f) }
func (s *Service) TaskEvents(id string, n int) ([]string, error) { return task.Events(id, n) }
func (s *Service) TaskStderr(id string) string                   { return task.Stderr(id, 8192) }
func (s *Service) CancelTask(id string) error                    { return task.RequestCancel(id) }
func (s *Service) DataRoot() string                              { return platform.Root() }
