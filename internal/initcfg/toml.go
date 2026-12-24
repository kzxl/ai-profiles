package initcfg

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"aip/internal/adapter"
)

// tomlFormat only handles top-level `key = value` lines (before the first [table]).
type tomlFormat struct{}

func init() { Register("toml", tomlFormat{}) }

var (
	tomlTableRe = regexp.MustCompile(`^\s*\[`)
	tomlKeyRe   = regexp.MustCompile(`^\s*([A-Za-z0-9_.-]+)\s*=`)
)

func tomlValue(v any) string {
	switch x := v.(type) {
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	default:
		s := fmt.Sprint(x)
		return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
	}
}

func readLines(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	s := strings.TrimSuffix(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func topLevel(lines []string) map[string]string {
	out := map[string]string{}
	for _, l := range lines {
		if tomlTableRe.MatchString(l) {
			break
		}
		if m := tomlKeyRe.FindStringSubmatch(l); m != nil {
			out[m[1]] = strings.TrimSpace(l)
		}
	}
	return out
}

// SetTopLevel replaces or inserts raw "key = value" lines before the first table.
func SetTopLevel(lines []string, raw map[string]string) []string {
	out := append([]string(nil), lines...)
	firstTable := len(out)
	for i, l := range out {
		if tomlTableRe.MatchString(l) {
			firstTable = i
			break
		}
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		re := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(key) + `\s*=`)
		idx := -1
		for i := 0; i < firstTable; i++ {
			if re.MatchString(out[i]) {
				idx = i
				break
			}
		}
		if idx >= 0 {
			out[idx] = raw[key]
			continue
		}
		out = append(out[:firstTable], append([]string{raw[key]}, out[firstTable:]...)...)
		firstTable++
	}
	return out
}

func (tomlFormat) Apply(target, source string, ic adapter.InitConfig) error {
	raw := map[string]string{}
	defaults := topLevel(readLines(source))
	for _, k := range ic.CopyFromDefault {
		if v, ok := defaults[k]; ok {
			raw[k] = v
		}
	}
	for k, v := range ic.Set {
		raw[k] = k + " = " + tomlValue(v)
	}
	out := SetTopLevel(readLines(target), raw)
	return os.WriteFile(target, []byte(strings.Join(out, "\n")+"\n"), 0o600)
}

func (tomlFormat) Missing(target string, ic adapter.InitConfig) []string {
	top := topLevel(readLines(target))
	var missing []string
	for k, v := range ic.Set {
		line, ok := top[k]
		if ok {
			ok = regexp.MustCompile(`=\s*` + regexp.QuoteMeta(tomlValue(v)) + `\s*(#.*)?$`).MatchString(line)
		}
		if !ok {
			missing = append(missing, k)
		}
	}
	return missing
}
