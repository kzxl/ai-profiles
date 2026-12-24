package profile

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"aip/internal/adapter"
	"aip/internal/initcfg"
	"aip/internal/platform"
)

type Check struct {
	Status string `json:"status"` // OK | WARN | FAIL | INFO
	Check  string `json:"check"`
	Detail string `json:"detail"`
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

func checkConfig(a *adapter.Adapter, p Profile) []Check {
	if missing := initcfg.Missing(a, p.Home); len(missing) > 0 {
		return []Check{{"FAIL", id(p) + " config", "missing or wrong: " + strings.Join(missing, ", ")}}
	}
	if len(a.InitConfig) > 0 {
		return []Check{{"OK", id(p) + " config", "required settings present"}}
	}
	return nil
}

func checkSharedAssets(a *adapter.Adapter, p Profile) []Check {
	var out []Check
	for _, asset := range a.SharedAssets {
		name := id(p) + " shared " + asset
		switch st := platform.LinkState(filepath.Join(p.Home, asset)); st {
		case "broken":
			out = append(out, Check{"WARN", name, "broken link"})
		case "absent":
			if _, err := os.Stat(filepath.Join(a.DefaultHome, asset)); err == nil {
				out = append(out, Check{"WARN", name, "not linked"})
			}
		case "plain":
			out = append(out, Check{"INFO", name, "local copy or hardlink"})
		default:
			out = append(out, Check{"OK", name, st})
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
				out = append(out, Check{"FAIL", id(p) + " never-share", filepath.Base(m) + " is a " + st + " to shared data"})
			}
		}
	}
	return out
}

// Doctor runs global checks (executables, isolation) plus registered checkers.
func (m *Manager) Doctor() ([]Check, error) {
	stored, err := readStore()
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
			out = append(out, Check{"OK", a.Name + " executable", exe})
		} else if len(profiles) > 0 {
			out = append(out, Check{"FAIL", a.Name + " executable", a.Executable + " not on PATH"})
		} else {
			out = append(out, Check{"INFO", a.Name + " executable", "not installed (no profiles)"})
		}
		homes[strings.ToLower(filepath.Clean(a.DefaultHome))] = a.Name + "/default"

		for _, p := range profiles {
			if _, err := os.Stat(p.Home); err != nil {
				out = append(out, Check{"FAIL", id(p) + " home", "missing: " + p.Home})
				continue
			}
			key := strings.ToLower(filepath.Clean(p.Home))
			if other, dup := homes[key]; dup {
				out = append(out, Check{"FAIL", id(p) + " isolation", "same home as " + other})
			} else {
				homes[key] = id(p)
				out = append(out, Check{"OK", id(p) + " isolation", p.Home})
			}
			for _, c := range list {
				out = append(out, c(a, p)...)
			}
		}
	}
	for _, p := range stored {
		if !m.Adapters.Has(p.Tool) {
			out = append(out, Check{"WARN", id(p), "no adapter for this tool"})
		}
	}
	return out, nil
}
