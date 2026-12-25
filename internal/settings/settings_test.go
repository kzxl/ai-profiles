package settings

import (
	"testing"
)

func TestSaveValidatesAndRoundTrips(t *testing.T) {
	t.Setenv("AIP_HOME", t.TempDir())
	if s, err := Load(); err != nil || s.Addr() != DefaultServeAddr {
		t.Fatalf("empty load: %+v %v", s, err)
	}
	bad := []Settings{
		{DefaultTimeoutSec: -1},
		{DefaultSandbox: "danger-full-access"},
		{TaskRetentionDays: -2},
		{Notify: Notify{UsageThreshold: 150}},
		{ServeAddr: "0.0.0.0:7878"},
		{ServeAddr: "192.168.1.5:80"},
		{ServeAddr: "127.0.0.1"},
		{MCPPresets: map[string]map[string]any{"bad name": {"command": "x"}}},
		{MCPPresets: map[string]map[string]any{"docs": {"args": []any{"x"}}}},
		{Notify: Notify{Webhook: "file:///etc/passwd"}},
		{Notify: Notify{On: []string{"everything"}}},
	}
	for _, s := range bad {
		if err := Save(s); err == nil {
			t.Errorf("accepted %+v", s)
		}
	}
	good := Settings{DefaultTimeoutSec: 600, DefaultSandbox: "workspace-write", ServeAddr: "localhost:9000",
		MCPPresets: map[string]map[string]any{"docs": {"url": "http://127.0.0.1:3000/mcp"}},
		Notify:     Notify{Toast: true, On: []string{EventSucceeded}}}
	if err := Save(good); err != nil {
		t.Fatal(err)
	}
	s, err := Load()
	if err != nil || s.Addr() != "localhost:9000" || s.DefaultSandbox != "workspace-write" || s.MCPPresets["docs"]["url"] == nil {
		t.Fatalf("round trip %+v %v", s, err)
	}
	if !s.Notify.Wants(EventSucceeded) || s.Notify.Wants(EventFailed) {
		t.Fatal("notify events")
	}
	if (Notify{On: []string{EventFailed}}).Wants(EventFailed) {
		t.Fatal("no channel configured should mean no notifications")
	}
}
