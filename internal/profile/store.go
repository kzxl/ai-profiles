// Package profile manages profiles: the registry file, creating isolated
// homes, removal and health checks.
package profile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"aip/internal/platform"
)

const DefaultMaxParallel = 2

// Profile is one isolated account home. A stored entry named "default" only
// carries metadata (tags, defaults) for the tool's normal home; its Home is empty.
type Profile struct {
	Tool        string   `json:"tool"`
	Name        string   `json:"name"`
	Home        string   `json:"home,omitempty"`
	Created     string   `json:"created,omitempty"`
	Note        string   `json:"note,omitempty"`
	MaxParallel int      `json:"maxParallel,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	// DefaultModel/DefaultEffort apply when a task does not choose one.
	DefaultModel  string `json:"defaultModel,omitempty"`
	DefaultEffort string `json:"defaultEffort,omitempty"`
	// Env holds plain settings the tool needs (e.g. GOOGLE_CLOUD_PROJECT); never secrets.
	Env map[string]string `json:"env,omitempty"`
	// Imported homes existed before aip registered them; aip never deletes them.
	Imported  bool `json:"imported,omitempty"`
	IsDefault bool `json:"-"`
}

// Parallel is how many headless tasks may run at once on this profile.
func (p Profile) Parallel() int {
	if p.MaxParallel > 0 {
		return p.MaxParallel
	}
	return DefaultMaxParallel
}

// Key identifies the profile in lock and file names.
func (p Profile) Key() string { return p.Tool + "-" + p.Name }

type storeFile struct {
	Version  int       `json:"version"`
	Profiles []Profile `json:"profiles"`
}

func storePath() string { return filepath.Join(platform.Root(), "profiles.json") }

func readStore() ([]Profile, error) {
	data, err := os.ReadFile(storePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var sf storeFile
	if err := json.Unmarshal(data, &sf); err != nil {
		return nil, fmt.Errorf("profiles.json: %w", err)
	}
	return sf.Profiles, nil
}

func writeStore(profiles []Profile) error {
	sort.Slice(profiles, func(i, j int) bool {
		if profiles[i].Tool != profiles[j].Tool {
			return profiles[i].Tool < profiles[j].Tool
		}
		return profiles[i].Name < profiles[j].Name
	})
	if profiles == nil {
		profiles = []Profile{}
	}
	data, err := json.MarshalIndent(storeFile{Version: 1, Profiles: profiles}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(platform.Root(), 0o700); err != nil {
		return err
	}
	tmp := storePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, storePath())
}

// updateStore applies fn under a cross-process lock.
func updateStore(fn func([]Profile) ([]Profile, error)) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lock, err := platform.Lock(ctx, "profiles")
	if err != nil {
		return fmt.Errorf("lock profiles.json: %w", err)
	}
	defer lock.Release()
	profiles, err := readStore()
	if err != nil {
		return err
	}
	if profiles, err = fn(profiles); err != nil {
		return err
	}
	return writeStore(profiles)
}
