// Package state keeps per-profile runtime facts that outlive a process:
// the cooldown after a limit/auth failure and the last usage snapshot seen in
// a task's events. Files: <root>/state/<tool>-<name>.json.
package state

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"aip/internal/platform"
	"aip/internal/usage"
)

// Cooldown records that the tool itself reported a limit or login problem.
// aip only reports it; it never moves work to another account.
type Cooldown struct {
	Kind    string     `json:"kind"`            // rate_limited | out_of_credits | auth
	Until   *time.Time `json:"until,omitempty"` // nil: until the next success or a manual clear
	Message string     `json:"message,omitempty"`
	TaskID  string     `json:"taskId,omitempty"`
	Set     time.Time  `json:"set"`
}

// Active reports whether the cooldown still applies at now.
func (c *Cooldown) Active(now time.Time) bool {
	return c != nil && (c.Until == nil || c.Until.After(now))
}

// RetryAfter is the remaining wait in whole seconds (0 if unknown or over).
func (c *Cooldown) RetryAfter(now time.Time) int {
	if c == nil || c.Until == nil || !c.Until.After(now) {
		return 0
	}
	return int(c.Until.Sub(now).Seconds() + 0.999)
}

type Profile struct {
	Cooldown *Cooldown    `json:"cooldown,omitempty"`
	Usage    *usage.Usage `json:"usage,omitempty"`
}

func path(key string) string { return filepath.Join(platform.StateRoot(), key+".json") }

// Load returns the saved state; expired cooldowns are dropped.
func Load(key string) Profile {
	var p Profile
	data, err := os.ReadFile(path(key))
	if err != nil {
		return p
	}
	_ = json.Unmarshal(data, &p)
	if p.Cooldown != nil && !p.Cooldown.Active(time.Now()) {
		p.Cooldown = nil
	}
	return p
}

// Update changes the state under a cross-process lock.
func Update(key string, fn func(*Profile)) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lock, err := platform.Lock(ctx, "state-"+key)
	if err != nil {
		return err
	}
	defer lock.Release()
	var p Profile
	if data, err := os.ReadFile(path(key)); err == nil {
		_ = json.Unmarshal(data, &p)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	fn(&p)
	if err := os.MkdirAll(platform.StateRoot(), 0o700); err != nil {
		return err
	}
	if p.Cooldown == nil && p.Usage == nil {
		err := os.Remove(path(key))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	data, _ := json.MarshalIndent(p, "", "  ")
	tmp := path(key) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path(key))
}

// ClearCooldown removes a cooldown (user action, or after a success).
func ClearCooldown(key string) error {
	return Update(key, func(p *Profile) { p.Cooldown = nil })
}
