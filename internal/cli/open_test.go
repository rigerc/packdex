package cli

import (
	"slices"
	"testing"
)

func TestOpener(t *testing.T) {
	for system, want := range map[string][]string{
		"linux": {"xdg-open", "a b.html"}, "darwin": {"open", "a b.html"},
		"windows": {"rundll32", "url.dll,FileProtocolHandler", "a b.html"},
	} {
		name, args := opener(system, "a b.html")
		if got := append([]string{name}, args...); !slices.Equal(got, want) {
			t.Errorf("%s: %q", system, got)
		}
	}
	t.Setenv("PATH", "")
	if err := OpenFile("page.html"); err == nil {
		t.Error("no error without a program")
	}
}
