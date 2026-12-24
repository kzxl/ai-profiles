package account

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"aip/internal/adapter"
)

func init() {
	Register("claude-config", readClaude)
	Register("grok-auth-json", readGrok)
	Register("json-keys", readJSONKeys)
}

// readClaude reads the account from .claude.json. The default ~/.claude home
// keeps that file next to the folder (~/.claude.json); with CLAUDE_CONFIG_DIR it
// lives inside. Tokens in .credentials.json are never read, only the plan name.
func readClaude(home string, spec adapter.AccountSpec) Info {
	file := spec.File
	if file == "" {
		file = ".claude.json"
	}
	paths := []string{filepath.Join(home, file)}
	if filepath.Base(home) == ".claude" {
		paths = append(paths, filepath.Join(filepath.Dir(home), file))
	}
	info := Info{}
	for _, p := range paths {
		m, err := readJSONFile(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return Info{Error: "unreadable " + file}
		}
		if email := lookup(m, "oauthAccount.emailAddress"); email != "" {
			info = Info{LoggedIn: true, Account: email, Mode: "claude.ai", Plan: lookup(m, "oauthAccount.organizationName")}
		}
		break
	}
	if c, err := readJSONFile(filepath.Join(home, ".credentials.json")); err == nil {
		if oauth, ok := c["claudeAiOauth"].(map[string]any); ok {
			info.LoggedIn = true
			if info.Mode == "" {
				info.Mode = "claude.ai"
			}
			if plan, _ := oauth["subscriptionType"].(string); plan != "" {
				info.Plan = plan
			}
		}
	}
	return info
}

// readGrok reads auth.json, a map of "<issuer>::<id>" to an auth record.
func readGrok(home string, spec adapter.AccountSpec) Info {
	file := spec.File
	if file == "" {
		file = "auth.json"
	}
	m, err := readJSONFile(filepath.Join(home, file))
	if errors.Is(err, os.ErrNotExist) {
		return Info{}
	}
	if err != nil {
		return Info{Error: "unreadable " + file}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		rec, ok := m[k].(map[string]any)
		if !ok {
			continue
		}
		email, _ := rec["email"].(string)
		mode, _ := rec["auth_mode"].(string)
		if email != "" || mode != "" {
			return Info{LoggedIn: true, Account: email, Mode: mode}
		}
	}
	return Info{}
}

// readJSONKeys lists the top-level keys of a credentials file (e.g. provider
// names in opencode auth.json). Values are never read out.
func readJSONKeys(home string, spec adapter.AccountSpec) Info {
	m, err := readJSONFile(filepath.Join(home, spec.File))
	if errors.Is(err, os.ErrNotExist) {
		return Info{}
	}
	if err != nil {
		return Info{Error: "unreadable " + filepath.Base(spec.File)}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return Info{}
	}
	return Info{LoggedIn: true, Account: strings.Join(keys, ", "), Mode: "providers"}
}
