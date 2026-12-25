// Package task runs headless agent tasks on a profile and keeps their records
// on disk (<root>/tasks/<id>/), so every process (CLI, MCP, web) sees the
// same history and can cancel any task.
package task

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"aip/internal/gitws"
	"aip/internal/platform"
)

type Status string

const (
	Queued    Status = "queued"
	Running   Status = "running"
	Succeeded Status = "succeeded"
	Failed    Status = "failed"
	Canceled  Status = "canceled"
	Lost      Status = "lost" // runner process died without finishing the record
)

func (s Status) Done() bool { return s != Queued && s != Running }

type Request struct {
	Tool       string `json:"tool"`
	Profile    string `json:"profile"`
	Prompt     string `json:"prompt"`
	Cwd        string `json:"cwd"`
	Sandbox    string `json:"sandbox,omitempty"`
	Model      string `json:"model,omitempty"`
	Effort     string `json:"effort,omitempty"`
	TimeoutSec int    `json:"timeoutSec,omitempty"`
	Source     string `json:"source,omitempty"` // cli | mcp | http
	// ResumeTask continues the session of an earlier task (same profile).
	ResumeTask string `json:"resumeTask,omitempty"`
	// Retries re-runs on the same profile after a short, transient rate limit (0-3).
	Retries int `json:"retries,omitempty"`
	// IgnoreCooldown runs even though the profile recently hit a limit (user decision).
	IgnoreCooldown bool `json:"ignoreCooldown,omitempty"`
	// WaitCooldown queues the task on the same profile until its cooldown ends
	// (at most MaxCooldownWait) instead of refusing it.
	WaitCooldown bool `json:"waitCooldown,omitempty"`
	// Worktree runs the task in a private git worktree of cwd's repository;
	// its changes can then be applied to the repository or discarded.
	Worktree bool `json:"worktree,omitempty"`
	// Instructions are added to the system prompt (or prepended to the prompt).
	Instructions string `json:"instructions,omitempty"`
	// MCPServers enables MCP server presets (defined by the user in settings) by name.
	MCPServers []string `json:"mcpServers,omitempty"`
	// Group links tasks started together, e.g. one prompt compared across profiles.
	Group string `json:"group,omitempty"`
}

// Tokens are the token counts and cost reported by the CLI for one task.
type Tokens struct {
	Input   int64   `json:"input"`
	Cached  int64   `json:"cached,omitempty"`
	Output  int64   `json:"output"`
	CostUSD float64 `json:"costUsd,omitempty"`
}

type Task struct {
	ID            string     `json:"id"`
	Tool          string     `json:"tool"`
	Profile       string     `json:"profile"`
	Cwd           string     `json:"cwd"`
	Sandbox       string     `json:"sandbox,omitempty"`
	Model         string     `json:"model,omitempty"`
	Effort        string     `json:"effort,omitempty"`
	Format        string     `json:"format,omitempty"` // event stream dialect, see adapter eventFormat
	Source        string     `json:"source,omitempty"`
	Status        Status     `json:"status"`
	ExitCode      *int       `json:"exitCode,omitempty"`
	Error         string     `json:"error,omitempty"`
	ErrorKind     string     `json:"errorKind,omitempty"`
	RetryAt       *time.Time `json:"retryAt,omitempty"`
	Attempts      int        `json:"attempts,omitempty"`
	Retries       int        `json:"retries,omitempty"`
	PromptPreview string     `json:"promptPreview"`
	Created       time.Time  `json:"created"`
	Started       *time.Time `json:"started,omitempty"`
	Finished      *time.Time `json:"finished,omitempty"`
	RunnerPID     int        `json:"runnerPid"`
	TimeoutSec    int        `json:"timeoutSec,omitempty"`
	SessionID     string     `json:"sessionId,omitempty"`
	ResumeOf      string     `json:"resumeOf,omitempty"`
	LastMessage   string     `json:"lastMessage,omitempty"`
	// NotBefore delays the start until a cooldown ends (WaitCooldown).
	NotBefore    *time.Time     `json:"notBefore,omitempty"`
	Workspace    *Workspace     `json:"workspace,omitempty"`
	Changes      *gitws.Changes `json:"changes,omitempty"`
	Tokens       *Tokens        `json:"tokens,omitempty"`
	Instructions bool           `json:"instructions,omitempty"` // instructions.txt was given
	MCPServers   []string       `json:"mcpServers,omitempty"`
	Group        string         `json:"group,omitempty"`
}

