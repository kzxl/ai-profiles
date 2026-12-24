// Package gitws gives headless tasks a git workspace: an optional private
// worktree per task, and before/after snapshots that capture exactly what a
// task changed. Snapshots use a temporary index, so the user's index and
// working tree are never touched; only git objects are added.
package gitws

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"aip/internal/platform"
)

const (
	gitTimeout = 2 * time.Minute
	// MaxPatch caps the stored patch; larger diffs keep the file list only.
	MaxPatch = 8 << 20
)

// FileChange is one changed path between two snapshots.
type FileChange struct {
	Path    string `json:"path"`
	Status  string `json:"status"` // A, M, D, R, T
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	Binary  bool   `json:"binary,omitempty"`
}

// Changes summarizes a diff.
type Changes struct {
	Files     []FileChange `json:"files"`
	Added     int          `json:"added"`
	Deleted   int          `json:"deleted"`
	Truncated bool         `json:"truncated,omitempty"` // patch exceeded MaxPatch and was not stored
}

func run(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	// The repository's own core.autocrlf / .gitattributes must apply: snapshots
	// then normalize line endings like `git add` does, and `git apply` can match
	// CRLF working-tree files against LF patches.
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.quotepath=off"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), append([]string{"GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0"}, env...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	platform.HideWindow(cmd)
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), fmt.Errorf("git %s: %s", args[0], msg)
	}
	return out.String(), nil
}

func git(dir string, args ...string) (string, error) {
	out, err := run(context.Background(), dir, nil, args...)
	return strings.TrimSpace(out), err
}

// Available reports whether git is on PATH.
func Available() bool {
	_, err := exec.LookPath("git")
	return err == nil
}

// Top returns the repository root containing dir.
func Top(dir string) (string, error) {
	if !Available() {
		return "", errors.New("git is not installed")
	}
	top, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("%s is not inside a git repository", dir)
	}
	return filepath.Clean(filepath.FromSlash(top)), nil
}

// Head returns the commit checked out in dir ("" for a repository without commits).
func Head(dir string) string {
	h, err := git(dir, "rev-parse", "--verify", "-q", "HEAD")
	if err != nil {
		return ""
	}
	return h
}

// Snapshot writes the current state of dir's working tree (tracked and
// untracked, honoring .gitignore) as a tree object and returns its id.
func Snapshot(dir string) (string, error) {
	tmp, err := os.CreateTemp("", "aip-index-*")
	if err != nil {
		return "", err
	}
	name := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(name)
	// Seeding from the real index lets git reuse its stat cache instead of rehashing every file.
	if idx, err := git(dir, "rev-parse", "--path-format=absolute", "--git-path", "index"); err == nil {
		if data, err := os.ReadFile(idx); err == nil {
			_ = os.WriteFile(name, data, 0o600)
		} else {
			_ = os.Remove(name)
		}
	}
	env := []string{"GIT_INDEX_FILE=" + name}
	ctx := context.Background()
	if _, err := run(ctx, dir, env, "add", "-A", "--", ":/"); err != nil {
		return "", err
	}
	tree, err := run(ctx, dir, env, "write-tree")
	return strings.TrimSpace(tree), err
}

// TreeOf returns the tree of a commit.
func TreeOf(dir, commit string) (string, error) {
	return git(dir, "rev-parse", commit+"^{tree}")
}

// Diff compares two trees and returns the binary-safe patch and a summary.
func Diff(dir, from, to string) ([]byte, Changes, error) {
	ch := Changes{Files: []FileChange{}}
	if from == to {
		return nil, ch, nil
	}
	ns, err := git(dir, "diff", "--name-status", "-z", "--no-renames", from, to)
	if err != nil {
		return nil, ch, err
	}
	parts := strings.Split(strings.TrimRight(ns, "\x00"), "\x00")
	byPath := map[string]int{}
	for i := 0; i+1 < len(parts); i += 2 {
		byPath[parts[i+1]] = len(ch.Files)
		ch.Files = append(ch.Files, FileChange{Status: parts[i][:1], Path: parts[i+1]})
	}
	num, err := git(dir, "diff", "--numstat", "-z", "--no-renames", from, to)
	if err != nil {
		return nil, ch, err
	}
	for _, rec := range strings.Split(strings.TrimRight(num, "\x00"), "\x00") {
		f := strings.SplitN(rec, "\t", 3)
		if len(f) != 3 {
			continue
		}
		i, ok := byPath[f[2]]
		if !ok {
			continue
		}
		if f[0] == "-" {
			ch.Files[i].Binary = true
			continue
		}
		ch.Files[i].Added, _ = strconv.Atoi(f[0])
		ch.Files[i].Deleted, _ = strconv.Atoi(f[1])
		ch.Added += ch.Files[i].Added
		ch.Deleted += ch.Files[i].Deleted
	}
	patch, err := run(context.Background(), dir, nil, "diff", "--binary", "--no-renames", from, to)
	if err != nil {
		return nil, ch, err
	}
	if len(patch) > MaxPatch {
		ch.Truncated = true
		return nil, ch, nil
	}
	return []byte(patch), ch, nil
}

