package task

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"aip/internal/adapter"
	"aip/internal/usage"
)

// Error kinds shared by all tools; adapters may add their own patterns.
const (
	KindRateLimited  = "rate_limited"
	KindOutOfCredits = "out_of_credits"
	KindAuth         = "auth"
	KindTimeout      = "timeout"
	KindCanceled     = "canceled"
	KindOther        = "error"
)

type errorKind struct {
	kind string
	re   *regexp.Regexp
}

var builtinKinds = []errorKind{
	{KindOutOfCredits, regexp.MustCompile(`(?i)credits?[ _](are |have been )?(depleted|exhausted)|out of credits|insufficient[ _](credits|balance|quota|funds)|credit balance is too low|payment required|\b402\b|billing (hard )?limit`)},
	{KindRateLimited, regexp.MustCompile(`(?i)rate[ _-]?limit|too many requests|\b429\b|usage limit|hit your .{0,40}limit|limit (reached|exceeded)|quota (exceeded|exhausted)|resource[ _]?exhausted|overloaded|try again (in|at|later)`)},
	{KindAuth, regexp.MustCompile(`(?i)not (signed|logged) in|unauthori[sz]ed|\b401\b|invalid (api[ _-]?key|token|credentials)|authentication (failed|required|error)|please (log|sign) ?in|login required|(token|session|credentials?) (has |have )?expired|refresh token|waiting for authentication|requires setting the GOOGLE_CLOUD_PROJECT`)},
}

var longURLRe = regexp.MustCompile(`https?://\S{80,}`)

// Classify returns the error kind for a failure message.
func Classify(a *adapter.Adapter, text string) string {
	if strings.TrimSpace(text) == "" {
		return KindOther
	}
	if a != nil && a.Exec != nil {
		for _, k := range a.Exec.ErrorKinds {
			if re, err := regexp.Compile(k.Pattern); err == nil && re.MatchString(text) {
				return k.Kind
			}
		}
	}
	for _, k := range builtinKinds {
		if k.re.MatchString(text) {
			return k.kind
		}
	}
	return KindOther
}

