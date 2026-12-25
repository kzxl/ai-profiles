package profile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"aip/internal/account"
	"aip/internal/adapter"
	"aip/internal/platform"
	"aip/internal/toolver"
)

// Found is an existing home of a CLI that is not registered with aip yet.
type Found struct {
	Tool    string       `json:"tool"`
	Home    string       `json:"home"`
	Name    string       `json:"name"` // suggested profile name
	Sources []string     `json:"sources"`
	Markers []string     `json:"markers"` // marker paths that exist (nothing is read)
	Account account.Info `json:"account"`
	score   float64
	byMark  bool // found only through markers, not tied to the tool by a variable
}

type DiscoverOptions struct {
	// Paths are extra folders to search (the folder and two levels below).
	Paths []string `json:"paths"`
}

const (
	maxScriptSize  = 256 << 10
	maxScriptFiles = 3000
	maxFolderDirs  = 5000
)

var skipDirs = map[string]bool{"node_modules": true, ".git": true, "$recycle.bin": true, "windows": true}

func pathKey(p string) string { return strings.ToLower(filepath.Clean(p)) }

// Discover lists homes that already exist on this machine (folders named like
// a profile, homes named in environment variables or shell scripts, unregistered
// folders in aip's profile root, and any extra folders given) and are not yet
// registered. It only checks that files exist and reads the same account
// details `aip list` shows; it never reads credentials or changes anything.
func (m *Manager) Discover(opt DiscoverOptions) ([]Found, error) {
	stored, err := readStore()
	if err != nil {
		return nil, err
	}
	taken := map[string]bool{pathKey(platform.Root()): true, pathKey(platform.ProfilesRoot()): true}
	used := map[string]bool{}
	for _, a := range m.Adapters.All() {
		taken[pathKey(a.DefaultHome)] = true
	}
	for _, p := range stored {
		used[p.Tool+"/"+p.Name] = true
		if p.Home != "" {
			taken[pathKey(p.Home)] = true
		}
	}

	found := map[string]*Found{} // tool|home
	var order []string
	add := func(a *adapter.Adapter, dir, source string, needMarkers bool) {
		dir = expandScriptPath(strings.TrimSpace(dir))
		if dir == "" || !filepath.IsAbs(dir) {
			return
		}
		dir = filepath.Clean(dir)
		if taken[pathKey(dir)] {
			return
		}
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return
		}
		marks, score := markers(a, dir)
		if needMarkers && !enoughMarkers(a, dir, marks) {
			return
		}
		key := a.Name + "|" + pathKey(dir)
		if f := found[key]; f != nil {
			if !slices.Contains(f.Sources, source) {
				f.Sources = append(f.Sources, source)
			}
			f.byMark = f.byMark && needMarkers
			return
		}
		found[key] = &Found{Tool: a.Name, Home: dir, Sources: []string{source}, Markers: marks, score: score, byMark: needMarkers}
		order = append(order, key)
	}

	adapters := m.Adapters.All()
	for _, a := range adapters {
		if a.Discover != nil {
			for _, g := range a.Discover.Globs {
				matches, _ := filepath.Glob(platform.ExpandPath(g))
				for _, d := range matches {
					add(a, d, "folder name "+g, true)
				}
			}
		}
		if a.HomeEnvVar != "" {
			if v := os.Getenv(a.HomeEnvVar); v != "" {
				add(a, v, "environment "+a.HomeEnvVar, false)
			}
		}
		entries, _ := os.ReadDir(filepath.Join(platform.ProfilesRoot(), a.Name))
		for _, e := range entries {
			if e.IsDir() {
				add(a, filepath.Join(platform.ProfilesRoot(), a.Name, e.Name()), "aip profile folder (not registered)", false)
			}
		}
	}
	for _, s := range scriptHomes(adapters) {
		add(s.adapter, s.value, "script "+s.file, false)
	}
	for _, root := range opt.Paths {
		root = filepath.Clean(platform.ExpandPath(strings.TrimSpace(root)))
		if root == "" || !filepath.IsAbs(root) {
			continue
		}
		for _, d := range walkDirs(root, 2, taken) {
			for _, a := range adapters {
				if a.Discover != nil && len(a.Discover.Markers) > 0 {
					add(a, d, "folder "+root, true)
				}
			}
		}
	}

	// A folder matched by markers alone belongs to the tool whose markers fit best.
	best := map[string]float64{}
	for _, k := range order {
		if f := found[k]; f.byMark && f.score > best[pathKey(f.Home)] {
			best[pathKey(f.Home)] = f.score
		}
	}
	var out []Found
	for _, k := range order {
		f := found[k]
		if f.byMark && f.score < best[pathKey(f.Home)] {
			continue
		}
		a, _ := m.Adapters.Get(f.Tool)
		f.Account = account.Read(a, f.Home)
		f.Name = suggestName(f.Tool, f.Home, used)
		used[f.Tool+"/"+f.Name] = true
		out = append(out, *f)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Tool < out[j].Tool })
	return out, nil
}

