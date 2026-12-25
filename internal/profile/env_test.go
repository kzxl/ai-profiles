package profile

import (
	"testing"

	"aip/internal/adapter"
)

func TestNormalizeEnv(t *testing.T) {
	a := &adapter.Adapter{Name: "x", HomeEnvVar: "X_HOME", ExtraEnv: map[string]string{"X_DATA": "{home}/data"}}
	if env, err := NormalizeEnv(a, map[string]string{" GOOGLE_CLOUD_PROJECT ": "my-proj"}); err != nil || env["GOOGLE_CLOUD_PROJECT"] != "my-proj" {
		t.Fatalf("valid env: %v %v", env, err)
	}
	for _, bad := range []map[string]string{
		{"OPENAI_API_KEY": "sk-x"},
		{"GITHUB_TOKEN": "x"},
		{"DB_PASSWORD": "x"},
		{"PATH": "C:\\"},
		{"x_home": "C:\\other"},
		{"X_DATA": "C:\\other"},
		{"1BAD": "x"},
		{"OK_NAME": "has \"quote\""},
		{"OK_NAME": "100%"},
		{"OK_NAME": "a\nb"},
	} {
		if _, err := NormalizeEnv(a, bad); err == nil {
			t.Errorf("NormalizeEnv(%v) accepted", bad)
		}
	}
	p := Profile{Home: "C:\\h", Env: map[string]string{"GOOGLE_CLOUD_PROJECT": "p"}}
	env := p.LaunchEnv(a)
	if env["GOOGLE_CLOUD_PROJECT"] != "p" || env["X_HOME"] != "C:\\h" {
		t.Errorf("LaunchEnv = %v", env)
	}
}
