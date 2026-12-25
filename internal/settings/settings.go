// Package settings stores user preferences in <root>/settings.json.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"aip/internal/platform"
)

type Settings struct {
	DefaultTimeoutSec int    `json:"defaultTimeoutSec,omitempty"`
	// TaskRetentionDays deletes finished tasks older than this (0 = keep all).
	TaskRetentionDays int    `json:"taskRetentionDays,omitempty"`
	DefaultSandbox    string `json:"defaultSandbox,omitempty"`
	ServeAddr         string `json:"serveAddr,omitempty"`
	// MCPPresets are MCP server definitions (Claude/Cursor mcpServers format)
	// that tasks may enable by name. Only the user edits them (UI/CLI), so an
	// orchestrator cannot make a task start arbitrary programs.
	MCPPresets map[string]map[string]any `json:"mcpPresets,omitempty"`
	Notify     Notify                    `json:"notify,omitzero"`
}

// Notify configures notifications for task results and cooldown resets.
type Notify struct {
	Toast   bool     `json:"toast,omitempty"`   // Windows notification
	Webhook string   `json:"webhook,omitempty"` // POST JSON to this URL
	On      []string `json:"on,omitempty"`      // events; empty = DefaultEvents
	// UsageThreshold (percent, 0 = off) sends usage_high once per usage window
	// when a profile reaches it. Information only: nothing switches accounts.
	UsageThreshold int `json:"usageThreshold,omitempty"`
}

const (
	EventSucceeded     = "succeeded"
	EventFailed        = "failed"
	EventCooldownReset = "cooldown_reset"
	EventUsageHigh     = "usage_high"
)

var (
	AllEvents     = []string{EventSucceeded, EventFailed, EventCooldownReset, EventUsageHigh}
	DefaultEvents = []string{EventFailed, EventCooldownReset, EventUsageHigh}
	PresetNameRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
)

// Wants reports whether notifications are enabled for event.
func (n Notify) Wants(event string) bool {
	if !n.Toast && n.Webhook == "" {
		return false
	}
	on := n.On
	if len(on) == 0 {
		on = DefaultEvents
	}
	return slices.Contains(on, event)
}

const DefaultServeAddr = "127.0.0.1:7878"

func path() string { return filepath.Join(platform.Root(), "settings.json") }

func Load() (Settings, error) {
	var s Settings
	data, err := os.ReadFile(path())
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("settings.json: %w", err)
	}
	return s, nil
}

func (s Settings) validate() error {
	if s.DefaultTimeoutSec < 0 || s.DefaultTimeoutSec > 24*3600 {
		return errors.New("defaultTimeoutSec must be between 0 and 86400")
	}
	if s.TaskRetentionDays < 0 || s.TaskRetentionDays > 3650 {
		return errors.New("taskRetentionDays must be between 0 (keep all) and 3650")
	}
	if s.Notify.UsageThreshold < 0 || s.Notify.UsageThreshold > 100 {
		return errors.New("notify.usageThreshold must be a percentage between 0 (off) and 100")
	}
	if s.DefaultSandbox != "" && s.DefaultSandbox != "read-only" && s.DefaultSandbox != "workspace-write" {
		return errors.New("defaultSandbox must be read-only or workspace-write")
	}
	if s.ServeAddr != "" {
		host, port, err := net.SplitHostPort(s.ServeAddr)
		ip := net.ParseIP(host)
		if err != nil || port == "" || (host != "localhost" && (ip == nil || !ip.IsLoopback())) {
			return errors.New("serveAddr must be a loopback host:port, e.g. 127.0.0.1:7878")
		}
	}
	for name, p := range s.MCPPresets {
		if !PresetNameRe.MatchString(name) {
			return fmt.Errorf("invalid MCP preset name %q", name)
		}
		_, cmd := p["command"].(string)
		_, u := p["url"].(string)
		if !cmd && !u {
			return fmt.Errorf("MCP preset %q needs a \"command\" or a \"url\"", name)
		}
	}
	if w := s.Notify.Webhook; w != "" {
		u, err := url.Parse(w)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("notify.webhook must be an http(s) URL")
		}
	}
	for _, e := range s.Notify.On {
		if !slices.Contains(AllEvents, e) {
			return fmt.Errorf("unknown notify event %q (allowed: %v)", e, AllEvents)
		}
	}
	return nil
}

func Save(s Settings) error {
	if err := s.validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(platform.Root(), 0o700); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(s, "", "  ")
	tmp := path() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path())
}

func (s Settings) Addr() string {
	if s.ServeAddr != "" {
		return s.ServeAddr
	}
	return DefaultServeAddr
}
