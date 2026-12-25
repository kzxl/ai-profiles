package app_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aip/internal/profile"
	"aip/internal/settings"
	"aip/internal/state"
	"aip/internal/task"
)

func gitRepo(t *testing.T) string { return gitRepoWith(t, "false", "orig\n") }

func gitRepoWith(t *testing.T, autocrlf, content string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	run("config", "user.email", "t@example.test")
	run("config", "user.name", "t")
	run("config", "core.autocrlf", autocrlf)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "a.txt")
	run("commit", "-q", "-m", "init")
	// Uncommitted work of the user is carried into the worktree, not reported as the task's change.
	if err := os.WriteFile(filepath.Join(dir, "wip.txt"), []byte("wip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

func changedPaths(tk task.Task) map[string]string {
	out := map[string]string{}
	if tk.Changes != nil {
		for _, f := range tk.Changes.Files {
			out[f.Path] = f.Status
		}
	}
	return out
}

// With core.autocrlf=true (Git for Windows default) the working tree holds CRLF
// files while blobs are LF; snapshots and apply must honor that conversion.
func TestWorktreeApplyAutoCRLF(t *testing.T) {
	svc, _ := newSvc(t)
	repo := gitRepoWith(t, "true", "orig\r\nkeep\r\n")
	if _, err := svc.AddProfile("fake", "work", profile.AddOptions{}); err != nil {
		t.Fatal(err)
	}
	idle, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hello", Cwd: repo, Sandbox: "workspace-write"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if ch := changedPaths(idle); len(ch) != 0 {
		t.Fatalf("untouched CRLF files reported as changed: %+v", ch)
	}
	tk, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "edit", Cwd: repo, Sandbox: "workspace-write", Worktree: true}, true)
	if err != nil {
		t.Fatal(err)
	}
	if tk.Status != task.Succeeded || tk.Changes == nil {
		t.Fatalf("task %+v", tk)
	}
	for _, f := range tk.Changes.Files {
		if f.Path == "a.txt" && (f.Added != 1 || f.Deleted != 2) {
			t.Fatalf("a.txt diff is not line-ending clean: %+v", f)
		}
	}
	if _, err := svc.ApplyTaskChanges(tk.ID); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(repo, "a.txt"))
	if strings.TrimSpace(string(data)) != "changed" || !strings.HasSuffix(string(data), "\r\n") {
		t.Fatalf("a.txt after apply = %q", data)
	}
}

func TestAutoPruneKeepsUnreviewedWorktrees(t *testing.T) {
	svc, _ := newSvc(t)
	repo := gitRepo(t)
	svc.AddProfile("fake", "work", profile.AddOptions{})
	pending, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "edit", Cwd: repo, Sandbox: "workspace-write", Worktree: true}, true)
	if err != nil || !task.PendingChanges(pending) {
		t.Fatalf("pending task %+v %v", pending, err)
	}
	plain, _ := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hello", Cwd: repo}, true)

	future := time.Now().Add(time.Hour)
	if n, err := task.Prune(future, true); err != nil || n != 1 {
		t.Fatalf("auto prune removed %d: %v", n, err)
	}
	if _, err := svc.Task(pending.ID); err != nil {
		t.Fatal("unreviewed worktree task was deleted")
	}
	if _, err := svc.Task(plain.ID); err == nil {
		t.Fatal("plain task kept")
	}
	if n, _ := task.Prune(future, false); n != 1 {
		t.Fatal("explicit prune should remove it")
	}
}

func TestWorktreeTaskApply(t *testing.T) {
	svc, _ := newSvc(t)
	repo := gitRepo(t)
	if _, err := svc.AddProfile("fake", "work", profile.AddOptions{}); err != nil {
		t.Fatal(err)
	}
	tk, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "edit", Cwd: repo, Sandbox: "workspace-write", Worktree: true}, true)
	if err != nil {
		t.Fatal(err)
	}
	if tk.Status != task.Succeeded {
		t.Fatalf("status %s: %s", tk.Status, tk.Error)
	}
	ws := tk.Workspace
	if ws == nil || ws.Mode != task.WorkspaceWorktree || !strings.HasPrefix(tk.Cwd, ws.Path) {
		t.Fatalf("workspace %+v cwd %s", ws, tk.Cwd)
	}
	if got := read(t, filepath.Join(repo, "a.txt")); got != "orig" {
		t.Fatalf("repo changed before apply: %q", got)
	}
	if got := read(t, filepath.Join(ws.Path, "wip.txt")); got != "wip" {
		t.Fatalf("worktree misses uncommitted file: %q", got)
	}
	ch := changedPaths(tk)
	if len(ch) != 2 || ch["a.txt"] != "M" || ch["new.txt"] != "A" {
		t.Fatalf("changes %+v", ch)
	}
	if tk.Tokens == nil || tk.Tokens.Input != 10 || tk.Tokens.Output != 5 || tk.Tokens.CostUSD != 0.25 {
		t.Fatalf("tokens %+v", tk.Tokens)
	}
	if p, _ := svc.TaskPatch(tk.ID); !strings.Contains(p, "+changed") {
		t.Fatalf("patch %q", p)
	}

	resumed, err := svc.StartTask(task.Request{ResumeTask: tk.ID, Prompt: "more"}, true)
	if err != nil || resumed.Status != task.Succeeded {
		t.Fatalf("resume: %v %+v", err, resumed)
	}
	if resumed.Workspace == nil || resumed.Workspace.Path != ws.Path || resumed.Cwd != tk.Cwd {
		t.Fatalf("resume did not reuse the worktree: %+v", resumed.Workspace)
	}

	if _, err := svc.ApplyTaskChanges(tk.ID); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(repo, "a.txt")); got != "changed" {
		t.Fatalf("a.txt after apply: %q", got)
	}
	if got := read(t, filepath.Join(repo, "new.txt")); got != "new" {
		t.Fatalf("new.txt after apply: %q", got)
	}
	if _, err := os.Stat(ws.Path); !os.IsNotExist(err) {
		t.Fatal("worktree still exists")
	}
	if out, _ := exec.Command("git", "-C", repo, "branch", "--list", ws.Branch).Output(); strings.TrimSpace(string(out)) != "" {
		t.Fatalf("branch not deleted: %s", out)
	}
	for _, id := range []string{tk.ID, resumed.ID} {
		if got, _ := svc.Task(id); got.Workspace.State != task.StateApplied {
			t.Fatalf("%s state %q", id, got.Workspace.State)
		}
	}
	if _, err := svc.ApplyTaskChanges(tk.ID); err == nil {
		t.Fatal("second apply should fail")
	}
}

