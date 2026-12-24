package toolver

import "testing"

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.18.0", "0.25.0", -1},
		{"0.25.0", "0.25.0", 0},
		{"1.0.116", "1.0.99", 1},
		{"2.1", "2.1.0", 0},
		{"0.25.0-preview.0", "0.25.0", -1},
		{"v1.2.3", "1.2.3", 0},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestDefaultRegex(t *testing.T) {
	for out, want := range map[string]string{
		"codex-cli 0.179.0":           "0.179.0",
		"2.1.353 (Claude Code)":       "2.1.353",
		"grok 1.0.116 (d45bc0d81417)": "1.0.116",
		"1.19.6\n":                    "1.19.6",
	} {
		if got := defaultRe.FindString(out); got != want {
			t.Errorf("%q -> %q, want %q", out, got, want)
		}
	}
}
