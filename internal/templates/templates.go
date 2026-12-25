// Package templates stores saved tasks (a prompt plus its options) in
// <root>/templates.json, with an optional schedule. A scheduled template
// always runs on the profile it names; nothing picks another account.
package templates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"aip/internal/platform"
	"aip/internal/task"
)

// MinEvery is the shortest interval schedule, to keep quota use deliberate.
const MinEvery = 30

// CatchUp is how late a daily run may still start (e.g. the PC was asleep).
const CatchUp = time.Hour

var (
	nameRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _.-]{0,63}$`)
	atRe   = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)$`)
	days   = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
)

// Schedule runs a template daily at a time (on some weekdays), or every N minutes.
type Schedule struct {
	Enabled  bool     `json:"enabled"`
	At       string   `json:"at,omitempty"`   // "HH:MM", local time
	Days     []string `json:"days,omitempty"` // sun..sat; empty = every day
	EveryMin int      `json:"everyMin,omitempty"`
}

type Template struct {
	Name string `json:"name"`
	// Request holds the prompt and options; Tool/Profile/Cwd may be empty for
	// prompt-only templates (those cannot be scheduled).
	Request   task.Request `json:"request"`
	Schedule  *Schedule    `json:"schedule,omitempty"`
	Since     *time.Time   `json:"since,omitempty"` // when the current schedule was turned on
	LastRun   *time.Time   `json:"lastRun,omitempty"`
	LastTask  string       `json:"lastTask,omitempty"`
	LastError string       `json:"lastError,omitempty"`
}

func path() string { return filepath.Join(platform.Root(), "templates.json") }

func read() ([]Template, error) {
	data, err := os.ReadFile(path())
	if errors.Is(err, os.ErrNotExist) {
		return []Template{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Template
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("templates.json: %w", err)
	}
	return out, nil
}

func update(fn func([]Template) ([]Template, error)) error {
	lock, err := platform.Lock(context.Background(), "templates")
	if err != nil {
		return err
	}
	defer lock.Release()
	list, err := read()
	if err != nil {
		return err
	}
	if list, err = fn(list); err != nil {
		return err
	}
	sort.Slice(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	data, _ := json.MarshalIndent(list, "", "  ")
	tmp := path() + ".tmp"
	if err := os.MkdirAll(platform.Root(), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path())
}

func List() ([]Template, error) { return read() }

func Get(name string) (Template, error) {
	list, err := read()
	if err != nil {
		return Template{}, err
	}
	for _, t := range list {
		if t.Name == name {
			return t, nil
		}
	}
	return Template{}, fmt.Errorf("template %q not found", name)
}

func (s *Schedule) validate(r task.Request) error {
	if s == nil {
		return nil
	}
	if r.Tool == "" || r.Profile == "" || r.Cwd == "" {
		return errors.New("a scheduled template needs a profile and a folder")
	}
	if (s.At == "") == (s.EveryMin == 0) {
		return errors.New("a schedule needs either a time of day or an interval")
	}
	if s.At != "" && !atRe.MatchString(s.At) {
		return fmt.Errorf("invalid time %q (use HH:MM)", s.At)
	}
	if s.EveryMin != 0 && (s.EveryMin < MinEvery || s.EveryMin > 7*24*60) {
		return fmt.Errorf("interval must be between %d minutes and 7 days", MinEvery)
	}
	for _, d := range s.Days {
		if !slices.Contains(days, d) {
			return fmt.Errorf("invalid day %q (use %s)", d, strings.Join(days, ", "))
		}
	}
	return nil
}

// Save creates or replaces a template; run state is kept. Options that only
// make sense for one interactive run are dropped.
func Save(t Template) (Template, error) {
	t.Name = strings.TrimSpace(t.Name)
	if !nameRe.MatchString(t.Name) {
		return t, fmt.Errorf("invalid template name %q: 1-64 letters, digits, spaces, '.', '-' or '_'", t.Name)
	}
	if strings.TrimSpace(t.Request.Prompt) == "" {
		return t, errors.New("the prompt is empty")
	}
	t.Request.ResumeTask, t.Request.IgnoreCooldown, t.Request.Source = "", false, ""
	if t.Request.Tool == "" || t.Request.Profile == "" {
		t.Request.Tool, t.Request.Profile = "", ""
	}
	if err := t.Schedule.validate(t.Request); err != nil {
		return t, err
	}
	now := time.Now()
	t.Since = nil
	if t.Schedule != nil && t.Schedule.Enabled {
		t.Since = &now
	}
	err := update(func(list []Template) ([]Template, error) {
		i := slices.IndexFunc(list, func(x Template) bool { return x.Name == t.Name })
		if i < 0 {
			return append(list, t), nil
		}
		if old := list[i]; t.Since != nil && old.Since != nil && old.Schedule != nil && sameSchedule(*old.Schedule, *t.Schedule) {
			t.Since = old.Since
		}
		t.LastRun, t.LastTask, t.LastError = list[i].LastRun, list[i].LastTask, list[i].LastError
		list[i] = t
		return list, nil
	})
	return t, err
}

func sameSchedule(a, b Schedule) bool {
	return a.Enabled == b.Enabled && a.At == b.At && a.EveryMin == b.EveryMin && slices.Equal(a.Days, b.Days)
}

func Delete(name string) error {
	return update(func(list []Template) ([]Template, error) {
		i := slices.IndexFunc(list, func(x Template) bool { return x.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("template %q not found", name)
		}
		return slices.Delete(list, i, i+1), nil
	})
}

// MarkRun records a scheduled run (taskID or errMsg).
func MarkRun(name string, at time.Time, taskID, errMsg string) error {
	return update(func(list []Template) ([]Template, error) {
		for i := range list {
			if list[i].Name == name {
				list[i].LastRun, list[i].LastTask, list[i].LastError = &at, taskID, errMsg
			}
		}
		return list, nil
	})
}

// Due reports whether t's schedule should start a run at now. Interval
// schedules count from the last run, or from when the schedule was turned on.
// Daily runs that were missed by more than CatchUp are skipped, not replayed.
func Due(t Template, now time.Time) bool {
	s := t.Schedule
	if s == nil || !s.Enabled {
		return false
	}
	if s.EveryMin > 0 {
		base := t.LastRun
		if base == nil || (t.Since != nil && t.Since.After(*base)) {
			base = t.Since
		}
		return base != nil && now.Sub(*base) >= time.Duration(s.EveryMin)*time.Minute
	}
	m := atRe.FindStringSubmatch(s.At)
	if m == nil {
		return false
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	now = now.Local()
	slot := time.Date(now.Year(), now.Month(), now.Day(), h, mi, 0, 0, now.Location())
	if len(s.Days) > 0 && !slices.Contains(s.Days, days[slot.Weekday()]) {
		return false
	}
	if now.Before(slot) || now.Sub(slot) > CatchUp || (t.Since != nil && t.Since.After(slot)) {
		return false
	}
	return t.LastRun == nil || t.LastRun.Before(slot)
}
