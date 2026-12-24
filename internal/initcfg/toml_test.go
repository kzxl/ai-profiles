package initcfg

import (
	"slices"
	"testing"
)

func TestSetTopLevelKeepsTables(t *testing.T) {
	got := SetTopLevel([]string{"a = 1", "[t]", "b = 2"}, map[string]string{"a": "a = 5", "c": `c = "x"`})
	want := []string{"a = 5", `c = "x"`, "[t]", "b = 2"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
