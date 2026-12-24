// Package account reads which account a profile is logged into, from local
// files only. Readers are registered by kind; adapters pick one via
// accountInfo.kind. Readers must never return tokens.
package account

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"aip/internal/adapter"
)

type Info struct {
	LoggedIn bool   `json:"loggedIn"`
	Account  string `json:"account,omitempty"`
	Plan     string `json:"plan,omitempty"`
	Mode     string `json:"mode,omitempty"`
	Error    string `json:"error,omitempty"`
}

// Reader inspects a profile home and reports the logged-in account.
type Reader func(home string, spec adapter.AccountSpec) Info

var (
	mu      sync.RWMutex
	readers = map[string]Reader{}
)

// Register adds a reader kind. Call from init().
func Register(kind string, r Reader) {
	mu.Lock()
	defer mu.Unlock()
	readers[kind] = r
}

func Kinds() []string {
	mu.RLock()
	defer mu.RUnlock()
	var out []string
	for k := range readers {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func Read(a *adapter.Adapter, home string) Info {
	mu.RLock()
	r, ok := readers[a.AccountInfo.Kind]
	mu.RUnlock()
	if !ok {
		return Info{Error: fmt.Sprintf("unknown accountInfo.kind %q (known: %s)", a.AccountInfo.Kind, strings.Join(Kinds(), ", "))}
	}
	return r(home, a.AccountInfo)
}

func init() {
	Register("none", func(string, adapter.AccountSpec) Info { return Info{} })
	Register("json-path", readJSONPath)
}

func readJSONFile(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	return m, json.Unmarshal(data, &m)
}

func lookup(m map[string]any, path string) string {
	if path == "" {
		return ""
	}
	var node any = m
	for _, part := range strings.Split(path, ".") {
		obj, ok := node.(map[string]any)
		if !ok {
			return ""
		}
		node = obj[part]
	}
	s, _ := node.(string)
	return s
}

func readJSONPath(home string, spec adapter.AccountSpec) Info {
	m, err := readJSONFile(filepath.Join(home, spec.File))
	if errors.Is(err, os.ErrNotExist) {
		return Info{}
	}
	if err != nil {
		return Info{Error: "unreadable " + spec.File}
	}
	email := lookup(m, spec.EmailPath)
	return Info{LoggedIn: email != "", Account: email, Plan: lookup(m, spec.PlanPath)}
}