func markers(a *adapter.Adapter, dir string) ([]string, float64) {
	if a.Discover == nil || len(a.Discover.Markers) == 0 {
		return []string{}, 0
	}
	out := []string{}
	for _, mk := range a.Discover.Markers {
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(mk))); err == nil {
			out = append(out, mk)
		}
	}
	return out, float64(len(out)) / float64(len(a.Discover.Markers))
}

func enoughMarkers(a *adapter.Adapter, dir string, have []string) bool {
	d := a.Discover
	if d == nil || len(d.Markers) == 0 || len(have) < max(d.MinMarkers, 1) {
		return false
	}
	exists := func(rel string) bool {
		_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel)))
		return err == nil
	}
	if len(d.Require) > 0 && !slices.ContainsFunc(d.Require, exists) {
		return false
	}
	return !slices.ContainsFunc(d.Exclude, exists)
}

// walkDirs lists root and its subfolders down to depth, without entering
// known homes (their subfolders are parts of that home, not other homes). The
// user folder is the exception: it is also the home of Gemini and OpenCode.
func walkDirs(root string, depth int, known map[string]bool) []string {
	userHome, _ := os.UserHomeDir()
	out := []string{}
	var walk func(dir string, d int)
	walk = func(dir string, d int) {
		if len(out) >= maxFolderDirs {
			return
		}
		out = append(out, dir)
		if d == 0 || (known[pathKey(dir)] && pathKey(dir) != pathKey(userHome)) {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.IsDir() && !skipDirs[strings.ToLower(e.Name())] {
				walk(filepath.Join(dir, e.Name()), d-1)
			}
		}
	}
	walk(root, depth)
	return out
}

type scriptHome struct {
	adapter *adapter.Adapter
	value   string
	file    string
}

// scriptHomes finds assignments such as `set CLAUDE_CONFIG_DIR=...`,
// `$env:CODEX_HOME = "..."` or `export GROK_HOME=...` in the user's shell
// profiles and in .cmd/.bat/.ps1 launchers on PATH inside the user folder.
func scriptHomes(adapters []*adapter.Adapter) []scriptHome {
	type re struct {
		a *adapter.Adapter
		r *regexp.Regexp
	}
	var res []re
	for _, a := range adapters {
		if a.HomeEnvVar != "" {
			res = append(res, re{a, regexp.MustCompile(`(?im)(?:^|[^A-Za-z0-9_])` + regexp.QuoteMeta(a.HomeEnvVar) + `\s*=\s*["']?([^"'\r\n;&|]+)`)})
		}
	}
	if len(res) == 0 {
		return nil
	}
	var out []scriptHome
	for _, f := range scriptFiles() {
		st, err := os.Stat(f)
		if err != nil || st.IsDir() || st.Size() > maxScriptSize {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, x := range res {
			for _, m := range x.r.FindAllSubmatch(data, -1) {
				out = append(out, scriptHome{x.a, string(m[1]), f})
			}
		}
	}
	return out
}

func scriptFiles() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	files := []string{
		filepath.Join(home, ".bashrc"), filepath.Join(home, ".bash_profile"), filepath.Join(home, ".profile"), filepath.Join(home, ".zshrc"),
	}
	for _, docs := range []string{filepath.Join(home, "Documents"), filepath.Join(home, "OneDrive", "Documents")} {
		for _, shell := range []string{"PowerShell", "WindowsPowerShell"} {
			for _, name := range []string{"Microsoft.PowerShell_profile.ps1", "profile.ps1", "Microsoft.VSCode_profile.ps1"} {
				files = append(files, filepath.Join(docs, shell, name))
			}
		}
	}
	dirs := []string{filepath.Join(home, "bin"), filepath.Join(home, ".local", "bin")}
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if d != "" && platform.IsUnder(d, home) && !platform.IsUnder(d, platform.BinRoot()) {
			dirs = append(dirs, d)
		}
	}
	seen := map[string]bool{}
	for _, d := range dirs {
		if seen[pathKey(d)] {
			continue
		}
		seen[pathKey(d)] = true
		for _, ext := range []string{"*.cmd", "*.bat", "*.ps1", "*.sh"} {
			m, _ := filepath.Glob(filepath.Join(d, ext))
			files = append(files, m...)
			if len(files) > maxScriptFiles {
				return files[:maxScriptFiles]
			}
		}
	}
	return files
}