const (
	fileTask   = "task.json"
	filePrompt = "prompt.txt"
	fileEvents = "events.jsonl"
	fileStderr = "stderr.log"
	fileLast   = "last.txt"
	fileCancel = "cancel"
	filePatch  = "changes.patch"
	fileInstr  = "instructions.txt"
	fileMCP    = "mcp.json"
)

var idRe = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}\.[0-9]{3}-[0-9a-f]{6}$`)

func Dir(id string) string { return filepath.Join(platform.TasksRoot(), id) }

func newID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return time.Now().Format("20060102-150405.000") + "-" + hex.EncodeToString(b)
}

func preview(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 160 {
		return string(r[:160]) + "..."
	}
	return s
}

func create(req Request, format string) (Task, error) {
	t := Task{ID: newID(), Tool: req.Tool, Profile: req.Profile, Cwd: req.Cwd, Sandbox: req.Sandbox, Format: format,
		Model: req.Model, Effort: req.Effort, Source: req.Source, Status: Queued, PromptPreview: preview(req.Prompt),
		Created: time.Now(), RunnerPID: os.Getpid(), TimeoutSec: req.TimeoutSec, ResumeOf: req.ResumeTask, Retries: req.Retries,
		Instructions: strings.TrimSpace(req.Instructions) != "", MCPServers: req.MCPServers, Group: req.Group}
	if err := os.MkdirAll(Dir(t.ID), 0o700); err != nil {
		return t, err
	}
	if err := os.WriteFile(filepath.Join(Dir(t.ID), filePrompt), []byte(req.Prompt), 0o600); err != nil {
		return t, err
	}
	if t.Instructions {
		if err := os.WriteFile(filepath.Join(Dir(t.ID), fileInstr), []byte(req.Instructions), 0o600); err != nil {
			return t, err
		}
	}
	return t, nil
}

// Instructions returns the extra instructions given to a task.
func Instructions(id string) string {
	if !idRe.MatchString(id) {
		return ""
	}
	data, _ := os.ReadFile(filepath.Join(Dir(id), fileInstr))
	return string(data)
}

// Patch returns the diff recorded for a task ("" if none).
func Patch(id string) (string, error) {
	if !idRe.MatchString(id) {
		return "", fmt.Errorf("invalid task id %q", id)
	}
	data, err := os.ReadFile(filepath.Join(Dir(id), filePatch))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(data), err
}

func save(t Task) error {
	t.LastMessage = ""
	data, _ := json.MarshalIndent(t, "", "  ")
	path := filepath.Join(Dir(t.ID), fileTask)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Get loads a task, including its final message, and marks orphaned ones as lost.
func Get(id string) (Task, error) {
	if !idRe.MatchString(id) {
		return Task{}, fmt.Errorf("invalid task id %q", id)
	}
	data, err := os.ReadFile(filepath.Join(Dir(id), fileTask))
	if errors.Is(err, os.ErrNotExist) {
		return Task{}, fmt.Errorf("task %s not found", id)
	}
	if err != nil {
		return Task{}, err
	}
	var t Task
	if err := json.Unmarshal(data, &t); err != nil {
		return Task{}, err
	}
	if !t.Status.Done() && t.RunnerPID != os.Getpid() && !platform.ProcessAlive(t.RunnerPID) {
		t.Status = Lost
	}
	if last, err := os.ReadFile(filepath.Join(Dir(id), fileLast)); err == nil {
		t.LastMessage = strings.TrimSpace(string(last))
	}
	return t, nil
}

type Filter struct {
	Tool    string
	Profile string
	Status  Status
	Source  string
	Group   string
	Query   string // case-insensitive match on the prompt preview
	Since   time.Time
	Offset  int
	Limit   int
}

func (f Filter) match(t Task) bool {
	return (f.Tool == "" || t.Tool == f.Tool) &&
		(f.Profile == "" || t.Profile == f.Profile) &&
		(f.Status == "" || t.Status == f.Status) &&
		(f.Group == "" || t.Group == f.Group) &&
		(f.Source == "" || t.Source == f.Source || strings.HasPrefix(t.Source, f.Source+":")) &&
		(f.Since.IsZero() || !t.Created.Before(f.Since)) &&
		(f.Query == "" || strings.Contains(strings.ToLower(t.PromptPreview+" "+t.ID), strings.ToLower(f.Query)))
}

func ids() ([]string, error) {
	entries, err := os.ReadDir(platform.TasksRoot())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && idRe.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out, nil
}

// Prompt returns the full prompt of a task.
func Prompt(id string) (string, error) {
	if !idRe.MatchString(id) {
		return "", fmt.Errorf("invalid task id %q", id)
	}
	data, err := os.ReadFile(filepath.Join(Dir(id), filePrompt))
	return string(data), err
}

// Prune deletes finished tasks created before cutoff and returns how many.
func Prune(cutoff time.Time, keepPending bool) (int, error) {
	all, err := ids()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range all {
		t, err := Get(id)
		if err != nil || !t.Status.Done() || !t.Created.Before(cutoff) {
			continue
		}
		if keepPending && PendingChanges(t) {
			continue
		}
		if ws := t.Workspace; ws != nil && ws.Mode == WorkspaceWorktree && ws.State == "" && filepath.Base(ws.Path) == t.ID {
			if err := gitws.Remove(ws.Repo, ws.Path, ws.Branch); err != nil {
				return n, fmt.Errorf("task %s: remove worktree: %w", id, err)
			}
		}
		if err := os.RemoveAll(Dir(id)); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// List returns tasks newest first.
func List(f Filter) ([]Task, error) {
	all, err := ids()
	if err != nil {
		return nil, err
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	out := []Task{}
	skipped := 0
	for _, id := range all {
		t, err := Get(id)
		if err != nil {
			continue
		}
		if !f.Since.IsZero() && t.Created.Before(f.Since) {
			break // ids are newest first
		}
		if !f.match(t) {
			continue
		}
		if skipped < f.Offset {
			skipped++
			continue
		}
		out = append(out, t)
		if len(out) >= f.Limit {
			break
		}
	}
	return out, nil
}

// Events returns the last n lines of the task's JSON event stream.
func Events(id string, n int) ([]string, error) {
	if !idRe.MatchString(id) {
		return nil, fmt.Errorf("invalid task id %q", id)
	}
	f, err := os.Open(filepath.Join(Dir(id), fileEvents))
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	lines := []string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		lines = append(lines, sc.Text())
		if n > 0 && len(lines) > n {
			lines = lines[1:]
		}
	}
	return lines, sc.Err()
}

// ReadEvents returns complete event lines after byte offset and the offset to continue from.
func ReadEvents(id string, offset int64) ([]string, int64, error) {
	if !idRe.MatchString(id) {
		return nil, offset, fmt.Errorf("invalid task id %q", id)
	}
	f, err := os.Open(filepath.Join(Dir(id), fileEvents))
	if errors.Is(err, os.ErrNotExist) {
		return nil, offset, nil
	}
	if err != nil {
		return nil, offset, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, err
	}
	data, err := io.ReadAll(io.LimitReader(f, 8<<20))
	if err != nil {
		return nil, offset, err
	}
	end := bytes.LastIndexByte(data, '\n')
	if end < 0 {
		return nil, offset, nil
	}
	var lines []string
	for _, l := range bytes.Split(data[:end], []byte{'\n'}) {
		if l = bytes.TrimSpace(l); len(l) > 0 {
			lines = append(lines, string(l))
		}
	}
	return lines, offset + int64(end) + 1, nil
}

// Signature changes whenever a recent task is created, updated or deleted.
func Signature() string {
	all, _ := ids()
	if len(all) > 200 {
		all = all[:200]
	}
	h := fnv.New64a()
	for _, id := range all {
		fi, err := os.Stat(filepath.Join(Dir(id), fileTask))
		if err != nil {
			continue
		}
		fmt.Fprintf(h, "%s:%d:%d;", id, fi.ModTime().UnixNano(), fi.Size())
	}
	return strconv.FormatUint(h.Sum64(), 36)
}

// Stderr returns the tail of the task's stderr log.
func Stderr(id string, maxBytes int) string {
	data, err := os.ReadFile(filepath.Join(Dir(id), fileStderr))
	if err != nil {
		return ""
	}
	if len(data) > maxBytes {
		data = data[len(data)-maxBytes:]
	}
	return string(data)
}

// RequestCancel asks whichever process runs the task to stop it.
func RequestCancel(id string) error {
	t, err := Get(id)
	if err != nil {
		return err
	}
	if t.Status.Done() {
		return fmt.Errorf("task %s is already %s", id, t.Status)
	}
	return os.WriteFile(filepath.Join(Dir(id), fileCancel), nil, 0o600)
}

func cancelRequested(id string) bool {
	_, err := os.Stat(filepath.Join(Dir(id), fileCancel))
	return err == nil
}
