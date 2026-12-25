package app_test

import (
	"testing"

	"aip/internal/profile"
	"aip/internal/task"
	"aip/internal/templates"
)

func TestTemplatesRunOnTheirProfile(t *testing.T) {
	svc, _ := newSvc(t)
	svc.AddProfile("fake", "work", profile.AddOptions{})
	cwd := t.TempDir()
	if _, err := svc.SaveTemplate(templates.Template{Name: "nope", Request: task.Request{Tool: "fake", Profile: "ghost", Cwd: cwd, Prompt: "x"}}); err == nil {
		t.Fatal("template for a missing profile accepted")
	}
	if _, err := svc.SaveTemplate(templates.Template{Name: "prompt only", Request: task.Request{Prompt: "just text"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunTemplate("prompt only", "cli"); err == nil {
		t.Fatal("prompt-only template ran")
	}
	if _, err := svc.SaveTemplate(templates.Template{Name: "daily", Request: task.Request{Tool: "fake", Profile: "work", Cwd: cwd, Prompt: "hello", Sandbox: "read-only"},
		Schedule: &templates.Schedule{Enabled: true, EveryMin: 60}}); err != nil {
		t.Fatal(err)
	}
	tk, err := svc.RunTemplate("daily", "cli")
	if err != nil {
		t.Fatal(err)
	}
	if tk.Tool != "fake" || tk.Profile != "work" || tk.Source != "cli" {
		t.Fatalf("task %+v", tk)
	}
	list, _ := svc.Templates()
	if len(list) != 2 || list[0].Since == nil && list[1].Since == nil {
		t.Fatalf("templates %+v", list)
	}
}
