// Package usage reports plan usage (rate-limit windows, credits) from local
// data only: files the CLI writes in the profile home (readers) or events in
// a task's stream (parsers). It never calls provider APIs.
package usage

import (
	"fmt"
	"sync"
	"time"

	"aip/internal/adapter"
)

type Window struct {
	Name        string     `json:"name"`
	UsedPercent float64    `json:"usedPercent"`
	ResetsAt    *time.Time `json:"resetsAt,omitempty"`
	Status      string     `json:"status,omitempty"` // allowed | rejected | reset (window already rolled over)
}

type Usage struct {
	Source  string    `json:"source"`
	Updated time.Time `json:"updated"`
	Plan    string    `json:"plan,omitempty"`
	Windows []Window  `json:"windows,omitempty"`
	Credits string    `json:"credits,omitempty"`
	Limited bool      `json:"limited"`
	Reason  string    `json:"reason,omitempty"`
}

// LimitedUntil returns the latest reset time of a window that is exhausted.
func (u *Usage) LimitedUntil() time.Time {
	var until time.Time
	if u == nil {
		return until
	}
	for _, w := range u.Windows {
		if w.ResetsAt != nil && (w.Status == "rejected" || w.UsedPercent >= 100) && w.ResetsAt.After(until) {
			until = *w.ResetsAt
		}
	}
	return until
}

// Reader inspects a profile home.
type Reader func(home string) (*Usage, error)

// Parser converts the object found by an adapter's usageEvent.
type Parser func(v any) *Usage

var (
	mu      sync.RWMutex
	readers = map[string]Reader{}
	parsers = map[string]Parser{}
)

// RegisterReader adds a usage reader kind. Call from init().
func RegisterReader(kind string, r Reader) {
	mu.Lock()
	defer mu.Unlock()
	readers[kind] = r
}

// RegisterParser adds a usage event parser kind. Call from init().
func RegisterParser(kind string, p Parser) {
	mu.Lock()
	defer mu.Unlock()
	parsers[kind] = p
}

// Read runs the adapter's usage reader, if any.
func Read(a *adapter.Adapter, home string) (*Usage, error) {
	if a.Usage == nil || a.Usage.Kind == "" {
		return nil, nil
	}
	mu.RLock()
	r, ok := readers[a.Usage.Kind]
	mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unknown usage.kind %q", a.Usage.Kind)
	}
	return r(home)
}

// Parse converts a usage event payload with the named parser.
func Parse(kind string, v any) *Usage {
	mu.RLock()
	p, ok := parsers[kind]
	mu.RUnlock()
	if !ok {
		return nil
	}
	return p(v)
}

func windowName(minutes float64) string {
	m := int(minutes)
	switch {
	case m <= 0:
		return "window"
	case m%1440 == 0:
		return fmt.Sprintf("%dd", m/1440)
	case m%60 == 0:
		return fmt.Sprintf("%dh", m/60)
	default:
		return fmt.Sprintf("%dm", m)
	}
}

func epoch(v any) *time.Time {
	f, ok := v.(float64)
	if !ok || f <= 0 {
		return nil
	}
	if f > 1e12 {
		f /= 1000
	}
	t := time.Unix(int64(f), 0)
	return &t
}

// finish marks windows that already rolled over and derives Limited.
func finish(u *Usage) *Usage {
	now := time.Now()
	hadLimit := false
	for i := range u.Windows {
		w := &u.Windows[i]
		if w.Status == "rejected" || w.UsedPercent >= 100 {
			hadLimit = true
		}
		if w.ResetsAt != nil && w.ResetsAt.Before(now) {
			w.Status, w.UsedPercent = "reset", 0
		}
	}
	switch {
	case !u.LimitedUntil().IsZero():
		u.Limited = true
	case hadLimit:
		u.Limited, u.Reason = false, ""
	}
	return u
}
