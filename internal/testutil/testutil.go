// Package testutil sets up an isolated data root with a fake CLI adapter.
package testutil

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

type Fake struct {
	Root        string
	DefaultHome string
}

// Setup points AIP_HOME at a temp dir and installs a "fake" adapter whose
// executable echoes its env and args, and supports headless exec.
func Setup(t *testing.T) Fake {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("fake CLI is a .cmd script")
	}
	dir := t.TempDir()
	f := Fake{Root: filepath.Join(dir, "data"), DefaultHome: filepath.Join(dir, "default-home")}
	t.Setenv("AIP_HOME", f.Root)

	bin := filepath.Join(dir, "bin")
	must(t, os.MkdirAll(bin, 0o755))
	must(t, os.MkdirAll(filepath.Join(f.DefaultHome, "skills"), 0o755))
	must(t, os.MkdirAll(filepath.Join(f.Root, "adapters"), 0o755))
	must(t, os.WriteFile(filepath.Join(f.DefaultHome, "AGENTS.md"), []byte("shared"), 0o644))
	must(t, os.WriteFile(filepath.Join(f.DefaultHome, "skills", "s.md"), []byte("skill"), 0o644))
	must(t, os.WriteFile(filepath.Join(f.DefaultHome, "config.toml"), []byte("model = \"m1\"\nother = 1\n\n[table]\nmodel = \"nested\"\n"), 0o644))

	// %1 = mode; exec mode: %2 = output file, %3 = sandbox. Prompt arrives on stdin.
	// resume mode: %2 = output file, %3 = session id. login prints a device URL and code.
	script := "@echo off\r\n" +
		"if \"%1\"==\"exec\" goto exec\r\n" +
		"if \"%1\"==\"resume\" goto resume\r\n" +
		"if \"%1\"==\"login\" (echo Open https://auth.example.test/device and enter ABCD-12345 & exit /b 0)\r\n" +
		"echo HOME=%FAKE_HOME% EXTRA=%FAKE_EXTRA% ARGS=%*\r\n" +
		"exit /b 0\r\n" +
		":exec\r\n" +
		"set /p PROMPT=\r\n" +
		"if \"%PROMPT%\"==\"fail\" (echo boom 1>&2 & exit /b 3)\r\n" +
		"if \"%PROMPT%\"==\"slow\" ping -n 30 127.0.0.1 >nul\r\n" +
		"if \"%PROMPT%\"==\"limit\" goto limit\r\n" +
		"if \"%PROMPT%\"==\"flaky\" if not exist \"%FAKE_HOME%\\flaky.flag\" goto flaky\r\n" +
		"echo {\"type\":\"thread.started\",\"thread_id\":\"sess-1\"}\r\n" +
		"echo {\"type\":\"started\",\"sandbox\":\"%3\",\"effort\":\"%4\"}\r\n" +
		"echo {\"type\":\"tokens\",\"in\":10,\"out\":5,\"cost\":0.25}\r\n" +
		"if \"%PROMPT%\"==\"edit\" (echo changed> a.txt & echo new> new.txt)\r\n" +
		"if \"%PROMPT%\"==\"nooutput\" (echo {\"type\":\"result\",\"result\":\"from-event\"} & exit /b 0)\r\n" +
		"echo done:%PROMPT%:%FAKE_HOME%> \"%2\"\r\n" +
		"exit /b 0\r\n" +
		":limit\r\n" +
		"echo {\"type\":\"error\",\"message\":\"You have hit your usage limit. Try again in 2 hours 5 minutes.\"}\r\n" +
		"exit /b 1\r\n" +
		":flaky\r\n" +
		"echo x> \"%FAKE_HOME%\\flaky.flag\"\r\n" +
		"echo {\"type\":\"error\",\"message\":\"429 Too Many Requests, retry after 1\"}\r\n" +
		"exit /b 1\r\n" +
		":resume\r\n" +
		"set /p PROMPT=\r\n" +
		"echo resumed:%3:%PROMPT%> \"%2\"\r\n" +
		"exit /b 0\r\n"
	must(t, os.WriteFile(filepath.Join(bin, "fakecli.cmd"), []byte(script), 0o755))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	adapter := map[string]any{
		"name": "fake", "executable": "fakecli", "homeEnvVar": "FAKE_HOME", "defaultHome": f.DefaultHome,
		"extraEnv":     map[string]string{"FAKE_EXTRA": "x1"},
		"loginArgs":    []string{"login"},
		"initConfig":   []map[string]any{{"file": "config.toml", "format": "toml", "set": map[string]any{"store": "file"}, "copyFromDefault": []string{"model"}}},
		"sharedAssets": []string{"AGENTS.md", "skills"},
		"neverShare":   []string{"auth.json"},
		"accountInfo":  map[string]string{"kind": "json-path", "file": "account.json", "emailPath": "user.email", "planPath": "user.plan"},
		"exec": map[string]any{
			"args": []string{"exec", "{output}"}, "sandboxArgs": []string{"{sandbox}"}, "effortArgs": []string{"{effort}"},
			"instructionsArgs": []string{"--instructions-file", "{instructionsFile}"},
			"resume":           map[string]any{"args": []string{"resume", "{output}", "{session}"}},
			"sessionEvent":     map[string]string{"typeField": "type", "type": "thread.started", "path": "thread_id"},
			"errorEvents":      map[string]any{"typeField": "type", "types": []string{"error"}, "messagePaths": []string{"message"}},
			"lastMessage":      map[string]any{"typeField": "type", "types": []string{"result"}, "path": "result"},
			"sandboxes":        []string{"read-only", "workspace-write"},
			"efforts":          []string{"low", "high"},
			"tokens":           map[string]any{"typeField": "type", "types": []string{"tokens"}, "input": "in", "output": "out", "cost": "cost", "sum": true},
		},
	}
	data, _ := json.MarshalIndent(adapter, "", "  ")
	must(t, os.WriteFile(filepath.Join(f.Root, "adapters", "fake.json"), data, 0o644))
	return f
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
