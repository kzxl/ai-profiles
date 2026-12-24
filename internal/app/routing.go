package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"aip/internal/adapter"
	"aip/internal/profile"
	"aip/internal/state"
	"aip/internal/task"
	"aip/internal/toolver"
	"aip/internal/usage"
)

type ToolInfo struct {
	*adapter.Adapter
	Installed   bool         `json:"installed"`
	VersionInfo toolver.Info `json:"versionInfo"`
}

// Tools lists adapters with their installed version; latest also asks the npm
// registry for the newest release (network, cached).
func (s *Service) Tools(ctx context.Context, latest bool) ([]ToolInfo, error) {
	reg, err := adapter.Load()
	if err != nil {
		return nil, err
	}
	all := reg.All()
	out := make([]ToolInfo, len(all))
	var wg sync.WaitGroup
	for i, a := range all {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v := toolver.Detect(a)
			if latest {
				v = toolver.WithLatest(ctx, a, v)
			}
			out[i] = ToolInfo{Adapter: a, Installed: v.Installed, VersionInfo: v}
		}()
	}
	wg.Wait()
	return out, nil
}

// RefreshToolVersion re-reads one tool's version, ignoring the cache.
func (s *Service) RefreshToolVersion(tool string) (toolver.Info, error) {
	reg, err := adapter.Load()
	if err != nil {
		return toolver.Info{}, err
	}
	a, err := reg.Get(tool)
	if err != nil {
		return toolver.Info{}, err
	}
	return toolver.Refresh(a), nil
}

// LastError summarizes the most recent failed task of a profile.
type LastError struct {
	TaskID  string    `json:"taskId"`
	Kind    string    `json:"kind"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

// ProfileStatus is a profile plus what an orchestrator needs to route work:
// load, recent failures, cooldown and plan usage. It is information only;
// aip never chooses or switches accounts by itself.
type ProfileStatus struct {
	profile.View
	Running       int             `json:"running"`
	Queued        int             `json:"queued"`
	FreeSlots     int             `json:"freeSlots"`
	Succeeded24h  int             `json:"succeeded24h"`
	Failed24h     int             `json:"failed24h"`
	LastError     *LastError      `json:"lastError,omitempty"`
	Cooldown      *state.Cooldown `json:"cooldown,omitempty"`
	RetryAfterSec int             `json:"retryAfterSec,omitempty"`
	Usage         *usage.Usage    `json:"usage,omitempty"`
	Available     bool            `json:"available"`
	Unavailable   string          `json:"unavailableReason,omitempty"`
}

// ProfileStatuses returns enriched profiles for routing decisions and dashboards.
func (s *Service) ProfileStatuses(tool string) ([]ProfileStatus, error) {
	m, err := s.manager()
	if err != nil {
		return nil, err
	}
	views, err := m.List(tool)
	if err != nil {
		return nil, err
	}
	stats, err := s.Stats()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]ProfileStatus, 0, len(views))
	for _, v := range views {
		ps := ProfileStatus{View: v}
		if st := stats.Profiles[v.Tool+"/"+v.Name]; st != nil {
			ps.Running, ps.Queued, ps.Succeeded24h, ps.Failed24h = st.Running, st.Queued, st.Succeeded, st.Failed
			if e := st.LastError; e != nil {
				le := &LastError{TaskID: e.ID, Kind: e.ErrorKind, Message: e.Error, At: e.Created}
				if e.Finished != nil {
					le.At = *e.Finished
				}
				ps.LastError = le
			}
		}
		ps.FreeSlots = max(v.MaxParallel-ps.Running, 0)
		saved := state.Load(v.Tool + "-" + v.Name)
		if saved.Cooldown != nil {
			ps.Cooldown, ps.RetryAfterSec = saved.Cooldown, saved.Cooldown.RetryAfter(now)
		}
		ps.Usage = saved.Usage
		if v.Exists {
			if a, err := m.Adapters.Get(v.Tool); err == nil {
				if u, err := usage.Read(a, v.Home); err == nil && u != nil {
					ps.Usage = u
				}
			}
		}
		switch {
		case !v.CanExec:
			ps.Unavailable = "no headless support"
		case !v.Exists:
			ps.Unavailable = "home missing"
		case !v.Account.LoggedIn && v.Account.Error == "":
			ps.Unavailable = "not logged in"
		case ps.Cooldown != nil:
			ps.Unavailable = "cooldown: " + ps.Cooldown.Kind
		case ps.Usage != nil && ps.Usage.Limited:
			ps.Unavailable = "usage limit reported"
			if ps.Usage.Reason != "" {
				ps.Unavailable += ": " + ps.Usage.Reason
			}
		}
		ps.Available = ps.Unavailable == ""
		out = append(out, ps)
	}
	return out, nil
}

// ClearCooldown forgets a profile's cooldown (the user knows the limit reset).
func (s *Service) ClearCooldown(tool, name string) error {
	_, p, err := s.find(tool, name)
	if err != nil {
		return err
	}
	return state.ClearCooldown(p.Key())
}

// Suggestion is a candidate profile for a task with the requested tags.
type Suggestion struct {
	Tool          string   `json:"tool"`
	Profile       string   `json:"profile"`
	Tags          []string `json:"tags"`
	Note          string   `json:"note,omitempty"`
	Account       string   `json:"account,omitempty"`
	DefaultModel  string   `json:"defaultModel,omitempty"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
	Available     bool     `json:"available"`
	Reason        string   `json:"reason,omitempty"`
	FreeSlots     int      `json:"freeSlots"`
	Queued        int      `json:"queued"`
	RetryAfterSec int      `json:"retryAfterSec,omitempty"`
}

