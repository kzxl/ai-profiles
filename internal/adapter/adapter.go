// Package adapter describes how each AI CLI is isolated and driven. Adapters
// are pure data (JSON): built-ins are embedded, user adapters in
// <root>/adapters/*.json override or extend them. Adding a CLI needs no code.
package adapter

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"aip/internal/platform"
)

//go:embed builtin/*.json
var builtinFS embed.FS

type InitConfig struct {
	File            string         `json:"file"`
	Format          string         `json:"format"` // registered initcfg format, e.g. toml | json
	Set             map[string]any `json:"set"`
	CopyFromDefault []string       `json:"copyFromDefault"`
}

type AccountSpec struct {
	Kind      string `json:"kind"` // registered account reader, e.g. codex-auth-json | json-path | none
	File      string `json:"file"`
	EmailPath string `json:"emailPath"`
	PlanPath  string `json:"planPath"`
}

// ExecArgs builds one command line. Placeholders: {cwd}, {output}, {sandbox},
// {model}, {session}. The prompt is written to stdin.
type ExecArgs struct {
	Args        []string `json:"args"`
	SandboxArgs []string `json:"sandboxArgs"`
	ModelArgs   []string `json:"modelArgs"`
	PromptArgs  []string `json:"promptArgs"`
}

// ExecSpec describes how to run non-interactive tasks.
type ExecSpec struct {
	ExecArgs
	// Resume continues an earlier task's session; needs SessionEvent.
	Resume         *ExecArgs `json:"resume,omitempty"`
	Sandboxes      []string  `json:"sandboxes"`
	DefaultSandbox string    `json:"defaultSandbox"`
	// SessionEvent finds the session id in the JSON event stream (stdout).
	SessionEvent *EventField `json:"sessionEvent,omitempty"`
	// ErrorEvents finds the failure reason in the JSON event stream.
	ErrorEvents *ErrorEvents `json:"errorEvents,omitempty"`
}

type EventField struct {
	TypeField string `json:"typeField"`
	Type      string `json:"type"`
	Path      string `json:"path"`
}

type ErrorEvents struct {
	TypeField    string   `json:"typeField"`    // e.g. "type"
	Types        []string `json:"types"`        // event types that carry an error
	MessagePaths []string `json:"messagePaths"` // dotted paths tried in order
}

type Adapter struct {
	Name           string            `json:"name"`
	Executable     string            `json:"executable"`
	HomeEnvVar     string            `json:"homeEnvVar"`
	DefaultHome    string            `json:"defaultHome"`
	ExtraEnv       map[string]string `json:"extraEnv"`
	LoginArgs      []string          `json:"loginArgs"`
	DeviceAuthArgs []string          `json:"deviceAuthArgs"`
	InitConfig     []InitConfig      `json:"initConfig"`
	SharedAssets   []string          `json:"sharedAssets"`
	NeverShare     []string          `json:"neverShare"`
	AccountInfo    AccountSpec       `json:"accountInfo"`
	Exec           *ExecSpec         `json:"exec,omitempty"`
	Source         string            `json:"source"`
}

// Env returns the variables that point the CLI at home.
func (a *Adapter) Env(home string) map[string]string {
	env := map[string]string{a.HomeEnvVar: home}
	for k, v := range a.ExtraEnv {
		env[k] = v
	}
	return env
}

func Parse(data []byte, source string) (*Adapter, error) {
	var a Adapter
	if err := json.Unmarshal(data, &a); err != nil {
		return nil, fmt.Errorf("adapter %s: %w", source, err)
	}
	for _, kv := range [][2]string{{"name", a.Name}, {"executable", a.Executable}, {"homeEnvVar", a.HomeEnvVar}, {"defaultHome", a.DefaultHome}} {
		if strings.TrimSpace(kv[1]) == "" {
			return nil, fmt.Errorf("adapter %s: missing required key %q", source, kv[0])
		}
	}
	a.DefaultHome = platform.ExpandPath(a.DefaultHome)
	if a.AccountInfo.Kind == "" {
		a.AccountInfo.Kind = "none"
	}
	if a.Exec != nil && a.Exec.DefaultSandbox == "" && len(a.Exec.Sandboxes) > 0 {
		a.Exec.DefaultSandbox = a.Exec.Sandboxes[0]
	}
	a.Source = source
	return &a, nil
}

// Registry is a snapshot of all known adapters.
type Registry struct{ byName map[string]*Adapter }

// Load reads built-in adapters, then user adapters (which win on name clash).
func Load() (*Registry, error) {
	r := &Registry{byName: map[string]*Adapter{}}
	entries, _ := builtinFS.ReadDir("builtin")
	for _, e := range entries {
		data, _ := builtinFS.ReadFile("builtin/" + e.Name())
		a, err := Parse(data, "builtin:"+e.Name())
		if err != nil {
			return nil, err
		}
		r.byName[a.Name] = a
	}
	files, _ := filepath.Glob(filepath.Join(platform.AdaptersRoot(), "*.json"))
	for _, f := range files {
		if strings.HasPrefix(filepath.Base(f), "_") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		a, err := Parse(data, f)
		if err != nil {
			return nil, err
		}
		r.byName[a.Name] = a
	}
	return r, nil
}

func (r *Registry) Get(name string) (*Adapter, error) {
	if a, ok := r.byName[name]; ok {
		return a, nil
	}
	return nil, fmt.Errorf("unknown tool %q (available: %s)", name, strings.Join(r.Names(), ", "))
}

func (r *Registry) Has(name string) bool { _, ok := r.byName[name]; return ok }

func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.byName))
	for n := range r.byName {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func (r *Registry) All() []*Adapter {
	var out []*Adapter
	for _, n := range r.Names() {
		out = append(out, r.byName[n])
	}
	return out
}
