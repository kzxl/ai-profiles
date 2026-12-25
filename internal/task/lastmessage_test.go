package task

import (
	"os"
	"path/filepath"
	"testing"

	"aip/internal/adapter"
)

func TestLastMessageFallback(t *testing.T) {
	t.Setenv("AIP_HOME", t.TempDir())
	spec := &adapter.MessageSpec{TypeField: "type", Types: []string{"assistant"}, Path: "message.content.0.text",
		Fallback: &adapter.MessageSpec{TypeField: "type", Types: []string{"result"}, Path: "result"}}
	write := func(id, events string) {
		if err := os.MkdirAll(Dir(id), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(Dir(id), fileEvents), []byte(events), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("20261225-000000.000-aaaaaa", `{"type":"assistant","message":{"content":[{"type":"text","text":"I will read it."}]}}
{"type":"tool_call","subtype":"completed"}
{"type":"assistant","message":{"content":[{"type":"text","text":"PINEAPPLE"}]}}
{"type":"result","result":"I will read it.PINEAPPLE"}
`)
	if got := lastMessage("20261225-000000.000-aaaaaa", spec); got != "PINEAPPLE" {
		t.Errorf("last assistant text = %q", got)
	}
	write("20261225-000000.000-bbbbbb", `{"type":"result","result":"only result"}
`)
	if got := lastMessage("20261225-000000.000-bbbbbb", spec); got != "only result" {
		t.Errorf("fallback = %q", got)
	}
}