func repoLock(ctx context.Context, repo string) (*platform.FileLock, error) {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(repo)))
	return platform.Lock(ctx, fmt.Sprintf("git-%08x", h.Sum32()))
}

// Branch is the branch name used for a task's worktree.
func Branch(taskID string) string { return "aip/" + taskID }

// Create adds a worktree at path on a new branch. The worktree starts from
// the repository's current state including uncommitted and untracked files
// (as an extra snapshot commit), and returns the base commit.
func Create(ctx context.Context, repo, path, branch string) (string, error) {
	lock, err := repoLock(ctx, repo)
	if err != nil {
		return "", err
	}
	defer lock.Release()
	head := Head(repo)
	if head == "" {
		return "", errors.New("the repository has no commits yet; commit once before using a worktree")
	}
	base := head
	tree, err := Snapshot(repo)
	if err != nil {
		return "", err
	}
	if headTree, _ := TreeOf(repo, head); headTree != tree {
		base, err = git(repo, "-c", "user.name=aip", "-c", "user.email=aip@localhost",
			"commit-tree", tree, "-p", head, "-m", "aip: uncommitted changes at task start")
		if err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if _, err := git(repo, "worktree", "add", "-b", branch, path, base); err != nil {
		return "", err
	}
	return base, nil
}

// Commit records everything in the worktree on its branch and returns the new
// head (unchanged when there is nothing to commit).
func Commit(path, msg string) (string, error) {
	if _, err := git(path, "add", "-A", "--", ":/"); err != nil {
		return "", err
	}
	if _, err := git(path, "diff", "--cached", "--quiet"); err != nil {
		if _, err := git(path, "-c", "user.name=aip", "-c", "user.email=aip@localhost",
			"commit", "-q", "--no-verify", "-m", msg); err != nil {
			return "", err
		}
	}
	return Head(path), nil
}

// Exists reports whether path is still a worktree.
func Exists(path string) bool {
	_, err := os.Stat(filepath.Join(path, ".git"))
	return err == nil
}

// Apply applies (or with reverse, undoes) patch in the working tree of repo.
// It refuses, changing nothing, when the patch does not apply cleanly.
func Apply(repo string, patch []byte, reverse bool) error {
	if len(bytes.TrimSpace(patch)) == 0 {
		return errors.New("no changes to apply")
	}
	f, err := os.CreateTemp("", "aip-patch-*.diff")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(patch); err != nil {
		f.Close()
		return err
	}
	f.Close()
	args := []string{"apply", "--whitespace=nowarn"}
	if reverse {
		args = append(args, "-R")
	}
	if _, err := git(repo, append(args, "--check", f.Name())...); err != nil {
		return fmt.Errorf("changes do not apply cleanly to %s (the files changed since the task ran): %w", repo, err)
	}
	_, err = git(repo, append(args, f.Name())...)
	return err
}

// Remove deletes the worktree and its branch.
func Remove(repo, path, branch string) error {
	lock, err := repoLock(context.Background(), repo)
	if err != nil {
		return err
	}
	defer lock.Release()
	var errs []error
	if Exists(path) {
		if _, err := git(repo, "worktree", "remove", "--force", path); err != nil {
			errs = append(errs, err)
		}
	}
	_, _ = git(repo, "worktree", "prune")
	if branch != "" {
		if _, err := git(repo, "rev-parse", "--verify", "-q", "refs/heads/"+branch); err == nil {
			if _, err := git(repo, "branch", "-D", branch); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}
