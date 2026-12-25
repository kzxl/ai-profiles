package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexRepointsExistingSection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	cfg := filepath.Join(dir, "config.toml")
	orig := "model = \"x\"\n\n[mcp_servers.aip]\ncommand = 'C:\\old\\aip.exe'\nargs = [\"mcp\"]\n\n[other]\ncommand = 'keep'\n"
	if err := os.WriteFile(cfg, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	st := codexToml{}.Status(`C:\new\aip.exe`)
	if !st.Installed || st.Command != `C:\old\aip.exe` {
		t.Fatalf("status = %+v", st)
	}
	if _, err := (codexToml{}).Install(`C:\new\aip.exe`); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(cfg)
	want := strings.Replace(orig, `C:\old\aip.exe`, `C:\new\aip.exe`, 1)
	if string(data) != want {
		t.Fatalf("config =\n%s\nwant\n%s", data, want)
	}
	if msg, _ := (codexToml{}).Install(`C:\new\aip.exe`); !strings.HasPrefix(msg, "already") {
		t.Errorf("second install = %q", msg)
	}
}

func TestSyncRuntime(t *testing.T) {
	t.Setenv("AIP_HOME", t.TempDir())
	src := filepath.Join(t.TempDir(), "aip.exe")
	if err := os.WriteFile(src, []byte("v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	RefreshRuntime(src)
	if _, err := os.Stat(RuntimePath()); !os.IsNotExist(err) {
		t.Fatal("RefreshRuntime must not create the copy")
	}
	dst, err := SyncRuntime(src)
	if err != nil || dst != RuntimePath() {
		t.Fatal(dst, err)
	}
	if err := os.WriteFile(src, []byte("v2-longer"), 0o755); err != nil {
		t.Fatal(err)
	}
	RefreshRuntime(src)
	if data, _ := os.ReadFile(dst); string(data) != "v2-longer" {
		t.Errorf("runtime copy = %q", data)
	}
	if !IsRuntime(dst) || IsRuntime(src) {
		t.Error("IsRuntime")
	}
}
