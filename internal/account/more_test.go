package account

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aip/internal/adapter"
)

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReaders(t *testing.T) {
	dir := t.TempDir()

	claude := filepath.Join(dir, "claude")
	write(t, filepath.Join(claude, ".claude.json"), `{"oauthAccount":{"emailAddress":"a@x.test","organizationName":"Org"}}`)
	write(t, filepath.Join(claude, ".credentials.json"), `{"claudeAiOauth":{"accessToken":"SECRET","subscriptionType":"max"}}`)
	if got := readClaude(claude, adapter.AccountSpec{}); !got.LoggedIn || got.Account != "a@x.test" || got.Plan != "max" {
		t.Fatalf("claude = %+v", got)
	}

	def := filepath.Join(dir, "home", ".claude")
	write(t, filepath.Join(dir, "home", ".claude.json"), `{"oauthAccount":{"emailAddress":"d@x.test"}}`)
	if got := readClaude(def, adapter.AccountSpec{}); got.Account != "d@x.test" {
		t.Fatalf("claude default home = %+v", got)
	}

	grok := filepath.Join(dir, "grok")
	write(t, filepath.Join(grok, "auth.json"), `{"https://auth.x.ai::id":{"key":"SECRET","refresh_token":"SECRET","email":"g@x.test","auth_mode":"oauth"}}`)
	if got := readGrok(grok, adapter.AccountSpec{}); got.Account != "g@x.test" || got.Mode != "oauth" {
		t.Fatalf("grok = %+v", got)
	}

	oc := filepath.Join(dir, "oc")
	write(t, filepath.Join(oc, "share", "auth.json"), `{"openrouter":{"type":"api","key":"SECRET"},"anthropic":{"type":"oauth"}}`)
	got := readJSONKeys(oc, adapter.AccountSpec{File: "share/auth.json"})
	if got.Account != "anthropic, openrouter" || strings.Contains(got.Account+got.Plan+got.Mode, "SECRET") {
		t.Fatalf("json-keys = %+v", got)
	}
}
