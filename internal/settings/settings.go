// Package settings stores user preferences in <root>/settings.json.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"aip/internal/platform"
)

type Settings struct {
	DefaultTimeoutSec int    `json:"defaultTimeoutSec,omitempty"`
	DefaultSandbox    string `json:"defaultSandbox,omitempty"`
	ServeAddr         string `json:"serveAddr,omitempty"`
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

func Save(s Settings) error {
	if s.DefaultTimeoutSec < 0 || s.DefaultTimeoutSec > 24*3600 {
		return errors.New("defaultTimeoutSec must be between 0 and 86400")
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