func TestWorktreeDiscardAndInPlaceRevert(t *testing.T) {
	svc, _ := newSvc(t)
	repo := gitRepo(t)
	svc.AddProfile("fake", "work", profile.AddOptions{MaxParallel: 2})

	wt, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "edit", Cwd: repo, Worktree: true}, true)
	if err != nil || wt.Status != task.Succeeded {
		t.Fatalf("%v %+v", err, wt)
	}
	if _, err := svc.DiscardTaskChanges(wt.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt.Workspace.Path); !os.IsNotExist(err) {
		t.Fatal("worktree still exists after discard")
	}
	if _, err := svc.StartTask(task.Request{ResumeTask: wt.ID, Prompt: "x"}, true); err == nil {
		t.Fatal("resuming a discarded worktree should fail")
	}

	ip, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "edit", Cwd: repo, Sandbox: "workspace-write"}, true)
	if err != nil || ip.Status != task.Succeeded {
		t.Fatalf("%v %+v", err, ip)
	}
	if ip.Workspace == nil || ip.Workspace.Mode != task.WorkspaceInPlace {
		t.Fatalf("workspace %+v", ip.Workspace)
	}
	if ch := changedPaths(ip); len(ch) != 2 || ch["a.txt"] != "M" || ch["new.txt"] != "A" {
		t.Fatalf("changes %+v", ch)
	}
	if got := read(t, filepath.Join(repo, "a.txt")); got != "changed" {
		t.Fatalf("in-place edit missing: %q", got)
	}
	if _, err := svc.RevertTaskChanges(ip.ID); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(repo, "a.txt")); got != "orig" {
		t.Fatalf("a.txt after revert: %q", got)
	}
	if _, err := os.Stat(filepath.Join(repo, "new.txt")); !os.IsNotExist(err) {
		t.Fatal("new.txt should be removed by revert")
	}
	if got := read(t, filepath.Join(repo, "wip.txt")); got != "wip" {
		t.Fatalf("user's file touched: %q", got)
	}

	ro, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hi", Cwd: repo}, true)
	if err != nil || ro.Workspace != nil {
		t.Fatalf("read-only tasks should not snapshot: %v %+v", err, ro.Workspace)
	}
	if _, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hi", Cwd: t.TempDir(), Worktree: true}, true); err == nil {
		t.Fatal("worktree outside a repository should fail")
	}
}

func TestWaitCooldownMCPPresetsAndStats(t *testing.T) {
	svc, _ := newSvc(t)
	svc.AddProfile("fake", "work", profile.AddOptions{})
	cwd := t.TempDir()

	until := time.Now().Add(1500 * time.Millisecond)
	if err := state.Update("fake-work", func(p *state.Profile) {
		p.Cooldown = &state.Cooldown{Kind: task.KindRateLimited, Until: &until, Set: time.Now()}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hi", Cwd: cwd}, true); err == nil {
		t.Fatal("cooldown should refuse")
	}
	start := time.Now()
	tk, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hi", Cwd: cwd, WaitCooldown: true}, true)
	if err != nil || tk.Status != task.Succeeded {
		t.Fatalf("%v %+v", err, tk)
	}
	if tk.NotBefore == nil || time.Since(start) < time.Second {
		t.Fatalf("did not wait: notBefore=%v took %s", tk.NotBefore, time.Since(start))
	}

	if err := settings.Save(settings.Settings{MCPPresets: map[string]map[string]any{"docs": {"command": "npx", "args": []any{"docs-mcp"}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hi", Cwd: cwd, MCPServers: []string{"docs"}}, true); err == nil ||
		!strings.Contains(err.Error(), "does not support") {
		t.Fatalf("expected unsupported MCP error, got %v", err)
	}
	if err := settings.Save(settings.Settings{MCPPresets: map[string]map[string]any{"bad": {"args": []any{"x"}}}}); err == nil {
		t.Fatal("preset without command/url should be rejected")
	}
	if err := settings.Save(settings.Settings{Notify: settings.Notify{Webhook: "file:///etc/passwd"}}); err == nil {
		t.Fatal("non-http webhook should be rejected")
	}

	withInstr, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hi", Cwd: cwd, Instructions: "Be brief."}, true)
	if err != nil || withInstr.Status != task.Succeeded || !withInstr.Instructions || svc.TaskInstructions(withInstr.ID) != "Be brief." {
		t.Fatalf("instructions not recorded: %v %+v", err, withInstr)
	}

	rows, err := svc.StatsHistory(7)
	if err != nil {
		t.Fatal(err)
	}
	var tasks int
	var in int64
	for _, r := range rows {
		if r.Profile == "fake/work" {
			tasks += r.Tasks
			in += r.Input
		}
	}
	if tasks != 2 || in != 20 {
		t.Fatalf("stats tasks=%d in=%d rows=%+v", tasks, in, rows)
	}
}
