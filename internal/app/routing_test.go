package app_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aip/internal/profile"
	"aip/internal/task"
)

func TestProfileDefaultsTagsAndSuggest(t *testing.T) {
	svc, _ := newSvc(t)
	if _, err := svc.AddProfile("fake", "work", profile.AddOptions{Tags: []string{"Frontend", "fast", "fast"}, DefaultEffort: "high"}); err != nil {
		t.Fatal(err)
	}
	svc.AddProfile("fake", "other", profile.AddOptions{Tags: []string{"backend"}})
	if _, err := svc.AddProfile("fake", "bad", profile.AddOptions{Tags: []string{"no spaces"}}); err == nil {
		t.Fatal("invalid tag accepted")
	}
	tags := []string{"review"}
	model := "m-default"
	if err := svc.UpdateProfile("fake", "default", profile.UpdateOptions{Tags: &tags, DefaultModel: &model}); err != nil {
		t.Fatal(err)
	}

	list, err := svc.ProfileStatuses("fake")
	if err != nil || len(list) != 3 {
		t.Fatalf("statuses = %+v, err = %v", list, err)
	}
	byName := map[string]int{}
	for i, p := range list {
		byName[p.Name] = i
	}
	def, work := list[byName["default"]], list[byName["work"]]
	if strings.Join(def.Tags, ",") != "review" || def.DefaultModel != "m-default" || !def.IsDefault {
		t.Fatalf("default meta = %+v", def)
	}
	if strings.Join(work.Tags, ",") != "frontend,fast" || work.FreeSlots != 2 {
		t.Fatalf("work = %+v", work)
	}

	got, err := svc.SuggestProfiles("", []string{"frontend"})
	if err != nil || len(got) != 1 || got[0].Profile != "work" {
		t.Fatalf("suggest = %+v, err = %v", got, err)
	}

	cwd := t.TempDir()
	tk, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hi", Cwd: cwd}, true)
	if err != nil || tk.Effort != "high" {
		t.Fatalf("profile default effort not applied: %+v, %v", tk, err)
	}
	events, _ := svc.TaskEvents(tk.ID, 0)
	if !strings.Contains(strings.Join(events, "\n"), `"effort":"high"`) {
		t.Fatalf("effort not passed: %v", events)
	}
	if _, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hi", Cwd: cwd, Effort: "max"}, true); err == nil {
		t.Fatal("effort outside the adapter list accepted")
	}
	if _, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hi", Cwd: cwd, Model: "a&b"}, true); err == nil {
		t.Fatal("unsafe model accepted")
	}
}

func TestRateLimitCooldownAndRetry(t *testing.T) {
	svc, _ := newSvc(t)
	svc.AddProfile("fake", "work", profile.AddOptions{})
	cwd := t.TempDir()

	tk, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "limit", Cwd: cwd}, true)
	if err != nil || tk.Status != task.Failed || tk.ErrorKind != task.KindRateLimited || tk.RetryAt == nil {
		t.Fatalf("limit task = %+v, err = %v", tk, err)
	}
	if d := time.Until(*tk.RetryAt); d < 2*time.Hour || d > 2*time.Hour+6*time.Minute {
		t.Fatalf("retryAt off: %s", d)
	}

	_, err = svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hi", Cwd: cwd}, true)
	var cd *task.CooldownError
	if !errors.As(err, &cd) || cd.RetryAfterSec < 7000 || !strings.Contains(err.Error(), "retryAfterSec") {
		t.Fatalf("expected cooldown error, got %v", err)
	}
	st, _ := svc.ProfileStatuses("fake")
	for _, p := range st {
		if p.Name == "work" && (p.Available || p.Cooldown == nil || p.LastError == nil || p.LastError.Kind != task.KindRateLimited) {
			t.Fatalf("status = %+v", p)
		}
	}
	if s, _ := svc.SuggestProfiles("fake", nil); len(s) == 0 || s[0].Profile == "work" {
		t.Fatalf("cooling profile ranked first: %+v", s)
	}

	ok, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hi", Cwd: cwd, IgnoreCooldown: true}, true)
	if err != nil || ok.Status != task.Succeeded {
		t.Fatalf("ignoreCooldown run = %+v, %v", ok, err)
	}
	if _, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hi", Cwd: cwd}, true); err != nil {
		t.Fatalf("success should clear the cooldown: %v", err)
	}

	flaky, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "flaky", Cwd: cwd, Retries: 1}, true)
	if err != nil || flaky.Status != task.Succeeded || flaky.Attempts != 2 {
		t.Fatalf("flaky = %+v, err = %v", flaky, err)
	}
	events, _ := svc.TaskEvents(flaky.ID, 0)
	if !strings.Contains(strings.Join(events, "\n"), `"type":"aip.retry"`) {
		t.Fatalf("no retry event: %v", events)
	}

	if err := svc.ClearCooldown("fake", "work"); err != nil {
		t.Fatal(err)
	}
}

func TestLastMessageFromEvents(t *testing.T) {
	svc, _ := newSvc(t)
	svc.AddProfile("fake", "work", profile.AddOptions{})
	tk, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "nooutput", Cwd: t.TempDir()}, true)
	if err != nil || tk.LastMessage != "from-event" {
		t.Fatalf("task = %+v, err = %v", tk, err)
	}
}

func TestToolsVersionAndModels(t *testing.T) {
	svc, f := newSvc(t)
	p, _ := svc.AddProfile("fake", "work", profile.AddOptions{DefaultModel: "m-prof"})
	_ = p
	tools, err := svc.Tools(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools {
		if tl.Name == "fake" && (!tl.Installed || tl.VersionInfo.Path == "") {
			t.Fatalf("fake tool = %+v", tl.VersionInfo)
		}
	}
	m, err := svc.Models("fake")
	if err != nil || !strings.Contains(strings.Join(m.Models, ","), "m-prof") || strings.Join(m.Efforts, ",") != "low,high" {
		t.Fatalf("models = %+v, err = %v", m, err)
	}
	_ = os.WriteFile(filepath.Join(f.DefaultHome, "x"), nil, 0o644)
}
