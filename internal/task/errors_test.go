package task

import (
	"testing"
	"time"
)

func TestClassify(t *testing.T) {
	cases := map[string]string{
		"You've hit your 5-hour limit · resets 6:10pm (Asia/Bangkok)": KindRateLimited,
		"429 Too Many Requests": KindRateLimited,
		"rate_limit_reached_type: workspace_member_credits_depleted":        KindOutOfCredits,
		"Not signed in. To authenticate without a browser, run: grok login": KindAuth,
		"Invalid API key · Please run /login":                               KindAuth,
		"exit status 2: something odd":                                      KindOther,
		"Claude AI usage limit reached|1798110600":                          KindRateLimited,
		"Your credit balance is too low to access the Anthropic API":        KindOutOfCredits,
		"This account requires setting the GOOGLE_CLOUD_PROJECT env var":    KindAuth,
	}
	for text, want := range cases {
		if got := Classify(nil, text); got != want {
			t.Errorf("Classify(%q) = %s, want %s", text, got, want)
		}
	}
}

func TestRetryAt(t *testing.T) {
	now := time.Date(2026, 12, 24, 16, 0, 0, 0, time.Local)
	check := func(text string, want time.Time) {
		t.Helper()
		if got := RetryAt(text, now); !got.Equal(want) {
			t.Errorf("RetryAt(%q) = %v, want %v", text, got, want)
		}
	}
	check("Try again in 2 hours 5 minutes.", now.Add(2*time.Hour+5*time.Minute))
	check("rate limited, please try again in 20s", now.Add(20*time.Second))
	check("Retry-After: 30", now.Add(30*time.Second))
	check("You've hit your 5-hour limit · resets 6:10pm (Asia/Bangkok)", time.Date(2026, 12, 24, 18, 10, 0, 0, time.Local))
	check("try again at 3:45 PM", time.Date(2026, 12, 25, 15, 45, 0, 0, time.Local))
	check("usage limit reached|1798110600", time.Unix(1798110600, 0))
	check("something failed", time.Time{})
}
