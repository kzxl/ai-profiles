package profile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"aip/internal/account"
	"aip/internal/adapter"
	"aip/internal/initcfg"
	"aip/internal/platform"
	"aip/internal/toolver"
)

var (
	nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	tagRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,23}$`)
	// ModelRe bounds model names and effort levels; they end up on a command line.
	ModelRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,127}$`)
)

const maxTags = 12

func ValidateName(name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("invalid profile name %q: use 1-32 lowercase letters, digits, '-' or '_'", name)
	}
	if name == "default" {
		return errors.New(`"default" is reserved for the tool's normal home`)
	}
	return nil
}

// NormalizeTags lowercases, dedupes and validates tags.
func NormalizeTags(tags []string) ([]string, error) {
	out := []string{}
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" || slices.Contains(out, t) {
			continue
		}
		if !tagRe.MatchString(t) {
			return nil, fmt.Errorf("invalid tag %q: use up to 24 lowercase letters, digits, '.', '-' or '_'", t)
		}
		out = append(out, t)
	}
	if len(out) > maxTags {
		return nil, fmt.Errorf("at most %d tags", maxTags)
	}
	return out, nil
}

func validateModel(field, v string) error {
	if v != "" && !ModelRe.MatchString(v) {
		return fmt.Errorf("invalid %s %q", field, v)
	}
	return nil
}

// Default is the tool's normal home, always available and never modified.
func Default(a *adapter.Adapter) Profile {
	return Profile{Tool: a.Name, Name: "default", Home: a.DefaultHome, IsDefault: true}
}

// withMeta copies the stored metadata of the default profile onto p.
func withMeta(p Profile, stored []Profile) Profile {
	for _, s := range stored {
		if s.Tool == p.Tool && s.Name == "default" {
			p.Note, p.MaxParallel, p.Tags = s.Note, s.MaxParallel, s.Tags
			p.DefaultModel, p.DefaultEffort = s.DefaultModel, s.DefaultEffort
		}
	}
	return p
}

// Manager operates on profiles using the current adapter registry.
type Manager struct{ Adapters *adapter.Registry }

func (m *Manager) Find(tool, name string) (*adapter.Adapter, Profile, error) {
	a, err := m.Adapters.Get(tool)
	if err != nil {
		return nil, Profile{}, err
	}
	profiles, err := readStore()
	if err != nil {
		return nil, Profile{}, err
	}
	if name == "default" {
		return a, withMeta(Default(a), profiles), nil
	}
	for _, p := range profiles {
		if p.Tool == tool && p.Name == name {
			return a, p, nil
		}
	}
	return nil, Profile{}, fmt.Errorf("profile %s/%s not found", tool, name)
}

// CheckIsolation errors when a non-default profile cannot be isolated with
// the installed CLI version.
func CheckIsolation(a *adapter.Adapter, p Profile) error {
	if p.IsDefault {
		return nil
	}
	return toolver.CheckIsolation(a)
}

type View struct {
	Tool          string       `json:"tool"`
	Name          string       `json:"name"`
	Home          string       `json:"home"`
	Note          string       `json:"note,omitempty"`
	IsDefault     bool         `json:"isDefault"`
	Exists        bool         `json:"exists"`
	MaxParallel   int          `json:"maxParallel"`
	CanExec       bool         `json:"canExec"`
	Tags          []string     `json:"tags"`
	DefaultModel  string       `json:"defaultModel,omitempty"`
	DefaultEffort string       `json:"defaultEffort,omitempty"`
	Account       account.Info `json:"account"`
}

func (m *Manager) view(a *adapter.Adapter, p Profile) View {
	v := View{Tool: p.Tool, Name: p.Name, Home: p.Home, Note: p.Note, IsDefault: p.IsDefault,
		MaxParallel: p.Parallel(), CanExec: a.Exec != nil, Tags: p.Tags,
		DefaultModel: p.DefaultModel, DefaultEffort: p.DefaultEffort}
	if v.Tags == nil {
		v.Tags = []string{}
	}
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
		out = append(out, m.view(a, withMeta(Default(a), stored)))
		for _, p := range stored {
			if p.Tool == a.Name && p.Name != "default" {
				out = append(out, m.view(a, p))
			}
		}
	}
	return out, nil
}

// Stored returns registered profiles (not the defaults' metadata entries).
func (m *Manager) Stored() ([]Profile, error) {
	all, err := readStore()
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, p := range all {
		if p.Name != "default" {
			out = append(out, p)
		}
	}
	return out, nil
}

type AddOptions struct {
	Note          string   `json:"note"`
	MaxParallel   int      `json:"maxParallel"`
	Tags          []string `json:"tags"`
	DefaultModel  string   `json:"defaultModel"`
	DefaultEffort string   `json:"defaultEffort"`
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
	if err := toolver.CheckIsolation(a); err != nil {
		return nil, Profile{}, err
	}
	tags, err := NormalizeTags(opt.Tags)
	if err != nil {
		return nil, Profile{}, err
	}
	if err := errors.Join(validateModel("model", opt.DefaultModel), validateModel("effort", opt.DefaultEffort)); err != nil {
		return nil, Profile{}, err
	}
	p := Profile{Tool: tool, Name: name, Home: filepath.Join(platform.ProfilesRoot(), tool, name),
		Created: time.Now().Format(time.RFC3339), Note: opt.Note, MaxParallel: opt.MaxParallel,
		Tags: tags, DefaultModel: opt.DefaultModel, DefaultEffort: opt.DefaultEffort}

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
	Note          *string   `json:"note"`
	MaxParallel   *int      `json:"maxParallel"`
	Tags          *[]string `json:"tags"`
	DefaultModel  *string   `json:"defaultModel"`
	DefaultEffort *string   `json:"defaultEffort"`
}

// Update edits profile metadata. For "default" it stores a metadata-only entry;
// the tool's normal home is never touched.
func (m *Manager) Update(tool, name string, opt UpdateOptions) error {
	if opt.MaxParallel != nil && (*opt.MaxParallel < 0 || *opt.MaxParallel > 16) {
		return errors.New("maxParallel must be between 0 (use default) and 16")
	}
	var tags []string
	if opt.Tags != nil {
		var err error
		if tags, err = NormalizeTags(*opt.Tags); err != nil {
			return err
		}
	}
	for field, v := range map[string]*string{"model": opt.DefaultModel, "effort": opt.DefaultEffort} {
		if v != nil {
			if err := validateModel(field, strings.TrimSpace(*v)); err != nil {
				return err
			}
		}
	}
	if name == "default" && !m.Adapters.Has(tool) {
		_, err := m.Adapters.Get(tool)
		return err
	}
	return updateStore(func(ps []Profile) ([]Profile, error) {
		i := slices.IndexFunc(ps, func(p Profile) bool { return p.Tool == tool && p.Name == name })
		if i < 0 {
			if name != "default" {
				return nil, fmt.Errorf("profile %s/%s not found", tool, name)
			}
			ps = append(ps, Profile{Tool: tool, Name: "default"})
			i = len(ps) - 1
		}
		p := &ps[i]
		if opt.Note != nil {
			p.Note = *opt.Note
		}
		if opt.MaxParallel != nil {
			p.MaxParallel = *opt.MaxParallel
		}
		if opt.Tags != nil {
			p.Tags = tags
		}
		if opt.DefaultModel != nil {
			p.DefaultModel = strings.TrimSpace(*opt.DefaultModel)
		}
		if opt.DefaultEffort != nil {
			p.DefaultEffort = strings.TrimSpace(*opt.DefaultEffort)
		}
		return ps, nil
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
