package task

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"aip/internal/adapter"
	"aip/internal/platform"
	"aip/internal/profile"
	"aip/internal/state"
)

const (
	DefaultTimeout = 60 * time.Minute
	MaxRetries     = 3
	// maxRetryDelay bounds automatic same-profile retries; longer limits are
	// usage windows, reported to the caller as a cooldown instead.
	maxRetryDelay = 2 * time.Minute
	// MaxCooldownWait bounds how long WaitCooldown may queue a task.
	MaxCooldownWait = 6 * time.Hour
	maxInstructions = 64 << 10
)

// Default cooldowns when the tool does not say when it can be used again.
var defaultCooldown = map[string]time.Duration{
	KindRateLimited:  15 * time.Minute,
	KindOutOfCredits: time.Hour,
}

// Defaults fill in request fields the caller left empty.
type Defaults struct {
	TimeoutSec int
	Sandbox    string
	MCPPresets map[string]map[string]any
}

// CooldownError reports that the tool recently said this profile hit a limit
// or lost its login. aip does not pick another account; the caller decides.
type CooldownError struct {
	Tool, Profile string
	Cooldown      state.Cooldown
	RetryAfterSec int
}

func (e *CooldownError) Error() string {
	msg := fmt.Sprintf("profile %s/%s is in cooldown (%s)", e.Tool, e.Profile, e.Cooldown.Kind)
	if e.Cooldown.Until != nil {
		msg += fmt.Sprintf(" until %s (retryAfterSec=%d)", e.Cooldown.Until.Local().Format("2006-01-02 15:04"), e.RetryAfterSec)
	} else {
		msg += " until the next successful run or a manual clear"
	}
	if e.Cooldown.Message != "" {
		msg += ": " + e.Cooldown.Message
	}
	return msg + ". Wait, or explicitly choose another profile; set ignoreCooldown to run anyway."
}

// Runner validates requests and executes them through the adapter's exec spec.
// Concurrency per profile is bounded by cross-process slot locks.
type Runner struct {
	Profiles *profile.Manager
	Defaults Defaults
	// OnFinish is called with the final record of every task this runner ran.
	OnFinish func(Task)
}

type Job struct {
	Task         Task
	adapter      *adapter.Adapter
	profile      profile.Profile
	prompt       string
	instructions string
	session      string
	timeout      time.Duration
	batch        bool // the executable is a .cmd/.bat shim
}

// maxInlineInstructions keeps an {instructions} argument well inside the
// Windows command-line limit (32K chars).
const maxInlineInstructions = 16 << 10

// instructionsAsFlag reports whether the instructions go through the adapter's
// flag; otherwise they are prepended to the prompt on stdin. Inline text is not
// passed to .cmd shims: cmd.exe limits lines to 8K and refuses newlines and &|<>.
func (j *Job) instructionsAsFlag() bool {
	args := j.spec().InstructionsArgs
	if j.instructions == "" || len(args) == 0 {
		return false
	}
	if !slices.ContainsFunc(args, func(s string) bool { return strings.Contains(s, "{instructions}") }) {
		return true
	}
	return !j.batch && len(j.instructions) <= maxInlineInstructions
}

func (j *Job) spec() adapter.ExecArgs {
	if j.session != "" {
		return *j.adapter.Exec.Resume
	}
	return j.adapter.Exec.ExecArgs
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
	req := Request{Tool: t.Tool, Profile: t.Profile, Prompt: prompt, Cwd: t.Cwd, Sandbox: t.Sandbox,
		Model: t.Model, Effort: t.Effort, TimeoutSec: t.TimeoutSec, Retries: t.Retries,
		Instructions: Instructions(id), MCPServers: t.MCPServers}
	if ws := t.Workspace; ws != nil && ws.Mode == WorkspaceWorktree {
		req.Worktree, req.Cwd = true, filepath.Join(ws.Repo, ws.Subdir)
	}
	return req, nil
}

