package app

import (
	"errors"
	"maps"
	"slices"
	"time"

	"aip/internal/profile"
	"aip/internal/settings"
)

const BackupFormat = "aip-backup/1"

// secretKeys are MCP preset fields that usually hold API keys or tokens.
var secretKeys = []string{"env", "headers"}

// Backup is aip's own metadata: profile names, tags, notes and defaults, and
// settings. It never contains credentials or profile homes; webhook URLs and
// MCP preset env/headers are left out because they often embed secrets.
type Backup struct {
	Format   string            `json:"format"`
	Version  string            `json:"version"`
	Exported time.Time         `json:"exported"`
	Settings settings.Settings `json:"settings"`
	Profiles []BackupProfile   `json:"profiles"`
	Redacted []string          `json:"redacted,omitempty"`
}

type BackupProfile struct {
	Tool          string   `json:"tool"`
	Name          string   `json:"name"`
	Note          string   `json:"note,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	MaxParallel   int      `json:"maxParallel,omitempty"`
	DefaultModel  string   `json:"defaultModel,omitempty"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
	// Env is validated to hold no secrets (see profile.NormalizeEnv).
	Env map[string]string `json:"env,omitempty"`
}

func (s *Service) ExportBackup() (Backup, error) {
	st, err := settings.Load()
	if err != nil {
		return Backup{}, err
	}
	b := Backup{Format: BackupFormat, Version: Version, Exported: time.Now().UTC(), Profiles: []BackupProfile{}}
	if st.Notify.Webhook != "" {
		st.Notify.Webhook = ""
		b.Redacted = append(b.Redacted, "notify.webhook")
	}
	if len(st.MCPPresets) > 0 {
		presets := map[string]map[string]any{}
		for _, name := range slices.Sorted(maps.Keys(st.MCPPresets)) {
			p := maps.Clone(st.MCPPresets[name])
			for _, k := range secretKeys {
				if _, ok := p[k]; ok {
					delete(p, k)
					b.Redacted = append(b.Redacted, "mcpPresets."+name+"."+k)
				}
			}
			presets[name] = p
		}
		st.MCPPresets = presets
	}
	b.Settings = st
	views, err := s.Profiles("")
	if err != nil {
		return Backup{}, err
	}
	for _, v := range views {
		maxPar := v.MaxParallel
		if maxPar == profile.DefaultMaxParallel {
			maxPar = 0
		}
		if v.IsDefault && v.Note == "" && len(v.Tags) == 0 && maxPar == 0 && v.DefaultModel == "" && v.DefaultEffort == "" && len(v.Env) == 0 {
			continue
		}
		b.Profiles = append(b.Profiles, BackupProfile{Tool: v.Tool, Name: v.Name, Note: v.Note, Tags: v.Tags,
			MaxParallel: maxPar, DefaultModel: v.DefaultModel, DefaultEffort: v.DefaultEffort, Env: v.Env})
	}
	return b, nil
}

type RestoreOptions struct {
	// Create makes missing profiles as new, empty homes (log in afterwards).
	Create bool `json:"create"`
	// Settings also restores settings; secrets left out of the backup keep
	// their current values on this machine.
	Settings bool `json:"settings"`
}

type RestoreResult struct {
	Updated []string `json:"updated"`
	Created []string `json:"created"`
	Skipped []string `json:"skipped"`
	Errors  []string `json:"errors"`
	// Settings is true when settings were restored.
	Settings bool `json:"settings"`
}

func (s *Service) RestoreBackup(b Backup, opt RestoreOptions) (RestoreResult, error) {
	res := RestoreResult{Updated: []string{}, Created: []string{}, Skipped: []string{}, Errors: []string{}}
	if b.Format != BackupFormat {
		return res, errors.New("not an aip backup (format " + b.Format + ")")
	}
	if opt.Settings {
		cur, err := settings.Load()
		if err != nil {
			return res, err
		}
		next := b.Settings
		if next.Notify.Webhook == "" {
			next.Notify.Webhook = cur.Notify.Webhook
		}
		for name, p := range next.MCPPresets {
			old := cur.MCPPresets[name]
			for _, k := range secretKeys {
				if _, ok := p[k]; !ok && old != nil && old[k] != nil {
					p[k] = old[k]
				}
			}
		}
		if err := settings.Save(next); err != nil {
			return res, err
		}
		res.Settings = true
	}
	views, err := s.Profiles("")
	if err != nil {
		return res, err
	}
	exists := map[string]bool{}
	for _, v := range views {
		exists[v.Tool+"/"+v.Name] = true
	}
	for _, p := range b.Profiles {
		key := p.Tool + "/" + p.Name
		if !exists[key] {
			if p.Name == "default" || !opt.Create {
				res.Skipped = append(res.Skipped, key)
				continue
			}
			if _, err := s.AddProfile(p.Tool, p.Name, profile.AddOptions{Note: p.Note, Tags: p.Tags, MaxParallel: p.MaxParallel,
				DefaultModel: p.DefaultModel, DefaultEffort: p.DefaultEffort}); err != nil {
				res.Errors = append(res.Errors, key+": "+err.Error())
				continue
			}
			if len(p.Env) > 0 {
				if err := s.UpdateProfile(p.Tool, p.Name, profile.UpdateOptions{Env: &p.Env}); err != nil {
					res.Errors = append(res.Errors, key+": "+err.Error())
				}
			}
			res.Created = append(res.Created, key)
			continue
		}
		tags := p.Tags
		if tags == nil {
			tags = []string{}
		}
		opt := profile.UpdateOptions{Note: &p.Note, Tags: &tags, MaxParallel: &p.MaxParallel,
			DefaultModel: &p.DefaultModel, DefaultEffort: &p.DefaultEffort}
		if p.Env != nil {
			opt.Env = &p.Env
		}
		err := s.UpdateProfile(p.Tool, p.Name, opt)
		if err != nil {
			res.Errors = append(res.Errors, key+": "+err.Error())
			continue
		}
		res.Updated = append(res.Updated, key)
	}
	return res, nil
}
