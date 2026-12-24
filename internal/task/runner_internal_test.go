package task

import (
	"slices"
	"strings"
	"testing"

	"aip/internal/adapter"
)

func TestInstructionsAndMCPArgs(t *testing.T) {
	withFlag := &adapter.Adapter{Name: "x", Exec: &adapter.ExecSpec{ExecArgs: adapter.ExecArgs{
		Args:             []string{"run"},
		InstructionsArgs: []string{"--sys", "{instructionsFile}"},
		MCPConfigArgs:    []string{"--mcp", "{mcpConfigFile}"},
	}}}
	j := &Job{Task: Task{ID: "20260101-000000.000-abcdef", MCPServers: []string{"docs"}}, adapter: withFlag,
		prompt: "do it", instructions: "be brief"}
	args := j.args()
	if !slices.Contains(args, "--sys") || !slices.Contains(args, "--mcp") ||
		!strings.HasSuffix(args[slices.Index(args, "--sys")+1], fileInstr) {
		t.Fatalf("args %v", args)
	}
	if j.stdin() != "do it" {
		t.Fatalf("stdin with an instructions flag: %q", j.stdin())
	}

	plain := &adapter.Adapter{Name: "y", Exec: &adapter.ExecSpec{ExecArgs: adapter.ExecArgs{Args: []string{"run"}}}}
	j = &Job{Task: Task{ID: "20260101-000000.000-abcdef"}, adapter: plain, prompt: "do it", instructions: "be brief"}
	if got := j.stdin(); !strings.HasPrefix(got, "Instructions:\nbe brief") || !strings.HasSuffix(got, "do it") {
		t.Fatalf("stdin without flag: %q", got)
	}
	if args := j.args(); len(args) != 1 {
		t.Fatalf("plain args %v", args)
	}

	r := &Runner{Defaults: Defaults{MCPPresets: map[string]map[string]any{"docs": {"command": "npx"}}}}
	if _, err := r.mcpConfig(withFlag, withFlag.Exec.ExecArgs, []string{"nope"}); err == nil {
		t.Fatal("unknown preset accepted")
	}
	cfg, err := r.mcpConfig(withFlag, withFlag.Exec.ExecArgs, []string{"docs"})
	if err != nil || !strings.Contains(string(cfg), `"mcpServers"`) || !strings.Contains(string(cfg), `"npx"`) {
		t.Fatalf("mcp config %s %v", cfg, err)
	}
}