var (
	winVarRe = regexp.MustCompile(`%([A-Za-z_][A-Za-z0-9_]*)%`)
	psVarRe  = regexp.MustCompile(`\$\{?env:([A-Za-z_][A-Za-z0-9_]*)\}?`)
	homeRe   = regexp.MustCompile(`\$\{?HOME\}?`)
	msysRe   = regexp.MustCompile(`^/([a-zA-Z])/`)
)

// expandScriptPath resolves the variable forms used in shell scripts; values
// that still contain an unresolved variable are dropped.
func expandScriptPath(v string) string {
	v = strings.TrimSpace(strings.Trim(strings.TrimSpace(v), `"'`))
	home, _ := os.UserHomeDir()
	v = winVarRe.ReplaceAllStringFunc(v, func(s string) string { return os.Getenv(s[1 : len(s)-1]) })
	v = psVarRe.ReplaceAllStringFunc(v, func(s string) string { return os.Getenv(psVarRe.FindStringSubmatch(s)[1]) })
	v = homeRe.ReplaceAllString(v, strings.ReplaceAll(home, `\`, `/`))
	if m := msysRe.FindStringSubmatch(v); m != nil {
		v = strings.ToUpper(m[1]) + ":/" + v[len(m[0]):]
	}
	if strings.ContainsAny(v, "%$") || !(filepath.IsAbs(v) || v == "~" || strings.HasPrefix(v, "~/") || strings.HasPrefix(v, `~\`)) {
		return ""
	}
	return platform.ExpandPath(v)
}

var nameCleanRe = regexp.MustCompile(`[^a-z0-9_-]+`)

func suggestName(tool, dir string, used map[string]bool) string {
	base := strings.TrimLeft(strings.ToLower(filepath.Base(dir)), ".")
	for _, p := range []string{tool + "-", tool + "_", tool + ".", tool} {
		if strings.HasPrefix(base, p) {
			base = base[len(p):]
			break
		}
	}
	base = strings.Trim(nameCleanRe.ReplaceAllString(base, "-"), "-_")
	if len(base) > 28 {
		base = strings.Trim(base[:28], "-_")
	}
	if base == "" || ValidateName(base) != nil {
		base = "imported"
	}
	name := base
	for i := 2; used[tool+"/"+name]; i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	return name
}

// Import registers an existing folder as a profile without changing it: no
// required settings are written and no shared assets are linked (Doctor offers
// both). The returned checks are the profile's non-OK Doctor results.
func (m *Manager) Import(tool, name, home string, opt AddOptions) (*adapter.Adapter, Profile, []Check, error) {
	a, p, err := m.prepare(tool, name, opt)
	if err != nil {
		return nil, Profile{}, nil, err
	}
	home = filepath.Clean(platform.ExpandPath(strings.TrimSpace(home)))
	if !filepath.IsAbs(home) {
		return nil, Profile{}, nil, fmt.Errorf("home %q must be an absolute path", home)
	}
	if st, err := os.Stat(home); err != nil || !st.IsDir() {
		return nil, Profile{}, nil, fmt.Errorf("home %s is not an existing folder", home)
	}
	for _, x := range m.Adapters.All() {
		if pathKey(x.DefaultHome) == pathKey(home) {
			return nil, Profile{}, nil, fmt.Errorf("%s is the normal home of %s; it is already available as %s/default", home, x.Label(), x.Name)
		}
	}
	if pathKey(home) == pathKey(platform.Root()) || pathKey(home) == pathKey(platform.ProfilesRoot()) {
		return nil, Profile{}, nil, errors.New("cannot import aip's own data folder")
	}
	p.Home, p.Imported = home, true
	err = updateStore(func(ps []Profile) ([]Profile, error) {
		for _, x := range ps {
			if x.Tool == tool && x.Name == name {
				return nil, fmt.Errorf("profile %s/%s already exists", tool, name)
			}
			if x.Home != "" && pathKey(x.Home) == pathKey(home) {
				return nil, fmt.Errorf("%s is already the home of %s/%s", home, x.Tool, x.Name)
			}
		}
		return append(ps, p), nil
	})
	if err != nil {
		return nil, Profile{}, nil, err
	}
	checkMu.RLock()
	list := append([]ProfileChecker(nil), checkers...)
	checkMu.RUnlock()
	var warn []Check
	for _, c := range list {
		for _, x := range c(a, p) {
			if x.Status != "OK" {
				warn = append(warn, x)
			}
		}
	}
	return a, p, warn, nil
}

// prepare validates a new profile's name and options.
func (m *Manager) prepare(tool, name string, opt AddOptions) (*adapter.Adapter, Profile, error) {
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
	return a, Profile{Tool: tool, Name: name, Created: time.Now().Format(time.RFC3339), Note: opt.Note,
		MaxParallel: opt.MaxParallel, Tags: tags, DefaultModel: opt.DefaultModel, DefaultEffort: opt.DefaultEffort}, nil
}
