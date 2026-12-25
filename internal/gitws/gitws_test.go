package gitws

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newRepo(t *testing.T) string {
	t.Helper()
	if !Available() {
		t.Skip("git not installed")
	}
	t.Setenv("AIP_HOME", t.TempDir())
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "t"}, {"config", "user.email", "t@x"}, {"config", "core.autocrlf", "false"}} {
		if _, err := git(dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, dir, "a.txt", "one\ntwo\n")
	writeFile(t, dir, "gone.txt", "bye\n")
	writeFile(t, dir, ".gitignore", "ignored.txt\n")
	if _, err := git(dir, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := git(dir, "commit", "-q", "-m", "init"); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeFile(t *testing.T, dir, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSnapshotLeavesIndexAlone(t *testing.T) {
	repo := newRepo(t)
	writeFile(t, repo, "a.txt", "one\nTWO\n")
	git(repo, "add", "a.txt")
	writeFile(t, repo, "new.txt", "untracked\n")
	writeFile(t, repo, "ignored.txt", "x\n")

	before, _ := git(repo, "diff", "--cached", "--name-only")
	tree, err := Snapshot(repo)
	if err != nil {
		t.Fatal(err)
	}
	if after, _ := git(repo, "diff", "--cached", "--name-only"); after != before || before != "a.txt" {
		t.Fatalf("index changed: before %q after %q", before, after)
	}
	files, _ := git(repo, "ls-tree", "--name-only", tree)
	if !strings.Contains(files, "new.txt") || strings.Contains(files, "ignored.txt") {
		t.Fatalf("snapshot files %q", files)
	}
}

func TestDiffSummary(t *testing.T) {
	repo := newRepo(t)
	from, _ := Snapshot(repo)
	writeFile(t, repo, "a.txt", "one\nchanged\nthree\n")
	os.Remove(filepath.Join(repo, "gone.txt"))
	writeFile(t, repo, "bin.dat", "\x00\x01\x02")
	to, _ := Snapshot(repo)

	patch, ch, err := Diff(repo, from, to)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]FileChange{}
	for _, f := range ch.Files {
		got[f.Path] = f
	}
	if a := got["a.txt"]; a.Status != "M" || a.Added != 2 || a.Deleted != 1 {
		t.Fatalf("a.txt %+v", a)
	}
	if got["gone.txt"].Status != "D" || got["bin.dat"].Status != "A" || !got["bin.dat"].Binary {
		t.Fatalf("files %+v", ch.Files)
	}
	if ch.Added != 2 || ch.Deleted != 2 || len(patch) == 0 {
		t.Fatalf("totals %+v patch %d", ch, len(patch))
	}
	if p, c, _ := Diff(repo, to, to); p != nil || len(c.Files) != 0 {
		t.Fatal("same trees should give no diff")
	}
}

func TestApplyRevertAndConflict(t *testing.T) {
	repo := newRepo(t)
	from, _ := Snapshot(repo)
	writeFile(t, repo, "a.txt", "one\nedited\n")
	to, _ := Snapshot(repo)
	patch, _, _ := Diff(repo, from, to)

	if err := Apply(repo, patch, true); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, repo, "a.txt"); got != "one\ntwo\n" {
		t.Fatalf("after revert %q", got)
	}
	if err := Apply(repo, patch, false); err != nil {
		t.Fatal(err)
	}
	writeFile(t, repo, "a.txt", "something else\n")
	if err := Apply(repo, patch, true); err == nil {
		t.Fatal("conflicting revert applied")
	}
	if got := readFile(t, repo, "a.txt"); got != "something else\n" {
		t.Fatalf("failed apply changed the file: %q", got)
	}
	if err := Apply(repo, nil, false); err == nil {
		t.Fatal("empty patch accepted")
	}
}

func TestWorktreeLifecycle(t *testing.T) {
	repo := newRepo(t)
	writeFile(t, repo, "wip.txt", "uncommitted\n")
	head := Head(repo)
	wt := filepath.Join(t.TempDir(), "task1")
	branch := Branch("task1")

	base, err := Create(context.Background(), repo, wt, branch)
	if err != nil {
		t.Fatal(err)
	}
	if base == head {
		t.Fatal("uncommitted changes should give a snapshot base commit")
	}
	if readFile(t, wt, "wip.txt") != "uncommitted\n" {
		t.Fatal("worktree misses uncommitted files")
	}
	if st, _ := git(repo, "status", "--porcelain"); !strings.Contains(st, "wip.txt") || Head(repo) != head {
		t.Fatalf("user repo changed: head %s status %q", Head(repo), st)
	}

	writeFile(t, wt, "out.txt", "result\n")
	tip, err := Commit(wt, "task")
	if err != nil || tip == base {
		t.Fatalf("commit %s %v", tip, err)
	}
	if again, _ := Commit(wt, "task"); again != tip {
		t.Fatal("empty commit created")
	}

	if err := Remove(repo, wt, branch); err != nil {
		t.Fatal(err)
	}
	if Exists(wt) {
		t.Fatal("worktree still there")
	}
	if _, err := git(repo, "rev-parse", "--verify", "-q", "refs/heads/"+branch); err == nil {
		t.Fatal("branch still there")
	}
}

func TestCreateNeedsCommit(t *testing.T) {
	if !Available() {
		t.Skip("git not installed")
	}
	t.Setenv("AIP_HOME", t.TempDir())
	dir := t.TempDir()
	git(dir, "init", "-q")
	if _, err := Create(context.Background(), dir, filepath.Join(t.TempDir(), "w"), "aip/x"); err == nil {
		t.Fatal("worktree created in a repository without commits")
	}
}
