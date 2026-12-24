package profile

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"aip/internal/adapter"
	"aip/internal/initcfg"
	"aip/internal/platform"
	"aip/internal/toolver"
)

type Check struct {
	Status string `json:"status"` // OK | WARN | FAIL | INFO
	Check  string `json:"check"`
	Detail string `json:"detail"`
	Fix    *Fix   `json:"fix,omitempty"`
}

// Fix is an automatic repair a check can offer.
type Fix struct {
	Kind  string `json:"kind"` // registered fixer, e.g. relink | initconfig
	Tool  string `json:"tool"`
	Name  string `json:"name"`
	Asset string `json:"asset,omitempty"`
	Label string `json:"label"`
}

// Fixer repairs one profile.
type Fixer func(a *adapter.Adapter, p Profile, f Fix) error

var fixers = map[string]Fixer{
	"relink": func(a *adapter.Adapter, p Profile, f Fix) error {
		path := filepath.Join(p.Home, f.Asset)
		if st := platform.LinkState(path); st == "broken" {
			if err := os.Remove(path); err != nil {
				return err
			}
		}
		_, err := platform.Link(path, filepath.Join(a.DefaultHome, f.Asset))
		return err
	},
	"initconfig": func(a *adapter.Adapter, p Profile, _ Fix) error { return initcfg.Apply(a, p.Home) },
}

// RegisterFixer adds a repair kind. Call from init().
func RegisterFixer(kind string, f Fixer) {
	checkMu.Lock()
	defer checkMu.Unlock()
	fixers[kind] = f
}

// Fix applies a repair offered by Doctor.
func (m *Manager) Fix(f Fix) error {
	a, p, err := m.Find(f.Tool, f.Name)
	if err != nil {
		return err
	}
	if p.IsDefault {
		return errors.New("aip never modifies the tool's normal home")
	}
	checkMu.RLock()
	fixer, ok := fixers[f.Kind]
	checkMu.RUnlock()
	if !ok {
		return fmt.Errorf("unknown fix %q", f.Kind)
	}
	return fixer(a, p, f)
}

// ProfileChecker inspects one registered profile.
type ProfileChecker func(a *adapter.Adapter, p Profile) []Check

var (
	checkMu  sync.RWMutex
	checkers []ProfileChecker
)

// RegisterCheck adds a per-profile health check. Call from init().
func RegisterCheck(c ProfileChecker) {
	checkMu.Lock()
	defer checkMu.Unlock()
	checkers = append(checkers, c)
}

func init() {
	RegisterCheck(checkConfig)
	RegisterCheck(checkSharedAssets)
	RegisterCheck(checkNeverShare)
}

func id(p Profile) string { return p.Tool + "/" + p.Name }

func orUnknown(v string) string {
	if v == "" {
		return "the installed version (unknown)"
	}
	return v
}

func chk(status, check, detail string) Check {
	return Check{Status: status, Check: check, Detail: detail}
}

func checkConfig(a *adapter.Adapter, p Profile) []Check {
	if missing := initcfg.Missing(a, p.Home); len(missing) > 0 {
		return []Check{{Status: "FAIL", Check: id(p) + " config", Detail: "missing or wrong: " + strings.Join(missing, ", "),
			Fix: &Fix{Kind: "initconfig", Tool: p.Tool, Name: p.Name, Label: "Rewrite required settings"}}}
	}
	if len(a.InitConfig) > 0 {
		return []Check{{Status: "OK", Check: id(p) + " config", Detail: "required settings present"}}
	}
	return nil
}

func checkSharedAssets(a *adapter.Adapter, p Profile) []Check {
	var out []Check
	for _, asset := range a.SharedAssets {
		name := id(p) + " shared " + asset
		relink := &Fix{Kind: "relink", Tool: p.Tool, Name: p.Name, Asset: asset, Label: "Link " + asset}
		switch st := platform.LinkState(filepath.Join(p.Home, asset)); st {
		case "broken":
			out = append(out, Check{Status: "WARN", Check: name, Detail: "broken link", Fix: relink})
		case "absent":
			if _, err := os.Stat(filepath.Join(a.DefaultHome, asset)); err == nil {
				out = append(out, Check{Status: "WARN", Check: name, Detail: "not linked", Fix: relink})
			}
		case "plain":
			out = append(out, Check{Status: "INFO", Check: name, Detail: "local copy or hardlink"})
		default:
			out = append(out, Check{Status: "OK", Check: name, Detail: st})
		}
	}
	return out
}

func checkNeverShare(a *adapter.Adapter, p Profile) []Check {
	var out []Check
	for _, pattern := range a.NeverShare {
		matches, _ := filepath.Glob(filepath.Join(p.Home, pattern))
		for _, m := range matches {
			if st := platform.LinkState(m); st == "symlink" || st == "junction" || st == "broken" {
				out = append(out, Check{Status: "FAIL", Check: id(p) + " never-share", Detail: filepath.Base(m) + " is a " + st + " to shared data"})
			}
		}
	}
	return out
}

// Doctor runs global checks (executables, isolation) plus registered checkers.
func (m *Manager) Doctor() ([]Check, error) {
	stored, err := m.Stored()
	if err != nil {
		return nil, err
	}
	checkMu.RLock()
	list := append([]ProfileChecker(nil), checkers...)
	checkMu.RUnlock()

	var out []Check
	homes := map[string]string{}
	for _, a := range m.Adapters.All() {
		var profiles []Profile
		for _, p := range stored {
			if p.Tool == a.Name {
				profiles = append(profiles, p)
			}
		}
		if exe, err := exec.LookPath(a.Executable); err == nil {
			v := toolver.Detect(a)
			detail := exe
			if v.Version != "" {
				detail = v.Version + " · " + exe
			}
			out = append(out, chk("OK", a.Name+" executable", detail))
			if v.Min != "" && !v.MeetsMin {
				status := "WARN"
				if len(profiles) > 0 {
					status = "FAIL"
				}
				out = append(out, chk(status, a.Name+" version", fmt.Sprintf("%s is older than %s, the first version that honours %s; profiles would use the normal home. Update %s.",
					orUnknown(v.Version), v.Min, a.HomeEnvVar, a.Executable)))
			}
		} else if len(profiles) > 0 {
			out = append(out, chk("FAIL", a.Name+" executable", a.Executable+" not on PATH"))
		} else {
			out = append(out, chk("INFO", a.Name+" executable", "not installed (no profiles)"))
		}
		homes[strings.ToLower(filepath.Clean(a.DefaultHome))] = a.Name + "/default"

		for _, p := range profiles {
			if _, err := os.Stat(p.Home); err != nil {
				out = append(out, chk("FAIL", id(p)+" home", "missing: "+p.Home))
				continue
			}
			key := strings.ToLower(filepath.Clean(p.Home))
			if other, dup := homes[key]; dup {
				out = append(out, chk("FAIL", id(p)+" isolation", "same home as "+other))
			} else {
				homes[key] = id(p)
				out = append(out, chk("OK", id(p)+" isolation", p.Home))
			}
			for _, c := range list {
				out = append(out, c(a, p)...)
			}
		}
	}
	for _, p := range stored {
		if !m.Adapters.Has(p.Tool) {
			out = append(out, chk("WARN", id(p), "no adapter for this tool"))
		}
	}
	return out, nil
}