// Prepare validates req and creates the queued task record.
func (r *Runner) Prepare(req Request) (*Job, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, errors.New("prompt is required")
	}
	var session string
	var parent *Task
	if req.ResumeTask != "" {
		pt, err := Get(req.ResumeTask)
		if err != nil {
			return nil, err
		}
		parent = &pt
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
	if err := profile.CheckIsolation(a, p); err != nil {
		return nil, err
	}
	if _, err := os.Stat(p.Home); err != nil {
		return nil, fmt.Errorf("profile home %s does not exist", p.Home)
	}
	var notBefore *time.Time
	if !req.IgnoreCooldown {
		if cd := state.Load(p.Key()).Cooldown; cd.Active(time.Now()) {
			cerr := &CooldownError{Tool: a.Name, Profile: p.Name, Cooldown: *cd, RetryAfterSec: cd.RetryAfter(time.Now())}
			if !req.WaitCooldown || cd.Until == nil || time.Until(*cd.Until) > MaxCooldownWait {
				return nil, cerr
			}
			until := *cd.Until
			notBefore = &until
		}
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
	if req.Model == "" {
		req.Model = p.DefaultModel
	}
	if req.Effort == "" {
		req.Effort = p.DefaultEffort
	}
	for field, v := range map[string]string{"model": req.Model, "effort": req.Effort} {
		if v != "" && !profile.ModelRe.MatchString(v) {
			return nil, fmt.Errorf("invalid %s %q", field, v)
		}
	}
	if req.Effort != "" {
		spec := a.Exec.ExecArgs
		if session != "" {
			spec = *a.Exec.Resume
		}
		if len(spec.EffortArgs) == 0 {
			if req.Effort == p.DefaultEffort {
				req.Effort = "" // a profile default the tool cannot apply is ignored
			} else {
				return nil, fmt.Errorf("tool %s does not support a reasoning effort setting", a.Name)
			}
		} else if len(a.Exec.Efforts) > 0 && !slices.Contains(a.Exec.Efforts, req.Effort) {
			return nil, fmt.Errorf("effort %q not supported by %s (allowed: %s)", req.Effort, a.Name, strings.Join(a.Exec.Efforts, ", "))
		}
	}
	req.Retries = min(max(req.Retries, 0), MaxRetries)
	spec := a.Exec.ExecArgs
	if session != "" {
		spec = *a.Exec.Resume
	}
	if len(req.Instructions) > maxInstructions {
		return nil, fmt.Errorf("instructions are too long (max %d KB)", maxInstructions>>10)
	}
	mcpConfig, err := r.mcpConfig(a, spec, req.MCPServers)
	if err != nil {
		return nil, err
	}
	ws, runCwd, err := planWorkspace(req, parent, req.Sandbox)
	if err != nil {
		return nil, err
	}
	req.Cwd = runCwd
	exe, err := exec.LookPath(a.Executable)
	if err != nil {
		return nil, fmt.Errorf("%s not found on PATH", a.Executable)
	}
	if err := platform.CheckBatchArgs(exe, []string{req.Cwd, req.Model, req.Effort, platform.TasksRoot()}); err != nil {
		return nil, err
	}
	if req.TimeoutSec <= 0 {
		req.TimeoutSec = r.Defaults.TimeoutSec
	}
	timeout := DefaultTimeout
	if req.TimeoutSec > 0 {
		timeout = time.Duration(req.TimeoutSec) * time.Second
	}
	t, err := create(req, a.Exec.EventFormat)
	if err == nil && mcpConfig != nil {
		err = os.WriteFile(filepath.Join(Dir(t.ID), fileMCP), mcpConfig, 0o600)
	}
	if err != nil {
		return nil, err
	}
	t.Workspace, t.NotBefore = ws, notBefore
	if err := save(t); err != nil {
		return nil, err
	}
	return &Job{Task: t, adapter: a, profile: p, prompt: req.Prompt, instructions: strings.TrimSpace(req.Instructions),
		session: session, timeout: timeout, batch: platform.IsBatch(exe)}, nil
}

// mcpConfig builds the --mcp-config file for the requested presets.
func (r *Runner) mcpConfig(a *adapter.Adapter, spec adapter.ExecArgs, names []string) ([]byte, error) {
	if len(names) == 0 {
		return nil, nil
	}
	if len(spec.MCPConfigArgs) == 0 {
		return nil, fmt.Errorf("tool %s does not support per-task MCP servers", a.Name)
	}
	servers := map[string]any{}
	for _, n := range names {
		p, ok := r.Defaults.MCPPresets[n]
		if !ok {
			return nil, fmt.Errorf("unknown MCP preset %q (define presets in Settings)", n)
		}
		servers[n] = p
	}
	return json.MarshalIndent(map[string]any{"mcpServers": servers}, "", "  ")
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
	spec := j.spec()
	dir := Dir(j.Task.ID)
	vars := map[string]string{
		"cwd": j.Task.Cwd, "output": filepath.Join(dir, fileLast), "promptFile": filepath.Join(dir, filePrompt),
		"sandbox": j.Task.Sandbox, "model": j.Task.Model, "effort": j.Task.Effort, "session": j.session,
		"instructionsFile": filepath.Join(dir, fileInstr), "instructions": j.instructions, "mcpConfigFile": filepath.Join(dir, fileMCP),
	}
	args := expand(spec.Args, vars)
	if j.instructionsAsFlag() {
		args = append(args, expand(spec.InstructionsArgs, vars)...)
	}
	if len(j.Task.MCPServers) > 0 {
		args = append(args, expand(spec.MCPConfigArgs, vars)...)
	}
	if j.Task.Sandbox != "" {
		if mode, ok := spec.SandboxModeArgs[j.Task.Sandbox]; ok {
			args = append(args, expand(mode, vars)...)
		} else {
			args = append(args, expand(spec.SandboxArgs, vars)...)
		}
	}
	if j.Task.Model != "" {
		args = append(args, expand(spec.ModelArgs, vars)...)
	}
	if j.Task.Effort != "" {
		args = append(args, expand(spec.EffortArgs, vars)...)
	}
	return append(args, expand(spec.PromptArgs, vars)...)
}

// diagnosis explains a failed attempt.
type diagnosis struct {
	err     error
	kind    string
	retryAt time.Time
}

func (j *Job) diagnose(runErr error) diagnosis {
	id, spec := j.Task.ID, j.adapter.Exec
	msg := eventError(id, spec.ErrorEvents)
	full := strings.TrimSpace(Stderr(id, 16<<10))
	tail := longURLRe.ReplaceAllString(full, "<url>")
	if len(tail) > 600 {
		tail = strings.ToValidUTF8(tail[len(tail)-600:], "")
	}
	err := runErr
	switch {
	case msg != "":
		err = fmt.Errorf("%w: %s", runErr, msg)
	case tail != "":
		err = fmt.Errorf("%w: %s", runErr, tail)
	}
	text := strings.Join([]string{msg, full, lastMessage(id, spec.LastMessage)}, "\n")
	d := diagnosis{err: err, kind: Classify(j.adapter, text), retryAt: RetryAt(text, time.Now())}
	if u := eventUsage(id, spec.UsageEvent); u != nil {
		if until := u.LimitedUntil(); !until.IsZero() {
			d.retryAt = until
			if d.kind == KindOther {
				d.kind = KindRateLimited
			}
		}
	}
	return d
}

func appendEvent(w io.Writer, v map[string]any) {
	data, _ := json.Marshal(v)
	_, _ = w.Write(append(data, '\n'))
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// Run executes the job to completion and returns the final task record.
func (r *Runner) Run(ctx context.Context, j *Job) Task {
	t := j.Task
	finish := func(status Status, d diagnosis) Task {
		now := time.Now()
		t.Status, t.Finished = status, &now
		if d.err != nil {
			t.Error = d.err.Error()
		}
		if status == Failed {
			t.ErrorKind = d.kind
			if !d.retryAt.IsZero() {
				t.RetryAt = &d.retryAt
			}
		}
		if t.SessionID == "" {
			t.SessionID = sessionID(t.ID, j.adapter.Exec.SessionEvent)
		}
		t.Tokens = eventTokens(t.ID, j.adapter.Exec.Tokens)
		if err := captureChanges(&t); err != nil {
			appendStderr(t.ID, "aip: could not record changes: "+err.Error())
		}
		j.writeLastMessage()
		_ = save(t)
		j.recordState(status, d)
		final, gerr := Get(t.ID)
		if gerr != nil {
			final = t
		}
		if r.OnFinish != nil {
			r.OnFinish(final)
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
	stopped := func(err error) (Status, diagnosis) {
		if cancelRequested(t.ID) {
			return Canceled, diagnosis{err: errors.New("canceled"), kind: KindCanceled}
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return Failed, diagnosis{err: fmt.Errorf("timed out after %s", j.timeout), kind: KindTimeout}
		}
		return Failed, diagnosis{err: err, kind: KindOther}
	}

	if t.NotBefore != nil {
		if wait := time.Until(*t.NotBefore); wait > 0 && !sleepCtx(ctx, wait) {
			return finish(stopped(ctx.Err()))
		}
	}
	slot, err := platform.AcquireSlot(ctx, j.profile.Key(), j.profile.Parallel(), nil)
	if err != nil {
		return finish(stopped(err))
	}
	defer slot.Release()

	runDir, err := setupWorkspace(ctx, &t)
	if err != nil {
		return finish(Failed, diagnosis{err: err, kind: KindOther})
	}
	t.Cwd, j.Task = runDir, t

	dir := Dir(t.ID)
	events, err := os.Create(filepath.Join(dir, fileEvents))
	if err != nil {
		return finish(Failed, diagnosis{err: err, kind: KindOther})
	}
	defer events.Close()
	stderr, err := os.Create(filepath.Join(dir, fileStderr))
	if err != nil {
		return finish(Failed, diagnosis{err: err, kind: KindOther})
	}
	defer stderr.Close()

	exe, err := exec.LookPath(j.adapter.Executable)
	if err != nil {
		return finish(Failed, diagnosis{err: err, kind: KindOther})
	}
	args := j.args()
	if err := platform.CheckBatchArgs(exe, args); err != nil {
		return finish(Failed, diagnosis{err: err, kind: KindOther})
	}

	now := time.Now()
	t.Status, t.Started = Running, &now
	_ = save(t)

	for attempt := 1; ; attempt++ {
		t.Attempts = attempt
		cmd := platform.Command(ctx, exe, args...)
		cmd.Dir = t.Cwd
		cmd.Env = platform.MergeEnv(j.adapter.ProfileEnv(j.profile.Home, j.profile.IsDefault))
		cmd.Stdin = strings.NewReader(j.stdin())
		cmd.Stdout, cmd.Stderr = events, stderr
		cmd.Cancel = func() error { return platform.KillTree(cmd.Process) }
		cmd.WaitDelay = 5 * time.Second
		platform.HideWindow(cmd)

		err = cmd.Run()
		if cmd.ProcessState != nil {
			code := cmd.ProcessState.ExitCode()
			t.ExitCode = &code
		}
		if ctx.Err() != nil {
			return finish(stopped(err))
		}
		if err == nil {
			return finish(Succeeded, diagnosis{})
		}
		d := j.diagnose(err)
		if d.kind != KindRateLimited || attempt > t.Retries {
			return finish(Failed, d)
		}
		delay := time.Duration(15<<(attempt-1)) * time.Second
		if !d.retryAt.IsZero() {
			delay = time.Until(d.retryAt)
		}
		if delay > maxRetryDelay {
			return finish(Failed, d)
		}
		delay = max(delay, time.Second)
		appendEvent(events, map[string]any{"type": "aip.retry", "attempt": attempt + 1, "delaySec": int(delay.Seconds()),
			"reason": d.kind, "message": d.err.Error()})
		_ = save(t)
		if !sleepCtx(ctx, delay) {
			return finish(stopped(err))
		}
	}
}

// stdin is the prompt, preceded by the instructions when the tool has no flag for them.
func (j *Job) stdin() string {
	if j.instructions == "" || j.instructionsAsFlag() {
		return j.prompt
	}
	return "Instructions:\n" + j.instructions + "\n\n---\n\n" + j.prompt
}

func appendStderr(id, line string) {
	f, err := os.OpenFile(filepath.Join(Dir(id), fileStderr), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString("\n" + line + "\n")
}

// writeLastMessage fills last.txt from the event stream when the CLI could not write it.
func (j *Job) writeLastMessage() {
	path := filepath.Join(Dir(j.Task.ID), fileLast)
	if fi, err := os.Stat(path); err == nil && fi.Size() > 0 {
		return
	}
	if msg := lastMessage(j.Task.ID, j.adapter.Exec.LastMessage); msg != "" {
		_ = os.WriteFile(path, []byte(msg), 0o600)
	}
}

// recordState keeps the profile's cooldown and usage snapshot up to date.
func (j *Job) recordState(status Status, d diagnosis) {
	u := eventUsage(j.Task.ID, j.adapter.Exec.UsageEvent)
	var cd *state.Cooldown
	clear := status == Succeeded
	if status == Failed {
		if _, known := defaultCooldown[d.kind]; known || d.kind == KindAuth {
			now := time.Now()
			cd = &state.Cooldown{Kind: d.kind, TaskID: j.Task.ID, Set: now, Message: shorten(d.err)}
			if !d.retryAt.IsZero() && d.retryAt.After(now) {
				cd.Until = &d.retryAt
			} else if dur, ok := defaultCooldown[d.kind]; ok {
				until := now.Add(dur)
				cd.Until = &until
			}
		}
	}
	if u == nil && cd == nil && !clear {
		return
	}
	_ = state.Update(j.profile.Key(), func(p *state.Profile) {
		if u != nil {
			p.Usage = u
		}
		if cd != nil {
			p.Cooldown = cd
		} else if clear {
			p.Cooldown = nil
		}
	})
}

func shorten(err error) string {
	if err == nil {
		return ""
	}
	s := strings.Join(strings.Fields(err.Error()), " ")
	if r := []rune(s); len(r) > 300 {
		return string(r[:300]) + "..."
	}
	return s
}
