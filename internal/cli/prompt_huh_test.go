package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"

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
	q := app.InitRequest{Name: "p", Version: "1", Minecraft: "1.21.1", Loader: "fabric"}
	p := huhPrompt{r: &runner{}}
	if err := p.Init(t.Context(), nil, &q); err != nil {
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

// TestFormResult: only a completed form counts as an answer.
func TestFormResult(t *testing.T) {
	t.Parallel()
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	for name, c := range map[string]struct {
		ctx   context.Context //nolint:containedctx // a table of inputs
		err   error
		state huh.FormState
		want  model.Code
	}{
		"completed": {t.Context(), nil, huh.StateCompleted, ""},
		"signal":    {t.Context(), nil, huh.StateNormal, model.CodeCancelled},
		"ctrl+c":    {t.Context(), huh.ErrUserAborted, huh.StateAborted, model.CodeCancelled},
		"context":   {ended, huh.ErrTimeout, huh.StateNormal, model.CodeCancelled},
		"failure":   {t.Context(), errors.New("tty"), huh.StateNormal, model.CodeUsage},
	} {
		err := formResult(c.ctx, c.err, c.state)
		if (err == nil) != (c.want == "") || err != nil && model.CodeOf(err) != c.want {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

// TestMultiSelectToggles: the space toggles the entry under the cursor at once,
// instead of going into a filter.
func TestMultiSelectToggles(t *testing.T) {
	t.Parallel()
	var picked []string
	form := huh.NewForm(huh.NewGroup(multiSelect("Entries:", []string{"only"}).Value(&picked)))
	form.Init()
	form.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if len(picked) != 1 || picked[0] != "0" {
		t.Fatalf("picked %v\n%s", picked, form.View())
	}
}

// TestMultiSelectShowsEveryChoice: the title does not hide the last choice.
func TestMultiSelectShowsEveryChoice(t *testing.T) {
	t.Parallel()
	form := huh.NewForm(huh.NewGroup(multiSelect("Entries:", []string{"first", "second", "last"}))).WithWidth(80)
	form.Init()
	for _, want := range []string{"Entries:", "first", "second", "last"} {
		if view := form.View(); !strings.Contains(view, want) {
			t.Errorf("no %q in:\n%s", want, view)
		}
	}
}

// TestHitRef: the reference fits --source, which add checks.
func TestHitRef(t *testing.T) {
	t.Parallel()
	both := app.SearchHit{Slug: "x", ModrinthID: "m", CurseForgeID: "1"}
	for _, c := range []struct {
		hit    app.SearchHit
		source model.Source
		want   string
	}{
		{both, "", "mr:m"},
		{both, model.Modrinth, "mr:m"},
		{both, model.CurseForge, "cf:1"},
		{app.SearchHit{Slug: "x", CurseForgeID: "1"}, "", "cf:1"},
		{app.SearchHit{Slug: "x", CurseForgeID: "1"}, model.Modrinth, ""},
		{app.SearchHit{Slug: "x"}, "", "x"},
	} {
		if got := hitRef(c.hit, c.source); got != c.want {
			t.Errorf("hitRef(%+v, %q) = %q, want %q", c.hit, c.source, got, c.want)
		}
	}
}
