package cli

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"

	"charm.land/huh/v2"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

// huhPrompt is the prompter for a real terminal. huh draws the prompts with a
// filter and a cursor, but it needs a terminal file to drive, so the plain
// prompter covers scripts, tests and every other stdin.
type huhPrompt struct{ r *runner }

// useHuh reports whether huh may run: stdin is a real terminal file, the
// terminal is not dumb, and accessible mode is not asked for. The rest is up to
// the prompt policy, which keeps huh away from scripts and pipes.
func (r *runner) useHuh() bool {
	return huhWants(r.stdinTerminalFile(), r.getenv("TERM"), r.getenv("ACCESSIBLE"))
}

// huhWants is the rule that picks huh. A simulated terminal from a test cannot
// drive huh, so the file itself decides.
func huhWants(stdinTerminal bool, term, accessible string) bool {
	return stdinTerminal && term != "dumb" && accessible == ""
}

// getenv reads a variable, with a default for an environment that has none.
func (r *runner) getenv(name string) string {
	if r.env.Getenv == nil {
		return ""
	}
	return r.env.Getenv(name)
}

func (h huhPrompt) run(ctx context.Context, fields ...huh.Field) error {
	form := huh.NewForm(huh.NewGroup(fields...)).
		WithInput(h.r.env.Stdin).
		WithOutput(h.r.env.Stderr)
	err := form.RunWithContext(ctx)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, huh.ErrUserAborted):
		return cancelled()
	default:
		return cannotRead(err)
	}
}

func (h huhPrompt) Input(ctx context.Context, label, fallback string) (string, error) {
	var answer string
	field := huh.NewInput().Title(label).Value(&answer)
	if fallback != "" {
		field.Placeholder(fallback)
	}
	if err := h.run(ctx, field); err != nil {
		return "", err
	}
	if answer == "" {
		return fallback, nil
	}
	return answer, nil
}

func (h huhPrompt) Select(ctx context.Context, label string, choices []string) (int, error) {
	var picked string
	field := huh.NewSelect[string]().
		Title(label).
		Options(options(choices)...).
		Value(&picked).
		Filtering(true)
	if err := h.run(ctx, field); err != nil {
		return 0, err
	}
	return parseIndex(picked, len(choices))
}

func (h huhPrompt) SelectMany(ctx context.Context, label string, choices []string) ([]int, error) {
	var picked []string
	field := huh.NewMultiSelect[string]().
		Title(label).
		Options(options(choices)...).
		Value(&picked).
		Filtering(true)
	if err := h.run(ctx, field); err != nil {
		return nil, err
	}
	out := make([]int, 0, len(picked))
	for _, p := range picked {
		i, err := parseIndex(p, len(choices))
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, nil
}

func (h huhPrompt) Secret(ctx context.Context, label string) (string, error) {
	var answer string
	field := huh.NewInput().
		Title(label).
		EchoMode(huh.EchoModePassword).
		Value(&answer)
	if err := h.run(ctx, field); err != nil {
		return "", err
	}
	return answer, nil
}

func (h huhPrompt) Confirm(ctx context.Context, label string) (bool, error) {
	var answer bool
	field := huh.NewConfirm().
		Title(label).
		Value(&answer)
	if err := h.run(ctx, field); err != nil {
		return false, err
	}
	return answer, nil
}

// Init asks the init questions in one screen, only for the values that no flag
// gave. The Minecraft version is a pick of the releases Mojang publishes when
// they were found, and the NeoForge version is a pick of the releases the maven
// has for the line.
func (h huhPrompt) Init(ctx context.Context, d *app.Deps, q *app.InitRequest, versions []string) error {
	var fields []huh.Field
	name := ""
	if q.Name == "" {
		field := huh.NewInput().Title("Pack name").Placeholder(filepath.Base(q.Dir)).Value(&name)
		fields = append(fields, field)
	}
	version := ""
	if q.Version == "" {
		fields = append(fields, huh.NewInput().Title("Pack version").Placeholder(app.DefaultPackVersion).Value(&version))
	}
	minecraft := q.Minecraft
	switch {
	case minecraft != "":
	case len(versions) > 0:
		fields = append(fields, h.minecraftSelect(versions).Value(&minecraft))
	default:
		fields = append(fields, h.minecraftField().Value(&minecraft))
	}
	if len(fields) > 0 {
		if err := h.run(ctx, fields...); err != nil {
			return err
		}
	}
	if name != "" {
		q.Name = name
	}
	if version != "" {
		q.Version = version
	}
	q.Minecraft = minecraft
	return h.askLoader(ctx, d, q)
}

// askLoader offers the NeoForge releases of the pack's Minecraft version when
// no flag pinned one and the maven answered. Newest stands as the default.
func (h huhPrompt) askLoader(ctx context.Context, d *app.Deps, q *app.InitRequest) error {
	if q.LoaderVersion != "" || q.Minecraft == "" || d == nil || d.Loader == nil {
		return nil
	}
	loaders, err := d.LoaderVersions(ctx, q.Minecraft)
	if err != nil || len(loaders) == 0 {
		return nil // the default, the newest release, stands
	}
	options := make([]huh.Option[string], 0, len(loaders)+1)
	options = append(options, huh.NewOption("Newest release", "").Selected(true))
	for _, v := range loaders {
		options = append(options, huh.NewOption(v, v))
	}
	var picked string
	field := huh.NewSelect[string]().Title("NeoForge version").Options(options...).Value(&picked)
	if err := h.run(ctx, field); err != nil {
		return err
	}
	q.LoaderVersion = picked
	return nil
}

// minecraftSelect is the Minecraft question as a pick of the releases Mojang
// publishes, newest first, with a filter for the older ones.
func (huhPrompt) minecraftSelect(versions []string) *huh.Select[string] {
	options := make([]huh.Option[string], len(versions))
	for i, v := range versions {
		options[i] = huh.NewOption(v, v).Selected(i == 0)
	}
	return huh.NewSelect[string]().Title("Minecraft version").Options(options...).Filtering(true)
}

// minecraftField is the Minecraft question of the init form. It accepts what a
// manifest would, so an invalid answer never leaves the form.
func (huhPrompt) minecraftField() *huh.Input {
	return huh.NewInput().Title("Minecraft version").Placeholder("1.21.1").Validate(checkMinecraft)
}

// checkMinecraft is the validator of the init form's Minecraft field.
func checkMinecraft(s string) error { return model.CheckMinecraft(s) }

// options hides service text and numbers the choices, so that the value stays
// the index.
func options(choices []string) []huh.Option[string] {
	out := make([]huh.Option[string], len(choices))
	for i, c := range choices {
		out[i] = huh.NewOption(clean(c), strconv.Itoa(i))
	}
	return out
}

func parseIndex(value string, choices int) (int, error) {
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 || n >= choices {
		return 0, badPick
	}
	return n, nil
}
