package task

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"aip/internal/adapter"
	"aip/internal/platform"
	"aip/internal/profile"
)

const DefaultTimeout = 60 * time.Minute

// Defaults fill in request fields the caller left empty.
type Defaults struct {
	TimeoutSec int
	Sandbox    string
}

// Runner validates requests and executes them through the adapter's exec spec.
// Concurrency per profile is bounded by cross-process slot locks.
type Runner struct {
	Profiles *profile.Manager
	Defaults Defaults
}

type Job struct {
	Task    Task
	adapter *adapter.Adapter
	profile profile.Profile
	prompt  string
	session string
	timeout time.Duration
}

// FromTask builds a request that repeats an earlier task.
func FromTask(id string) (Request, error) {
	t, err := Get(id)
	if err != nil {
		return Request{}, err
	}
	prompt, err := Prompt(id)
	if err != nil {
		return Request{}, err
	}
	return Request{Tool: t.Tool, Profile: t.Profile, Prompt: prompt, Cwd: t.Cwd, Sandbox: t.Sandbox,
		Model: t.Model, TimeoutSec: t.TimeoutSec}, nil
}

// Prepare validates req and creates the queued task record.
func (r *Runner) Prepare(req Request) (*Job, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, errors.New("prompt is required")
	}
	var session string
	if req.ResumeTask != "" {
		parent, err := Get(req.ResumeTask)
		if err != nil {
			return nil, err
		}
		if parent.SessionID == "" {
			return nil, fmt.Errorf("task %s has no session to resume", parent.ID)
		}
		if (req.Tool != "" && req.Tool != parent.Tool) || (req.Profile != "" && req.Profile != parent.Profile) {
			return nil, errors.New("a resumed task must run on the same profile as the original")
		}
		req.Tool, req.Profile, session = parent.Tool, parent.Profile, parent.SessionID
		if req.Cwd == "" {
			req.Cwd = parent.Cwd
		}
		if req.Sandbox == "" {
			req.Sandbox = parent.Sandbox
		}
	}
	if req.Tool == "" {
		req.Tool = "codex"
	}
	if req.Profile == "" {
		return nil, errors.New("profile is required")
	}
	a, p, err := r.Profiles.Find(req.Tool, req.Profile)
	if err != nil {
		return nil, err
	}
	if a.Exec == nil {
		return nil, fmt.Errorf("tool %s has no exec spec; headless tasks are not supported", a.Name)
	}
	if session != "" && a.Exec.Resume == nil {
		return nil, fmt.Errorf("tool %s does not support resuming tasks", a.Name)
	}
	if _, err := os.Stat(p.Home); err != nil {
		return nil, fmt.Errorf("profile home %s does not exist", p.Home)
	}
	if req.Cwd == "" {
		return nil, errors.New("cwd is required")
	}
	req.Cwd = platform.ExpandPath(req.Cwd)
	if fi, err := os.Stat(req.Cwd); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("cwd %s is not a directory", req.Cwd)
	}
	if req.Sandbox == "" && slices.Contains(a.Exec.Sandboxes, r.Defaults.Sandbox) {
		req.Sandbox = r.Defaults.Sandbox
	}
	if req.Sandbox == "" {
		req.Sandbox = a.Exec.DefaultSandbox
	}
	if len(a.Exec.Sandboxes) > 0 && !slices.Contains(a.Exec.Sandboxes, req.Sandbox) {
		return nil, fmt.Errorf("sandbox %q not allowed (allowed: %s)", req.Sandbox, strings.Join(a.Exec.Sandboxes, ", "))
	}
	if _, err := exec.LookPath(a.Executable); err != nil {
		return nil, fmt.Errorf("%s not found on PATH", a.Executable)
	}
	if req.TimeoutSec <= 0 {
		req.TimeoutSec = r.Defaults.TimeoutSec
	}
	timeout := DefaultTimeout
	if req.TimeoutSec > 0 {
		timeout = time.Duration(req.TimeoutSec) * time.Second
	}
	t, err := create(req)
	if err != nil {
		return nil, err
	}
	return &Job{Task: t, adapter: a, profile: p, prompt: req.Prompt, session: session, timeout: timeout}, nil
}

