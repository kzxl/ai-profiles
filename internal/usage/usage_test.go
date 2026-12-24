package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCodexRollout(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "sessions", "2026", "12", "24")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	reset := time.Now().Add(time.Hour).Unix()
	old := time.Now().Add(-time.Hour).Unix()
	lines := fmt.Sprintf(`{"timestamp":"2026-12-24T09:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":null}}
{"timestamp":"2026-12-24T09:01:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"limit_id":"codex","primary":{"used_percent":42.5,"window_minutes":300,"resets_at":%d},"secondary":{"used_percent":100,"window_minutes":10080,"resets_at":%d},"credits":{"has_credits":false,"unlimited":false,"balance":null},"plan_type":"team","rate_limit_reached_type":null}}}
{"timestamp":"2026-12-24T09:02:00Z","type":"response_item","payload":{"type":"message"}}
`, reset, old)
	if err := os.WriteFile(filepath.Join(dir, "rollout-2026-12-24T09-00-00-abc.jsonl"), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	u, err := readCodexRollout(home)
	if err != nil || u == nil {
		t.Fatalf("usage = %v, err = %v", u, err)
	}
	if len(u.Windows) != 2 || u.Windows[0].Name != "5h" || u.Windows[0].UsedPercent != 42.5 || u.Windows[1].Name != "7d" {
		t.Fatalf("windows = %+v", u.Windows)
	}
	if u.Windows[1].Status != "reset" || u.Limited {
		t.Fatalf("rolled-over window should not limit: %+v limited=%v", u.Windows[1], u.Limited)
	}
	if u.Plan != "team" || u.Credits != "none" {
		t.Fatalf("plan/credits = %s/%s", u.Plan, u.Credits)
	}
}

func TestClaudeRateLimit(t *testing.T) {
	reset := float64(time.Now().Add(30 * time.Minute).Unix())
	u := parseClaudeRateLimit(map[string]any{
		"status": "rejected", "rateLimitType": "five_hour", "resetsAt": reset,
		"unifiedWindows": map[string]any{
			"five_hour": map[string]any{"utilization": 1.0, "resetsAt": reset, "status": "rejected"},
			"seven_day": map[string]any{"utilization": 0.71, "resetsAt": reset + 86400, "status": "allowed"},
		},
	})
	if u == nil || !u.Limited || len(u.Windows) != 2 || u.Windows[0].Name != "five hour" || u.Windows[0].UsedPercent != 100 {
		t.Fatalf("usage = %+v", u)
	}
	if until := u.LimitedUntil(); until.Unix() != int64(reset) {
		t.Fatalf("LimitedUntil = %v", until)
	}
}
