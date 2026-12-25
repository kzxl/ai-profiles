package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"aip/internal/app"
	"aip/internal/cli"
	"aip/internal/profile"
	"aip/internal/state"
	"aip/internal/task"
	"aip/internal/testutil"
)

func TestExecStream(t *testing.T) {
	testutil.Setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	svc := app.New(ctx)
	if _, err := svc.AddProfile("fake", "work", profile.AddOptions{}); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (int, []map[string]any) {
		var out, errOut bytes.Buffer
		code := cli.Main(&cli.Env{Svc: svc, Stdout: &out, Stderr: &errOut, Stdin: strings.NewReader("hello\n")}, args)
		var lines []map[string]any
		for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
			var m map[string]any
			if err := json.Unmarshal([]byte(l), &m); err != nil {
				t.Fatalf("not a JSON line: %q (%v)", l, err)
			}
			lines = append(lines, m)
		}
		return code, lines
	}

	code, lines := run("exec", "fake", "work", "--cwd", t.TempDir(), "--stream", "-")
	if code != 0 || len(lines) < 3 || lines[0]["type"] != "aip.task" || lines[1]["type"] != "thread.started" {
		t.Fatalf("code %d lines %v", code, lines)
	}
	last := lines[len(lines)-1]
	if last["type"] != "aip.result" || last["status"] != "succeeded" {
		t.Fatalf("result %v", last)
	}

	until := time.Now().Add(time.Hour)
	if err := state.Update("fake-work", func(p *state.Profile) {
		p.Cooldown = &state.Cooldown{Kind: task.KindRateLimited, Until: &until, Set: time.Now()}
	}); err != nil {
		t.Fatal(err)
	}
	code, lines = run("exec", "fake", "work", "--cwd", t.TempDir(), "--stream", "-")
	if code != 1 || len(lines) != 1 || lines[0]["status"] != "refused" || lines[0]["errorKind"] != string(task.KindRateLimited) || lines[0]["retryAfterSec"] == nil {
		t.Fatalf("code %d lines %v", code, lines)
	}
}
