package profile

import (
	"fmt"
	"maps"
	"regexp"
	"strings"

	"aip/internal/adapter"
)

const (
	maxEnvVars  = 16
	maxEnvValue = 512
)

var (
	envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	// Secrets stay in the tool's own login; aip never stores them.
	secretEnvRe = regexp.MustCompile(`(?i)token|secret|key|pass(word|wd)?|credential|auth|cookie|session|bearer|private`)
	systemEnv   = map[string]bool{"PATH": true, "PATHEXT": true, "HOME": true, "USERPROFILE": true, "APPDATA": true,
		"LOCALAPPDATA": true, "SYSTEMROOT": true, "COMSPEC": true, "TEMP": true, "TMP": true, "HOMEDRIVE": true,
		"HOMEPATH": true, "WINDIR": true, "PROGRAMFILES": true, "SYSTEMDRIVE": true, "XDG_CONFIG_HOME": true,
		"XDG_DATA_HOME": true, "XDG_STATE_HOME": true, "XDG_CACHE_HOME": true}
)

// NormalizeEnv validates per-profile variables: plain settings only, no
// secrets, nothing that would move the profile off its isolated home.
func NormalizeEnv(a *adapter.Adapter, env map[string]string) (map[string]string, error) {
	if len(env) > maxEnvVars {
		return nil, fmt.Errorf("at most %d environment variables", maxEnvVars)
	}
	reserved := a.Env("x")
	out := map[string]string{}
	for k, v := range env {
		k = strings.TrimSpace(k)
		switch {
		case !envNameRe.MatchString(k):
			return nil, fmt.Errorf("invalid variable name %q", k)
		case secretEnvRe.MatchString(k):
			return nil, fmt.Errorf("%s looks like a secret; log in with the tool instead (aip never stores credentials)", k)
		case systemEnv[strings.ToUpper(k)]:
			return nil, fmt.Errorf("%s is a system variable and cannot be set per profile", k)
		}
		for r := range reserved {
			if strings.EqualFold(r, k) {
				return nil, fmt.Errorf("%s is set by aip to isolate the profile", k)
			}
		}
		if len(v) > maxEnvValue || strings.ContainsAny(v, "\"%\r\n\x00") {
			return nil, fmt.Errorf("invalid value for %s: up to %d characters, no quotes, %% or line breaks", k, maxEnvValue)
		}
		out[k] = v
	}
	return out, nil
}

// LaunchEnv is the environment the tool runs with: the profile's own
// variables, then the ones that point the tool at its home.
func (p Profile) LaunchEnv(a *adapter.Adapter) map[string]string {
	env := maps.Clone(p.Env)
	if env == nil {
		env = map[string]string{}
	}
	maps.Copy(env, a.ProfileEnv(p.Home, p.IsDefault))
	return env
}
