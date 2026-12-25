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
	"regexp"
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
// {model}, {effort}, {session}, {promptFile}, {instructionsFile},
// {instructions}, {mcpConfigFile}. The prompt is also written to stdin.
type ExecArgs struct {
	Args        []string `json:"args"`
	SandboxArgs []string `json:"sandboxArgs"`
	// SandboxModeArgs maps a sandbox mode to tool-specific flags; it wins over SandboxArgs.
	SandboxModeArgs map[string][]string `json:"sandboxModeArgs,omitempty"`
	ModelArgs       []string            `json:"modelArgs"`
	EffortArgs      []string            `json:"effortArgs,omitempty"`
	// InstructionsArgs add per-task instructions to the system prompt; without
	// them the instructions are prepended to the prompt.
	InstructionsArgs []string `json:"instructionsArgs,omitempty"`
	// MCPConfigArgs load extra MCP servers from a generated JSON file
	// ({"mcpServers": {...}}); tasks can only use servers from the user's presets.
	MCPConfigArgs []string `json:"mcpConfigArgs,omitempty"`
	PromptArgs    []string `json:"promptArgs"`
}

// ExecSpec describes how to run non-interactive tasks.
type ExecSpec struct {
	ExecArgs
	// Resume continues an earlier task's session; needs SessionEvent.
	Resume         *ExecArgs `json:"resume,omitempty"`
	Sandboxes      []string  `json:"sandboxes"`
	DefaultSandbox string    `json:"defaultSandbox"`
	// Efforts lists accepted reasoning-effort values (empty = any, if EffortArgs is set).
	Efforts []string `json:"efforts,omitempty"`
	// Models are suggestions only; any model name the CLI accepts may be used.
	Models []string `json:"models,omitempty"`
	// EventFormat names the event stream dialect so UIs can render it: codex | claude | opencode | gemini.
	EventFormat string `json:"eventFormat,omitempty"`
	// SessionEvent finds the session id in the JSON event stream (stdout).
	SessionEvent *EventField `json:"sessionEvent,omitempty"`
	// ErrorEvents finds the failure reason in the JSON event stream.
	ErrorEvents *ErrorEvents `json:"errorEvents,omitempty"`
	// LastMessage extracts the final answer when the CLI cannot write it to {output}.
	LastMessage *MessageSpec `json:"lastMessage,omitempty"`
	// UsageEvent carries rate-limit/usage info inside the event stream.
	UsageEvent *UsageEvent `json:"usageEvent,omitempty"`
	// ErrorKinds classify failures (checked before the built-in patterns).
	ErrorKinds []ErrorKind `json:"errorKinds,omitempty"`
	// Tokens reads token counts and cost from the event stream for statistics.
	Tokens *TokenSpec `json:"tokens,omitempty"`
}

// TokenSpec picks token counts (dotted paths) from matching events; Sum adds
// up every match, otherwise the last match wins.
type TokenSpec struct {
	TypeField string   `json:"typeField"`
	Types     []string `json:"types"`
	Input     string   `json:"input,omitempty"`
	Cached    string   `json:"cached,omitempty"`
	Output    string   `json:"output,omitempty"`
	Cost      string   `json:"cost,omitempty"` // USD
	Sum       bool     `json:"sum,omitempty"`
}

// EventField selects a value from events whose TypeField equals Type (any event if Type is empty).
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

// MessageSpec picks the answer text from events: the last match, or all matches joined.
type MessageSpec struct {
	TypeField string            `json:"typeField"`
	Types     []string          `json:"types"`
	Path      string            `json:"path"`
	Join      bool              `json:"join,omitempty"`
	Where     map[string]string `json:"where,omitempty"` // extra field == value filters
	// Fallback is tried when this spec finds nothing.
	Fallback *MessageSpec `json:"fallback,omitempty"`
}

type UsageEvent struct {
	TypeField string `json:"typeField"`
	Type      string `json:"type"`
	Path      string `json:"path"`
	Kind      string `json:"kind"` // registered usage parser
}

type ErrorKind struct {
	Kind    string `json:"kind"`    // rate_limited | out_of_credits | auth | ...
	Pattern string `json:"pattern"` // regular expression matched against the error text
}

// VersionSpec tells how to read the installed CLI version.
type VersionSpec struct {
	Args  []string `json:"args,omitempty"`  // default ["--version"]
	Regex string   `json:"regex,omitempty"` // first capture group or whole match; default semver
	// Min is the oldest version whose home relocation works; older CLIs would
	// silently use the default home, so profiles are refused.
	Min        string `json:"min,omitempty"`
	NpmPackage string `json:"npmPackage,omitempty"` // for the opt-in latest-version lookup
	// UpdateArgs run the CLI's own updater; without them an npm-installed CLI
	// is updated with `npm install -g <npmPackage>@latest`.
	UpdateArgs []string `json:"updateArgs,omitempty"`
}

// ModelsCache reads model suggestions from the CLI's own cache file in the profile home.
type ModelsCache struct {
	File string `json:"file"`
	Path string `json:"path"` // dotted path to an array of objects, or an object keyed by model id
	// IDField names the id field of array items; empty means the object keys are the ids.
	IDField      string `json:"idField,omitempty"`
	HideField    string `json:"hideField,omitempty"`
	HideValue    string `json:"hideValue,omitempty"`
	EffortsField string `json:"effortsField,omitempty"` // array of strings or of objects with EffortKey
	EffortKey    string `json:"effortKey,omitempty"`
}