// SuggestProfiles lists profiles carrying all tags, available ones first, then
// by free slots. Usage levels are deliberately not used for ranking.
func (s *Service) SuggestProfiles(tool string, tags []string) ([]Suggestion, error) {
	want, err := profile.NormalizeTags(tags)
	if err != nil {
		return nil, err
	}
	all, err := s.ProfileStatuses(tool)
	if err != nil {
		return nil, err
	}
	out := []Suggestion{}
	for _, p := range all {
		if !p.CanExec {
			continue
		}
		if !hasAll(p.Tags, want) {
			continue
		}
		out = append(out, Suggestion{Tool: p.Tool, Profile: p.Name, Tags: p.Tags, Note: p.Note, Account: p.Account.Account,
			DefaultModel: p.DefaultModel, DefaultEffort: p.DefaultEffort, Available: p.Available, Reason: p.Unavailable,
			FreeSlots: p.FreeSlots, Queued: p.Queued, RetryAfterSec: p.RetryAfterSec})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Available != b.Available {
			return a.Available
		}
		if (a.FreeSlots > 0) != (b.FreeSlots > 0) {
			return a.FreeSlots > 0
		}
		if a.Queued != b.Queued {
			return a.Queued < b.Queued
		}
		return a.Tool+"/"+a.Profile < b.Tool+"/"+b.Profile
	})
	return out, nil
}

func hasAll(have, want []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}

// Models are suggestions for a tool: adapter list, the CLI's own model cache,
// profile defaults and models used by recent tasks.
type Models struct {
	Tool    string   `json:"tool"`
	Models  []string `json:"models"`
	Efforts []string `json:"efforts"`
}

func (s *Service) Models(tool string) (Models, error) {
	m, err := s.manager()
	if err != nil {
		return Models{}, err
	}
	a, err := m.Adapters.Get(tool)
	if err != nil {
		return Models{}, err
	}
	out := Models{Tool: tool, Models: []string{}, Efforts: []string{}}
	add := func(list *[]string, v string) {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(*list, v) {
			*list = append(*list, v)
		}
	}
	if a.Exec != nil {
		for _, v := range a.Exec.Models {
			add(&out.Models, v)
		}
		for _, v := range a.Exec.Efforts {
			add(&out.Efforts, v)
		}
	}
	views, err := m.List(tool)
	if err != nil {
		return out, err
	}
	cacheEfforts := []string{}
	for _, v := range views {
		add(&out.Models, v.DefaultModel)
		if v.Exists && a.ModelsCache != nil {
			ids, efforts := readModelsCache(v.Home, a.ModelsCache)
			for _, id := range ids {
				add(&out.Models, id)
			}
			for _, e := range efforts {
				add(&cacheEfforts, e)
			}
		}
	}
	if tasks, err := task.List(task.Filter{Tool: tool, Limit: 200}); err == nil {
		for _, t := range tasks {
			add(&out.Models, t.Model)
		}
	}
	if len(out.Efforts) == 0 && a.Exec != nil && len(a.Exec.EffortArgs) > 0 {
		out.Efforts = cacheEfforts
	}
	return out, nil
}

func readModelsCache(home string, spec *adapter.ModelsCache) (ids, efforts []string) {
	data, err := os.ReadFile(filepath.Join(home, spec.File))
	if err != nil {
		return nil, nil
	}
	var root any
	if json.Unmarshal(data, &root) != nil {
		return nil, nil
	}
	node := root
	if spec.Path != "" {
		for _, part := range strings.Split(spec.Path, ".") {
			obj, ok := node.(map[string]any)
			if !ok {
				return nil, nil
			}
			node = obj[part]
		}
	}
	addEfforts := func(item map[string]any) {
		list, _ := item[spec.EffortsField].([]any)
		for _, e := range list {
			switch v := e.(type) {
			case string:
				if !slices.Contains(efforts, v) {
					efforts = append(efforts, v)
				}
			case map[string]any:
				if s, _ := v[spec.EffortKey].(string); s != "" && !slices.Contains(efforts, s) {
					efforts = append(efforts, s)
				}
			}
		}
	}
	switch n := node.(type) {
	case []any:
		for _, it := range n {
			item, ok := it.(map[string]any)
			if !ok {
				continue
			}
			if spec.HideField != "" {
				if hv, _ := item[spec.HideField].(string); hv == spec.HideValue {
					continue
				}
			}
			if id, _ := item[spec.IDField].(string); id != "" && profile.ModelRe.MatchString(id) {
				ids = append(ids, id)
				if spec.EffortsField != "" {
					addEfforts(item)
				}
			}
		}
	case map[string]any:
		for id, it := range n {
			if !profile.ModelRe.MatchString(id) {
				continue
			}
			if item, ok := it.(map[string]any); ok && spec.HideField != "" {
				if hv, _ := item[spec.HideField].(string); hv == spec.HideValue {
					continue
				}
			}
			ids = append(ids, id)
		}
		sort.Strings(ids)
	}
	return ids, efforts
}
