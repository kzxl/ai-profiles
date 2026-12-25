package task

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"aip/internal/gitws"
	"aip/internal/platform"
)

const (
	WorkspaceWorktree = "worktree" // private worktree on branch aip/<task id>
	WorkspaceInPlace  = "inplace"  // ran directly in cwd; changes are only recorded

	StateApplied   = "applied"
	StateDiscarded = "discarded"
	StateReverted  = "reverted"
)

// Workspace records where a task ran inside a git repository and the
// snapshots used to compute its changes.
type Workspace struct {
	Mode   string `json:"mode"`
	Repo   string `json:"repo"`             // repository root of the requested cwd
	Subdir string `json:"subdir,omitempty"` // cwd relative to Repo
	Path   string `json:"path,omitempty"`   // worktree directory
	Branch string `json:"branch,omitempty"`
	Origin string `json:"origin,omitempty"` // commit the worktree started from (shared by resumed tasks)
	Base   string `json:"base,omitempty"`   // tree before this task ran
	After  string `json:"after,omitempty"`  // tree after it finished
	State  string `json:"state,omitempty"`  // applied | discarded | reverted
}

// PendingChanges reports whether t has worktree changes that were neither
// applied nor discarded.
func PendingChanges(t Task) bool {
	ws := t.Workspace
	return ws != nil && ws.Mode == WorkspaceWorktree && ws.State == "" && ws.After != "" && ws.After != ws.Base
}

// WorktreesRoot holds task worktrees, outside every repository.
func WorktreesRoot() string { return filepath.Join(platform.Root(), "worktrees") }

// planWorkspace decides the workspace in Prepare (nothing is created yet).
func planWorkspace(req Request, parent *Task, sandbox string) (*Workspace, string, error) {
	if parent != nil && parent.Workspace != nil && parent.Workspace.Mode == WorkspaceWorktree {
		pw := parent.Workspace
		if pw.State != "" || !gitws.Exists(pw.Path) {
			return nil, "", fmt.Errorf("the worktree of task %s was %s; it cannot be resumed", parent.ID, orRemoved(pw.State))
		}
		ws := &Workspace{Mode: WorkspaceWorktree, Repo: pw.Repo, Subdir: pw.Subdir, Path: pw.Path, Branch: pw.Branch, Origin: pw.Origin}
		return ws, filepath.Join(pw.Path, pw.Subdir), nil
	}
	if req.Worktree {
		top, err := gitws.Top(req.Cwd)
		if err != nil {
			return nil, "", fmt.Errorf("worktree: %w", err)
		}
		rel, err := filepath.Rel(top, req.Cwd)
		if err != nil || strings.HasPrefix(rel, "..") {
			rel = "."
		}
		if rel == "." {
			rel = ""
		}
		return &Workspace{Mode: WorkspaceWorktree, Repo: top, Subdir: rel}, req.Cwd, nil
	}
	if sandbox != "read-only" && gitws.Available() {
		if top, err := gitws.Top(req.Cwd); err == nil {
			return &Workspace{Mode: WorkspaceInPlace, Repo: top}, req.Cwd, nil
		}
	}
	return nil, req.Cwd, nil
}

func orRemoved(s string) string {
	if s == "" {
		return "removed"
	}
	return s
}

// setupWorkspace creates the worktree (first run) and takes the "before"
// snapshot. It returns the directory the CLI must run in.
func setupWorkspace(ctx context.Context, t *Task) (string, error) {
	ws := t.Workspace
	if ws == nil {
		return t.Cwd, nil
	}
	switch ws.Mode {
	case WorkspaceWorktree:
		if ws.Path == "" {
			ws.Path = filepath.Join(WorktreesRoot(), t.ID)
			ws.Branch = gitws.Branch(t.ID)
			origin, err := gitws.Create(ctx, ws.Repo, ws.Path, ws.Branch)
			if err != nil {
				return "", fmt.Errorf("create worktree: %w", err)
			}
			ws.Origin = origin
		}
		base, err := gitws.TreeOf(ws.Path, "HEAD")
		if err != nil {
			return "", err
		}
		ws.Base = base
		return filepath.Join(ws.Path, ws.Subdir), nil
	case WorkspaceInPlace:
		base, err := gitws.Snapshot(ws.Repo)
		if err != nil {
			t.Workspace = nil // recording changes is best effort for in-place runs
			return t.Cwd, nil
		}
		ws.Base = base
	}
	return t.Cwd, nil
}

