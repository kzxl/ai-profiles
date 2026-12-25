package profile

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSuggestName(t *testing.T) {
	used := map[string]bool{"claude/work": true}
	cases := []struct{ tool, dir, want string }{
		{"claude", `C:\u\.claude-work`, "work-2"},
		{"claude", `C:\u\.claude_Team.A`, "team-a"},
		{"codex", `C:\u\.codex`, "imported"},
		{"gemini", `D:\homes\Gemini Personal`, "personal"},
		{"gemini", `D:\homes\My Gemini`, "my-gemini"},
		{"qwen", `D:\x\default`, "imported"},
		{"grok", `D:\x\` + "---", "imported"},
	}
	for _, c := range cases {
		if got := suggestName(c.tool, c.dir, used); got != c.want {
			t.Errorf("suggestName(%s, %s) = %s, want %s", c.tool, c.dir, got, c.want)
		}
	}
}

func TestExpandScriptPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("MYDIR", `D:\ai`)
	cases := map[string]string{
		`"%USERPROFILE%\.claude-work"`: filepath.Join(home, ".claude-work"),
		`$env:USERPROFILE\.codex-b`:    filepath.Join(home, ".codex-b"),
		`${env:MYDIR}\grok`:            `D:\ai\grok`,
		`$HOME/.kimi-x`:                filepath.Join(home, ".kimi-x"),
		`~/.qwen-y`:                    filepath.Join(home, ".qwen-y"),
		`/d/homes/claude`:              `D:\homes\claude`,
		`%~dp0\home`:                   "",
		`relative\dir`:                 "",
		`$UNKNOWN_THING\x`:             "",
	}
	for in, want := range cases {
		if got := expandScriptPath(in); got != want {
			t.Errorf("expandScriptPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWalkDirsSkipsKnownHomes(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"a/b", "known/inner", "node_modules/x", "a/b/c/d"} {
		os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	known := map[string]bool{pathKey(filepath.Join(root, "known")): true}
	got := walkDirs(root, 2, known)
	has := func(rel string) bool { return slices.Contains(got, filepath.Join(root, rel)) }
	if !has("a/b") || !has("known") || has("known/inner") || has("node_modules/x") || has("a/b/c") {
		t.Fatalf("walk %v", got)
	}
}
