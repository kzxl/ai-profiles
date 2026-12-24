// Package task runs headless agent tasks on a profile and keeps their records
// on disk (<root>/tasks/<id>/), so every process (CLI, MCP, web) sees the
// same history and can cancel any task.
package task

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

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
	TimeoutSec int    `json:"timeoutSec,omitempty"`
	Source     string `json:"source,omitempty"` // cli | mcp | http
}

type Task struct {
	ID            string     `json:"id"`
	Tool          string     `json:"tool"`
	Profile       string     `json:"profile"`
	Cwd           string     `json:"cwd"`
	Sandbox       string     `json:"sandbox,omitempty"`
	Model         string     `json:"model,omitempty"`
	Source        string     `json:"source,omitempty"`
	Status        Status     `json:"status"`
	ExitCode      *int       `json:"exitCode,omitempty"`
	Error         string     `json:"error,omitempty"`
	PromptPreview string     `json:"promptPreview"`
	Created       time.Time  `json:"created"`
	Started       *time.Time `json:"started,omitempty"`
	Finished      *time.Time `json:"finished,omitempty"`
	RunnerPID     int        `json:"runnerPid"`
	LastMessage   string     `json:"lastMessage,omitempty"`
}

const (
	fileTask   = "task.json"
	filePrompt = "prompt.txt"
	fileEvents = "events.jsonl"
	fileStderr = "stderr.log"
	fileLast   = "last.txt"
	fileCancel = "cancel"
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

func create(req Request) (Task, error) {
	t := Task{ID: newID(), Tool: req.Tool, Profile: req.Profile, Cwd: req.Cwd, Sandbox: req.Sandbox,
		Model: req.Model, Source: req.Source, Status: Queued, PromptPreview: preview(req.Prompt),
		Created: time.Now(), RunnerPID: os.Getpid()}
	if err := os.MkdirAll(Dir(t.ID), 0o700); err != nil {
		return t, err
	}
	if err := os.WriteFile(filepath.Join(Dir(t.ID), filePrompt), []byte(req.Prompt), 0o600); err != nil {
		return t, err
	}
	return t, save(t)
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
	Limit   int
}

// List returns tasks newest first.
func List(f Filter) ([]Task, error) {
	entries, err := os.ReadDir(platform.TasksRoot())
	if errors.Is(err, os.ErrNotExist) {
		return []Task{}, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() && idRe.MatchString(e.Name()) {
			ids = append(ids, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	if f.Limit <= 0 {
		f.Limit = 50
	}
	out := []Task{}
	for _, id := range ids {
		t, err := Get(id)
		if err != nil {
			continue
		}
		if (f.Tool != "" && t.Tool != f.Tool) || (f.Profile != "" && t.Profile != f.Profile) || (f.Status != "" && t.Status != f.Status) {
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
