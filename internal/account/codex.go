package account

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"aip/internal/adapter"
)

func init() { Register("codex-auth-json", readCodexAuth) }

func jwtClaims(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return nil
	}
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	return m
}

func readCodexAuth(home string, spec adapter.AccountSpec) Info {
	file := spec.File
	if file == "" {
		file = "auth.json"
	}
	data, err := os.ReadFile(filepath.Join(home, file))
	if err != nil {
		return Info{}
	}
	var auth struct {
		APIKey *string `json:"OPENAI_API_KEY"`
		Tokens *struct {
			IDToken string `json:"id_token"`
		} `json:"tokens"`
	}
	if err := json.Unmarshal(data, &auth); err != nil {
		return Info{Error: "unreadable " + file}
	}
	if auth.Tokens != nil && auth.Tokens.IDToken != "" {
		info := Info{LoggedIn: true, Mode: "chatgpt"}
		if c := jwtClaims(auth.Tokens.IDToken); c != nil {
			info.Account, _ = c["email"].(string)
			if oa, ok := c["https://api.openai.com/auth"].(map[string]any); ok {
				info.Plan, _ = oa["chatgpt_plan_type"].(string)
			}
		}
		return info
	}
	if auth.APIKey != nil && *auth.APIKey != "" {
		return Info{LoggedIn: true, Mode: "api-key"}
	}
	return Info{}
}
