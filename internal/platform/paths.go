// Package platform holds OS-level helpers: data paths, cross-process locks,
// links and process utilities. It has no knowledge of tools or profiles.
package platform

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Root is the data directory (profiles.json, profile homes, tasks, locks).
func Root() string {
	if v := os.Getenv("AIP_HOME"); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".ai-profiles")
}

func ProfilesRoot() string { return filepath.Join(Root(), "profiles") }
func TasksRoot() string    { return filepath.Join(Root(), "tasks") }
func LocksRoot() string    { return filepath.Join(Root(), "locks") }
func BinRoot() string      { return filepath.Join(Root(), "bin") }
func AdaptersRoot() string { return filepath.Join(Root(), "adapters") }
func StateRoot() string    { return filepath.Join(Root(), "state") }

var winEnvRe = regexp.MustCompile(`%([A-Za-z0-9_]+)%`)

// ExpandPath expands ~, %VAR% and $VAR and returns an absolute, cleaned path.
func ExpandPath(p string) string {
	p = winEnvRe.ReplaceAllStringFunc(p, func(m string) string {
		if v, ok := os.LookupEnv(m[1 : len(m)-1]); ok {
			return v
		}
		return m
	})
	p = os.ExpandEnv(p)
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, _ := os.UserHomeDir()
		p = filepath.Join(home, p[min(2, len(p)):])
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return filepath.Clean(p)
}

// IsUnder reports whether path is strictly inside parent.
func IsUnder(path, parent string) bool {
	rel, err := filepath.Rel(parent, path)
	if err != nil || rel == "." {
		return false
	}
	return !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}
