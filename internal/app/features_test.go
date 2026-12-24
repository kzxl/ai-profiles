package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aip/internal/profile"
	"aip/internal/settings"
	"aip/internal/task"
)

func TestResumeRerunAndFilters(t *testing.T) {
	svc, _ := newSvc(t)
	svc.AddProfile("fake", "work", profile.AddOptions{})
	svc.AddProfile("fake", "other", profile.AddOptions{})
	cwd := t.TempDir()

	first, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "alpha", Cwd: cwd, Sandbox: "workspace-write"}, true)
	if err != nil || first.SessionID != "sess-1" {
		t.Fatalf("first = %+v, err = %v", first, err)
	}
	if _, err := svc.StartTask(task.Request{Profile: "other", ResumeTask: first.ID, Prompt: "x"}, true); err == nil {
		t.Fatal("resume on another profile accepted")
	}
	resumed, err := svc.StartTask(task.Request{ResumeTask: first.ID, Prompt: "beta"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Status != task.Succeeded || resumed.LastMessage != "resumed:sess-1:beta" || resumed.ResumeOf != first.ID ||
		resumed.Profile != "work" || resumed.Cwd != cwd || resumed.Sandbox != "workspace-write" {
		t.Fatalf("resumed = %+v", resumed)
	}

	again, err := svc.RerunTask(first.ID, "http", true)
	if err != nil || again.LastMessage != first.LastMessage || again.Source != "http" || again.Sandbox != "workspace-write" {
		t.Fatalf("rerun = %+v, err = %v", again, err)
	}

	if list, _ := svc.Tasks(task.Filter{Query: "ALPHA"}); len(list) != 2 {
		t.Fatalf("query filter = %d tasks", len(list))
	}
	if list, _ := svc.Tasks(task.Filter{Source: "http"}); len(list) != 1 || list[0].ID != again.ID {
		t.Fatalf("source filter = %+v", list)
	}
	if list, _ := svc.Tasks(task.Filter{Offset: 1, Limit: 1}); len(list) != 1 || list[0].ID != resumed.ID {
		t.Fatalf("offset = %+v", list)
	}

	stats, err := svc.Stats()
	if err != nil || stats.Succeeded != 3 || stats.Profiles["fake/work"].LastTask.ID != again.ID || len(stats.RecentCwds) != 1 {
		t.Fatalf("stats = %+v, err = %v", stats, err)
	}

	if n, _ := svc.PruneTasks(1); n != 0 {
		t.Fatalf("pruned %d recent tasks", n)
	}
	if n, _ := svc.PruneTasks(0); n != 3 {
		t.Fatalf("pruned %d, want 3", n)
	}
}

func TestSettingsDefaults(t *testing.T) {
	svc, _ := newSvc(t)
	svc.AddProfile("fake", "work", profile.AddOptions{})
	if err := svc.SaveSettings(settings.Settings{DefaultSandbox: "workspace-write", DefaultTimeoutSec: 90}); err != nil {
		t.Fatal(err)
	}
	tk, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "p", Cwd: t.TempDir()}, true)
	if err != nil || tk.Sandbox != "workspace-write" || tk.TimeoutSec != 90 {
		t.Fatalf("task = %+v, err = %v", tk, err)
	}
	if err := svc.SaveSettings(settings.Settings{DefaultTimeoutSec: -1}); err == nil {
		t.Fatal("negative timeout accepted")
	}
}

func TestDoctorFixRelinks(t *testing.T) {
	svc, _ := newSvc(t)
	p, _ := svc.AddProfile("fake", "work", profile.AddOptions{})
	os.Remove(filepath.Join(p.Home, "AGENTS.md"))
	os.WriteFile(filepath.Join(p.Home, "config.toml"), []byte(`store = "keyring"`), 0o600)

	checks, _ := svc.Doctor()
	var fixes []profile.Fix
	for _, c := range checks {
		if c.Fix != nil {
			fixes = append(fixes, *c.Fix)
		}
	}
	if len(fixes) != 2 {
		t.Fatalf("fixes = %+v", fixes)
	}
	for _, f := range fixes {
		if err := svc.FixDoctor(f); err != nil {
			t.Fatal(err)
		}
	}
	checks, _ = svc.Doctor()
	for _, c := range checks {
		if strings.HasPrefix(c.Check, "fake/work") && (c.Status == "FAIL" || c.Status == "WARN") {
			t.Fatalf("still unhealthy: %+v", c)
		}
	}
	if err := svc.FixDoctor(profile.Fix{Kind: "initconfig", Tool: "fake", Name: "default"}); err == nil {
		t.Fatal("fix on default profile accepted")
	}
}

func TestLoginSessionCapturesURLAndCode(t *testing.T) {
	svc, _ := newSvc(t)
	svc.AddProfile("fake", "work", profile.AddOptions{})
	ls, err := svc.StartLogin("fake", "work", true)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for ls.Status == "running" && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		ls, _ = svc.Login(ls.ID)
	}
	if ls.Status != "succeeded" || len(ls.URLs) != 1 || ls.URLs[0] != "https://auth.example.test/device" || ls.Code != "ABCD-12345" {
		t.Fatalf("login = %+v", ls)
	}
	if len(svc.Logins()) != 1 {
		t.Fatal("login not listed")
	}
}

func TestIntegrationsInstallWithBackup(t *testing.T) {
	svc, _ := newSvc(t)
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	os.MkdirAll(filepath.Join(home, ".cursor"), 0o755)
	os.WriteFile(filepath.Join(home, ".cursor", "mcp.json"), []byte(`{"mcpServers":{"other":{"command":"x"}}}`), 0o600)
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("model = \"m\"\n"), 0o600)

	for _, id := range []string{"cursor", "codex"} {
		if _, err := svc.InstallIntegration(id); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	mcp, _ := os.ReadFile(filepath.Join(home, ".cursor", "mcp.json"))
	if !strings.Contains(string(mcp), `"other"`) || !strings.Contains(string(mcp), `"aip"`) {
		t.Fatalf("mcp.json = %s", mcp)
	}
	toml, _ := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if !strings.HasPrefix(string(toml), "model = \"m\"") || !strings.Contains(string(toml), "[mcp_servers.aip]") {
		t.Fatalf("config.toml = %s", toml)
	}
	backups, _ := filepath.Glob(filepath.Join(home, ".cursor", "mcp.json.aip-backup-*"))
	if len(backups) != 1 {
		t.Fatalf("backups = %v", backups)
	}
	for _, st := range svc.Integrations() {
		if (st.ID == "cursor" || st.ID == "codex") && !st.Installed {
			t.Fatalf("%s not detected as installed", st.ID)
		}
	}
}