func expand(args []string, vars map[string]string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		for k, v := range vars {
			a = strings.ReplaceAll(a, "{"+k+"}", v)
		}
		out = append(out, a)
	}
	return out
}

func (j *Job) args() []string {
	spec := j.adapter.Exec.ExecArgs
	if j.session != "" {
		spec = *j.adapter.Exec.Resume
	}
	vars := map[string]string{
		"cwd": j.Task.Cwd, "output": filepath.Join(Dir(j.Task.ID), fileLast),
		"sandbox": j.Task.Sandbox, "model": j.Task.Model, "session": j.session,
	}
	args := expand(spec.Args, vars)
	if j.Task.Sandbox != "" {
		args = append(args, expand(spec.SandboxArgs, vars)...)
	}
	if j.Task.Model != "" {
		args = append(args, expand(spec.ModelArgs, vars)...)
	}
	return append(args, expand(spec.PromptArgs, vars)...)
}

// Run executes the job to completion and returns the final task record.
func (r *Runner) Run(ctx context.Context, j *Job) Task {
	t := j.Task
	finish := func(status Status, err error) Task {
		now := time.Now()
		t.Status, t.Finished = status, &now
		if err != nil {
			t.Error = err.Error()
		}
		if t.SessionID == "" {
			t.SessionID = sessionID(t.ID, j.adapter.Exec.SessionEvent)
		}
		_ = save(t)
		final, gerr := Get(t.ID)
		if gerr != nil {
			return t
		}
		return final
	}

	ctx, cancel := context.WithTimeout(ctx, j.timeout)
	defer cancel()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(500 * time.Millisecond):
				if cancelRequested(t.ID) {
					cancel()
					return
				}
			}
		}
	}()
	stopped := func(err error) (Status, error) {
		if cancelRequested(t.ID) {
			return Canceled, errors.New("canceled")
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return Failed, fmt.Errorf("timed out after %s", j.timeout)
		}
		return Failed, err
	}

	slot, err := platform.AcquireSlot(ctx, j.profile.Key(), j.profile.Parallel(), nil)
	if err != nil {
		return finish(stopped(err))
	}
	defer slot.Release()

	dir := Dir(t.ID)
	events, err := os.Create(filepath.Join(dir, fileEvents))
	if err != nil {
		return finish(Failed, err)
	}
	defer events.Close()
	stderr, err := os.Create(filepath.Join(dir, fileStderr))
	if err != nil {
		return finish(Failed, err)
	}
	defer stderr.Close()

	exe, err := exec.LookPath(j.adapter.Executable)
	if err != nil {
		return finish(Failed, err)
	}
	cmd := exec.CommandContext(ctx, exe, j.args()...)
	cmd.Dir = t.Cwd
	cmd.Env = platform.MergeEnv(j.adapter.Env(j.profile.Home))
	cmd.Stdin = strings.NewReader(j.prompt)
	cmd.Stdout, cmd.Stderr = events, stderr
	cmd.Cancel = func() error { return platform.KillTree(cmd.Process) }
	cmd.WaitDelay = 5 * time.Second
	platform.HideWindow(cmd)

	now := time.Now()
	t.Status, t.Started = Running, &now
	_ = save(t)

	err = cmd.Run()
	if cmd.ProcessState != nil {
		code := cmd.ProcessState.ExitCode()
		t.ExitCode = &code
	}
	if ctx.Err() != nil {
		return finish(stopped(err))
	}
	if err != nil {
		if msg := eventError(t.ID, j.adapter.Exec.ErrorEvents); msg != "" {
			err = fmt.Errorf("%w: %s", err, msg)
		} else if tail := strings.TrimSpace(Stderr(t.ID, 600)); tail != "" {
			err = fmt.Errorf("%w: %s", err, tail)
		}
		return finish(Failed, err)
	}
	return finish(Succeeded, nil)
}