// captureChanges stores what the task changed: commits the worktree, or
// snapshots the repository again, then diffs against the "before" snapshot.
func captureChanges(t *Task) error {
	ws := t.Workspace
	if ws == nil || ws.Base == "" {
		return nil
	}
	dir := ws.Repo
	switch ws.Mode {
	case WorkspaceWorktree:
		if !gitws.Exists(ws.Path) {
			return nil
		}
		head, err := gitws.Commit(ws.Path, "aip task "+t.ID+": "+t.PromptPreview)
		if err != nil {
			return err
		}
		if ws.After, err = gitws.TreeOf(ws.Path, head); err != nil {
			return err
		}
		dir = ws.Path
	case WorkspaceInPlace:
		after, err := gitws.Snapshot(ws.Repo)
		if err != nil {
			return err
		}
		ws.After = after
	}
	patch, ch, err := gitws.Diff(dir, ws.Base, ws.After)
	if err != nil {
		return err
	}
	t.Changes = &ch
	if len(patch) > 0 {
		return os.WriteFile(filepath.Join(Dir(t.ID), filePatch), patch, 0o600)
	}
	return nil
}

// ApplyChanges copies a worktree task's work into the repository's working
// tree (everything on its branch since the worktree was created, including
// resumed tasks), then removes the worktree. It changes nothing when the
// patch does not apply cleanly.
func ApplyChanges(id string) (Task, error) {
	t, ws, err := worktreeTask(id)
	if err != nil {
		return t, err
	}
	if !gitws.Exists(ws.Path) {
		return t, errors.New("the worktree no longer exists")
	}
	if _, err := gitws.Commit(ws.Path, "aip: uncommitted changes"); err != nil {
		return t, err
	}
	from, err := gitws.TreeOf(ws.Path, ws.Origin)
	if err != nil {
		return t, err
	}
	to, err := gitws.TreeOf(ws.Path, "HEAD")
	if err != nil {
		return t, err
	}
	patch, ch, err := gitws.Diff(ws.Path, from, to)
	if err != nil {
		return t, err
	}
	if ch.Truncated {
		return t, fmt.Errorf("the changes are too large to apply automatically; merge branch %s with git instead", ws.Branch)
	}
	if err := gitws.Apply(ws.Repo, patch, false); err != nil {
		return t, err
	}
	return t, finishWorktree(&t, StateApplied)
}

// DiscardChanges removes a worktree task's worktree and branch.
func DiscardChanges(id string) (Task, error) {
	t, _, err := worktreeTask(id)
	if err != nil {
		return t, err
	}
	return t, finishWorktree(&t, StateDiscarded)
}

// RevertChanges undoes the recorded changes of an in-place task in the
// repository's working tree, if the files were not changed since.
func RevertChanges(id string) (Task, error) {
	t, err := Get(id)
	if err != nil {
		return t, err
	}
	ws := t.Workspace
	if ws == nil || ws.Mode != WorkspaceInPlace || t.Changes == nil || len(t.Changes.Files) == 0 {
		return t, errors.New("this task has no recorded in-place changes")
	}
	if !t.Status.Done() {
		return t, errors.New("the task is still running")
	}
	if ws.State != "" {
		return t, fmt.Errorf("the changes were already %s", ws.State)
	}
	patch, err := Patch(id)
	if err != nil || patch == "" {
		return t, errors.New("no stored patch for this task")
	}
	if err := gitws.Apply(ws.Repo, []byte(patch), true); err != nil {
		return t, err
	}
	ws.State = StateReverted
	return t, save(t)
}

func worktreeTask(id string) (Task, *Workspace, error) {
	t, err := Get(id)
	if err != nil {
		return t, nil, err
	}
	ws := t.Workspace
	if ws == nil || ws.Mode != WorkspaceWorktree || ws.Path == "" {
		return t, nil, errors.New("this task did not run in a worktree")
	}
	if !t.Status.Done() {
		return t, nil, errors.New("the task is still running")
	}
	if ws.State != "" {
		return t, nil, fmt.Errorf("the worktree was already %s", ws.State)
	}
	for _, o := range worktreeUsers(ws.Path) {
		if o.ID != t.ID && !o.Status.Done() {
			return t, nil, fmt.Errorf("task %s is still running in this worktree", o.ID)
		}
	}
	return t, ws, nil
}

// worktreeUsers lists the tasks that ran in a worktree (the owner and its resumes).
func worktreeUsers(path string) []Task {
	all, _ := ids()
	var out []Task
	for _, id := range all {
		if o, err := Get(id); err == nil && o.Workspace != nil && o.Workspace.Path == path {
			out = append(out, o)
		}
	}
	return out
}

func finishWorktree(t *Task, state string) error {
	ws := t.Workspace
	if err := gitws.Remove(ws.Repo, ws.Path, ws.Branch); err != nil {
		return err
	}
	for _, o := range worktreeUsers(ws.Path) {
		if o.Workspace.State == "" {
			o.Workspace.State = state
			_ = save(o)
		}
	}
	ws.State = state
	return nil
}
