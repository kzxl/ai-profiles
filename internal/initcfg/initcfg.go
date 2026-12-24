// Package initcfg writes the settings a new profile needs (adapter
// initConfig) and verifies them later. Formats are registered by name.
package initcfg

import (
	"fmt"
	"path/filepath"
	"sort"
	"sync"

	"aip/internal/adapter"
)

// Format applies and verifies one config file format.
type Format interface {
	// Apply writes ic.Set into target, copying ic.CopyFromDefault keys from source.
	Apply(target, source string, ic adapter.InitConfig) error
	// Missing returns the ic.Set keys that are absent or different in target.
	Missing(target string, ic adapter.InitConfig) []string
}

var (
	mu      sync.RWMutex
	formats = map[string]Format{}
)

// Register adds a format. Call from init().
func Register(name string, f Format) {
	mu.Lock()
	defer mu.Unlock()
	formats[name] = f
}

func get(name string) (Format, error) {
	mu.RLock()
	defer mu.RUnlock()
	if f, ok := formats[name]; ok {
		return f, nil
	}
	return nil, fmt.Errorf("unsupported initConfig format %q", name)
}

func Apply(a *adapter.Adapter, home string) error {
	for _, ic := range a.InitConfig {
		f, err := get(ic.Format)
		if err != nil {
			return fmt.Errorf("adapter %s: %w", a.Name, err)
		}
		if err := f.Apply(filepath.Join(home, ic.File), filepath.Join(a.DefaultHome, ic.File), ic); err != nil {
			return fmt.Errorf("adapter %s, %s: %w", a.Name, ic.File, err)
		}
	}
	return nil
}

func Missing(a *adapter.Adapter, home string) []string {
	var out []string
	for _, ic := range a.InitConfig {
		f, err := get(ic.Format)
		if err != nil {
			out = append(out, ic.File+": "+err.Error())
			continue
		}
		for _, k := range f.Missing(filepath.Join(home, ic.File), ic) {
			out = append(out, ic.File+": "+k)
		}
	}
	sort.Strings(out)
	return out
}
