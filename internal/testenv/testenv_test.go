package testenv

import (
	"os"
	"testing"
)

func TestGORACE(t *testing.T) {
	for _, tt := range []struct{ current, want string }{
		{"", "atexit_sleep_ms=0"},
		{"halt_on_error=1 atexit_sleep_ms=100", "halt_on_error=1 atexit_sleep_ms=100 atexit_sleep_ms=0"},
		{"halt_on_error=1 atexit_sleep_ms=0", "halt_on_error=1 atexit_sleep_ms=0"},
	} {
		t.Setenv("GORACE", tt.current)
		if got := GORACE(); got != "GORACE="+tt.want {
			t.Errorf("GORACE() with %q = %q", tt.current, got)
		}
		FastChildren()
		if got := os.Getenv("GORACE"); got != tt.want {
			t.Errorf("FastChildren() with %q set %q", tt.current, got)
		}
	}
}
