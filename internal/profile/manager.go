package profile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"aip/internal/account"
	"aip/internal/adapter"
	"aip/internal/initcfg"
	"aip/internal/platform"
)

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func ValidateName(name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("invalid profile name %q: use 1-32 lowercase letters, digits, '-' or '_'", name)
	}
	if name == "default" {
		return errors.New(`"default" is reserved for the tool's normal home`)
	}
	return nil
}

// Default is the tool's normal home, always available and never modified.
func Default(a *adapter.Adapter) Profile {
	return Profile{Tool: a.Name, Name: "default", Home: a.DefaultHome, IsDefault: true}
}

// Manager operates on profiles using the current adapter registry.
type Manager struct{ Adapters *adapter.Registry }

func (m *Manager) Find(tool, name string) (*adapter.Adapter, Profile, error) {
	a, err := m.Adapters.Get(tool)
	if err != nil {
		return nil, Profile{}, err
	}
	if name == "default" {
		return a, Default(a), nil
	}
	profiles, err := readStore()
	if err != nil {
		return nil, Profile{}, err
	}
	for _, p := range profiles {
		if p.Tool == tool && p.Name == name {
			return a, p, nil
		}
	}
	return nil, Profile{}, fmt.Errorf("profile %s/%s not found", tool, name)
}

type View struct {
	Tool        string       `json:"tool"`
	Name        string       `json:"name"`
	Home        string       `json:"home"`
	Note        string       `json:"note,omitempty"`
	IsDefault   bool         `json:"isDefault"`
	Exists      bool         `json:"exists"`
	MaxParallel int          `json:"maxParallel"`
	CanExec     bool         `json:"canExec"`
	Account     account.Info `json:"account"`
}

func (m *Manager) view(a *adapter.Adapter, p Profile) View {
	v := View{Tool: p.Tool, Name: p.Name, Home: p.Home, Note: p.Note, IsDefault: p.IsDefault,
		MaxParallel: p.Parallel(), CanExec: a.Exec != nil}
	if _, err := os.Stat(p.Home); err == nil {
		v.Exists = true
		v.Account = account.Read(a, p.Home)
	}
	return v
}

// List returns each tool's default profile followed by registered ones.
func (m *Manager) List(tool string) ([]View, error) {
	if tool != "" && !m.Adapters.Has(tool) {
		_, err := m.Adapters.Get(tool)
		return nil, err
	}
	stored, err := readStore()
	if err != nil {
		return nil, err
	}
	var out []View
	for _, a := range m.Adapters.All() {
		if tool != "" && a.Name != tool {
			continue
		}
		out = append(out, m.view(a, Default(a)))
		for _, p := range stored {
			if p.Tool == a.Name {
				out = append(out, m.view(a, p))
			}
		}
	}
	return out, nil
}

func (m *Manager) Stored() ([]Profile, error) { return readStore() }

type AddOptions struct {
	Note        string `json:"note"`
	MaxParallel int    `json:"maxParallel"`
}

// Add creates an isolated home, applies initConfig and links shared assets.
func (m *Manager) Add(tool, name string, opt AddOptions) (*adapter.Adapter, Profile, error) {
	if err := ValidateName(name); err != nil {
		return nil, Profile{}, err
	}
	a, err := m.Adapters.Get(tool)
	if err != nil {
		return nil, Profile{}, err
	}
	p := Profile{Tool: tool, Name: name, Home: filepath.Join(platform.ProfilesRoot(), tool, name),
		Created: time.Now().Format(time.RFC3339), Note: opt.Note, MaxParallel: opt.MaxParallel}

	err = updateStore(func(ps []Profile) ([]Profile, error) {
		for _, x := range ps {
			if x.Tool == tool && x.Name == name {
				return nil, fmt.Errorf("profile %s/%s already exists", tool, name)
			}
		}
		if err := os.MkdirAll(p.Home, 0o700); err != nil {
			return nil, err
		}
		if err := initcfg.Apply(a, p.Home); err != nil {
			return nil, err
		}
		for _, asset := range a.SharedAssets {
			if _, err := platform.Link(filepath.Join(p.Home, asset), filepath.Join(a.DefaultHome, asset)); err != nil {
				return nil, fmt.Errorf("link %s: %w", asset, err)
			}
		}
		return append(ps, p), nil
	})
	return a, p, err
}

type UpdateOptions struct {
	Note        *string `json:"note"`
	MaxParallel *int    `json:"maxParallel"`
}

func (m *Manager) Update(tool, name string, opt UpdateOptions) error {
	if opt.MaxParallel != nil && (*opt.MaxParallel < 0 || *opt.MaxParallel > 16) {
		return errors.New("maxParallel must be between 0 (use default) and 16")
	}
	return updateStore(func(ps []Profile) ([]Profile, error) {
		for i := range ps {
			if ps[i].Tool == tool && ps[i].Name == name {
				if opt.Note != nil {
					ps[i].Note = *opt.Note
				}
				if opt.MaxParallel != nil {
					ps[i].MaxParallel = *opt.MaxParallel
				}
				return ps, nil
			}
		}
		return nil, fmt.Errorf("profile %s/%s not found", tool, name)
	})
}

// Remove unregisters a profile; purge also deletes its home folder.
func (m *Manager) Remove(tool, name string, purge bool) (string, error) {
	if name == "default" {
		return "", errors.New("the default profile cannot be removed; aip never modifies the tool's normal home")
	}
	_, p, err := m.Find(tool, name)
	if err != nil {
		return "", err
	}
	if purge && !platform.IsUnder(p.Home, platform.ProfilesRoot()) {
		return "", fmt.Errorf("refusing to delete %s: it is outside %s", p.Home, platform.ProfilesRoot())
	}
	err = updateStore(func(ps []Profile) ([]Profile, error) {
		out := ps[:0]
		for _, x := range ps {
			if !(x.Tool == tool && x.Name == name) {
				out = append(out, x)
			}
		}
		return out, nil
	})
	if err != nil || !purge {
		return p.Home, err
	}
	if _, err := os.Stat(p.Home); err == nil {
		return p.Home, platform.RemoveTree(p.Home)
	}
	return p.Home, nil
}
