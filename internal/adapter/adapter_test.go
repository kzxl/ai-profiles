package adapter

import (
	"path/filepath"
	"testing"
)

func TestBuiltinsParse(t *testing.T) {
	r, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"codex", "claude", "grok", "opencode", "gemini", "qwen"} {
		a, err := r.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		if a.Exec == nil || a.Exec.Resume == nil || a.Exec.EventFormat == "" {
			t.Errorf("%s: incomplete exec spec", name)
		}
		for _, s := range a.Exec.Sandboxes {
			if s != "read-only" && s != "workspace-write" {
				t.Errorf("%s: unexpected sandbox %s", name, s)
			}
		}
	}
	// Profile-only CLIs: no trustworthy read-only headless mode.
	for _, name := range []string{"kimi", "crush"} {
		a, err := r.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		if a.Exec != nil || a.Discover == nil {
			t.Errorf("%s: want no exec and a discover spec", name)
		}
	}
	crush, _ := r.Get("crush")
	home := filepath.Join("C:", "p", "c")
	if env := crush.ProfileEnv(home, false); env["CRUSH_GLOBAL_DATA"] != filepath.Join(home, "data") || env["CRUSH_CLIENT_SERVER"] != "false" {
		t.Fatalf("crush env %v", env)
	}
	if env := crush.ProfileEnv(crush.DefaultHome, true); len(env) != 0 {
		t.Fatalf("crush default profile must use its native locations: %v", env)
	}
	if kimi, _ := r.Get("kimi"); len(kimi.ProfileEnv(kimi.DefaultHome, true)) != 1 {
		t.Fatal("kimi default profile should keep KIMI_SHARE_DIR")
	}
}

func TestEnvTemplate(t *testing.T) {
	a, err := Parse([]byte(`{"name":"x","executable":"x","defaultHome":"~","extraEnv":{"XDG_DATA_HOME":"{home}/.local/share","K":"v"}}`), "test")
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join("C:", "p", "x")
	env := a.Env(home)
	if env["XDG_DATA_HOME"] != filepath.Join(home, ".local", "share") || env["K"] != "v" || len(env) != 2 {
		t.Fatalf("env = %v", env)
	}
	if _, err := Parse([]byte(`{"name":"x","executable":"x","defaultHome":"~"}`), "test"); err == nil {
		t.Fatal("adapter without any home variable accepted")
	}
	if _, err := Parse([]byte(`{"name":"x","executable":"x","homeEnvVar":"H","defaultHome":"~","exec":{"sandboxes":["danger-full-access"]}}`), "test"); err == nil {
		t.Fatal("danger-full-access accepted")
	}
}
