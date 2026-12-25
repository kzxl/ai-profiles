package templates

import (
	"testing"
	"time"

	"aip/internal/task"
)

func TestSaveValidatesAndKeepsRunState(t *testing.T) {
	t.Setenv("AIP_HOME", t.TempDir())
	req := task.Request{Tool: "codex", Profile: "work", Cwd: `E:\repo`, Prompt: "review", ResumeTask: "x", IgnoreCooldown: true}
	bad := []Template{
		{Name: "", Request: req},
		{Name: "ok", Request: task.Request{Prompt: " "}},
		{Name: "ok", Request: task.Request{Prompt: "p"}, Schedule: &Schedule{Enabled: true, At: "09:00"}},
		{Name: "ok", Request: req, Schedule: &Schedule{At: "25:00"}},
		{Name: "ok", Request: req, Schedule: &Schedule{EveryMin: 5}},
		{Name: "ok", Request: req, Schedule: &Schedule{At: "09:00", EveryMin: 60}},
		{Name: "ok", Request: req, Schedule: &Schedule{At: "09:00", Days: []string{"monday"}}},
	}
	for _, x := range bad {
		if _, err := Save(x); err == nil {
			t.Errorf("accepted %+v", x)
		}
	}
	saved, err := Save(Template{Name: "Review hằng ngày", Request: req, Schedule: &Schedule{Enabled: true, At: "09:00", Days: []string{"mon", "fri"}}})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Request.ResumeTask != "" || saved.Request.IgnoreCooldown {
		t.Fatalf("one-off options kept: %+v", saved.Request)
	}
	now := time.Now()
	MarkRun("Review hằng ngày", now, "task-1", "")
	Save(Template{Name: "Review hằng ngày", Request: req})
	got, _ := Get("Review hằng ngày")
	if got.LastTask != "task-1" || got.Schedule != nil {
		t.Fatalf("run state lost or schedule kept: %+v", got)
	}
	if err := Delete("Review hằng ngày"); err != nil {
		t.Fatal(err)
	}
	if list, _ := List(); len(list) != 0 {
		t.Fatal("not deleted")
	}
}

func TestDue(t *testing.T) {
	loc := time.Local
	mon9 := time.Date(2026, 12, 21, 9, 0, 0, 0, loc) // a Monday
	daily := Template{Schedule: &Schedule{Enabled: true, At: "09:00", Days: []string{"mon"}}}
	if Due(daily, mon9.Add(-time.Minute)) || !Due(daily, mon9.Add(time.Minute)) {
		t.Fatal("daily slot")
	}
	if Due(daily, mon9.Add(2*time.Hour)) {
		t.Fatal("missed slot replayed")
	}
	late := daily
	enabled := mon9.Add(5 * time.Minute)
	late.Since = &enabled
	if Due(late, mon9.Add(10*time.Minute)) {
		t.Fatal("slot before the schedule was enabled ran")
	}
	ran := mon9.Add(time.Minute)
	daily.LastRun = &ran
	if Due(daily, mon9.Add(10*time.Minute)) {
		t.Fatal("ran twice in one slot")
	}
	if Due(daily, mon9.Add(24*time.Hour+time.Minute)) {
		t.Fatal("ran on a day not listed")
	}
	off := daily
	off.Schedule = &Schedule{At: "09:00"}
	if Due(off, mon9.Add(time.Minute)) {
		t.Fatal("disabled schedule ran")
	}

	every := Template{Schedule: &Schedule{Enabled: true, EveryMin: 60}}
	if Due(every, mon9) {
		t.Fatal("interval without a baseline ran at once")
	}
	every.Since = &mon9
	if Due(every, mon9.Add(59*time.Minute)) || !Due(every, mon9.Add(61*time.Minute)) {
		t.Fatal("interval from when it was turned on")
	}
	later := mon9.Add(61 * time.Minute)
	every.LastRun = &later
	if Due(every, mon9.Add(90*time.Minute)) || !Due(every, mon9.Add(122*time.Minute)) {
		t.Fatal("interval from the last run")
	}
}
