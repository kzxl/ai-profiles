package account

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aip/internal/adapter"
)

func TestCodexAuthReadsClaimsWithoutTokens(t *testing.T) {
	home := t.TempDir()
	claims, _ := json.Marshal(map[string]any{"email": "a@b.c", "https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "plus"}})
	idToken := "h." + base64.RawURLEncoding.EncodeToString(claims) + ".s"
	auth, _ := json.Marshal(map[string]any{"OPENAI_API_KEY": nil, "tokens": map[string]any{"id_token": idToken, "access_token": "secret"}})
	if err := os.WriteFile(filepath.Join(home, "auth.json"), auth, 0o600); err != nil {
		t.Fatal(err)
	}
	info := Read(&adapter.Adapter{AccountInfo: adapter.AccountSpec{Kind: "codex-auth-json"}}, home)
	if !info.LoggedIn || info.Account != "a@b.c" || info.Plan != "plus" || info.Mode != "chatgpt" {
		t.Fatalf("unexpected info %+v", info)
	}
	out, _ := json.Marshal(info)
	if strings.Contains(string(out), "secret") {
		t.Fatal("token leaked")
	}
}

func TestUnknownKindReportsError(t *testing.T) {
	info := Read(&adapter.Adapter{AccountInfo: adapter.AccountSpec{Kind: "nope"}}, t.TempDir())
	if info.Error == "" {
		t.Fatal("expected error for unknown kind")
	}
}
