package usage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func init() {
	RegisterReader("codex-rollout", readCodexRollout)
	RegisterParser("claude-rate-limit", parseClaudeRateLimit)
}

// readCodexRollout finds the newest token_count event with rate_limits in
// <home>/sessions/YYYY/MM/DD/rollout-*.jsonl.
func readCodexRollout(home string) (*Usage, error) {
	for _, f := range newestFiles(filepath.Join(home, "sessions"), 4) {
		if u := codexFromFile(f); u != nil {
			return finish(u), nil
		}
	}
	return nil, nil
}

func sortedDesc(dir string, wantDir bool) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() == wantDir {
			out = append(out, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

func newestFiles(root string, n int) []string {
	var out []string
	for _, y := range sortedDesc(root, true) {
		for _, m := range sortedDesc(filepath.Join(root, y), true) {
			for _, d := range sortedDesc(filepath.Join(root, y, m), true) {
				dir := filepath.Join(root, y, m, d)
				for _, f := range sortedDesc(dir, false) {
					if strings.HasPrefix(f, "rollout-") && strings.HasSuffix(f, ".jsonl") {
						out = append(out, filepath.Join(dir, f))
						if len(out) >= n {
							return out
						}
					}
				}
			}
		}
	}
	return out
}

func tail(path string, max int64) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil
	}
	if fi.Size() > max {
		if _, err := f.Seek(fi.Size()-max, io.SeekStart); err != nil {
			return nil
		}
	}
	data, _ := io.ReadAll(f)
	return data
}

type codexWindow struct {
	UsedPercent   float64 `json:"used_percent"`
	WindowMinutes float64 `json:"window_minutes"`
	ResetsAt      float64 `json:"resets_at"`
}

type codexLimits struct {
	LimitID   string       `json:"limit_id"`
	Primary   *codexWindow `json:"primary"`
	Secondary *codexWindow `json:"secondary"`
	Credits   *struct {
		HasCredits bool    `json:"has_credits"`
		Unlimited  bool    `json:"unlimited"`
		Balance    *string `json:"balance"`
	} `json:"credits"`
	PlanType string  `json:"plan_type"`
	Reached  *string `json:"rate_limit_reached_type"`
}

func codexFromFile(path string) *Usage {
	lines := bytes.Split(tail(path, 2<<20), []byte{'\n'})
	latest := map[string]codexLimits{}
	var order []string
	var stamp time.Time
	for i := len(lines) - 1; i >= 0; i-- {
		if !bytes.Contains(lines[i], []byte(`"rate_limits"`)) {
			continue
		}
		var ev struct {
			Timestamp string `json:"timestamp"`
			Payload   struct {
				Type       string       `json:"type"`
				RateLimits *codexLimits `json:"rate_limits"`
			} `json:"payload"`
		}
		if json.Unmarshal(lines[i], &ev) != nil || ev.Payload.RateLimits == nil {
			continue
		}
		rl := *ev.Payload.RateLimits
		if _, seen := latest[rl.LimitID]; seen {
			continue
		}
		latest[rl.LimitID] = rl
		order = append(order, rl.LimitID)
		if stamp.IsZero() {
			stamp, _ = time.Parse(time.RFC3339Nano, ev.Timestamp)
		}
	}
	if len(order) == 0 {
		return nil
	}
	if stamp.IsZero() {
		if fi, err := os.Stat(path); err == nil {
			stamp = fi.ModTime()
		}
	}
	sort.Strings(order)
	u := &Usage{Source: "codex sessions", Updated: stamp}
	for _, id := range order {
		rl := latest[id]
		prefix := ""
		if id != "" && id != "codex" {
			prefix = id + " "
		}
		for _, w := range []*codexWindow{rl.Primary, rl.Secondary} {
			if w == nil {
				continue
			}
			u.Windows = append(u.Windows, Window{Name: prefix + windowName(w.WindowMinutes), UsedPercent: w.UsedPercent, ResetsAt: epoch(w.ResetsAt)})
		}
		if rl.PlanType != "" && u.Plan == "" {
			u.Plan = rl.PlanType
		}
		if rl.Credits != nil && u.Credits == "" {
			switch {
			case rl.Credits.Unlimited:
				u.Credits = "unlimited"
			case rl.Credits.Balance != nil:
				u.Credits = *rl.Credits.Balance
			case !rl.Credits.HasCredits:
				u.Credits = "none"
			}
		}
		if rl.Reached != nil && *rl.Reached != "" {
			u.Limited, u.Reason = true, *rl.Reached
		}
	}
	return u
}

// parseClaudeRateLimit converts Claude Code's rate_limit_event.rate_limit_info.
func parseClaudeRateLimit(v any) *Usage {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	u := &Usage{Source: "task events", Updated: time.Now()}
	if wins, ok := m["unifiedWindows"].(map[string]any); ok {
		names := make([]string, 0, len(wins))
		for k := range wins {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, name := range names {
			w, ok := wins[name].(map[string]any)
			if !ok {
				continue
			}
			util, _ := w["utilization"].(float64)
			status, _ := w["status"].(string)
			u.Windows = append(u.Windows, Window{Name: strings.ReplaceAll(name, "_", " "), UsedPercent: util * 100,
				ResetsAt: epoch(w["resetsAt"]), Status: status})
		}
	} else if typ, _ := m["rateLimitType"].(string); typ != "" {
		status, _ := m["status"].(string)
		u.Windows = append(u.Windows, Window{Name: strings.ReplaceAll(typ, "_", " "), ResetsAt: epoch(m["resetsAt"]), Status: status})
	}
	if status, _ := m["status"].(string); status == "rejected" {
		u.Limited = true
		u.Reason, _ = m["rateLimitType"].(string)
		if u.Reason == "" {
			u.Reason = "rejected"
		}
		u.Reason = fmt.Sprintf("%s limit reached", strings.ReplaceAll(u.Reason, "_", " "))
	}
	return finish(u)
}
