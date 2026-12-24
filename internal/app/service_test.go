package app_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aip/internal/app"
	"aip/internal/platform"
	"aip/internal/profile"
	"aip/internal/task"
	"aip/internal/testutil"
)

func newSvc(t *testing.T) (*app.Service, testutil.Fake) {
	f := testutil.Setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	svc := app.New(ctx)
	t.Cleanup(func() { cancel(); svc.Wait() })
	return svc, f
}

func TestProfileLifecycle(t *testing.T) {
	svc, f := newSvc(t)

	p, err := svc.AddProfile("fake", "work", profile.AddOptions{Note: "n"})
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := os.ReadFile(filepath.Join(p.Home, "config.toml"))
	if !strings.Contains(string(cfg), `store = "file"`) || !strings.Contains(string(cfg), `model = "m1"`) || strings.Contains(string(cfg), "other") {
		t.Fatalf("config.toml = %q", cfg)
	}
	if st := platform.LinkState(filepath.Join(p.Home, "skills")); st != "junction" {
		t.Fatalf("skills link state = %s", st)
	}
	if _, err := svc.AddProfile("fake", "work", profile.AddOptions{}); err == nil {
		t.Fatal("duplicate accepted")
	}
	for _, bad := range []string{"default", "Bad Name", ""} {
		if _, err := svc.AddProfile("fake", bad, profile.AddOptions{}); err == nil {
			t.Fatalf("name %q accepted", bad)
		}
	}

	os.WriteFile(filepath.Join(p.Home, "account.json"), []byte(`{"user":{"email":"me@x.com","plan":"pro"}}`), 0o600)
	views, err := svc.Profiles("fake")
	if err != nil || len(views) != 2 || views[0].Name != "default" || views[1].Account.Account != "me@x.com" {
		t.Fatalf("views = %+v, err = %v", views, err)
	}

	checks, _ := svc.Doctor()
	for _, c := range checks {
		if strings.HasPrefix(c.Check, "fake/work") && c.Status == "FAIL" {
			t.Fatalf("doctor failed: %+v", c)
		}
	}
	os.WriteFile(filepath.Join(p.Home, "config.toml"), []byte(`store = "keyring"`), 0o600)
	checks, _ = svc.Doctor()
	found := false
	for _, c := range checks {
		found = found || (c.Check == "fake/work config" && c.Status == "FAIL")
	}
	if !found {
		t.Fatal("doctor did not flag broken config")
	}

	if _, err := svc.RemoveProfile("fake", "default", true); err == nil {
		t.Fatal("default removal accepted")
	}
	if _, err := svc.RemoveProfile("fake", "work", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.Home); !os.IsNotExist(err) {
		t.Fatal("profile home not deleted")
	}
	for _, shared := range []string{"AGENTS.md", filepath.Join("skills", "s.md")} {
		if _, err := os.Stat(filepath.Join(f.DefaultHome, shared)); err != nil {
			t.Fatalf("shared %s was deleted", shared)
		}
	}
}

func TestShimSetsProfileEnv(t *testing.T) {
	svc, _ := newSvc(t)
	p, _ := svc.AddProfile("fake", "work", profile.AddOptions{})
	path, err := svc.Shim("fake", "work", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	for _, want := range []string{`set "FAKE_HOME=` + p.Home + `"`, `set "FAKE_EXTRA=x1"`, "fakecli %*"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("shim missing %q:\n%s", want, data)
		}
	}
}

func TestTaskRunsInProfileHome(t *testing.T) {
	svc, _ := newSvc(t)
	p, _ := svc.AddProfile("fake", "work", profile.AddOptions{})

	done, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hello", Cwd: t.TempDir()}, true)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != task.Succeeded || done.LastMessage != "done:hello:"+p.Home || done.Sandbox != "read-only" {
		t.Fatalf("task = %+v", done)
	}
	events, _ := svc.TaskEvents(done.ID, 10)
	if len(events) != 3 || !strings.Contains(events[1], `"sandbox":"read-only"`) || done.SessionID != "sess-1" {
		t.Fatalf("events = %q, session = %q", events, done.SessionID)
	}

	failed, _ := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "fail", Cwd: t.TempDir()}, true)
	if failed.Status != task.Failed || failed.ExitCode == nil || *failed.ExitCode != 3 || !strings.Contains(failed.Error, "boom") {
		t.Fatalf("failed task = %+v", failed)
	}

	if _, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "x", Cwd: t.TempDir(), Sandbox: "danger-full-access"}, true); err == nil {
		t.Fatal("disallowed sandbox accepted")
	}
	if _, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "x", Cwd: filepath.Join(t.TempDir(), "nope")}, true); err == nil {
		t.Fatal("missing cwd accepted")
	}

	list, _ := svc.Tasks(task.Filter{Profile: "work"})
	if len(list) != 2 || list[0].ID != failed.ID {
		t.Fatalf("list = %+v", list)
	}
}

func TestParallelLimitQueuesAndCancel(t *testing.T) {
	svc, _ := newSvc(t)
	svc.AddProfile("fake", "work", profile.AddOptions{MaxParallel: 1})
	cwd := t.TempDir()

	slow, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "slow", Cwd: cwd}, false)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, svc, slow.ID, task.Running)
	queued, _ := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "next", Cwd: cwd}, false)
	time.Sleep(time.Second)
	if q, _ := svc.Task(queued.ID); q.Status != task.Queued {
		t.Fatalf("second task should queue behind maxParallel=1, got %s", q.Status)
	}

	if err := svc.CancelTask(slow.ID); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, svc, slow.ID, task.Canceled)
	waitStatus(t, svc, queued.ID, task.Succeeded)
}

func waitStatus(t *testing.T, svc *app.Service, id string, want task.Status) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if tk, _ := svc.Task(id); tk.Status == want {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	tk, _ := svc.Task(id)
	t.Fatalf("task %s: status %s, want %s", id, tk.Status, want)
}
