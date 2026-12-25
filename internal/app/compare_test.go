package app_test

import (
	"testing"
	"time"

	"aip/internal/profile"
	"aip/internal/state"
	"aip/internal/task"
)

func TestCompareRunsOnChosenProfilesOnly(t *testing.T) {
	svc, _ := newSvc(t)
	for _, n := range []string{"a", "b", "cool", "spare"} {
		if _, err := svc.AddProfile("fake", n, profile.AddOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	until := time.Now().Add(time.Hour)
	if err := state.Update("fake-cool", func(p *state.Profile) {
		p.Cooldown = &state.Cooldown{Kind: task.KindRateLimited, Until: &until, Set: time.Now()}
	}); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	req := task.Request{Prompt: "hello", Cwd: cwd, Source: "http", IgnoreCooldown: true}

	if _, err := svc.Compare(req, []string{"fake/a"}); err == nil {
		t.Fatal("one profile accepted")
	}
	if _, err := svc.Compare(req, []string{"fake/a", "fake/a"}); err == nil {
		t.Fatal("duplicate accepted")
	}
	w := req
	w.Sandbox = "workspace-write"
	if _, err := svc.Compare(w, []string{"fake/a", "fake/b"}); err == nil {
		t.Fatal("shared writable folder accepted")
	}

	res, err := svc.Compare(req, []string{"fake/a", "fake/b", "fake/cool"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Runs) != 3 || res.Runs[2].Task != nil || res.Runs[2].Error == "" {
		t.Fatalf("runs %+v", res.Runs)
	}
	for _, r := range res.Runs[:2] {
		if r.Task == nil || r.Task.Group != res.Group || r.Task.Sandbox != "read-only" {
			t.Fatalf("run %+v", r)
		}
		waitStatus(t, svc, r.Task.ID, task.Succeeded)
	}
	list, _ := svc.Tasks(task.Filter{Group: res.Group})
	if len(list) != 2 {
		t.Fatalf("group has %d tasks", len(list))
	}
	for _, tk := range list {
		if tk.Profile == "spare" || tk.Profile == "cool" {
			t.Fatalf("ran on %s", tk.Profile)
		}
	}
}