var (
	durationRe = regexp.MustCompile(`(?i)(?:try again|retry|resets?|available again|wait)\s+(?:in|after)\s+((?:\d+(?:\.\d+)?\s*(?:days?|d|hours?|hrs?|h|minutes?|mins?|m|seconds?|secs?|s)\b[\s,]*(?:and\s+)?)+)`)
	partRe     = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(days?|d|hours?|hrs?|h|minutes?|mins?|m|seconds?|secs?|s)\b`)
	afterSecRe = regexp.MustCompile(`(?i)retry[- ]after[:\s]+(\d+)`)
	clockRe    = regexp.MustCompile(`(?i)(?:try again|resets?|available again)\s+(?:at\s+)?(\d{1,2})(?::(\d{2}))?\s*(am|pm)?\b`)
	epochRe    = regexp.MustCompile(`(?i)limit reached\|(\d{10})`)
)

// RetryAt extracts when the tool says it can be used again; zero if unknown.
func RetryAt(text string, now time.Time) time.Time {
	if m := epochRe.FindStringSubmatch(text); m != nil {
		if n, err := strconv.ParseInt(m[1], 10, 64); err == nil {
			return time.Unix(n, 0)
		}
	}
	if m := durationRe.FindStringSubmatch(text); m != nil {
		var d time.Duration
		for _, p := range partRe.FindAllStringSubmatch(m[1], -1) {
			n, _ := strconv.ParseFloat(p[1], 64)
			unit := time.Second
			switch u := strings.ToLower(p[2]); {
			case strings.HasPrefix(u, "d"):
				unit = 24 * time.Hour
			case strings.HasPrefix(u, "h"):
				unit = time.Hour
			case strings.HasPrefix(u, "m"):
				unit = time.Minute
			}
			d += time.Duration(n * float64(unit))
		}
		if d > 0 {
			return now.Add(d)
		}
	}
	if m := afterSecRe.FindStringSubmatch(text); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			return now.Add(time.Duration(n) * time.Second)
		}
	}
	if m := clockRe.FindStringSubmatch(text); m != nil && (m[2] != "" || m[3] != "") {
		h, _ := strconv.Atoi(m[1])
		mins, _ := strconv.Atoi(m[2])
		switch strings.ToLower(m[3]) {
		case "pm":
			if h < 12 {
				h += 12
			}
		case "am":
			if h == 12 {
				h = 0
			}
		}
		if h < 24 && mins < 60 {
			t := time.Date(now.Year(), now.Month(), now.Day(), h, mins, 0, 0, now.Location())
			if !t.After(now) {
				t = t.Add(24 * time.Hour)
			}
			return t
		}
	}
	return time.Time{}
}

func parseEvents(id string, n int) []map[string]any {
	lines, err := Events(id, n)
	if err != nil {
		return nil
	}
	out := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var ev map[string]any
		if json.Unmarshal([]byte(line), &ev) == nil {
			out = append(out, ev)
		}
	}
	return out
}

// sessionID returns the session id announced in the event stream.
func sessionID(id string, spec *adapter.EventField) string {
	if spec == nil {
		return ""
	}
	for _, ev := range parseEvents(id, 0) {
		if typ, _ := ev[spec.TypeField].(string); spec.Type == "" || typ == spec.Type {
			if s := lookup(ev, spec.Path); s != "" {
				return s
			}
		}
	}
	return ""
}

// eventError returns the last error message found in the event stream.
func eventError(id string, spec *adapter.ErrorEvents) string {
	if spec == nil {
		return ""
	}
	evs := parseEvents(id, 200)
	for i := len(evs) - 1; i >= 0; i-- {
		if typ, _ := evs[i][spec.TypeField].(string); !slices.Contains(spec.Types, typ) {
			continue
		}
		for _, path := range spec.MessagePaths {
			if msg := lookup(evs[i], path); msg != "" {
				return msg
			}
		}
	}
	return ""
}

// lastMessage extracts the final answer text from the event stream.
func lastMessage(id string, spec *adapter.MessageSpec) string {
	if spec == nil {
		return ""
	}
	var parts []string
	for _, ev := range parseEvents(id, 0) {
		if typ, _ := ev[spec.TypeField].(string); !slices.Contains(spec.Types, typ) {
			continue
		}
		match := true
		for k, v := range spec.Where {
			if lookup(ev, k) != v {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		if s := lookup(ev, spec.Path); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return lastMessage(id, spec.Fallback)
	}
	if spec.Join {
		return strings.TrimSpace(strings.Join(parts, ""))
	}
	return strings.TrimSpace(parts[len(parts)-1])
}

// eventUsage returns the last usage snapshot carried in the event stream.
func eventUsage(id string, spec *adapter.UsageEvent) *usage.Usage {
	if spec == nil {
		return nil
	}
	evs := parseEvents(id, 0)
	for i := len(evs) - 1; i >= 0; i-- {
		if typ, _ := evs[i][spec.TypeField].(string); typ != spec.Type {
			continue
		}
		if u := usage.Parse(spec.Kind, value(evs[i], spec.Path)); u != nil {
			return u
		}
	}
	return nil
}

// eventTokens adds up (or takes the last of) the token counts in the event stream.
func eventTokens(id string, spec *adapter.TokenSpec) *Tokens {
	if spec == nil {
		return nil
	}
	num := func(ev map[string]any, path string) float64 {
		if path == "" {
			return 0
		}
		switch v := value(ev, path).(type) {
		case float64:
			return v
		case string:
			f, _ := strconv.ParseFloat(v, 64)
			return f
		}
		return 0
	}
	var t Tokens
	found := false
	for _, ev := range parseEvents(id, 0) {
		if typ, _ := ev[spec.TypeField].(string); !slices.Contains(spec.Types, typ) {
			continue
		}
		cur := Tokens{Input: int64(num(ev, spec.Input)), Cached: int64(num(ev, spec.Cached)),
			Output: int64(num(ev, spec.Output)), CostUSD: num(ev, spec.Cost)}
		if spec.Sum {
			t.Input, t.Cached, t.Output, t.CostUSD = t.Input+cur.Input, t.Cached+cur.Cached, t.Output+cur.Output, t.CostUSD+cur.CostUSD
		} else {
			t = cur
		}
		found = true
	}
	if !found || (t.Input == 0 && t.Output == 0 && t.CostUSD == 0) {
		return nil
	}
	return &t
}

func value(m map[string]any, path string) any {
	var node any = m
	if path == "" {
		return node
	}
	for _, part := range strings.Split(path, ".") {
		switch n := node.(type) {
		case map[string]any:
			node = n[part]
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(n) {
				return nil
			}
			node = n[i]
		default:
			return nil
		}
	}
	return node
}

func lookup(m map[string]any, path string) string {
	switch v := value(m, path).(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}
