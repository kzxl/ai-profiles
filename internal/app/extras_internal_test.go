package app

import (
	"testing"
	"time"

	"aip/internal/profile"
	"aip/internal/usage"
)

func TestUsageAlertsOncePerWindow(t *testing.T) {
	reset := time.Now().Add(time.Hour)
	ps := []ProfileStatus{{View: profile.View{Tool: "claude", Name: "work"}, Usage: &usage.Usage{Windows: []usage.Window{
		{Name: "5h", UsedPercent: 85, ResetsAt: &reset},
		{Name: "7d", UsedPercent: 40},
		{Name: "old", UsedPercent: 99, Status: "reset"},
	}}}}
	sent := map[string]bool{}
	if got := usageAlerts(ps, 0, sent); len(got) != 0 {
		t.Fatal("threshold 0 must be off")
	}
	got := usageAlerts(ps, 80, sent)
	if len(got) != 1 || got[0].Profile != "work" || got[0].Event != "usage_high" {
		t.Fatalf("alerts %+v", got)
	}
	if again := usageAlerts(ps, 80, sent); len(again) != 0 {
		t.Fatal("same window reported twice")
	}
	next := reset.Add(5 * time.Hour)
	ps[0].Usage.Windows[0].ResetsAt = &next
	if got := usageAlerts(ps, 80, sent); len(got) != 1 {
		t.Fatal("a new period should be reported again")
	}
}
