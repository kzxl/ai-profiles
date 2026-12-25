package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"aip/internal/platform"
)

func init() {
	Register("cursor", jsonFile{name: "Cursor", path: func() string { return filepath.Join(home(), ".cursor", "mcp.json") },
		detect: func() bool { return exists(filepath.Join(home(), ".cursor")) }})
	Register("codex", codexToml{})
	Register("claude", claudeCLI{})
}

// jsonFile registers under mcpServers in a JSON config (Cursor style).
type jsonFile struct {
	name   string
	path   func() string
	detect func() bool
}

func (j jsonFile) read() (map[string]any, error) {
	cfg := map[string]any{}
	data, err := os.ReadFile(j.path())
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return cfg, nil
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", j.path(), err)
	}
	return cfg, nil
}

func (j jsonFile) Status(string) Status {
	st := Status{Name: j.name, Description: "Adds aip to " + j.name + "'s MCP servers.", Target: j.path(), Available: j.detect()}
	cfg, err := j.read()
	if err != nil {
		st.Detail = err.Error()
		return st
	}
	servers, _ := cfg["mcpServers"].(map[string]any)
	var entry any
	entry, st.Installed = servers[ServerName]
	if e, ok := entry.(map[string]any); ok {
		st.Command, _ = e["command"].(string)
	}
	return st
}

func (j jsonFile) Install(exe string) (string, error) {
	cfg, err := j.read()
	if err != nil {
		return "", err
	}
	servers, _ := cfg["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	servers[ServerName] = map[string]any{"command": exe, "args": []string{"mcp"}}
	cfg["mcpServers"] = servers
	data, _ := json.MarshalIndent(cfg, "", "  ")
	bak, err := backup(j.path())
	if err != nil {
		return "", err
	}
	if err := writeAtomic(j.path(), append(data, '\n')); err != nil {
		return "", err
	}
	return installed(bak, j.path()) + "; restart " + j.name + " or reload its MCP servers", nil
}

// codexToml adds [mcp_servers.aip] to the normal Codex config.
type codexToml struct{}

var (
	codexSection = regexp.MustCompile(`(?m)^\s*\[mcp_servers\.(aip|"aip")\]\s*$`)
	codexTable   = regexp.MustCompile(`(?m)^\s*\[`)
	codexCommand = regexp.MustCompile(`(?m)^(\s*command\s*=\s*)(?:'([^'\r\n]*)'|"([^"\r\n]*)")`)
)

// codexAipSection returns the bounds of the [mcp_servers.aip] table body.
func codexAipSection(text string) (start, end int, ok bool) {
	loc := codexSection.FindStringIndex(text)
	if loc == nil {
		return 0, 0, false
	}
	start, end = loc[1], len(text)
	if next := codexTable.FindStringIndex(text[start:]); next != nil {
		end = start + next[0]
	}
	return start, end, true
}

func codexConfig() string {
	if h := os.Getenv("CODEX_HOME"); h != "" {
		return filepath.Join(h, "config.toml")
	}
	return filepath.Join(home(), ".codex", "config.toml")
}

func (codexToml) Status(string) Status {
	path := codexConfig()
	st := Status{Name: "Codex CLI", Description: "Adds [mcp_servers.aip] to Codex's config so a Codex session can delegate tasks to other profiles.",
		Target: path, Available: exists(filepath.Dir(path))}
	if data, err := os.ReadFile(path); err == nil {
		if start, end, ok := codexAipSection(string(data)); ok {
			st.Installed = true
			if m := codexCommand.FindStringSubmatch(string(data)[start:end]); m != nil {
				st.Command = m[2] + m[3]
			}
		}
	}
	return st
}

func (c codexToml) Install(exe string) (string, error) {
	path := codexConfig()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	var text string
	if start, end, ok := codexAipSection(string(data)); ok {
		body := string(data)[start:end]
		m := codexCommand.FindStringSubmatchIndex(body)
		if m == nil {
			return "", fmt.Errorf("[mcp_servers.%s] in %s has no command line; edit it by hand", ServerName, path)
		}
		if cur := body[max(m[4], m[6]):max(m[5], m[7])]; samePath(cur, exe) {
			return "already configured in " + path, nil
		}
		body = body[:m[3]] + "'" + exe + "'" + body[m[1]:]
		text = string(data)[:start] + body + string(data)[end:]
	} else {
		text = strings.TrimRight(string(data), "\r\n")
		if text != "" {
			text += "\n\n"
		}
		// TOML literal string: no escaping needed for Windows paths.
		text += fmt.Sprintf("[mcp_servers.%s]\ncommand = '%s'\nargs = [\"mcp\"]\n", ServerName, exe)
	}
	bak, err := backup(path)
	if err != nil {
		return "", err
	}
	if err := writeAtomic(path, []byte(text)); err != nil {
		return "", err
	}
	return installed(bak, path), nil
}

// claudeCLI uses `claude mcp add` so Claude Code owns its config format.
type claudeCLI struct{}

func (claudeCLI) Status(string) Status {
	st := Status{Name: "Claude Code", Description: "Runs `claude mcp add --scope user aip -- <aip> mcp`.",
		Target: "claude mcp add --scope user"}
	if _, err := exec.LookPath("claude"); err != nil {
		st.Detail = "claude not found on PATH"
		return st
	}
	st.Available = true
	if data, err := os.ReadFile(filepath.Join(home(), ".claude.json")); err == nil {
		var cfg struct {
			MCPServers map[string]struct {
				Command string `json:"command"`
			} `json:"mcpServers"`
		}
		if json.Unmarshal(data, &cfg) == nil {
			var e struct {
				Command string `json:"command"`
			}
			e, st.Installed = cfg.MCPServers[ServerName]
			st.Command = e.Command
		}
	}
	return st
}

func (c claudeCLI) Install(exe string) (string, error) {
	claude, err := exec.LookPath("claude")
	if err != nil {
		return "", fmt.Errorf("claude not found on PATH")
	}
	if st := c.Status(exe); st.Installed {
		if samePath(st.Command, exe) {
			return "already configured (claude mcp, user scope)", nil
		}
		if out, err := platform.Command(context.Background(), claude, "mcp", "remove", "--scope", "user", ServerName).CombinedOutput(); err != nil {
			return "", fmt.Errorf("claude mcp remove: %v: %s", err, strings.TrimSpace(string(out)))
		}
	}
	out, err := platform.Command(context.Background(), claude, "mcp", "add", "--scope", "user", ServerName, "--", exe, "mcp").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("claude mcp add: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}
