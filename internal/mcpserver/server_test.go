package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"aip/internal/app"
	"aip/internal/profile"
	"aip/internal/testutil"
)

func TestMCPRoundTrip(t *testing.T) {
	testutil.Setup(t)
	svc := app.New(context.Background())
	if _, err := svc.AddProfile("fake", "work", profile.AddOptions{}); err != nil {
		t.Fatal(err)
	}
	cwd := strings.ReplaceAll(t.TempDir(), `\`, `\\`)

	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"run_task","arguments":{"tool":"fake","profile":"work","prompt":"hi","cwd":"` + cwd + `"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"run_task","arguments":{"tool":"fake","profile":"nobody","prompt":"hi","cwd":"` + cwd + `"}}}`,
	}, "\n") + "\n"

	pr, pw := io.Pipe()
	go func() {
		Serve(context.Background(), svc, strings.NewReader(in), pw, io.Discard)
		pw.Close()
	}()

	got := map[string]map[string]any{}
	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var resp map[string]any
		if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		got[string(mustJSON(resp["id"]))] = resp
	}
	if len(got) != 4 {
		t.Fatalf("expected 4 responses (notification has none), got %d", len(got))
	}
	if v := got["1"]["result"].(map[string]any)["protocolVersion"]; v != "2025-03-26" {
		t.Fatalf("protocolVersion = %v", v)
	}
	if n := len(got["2"]["result"].(map[string]any)["tools"].([]any)); n != 10 {
		t.Fatalf("tools = %d", n)
	}
	ok := got["3"]["result"].(map[string]any)
	text := ok["content"].([]any)[0].(map[string]any)["text"].(string)
	if ok["isError"] != false || !strings.Contains(text, `"status": "succeeded"`) || !strings.Contains(text, "done:hi") {
		t.Fatalf("run_task result = %s", text)
	}
	if bad := got["4"]["result"].(map[string]any); bad["isError"] != true {
		t.Fatalf("expected isError for unknown profile: %v", bad)
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
