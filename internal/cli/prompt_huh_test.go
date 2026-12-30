package cli

import (
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

// TestHuhWants walks the rule that picks huh over the plain prompter.
func TestHuhWants(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		terminal   bool
		term       string
		accessible string
		want       bool
	}{
		{true, "xterm-256color", "", true},
		{true, "dumb", "", false},
		{true, "DUMB", "", true}, // the variable is compared as it is
		{true, "", "1", false},
		{true, "", "0", false},
		{true, "", "", true},
		{false, "", "", false},
		{false, "dumb", "1", false},
	} {
		if got := huhWants(c.terminal, c.term, c.accessible); got != c.want {
			t.Errorf("terminal=%v TERM=%q ACCESSIBLE=%q: huh %v, want %v", c.terminal, c.term, c.accessible, got, c.want)
		}
	}
	// A stdin that is not a terminal file never gets huh, whatever the
	// environment says.
	r := &runner{env: Env{Stdin: strings.NewReader("")}}
	if r.useHuh() {
		t.Error("piped stdin: huh")
	}
}

// TestInitFormSkipsAskedFields: a form with nothing to ask does not run.
func TestInitFormSkipsAskedFields(t *testing.T) {
	t.Parallel()
	q := app.InitRequest{Name: "p", Version: "1", Minecraft: "1.21.1"}
	p := huhPrompt{r: &runner{}}
	if err := p.Init(t.Context(), nil, &q, nil); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if q.Name != "p" || q.Version != "1" || q.Minecraft != "1.21.1" {
		t.Fatalf("Init changed the request: %+v", q)
	}
}

// TestInitFormValidator: the Minecraft field of the init form checks the
// version the manifest would hold.
func TestInitFormValidator(t *testing.T) {
	t.Parallel()
	if err := checkMinecraft("1.21.1"); err != nil {
		t.Errorf("1.21.1: %v", err)
	}
	if err := checkMinecraft("1.19"); err == nil || model.CodeOf(err) != model.CodeManifestInvalid {
		t.Errorf("1.19: %v", err)
	}
}