// DiscoverSpec finds homes of this CLI that already exist on the machine
// (created by hand or by another tool) so they can be registered as profiles.
type DiscoverSpec struct {
	// Globs are candidate homes, e.g. "~/.claude-*".
	Globs []string `json:"globs,omitempty"`
	// Markers are paths relative to a home; a folder counts as a home when at
	// least MinMarkers (default 1) of them exist. Only existence is checked.
	Markers    []string `json:"markers"`
	MinMarkers int      `json:"minMarkers,omitempty"`
	// Require: at least one of these must exist too (usually the login file).
	Require []string `json:"require,omitempty"`
	// Exclude: a folder with any of these belongs to another CLI.
	Exclude []string `json:"exclude,omitempty"`
}

// UsageSpec reads plan usage for a profile from local files.
type UsageSpec struct {
	Kind string `json:"kind"` // registered usage reader, e.g. codex-rollout
}

type Adapter struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
	Executable  string `json:"executable"`
	// HomeEnvVar is set to the profile home; ExtraEnv values may use {home}.
	HomeEnvVar     string            `json:"homeEnvVar,omitempty"`
	DefaultHome    string            `json:"defaultHome"`
	ExtraEnv       map[string]string `json:"extraEnv"`
	LoginArgs      []string          `json:"loginArgs"`
	DeviceAuthArgs []string          `json:"deviceAuthArgs"`
	// LoginInteractive means the login command needs a real console (menus), so it opens a window.
	LoginInteractive bool `json:"loginInteractive,omitempty"`
	// NativeDefault runs the default profile without env overrides, for CLIs
	// whose normal locations do not fit one home (DefaultHome is then only
	// where its account is read from).
	NativeDefault bool          `json:"nativeDefault,omitempty"`
	InitConfig    []InitConfig  `json:"initConfig"`
	SharedAssets  []string      `json:"sharedAssets"`
	NeverShare    []string      `json:"neverShare"`
	AccountInfo   AccountSpec   `json:"accountInfo"`
	Usage         *UsageSpec    `json:"usage,omitempty"`
	Version       *VersionSpec  `json:"version,omitempty"`
	ModelsCache   *ModelsCache  `json:"modelsCache,omitempty"`
	Discover      *DiscoverSpec `json:"discover,omitempty"`
	Exec          *ExecSpec     `json:"exec,omitempty"`
	Source        string        `json:"source"`
}

// ProfileEnv is Env for a profile; with NativeDefault the default profile
// gets no overrides and the CLI uses its own locations.
func (a *Adapter) ProfileEnv(home string, isDefault bool) map[string]string {
	if isDefault && a.NativeDefault {
		return map[string]string{}
	}
	return a.Env(home)
}

// Env returns the variables that point the CLI at home.
func (a *Adapter) Env(home string) map[string]string {
	env := map[string]string{}
	if a.HomeEnvVar != "" {
		env[a.HomeEnvVar] = home
	}
	for k, v := range a.ExtraEnv {
		env[k] = filepath.FromSlash(strings.ReplaceAll(v, "{home}", filepath.ToSlash(home)))
	}
	return env
}

// Label is the human-readable tool name.
func (a *Adapter) Label() string {
	if a.DisplayName != "" {
		return a.DisplayName
	}
	return a.Name
}

func Parse(data []byte, source string) (*Adapter, error) {
	var a Adapter
	if err := json.Unmarshal(data, &a); err != nil {
		return nil, fmt.Errorf("adapter %s: %w", source, err)
	}
	for _, kv := range [][2]string{{"name", a.Name}, {"executable", a.Executable}, {"defaultHome", a.DefaultHome}} {
		if strings.TrimSpace(kv[1]) == "" {
			return nil, fmt.Errorf("adapter %s: missing required key %q", source, kv[0])
		}
	}
	if a.HomeEnvVar == "" && !a.usesHome() {
		return nil, fmt.Errorf("adapter %s: set homeEnvVar or an extraEnv value containing {home}", source)
	}
	a.DefaultHome = platform.ExpandPath(a.DefaultHome)
	if a.AccountInfo.Kind == "" {
		a.AccountInfo.Kind = "none"
	}
	if a.Exec != nil {
		if a.Exec.DefaultSandbox == "" && len(a.Exec.Sandboxes) > 0 {
			a.Exec.DefaultSandbox = a.Exec.Sandboxes[0]
		}
		for _, s := range a.Exec.Sandboxes {
			if s == "danger-full-access" {
				return nil, fmt.Errorf("adapter %s: sandbox %q is not allowed for headless tasks", source, s)
			}
		}
		for _, k := range a.Exec.ErrorKinds {
			if _, err := regexp.Compile(k.Pattern); err != nil {
				return nil, fmt.Errorf("adapter %s: errorKinds %s: %w", source, k.Kind, err)
			}
		}
	}
	if a.Version != nil && a.Version.Regex != "" {
		if _, err := regexp.Compile(a.Version.Regex); err != nil {
			return nil, fmt.Errorf("adapter %s: version.regex: %w", source, err)
		}
	}
	a.Source = source
	return &a, nil
}

func (a *Adapter) usesHome() bool {
	for _, v := range a.ExtraEnv {
		if strings.Contains(v, "{home}") {
			return true
		}
	}
	return false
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
