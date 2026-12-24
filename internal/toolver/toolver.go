// Package toolver detects installed CLI versions (cached by executable
// fingerprint), looks up the latest published version on request, and
// enforces the minimum version an adapter needs for home isolation.
package toolver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"aip/internal/adapter"
	"aip/internal/platform"
)

type Info struct {
	Installed       bool      `json:"installed"`
	Path            string    `json:"path,omitempty"`
	Version         string    `json:"version,omitempty"`
	Min             string    `json:"min,omitempty"`
	MeetsMin        bool      `json:"meetsMin"`
	Latest          string    `json:"latest,omitempty"`
	UpdateAvailable bool      `json:"updateAvailable,omitempty"`
	Error           string    `json:"error,omitempty"`
	Checked         time.Time `json:"checked,omitzero"`
}

var defaultRe = regexp.MustCompile(`\d+\.\d+(?:\.\d+)?(?:[-+][0-9A-Za-z.-]+)?`)

const (
	versionTTL = 24 * time.Hour
	latestTTL  = 6 * time.Hour
)

type cacheEntry struct {
	Key     string    `json:"key"`
	Version string    `json:"version"`
	Checked time.Time `json:"checked"`
}

type cacheFile struct {
	Installed map[string]cacheEntry `json:"installed"` // by executable path
	Latest    map[string]cacheEntry `json:"latest"`    // by npm package
}

var mu sync.Mutex

func cachePath() string { return filepath.Join(platform.StateRoot(), "versions.json") }

func readCache() cacheFile {
	c := cacheFile{Installed: map[string]cacheEntry{}, Latest: map[string]cacheEntry{}}
	if data, err := os.ReadFile(cachePath()); err == nil {
		_ = json.Unmarshal(data, &c)
	}
	if c.Installed == nil {
		c.Installed = map[string]cacheEntry{}
	}
	if c.Latest == nil {
		c.Latest = map[string]cacheEntry{}
	}
	return c
}

func writeCache(c cacheFile) {
	data, _ := json.MarshalIndent(c, "", "  ")
	if os.MkdirAll(platform.StateRoot(), 0o700) != nil {
		return
	}
	tmp := cachePath() + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, cachePath())
	}
}

func fingerprint(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d|%d", fi.Size(), fi.ModTime().UnixNano())
}

// Detect returns the installed version of a's executable.
func Detect(a *adapter.Adapter) Info {
	return detect(a, false)
}

// Refresh re-reads the version, ignoring the cache.
func Refresh(a *adapter.Adapter) Info {
	return detect(a, true)
}

func detect(a *adapter.Adapter, force bool) Info {
	info := Info{}
	if a.Version != nil {
		info.Min = a.Version.Min
	}
	path, err := exec.LookPath(a.Executable)
	if err != nil {
		info.MeetsMin = info.Min == ""
		return info
	}
	info.Installed, info.Path = true, path
	key := fingerprint(path)

	mu.Lock()
	c := readCache()
	e, ok := c.Installed[path]
	mu.Unlock()
	if !force && ok && e.Key == key && time.Since(e.Checked) < versionTTL {
		info.Version, info.Checked = e.Version, e.Checked
	} else {
		v, err := run(a, path)
		if err != nil {
			info.Error = err.Error()
		}
		info.Version, info.Checked = v, time.Now()
		if v != "" {
			mu.Lock()
			c = readCache()
			c.Installed[path] = cacheEntry{Key: key, Version: v, Checked: info.Checked}
			writeCache(c)
			mu.Unlock()
		}
	}
	info.MeetsMin = info.Min == "" || (info.Version != "" && Compare(info.Version, info.Min) >= 0)
	return info
}

func run(a *adapter.Adapter, path string) (string, error) {
	args := []string{"--version"}
	re := defaultRe
	if a.Version != nil {
		if len(a.Version.Args) > 0 {
			args = a.Version.Args
		}
		if a.Version.Regex != "" {
			re = regexp.MustCompile(a.Version.Regex)
		}
	}
	if err := platform.CheckBatchArgs(path, args); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	platform.HideWindow(cmd)
	out, err := cmd.CombinedOutput()
	m := re.FindStringSubmatch(string(out))
	if m == nil {
		if err == nil {
			err = errors.New("no version in output")
		}
		return "", fmt.Errorf("%s %s: %w", a.Executable, strings.Join(args, " "), err)
	}
	if len(m) > 1 && m[1] != "" {
		return m[1], nil
	}
	return m[0], nil
}

// WithLatest fills Latest/UpdateAvailable from the npm registry (cached).
func WithLatest(ctx context.Context, a *adapter.Adapter, info Info) Info {
	if a.Version == nil || a.Version.NpmPackage == "" {
		return info
	}
	v, err := Latest(ctx, a.Version.NpmPackage)
	if err != nil {
		if info.Error == "" {
			info.Error = "latest: " + err.Error()
		}
		return info
	}
	info.Latest = v
	info.UpdateAvailable = info.Version != "" && Compare(v, info.Version) > 0
	return info
}

// Latest returns the newest published version of an npm package.
func Latest(ctx context.Context, pkg string) (string, error) {
	mu.Lock()
	e, ok := readCache().Latest[pkg]
	mu.Unlock()
	if ok && time.Since(e.Checked) < latestTTL {
		return e.Version, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	u := "https://registry.npmjs.org/" + strings.Replace(url.PathEscape(pkg), "%40", "@", 1) + "/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("npm registry: %s", resp.Status)
	}
	var body struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || body.Version == "" {
		return "", errors.New("npm registry: no version")
	}
	mu.Lock()
	c := readCache()
	c.Latest[pkg] = cacheEntry{Version: body.Version, Checked: time.Now()}
	writeCache(c)
	mu.Unlock()
	return body.Version, nil
}

// CheckIsolation errors when the installed CLI is too old to honour the
// adapter's home relocation, so a profile would silently use the default home.
func CheckIsolation(a *adapter.Adapter) error {
	if a.Version == nil || a.Version.Min == "" {
		return nil
	}
	info := Detect(a)
	if !info.Installed {
		return fmt.Errorf("%s is not installed; aip needs %s >= %s to keep profiles isolated", a.Executable, a.Executable, a.Version.Min)
	}
	if info.Version == "" {
		return fmt.Errorf("cannot read the %s version (%s); aip needs >= %s to keep profiles isolated", a.Executable, info.Error, a.Version.Min)
	}
	if !info.MeetsMin {
		return fmt.Errorf("%s %s is too old: profiles need >= %s (older versions ignore the profile home and would use your normal account); update %s first",
			a.Executable, info.Version, a.Version.Min, a.Executable)
	}
	return nil
}

// Compare compares dotted numeric versions; pre-release suffixes sort before the release.
func Compare(a, b string) int {
	pa, sa := parse(a)
	pb, sb := parse(b)
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	switch {
	case sa == sb:
		return 0
	case sa == "":
		return 1
	case sb == "":
		return -1
	case sa < sb:
		return -1
	default:
		return 1
	}
}

func parse(v string) ([]int, string) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	core, suffix, _ := strings.Cut(v, "-")
	core, _, _ = strings.Cut(core, "+")
	var out []int
	for _, p := range strings.Split(core, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			break
		}
		out = append(out, n)
	}
	return out, suffix
}
