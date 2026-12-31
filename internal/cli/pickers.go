package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/pkgio"
	"github.com/rigerc/packdex/internal/userconfig"
)

// searchPickLimit is how many hits the picker of add shows.
const searchPickLimit = 10

// argsOrAsk lets a picker fill in a missing argument. The Cobra check rules
// when prompts may not: its message and exit 2 stay. The pickers themselves run
// inside do and doLocal, so that -C applies first.

// exactArgsOrAsk is cobra.ExactArgs(n) that lets a picker fill in missing
// arguments when prompts are allowed. Too many arguments is always a mistake.
func (r *runner) exactArgsOrAsk(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if r.mayAsk() && len(args) < n {
			return nil
		}
		return cobra.ExactArgs(n)(cmd, args)
	}
}

// minArgsOrAsk is cobra.MinimumNArgs(n) that lets a picker fill in the missing
// arguments when prompts are allowed.
func (r *runner) minArgsOrAsk(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if r.mayAsk() && len(args) < n {
			return nil
		}
		return cobra.MinimumNArgs(n)(cmd, args)
	}
}

// pickTarget asks which of the export targets to build.
func (r *runner) pickTarget(ctx context.Context) (pkgio.Target, error) {
	choices := []string{string(pkgio.TargetModrinth), string(pkgio.TargetCurseForge), string(pkgio.TargetServer)}
	i, err := r.prompts().Select(ctx, "Export target:", choices)
	if err != nil {
		return "", err
	}
	return pkgio.Target(choices[i]), nil
}

// pickKeys asks which entries to remove, and whether to go on.
func (r *runner) pickKeys(ctx context.Context, d *app.Deps) ([]string, error) {
	res, _, err := d.List(app.ListRequest{WorkDir: r.env.Dir, Side: "", Type: ""})
	if err != nil {
		return nil, err
	}
	if len(res.Entries) == 0 {
		return nil, &model.Error{Code: model.CodeNotFound, Message: "the pack has no entries", Hint: "", Entries: nil, Err: nil}
	}
	p := r.prompts()
	picked, err := p.SelectMany(ctx, "Entries to remove:", entryChoices(res.Entries))
	if err != nil {
		return nil, err
	}
	if len(picked) == 0 {
		return nil, cancelled()
	}
	keys := make([]string, len(picked))
	for i, j := range picked {
		keys[i] = res.Entries[j].Key
	}
	what := "entries"
	if len(keys) == 1 {
		what = "entry"
	}
	ok, err := p.Confirm(ctx, fmt.Sprintf("Remove %d %s, with the dependencies nothing else needs?", len(keys), what))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	return keys, nil
}

// askLauncherInstance fills the launcher and instance of link and create from
// the arguments, and asks only for what is missing. For create the instance is a
// new name to type; for link it is one of the instances the launcher has.
func (r *runner) askLauncherInstance(ctx context.Context, d *app.Deps, args []string, create bool) (string, string, error) {
	if len(args) >= 2 {
		return args[0], args[1], nil
	}
	var name string
	var err error
	if len(args) == 1 {
		// A wrong name fails before the next question.
		if _, err = launcher.ParseName(args[0]); err != nil {
			return "", "", err
		}
		name = args[0]
	} else if name, err = r.pickLauncher(ctx); err != nil {
		return "", "", err
	}
	var instance string
	if create {
		instance, err = r.pickNewInstance(ctx)
	} else {
		instance, err = r.pickInstance(ctx, d, name)
	}
	return name, instance, err
}

// pickLauncher asks which launcher to use.
func (r *runner) pickLauncher(ctx context.Context) (string, error) {
	names := model.LauncherNames()
	choices := make([]string, len(names))
	for i, n := range names {
		choices[i] = string(n)
	}
	i, err := r.prompts().Select(ctx, "Launcher:", choices)
	if err != nil {
		return "", err
	}
	return choices[i], nil
}

// linkInstance links an instance to a pack that has none, for play: one that the
// launcher has, or a new one. It leaves out the warnings that play, which follows,
// gives itself: those about the Java settings.
func (r *runner) linkInstance(ctx context.Context, d *app.Deps) ([]model.Warning, error) {
	name, err := r.pickLauncher(ctx)
	if err != nil {
		return nil, err
	}
	res, err := d.LauncherList(ctx, app.LauncherListRequest{
		WorkDir: r.env.Dir, Launcher: name, Streams: r.launcherStreams(), Environ: r.env.Environ,
	})
	if err != nil {
		return nil, err
	}
	choices := append([]string{"Create a new instance"}, instanceChoices(res.Instances)...)
	i, err := r.prompts().Select(ctx, "This pack has no linked instance. Instance of "+name+":", choices)
	if err != nil {
		return nil, err
	}
	if i > 0 {
		_, _, err = d.LauncherLink(ctx, app.LauncherLinkRequest{
			WorkDir: r.env.Dir, Launcher: name, Instance: res.Instances[i-1].Name, Streams: r.launcherStreams(), Environ: r.env.Environ,
		})
		return nil, err
	}
	instance, err := r.pickNewInstance(ctx)
	if err != nil {
		return nil, err
	}
	_, warnings, err := d.LauncherCreate(ctx, app.LauncherCreateRequest{
		WorkDir: r.env.Dir, Launcher: name, Instance: instance, Streams: r.launcherStreams(), Environ: r.env.Environ,
	})
	return slices.DeleteFunc(warnings, func(w model.Warning) bool { return w.Code != app.WarnMemoryLow }), err
}

func instanceChoices(instances []app.LauncherInstance) []string {
	choices := make([]string, len(instances))
	for i, inst := range instances {
		choices[i] = inst.Name + " (" + inst.Path + ")"
	}
	return choices
}

// pickInstance asks which instance of the launcher to link.
func (r *runner) pickInstance(ctx context.Context, d *app.Deps, launcher string) (string, error) {
	res, err := d.LauncherList(ctx, app.LauncherListRequest{
		WorkDir: r.env.Dir, Launcher: launcher, Streams: r.launcherStreams(), Environ: r.env.Environ,
	})
	if err != nil {
		return "", err
	}
	if len(res.Instances) == 0 {
		return "", &model.Error{
			Code: model.CodeNotFound, Message: "no " + launcher + " instances were found",
			Hint: "Create one with packdex launcher create " + launcher + " <name>", Entries: nil, Err: nil,
		}
	}
	i, err := r.prompts().Select(ctx, "Instance of "+launcher+":", instanceChoices(res.Instances))
	if err != nil {
		return "", err
	}
	return res.Instances[i].Name, nil
}

// pickNewInstance asks for the name of the instance to create.
func (r *runner) pickNewInstance(ctx context.Context) (string, error) {
	name, err := r.prompts().Input(ctx, "Name of the new instance", "")
	if err != nil {
		return "", err
	}
	if name == "" {
		return "", &model.Error{Code: model.CodeUsage, Message: "an instance name is needed", Hint: "", Entries: nil, Err: nil}
	}
	return name, nil
}

// searchHits asks what to look for. It gives the hits to pick from and the refs
// that add and info take: mr: or cf: plus the ID of the project. With a source
// it offers only the projects that are there.
func (r *runner) searchHits(ctx context.Context, d *app.Deps, typ model.Type, source model.Source) (choices, refs []string, err error) {
	query, err := r.askText(ctx, askQuery)
	if err != nil {
		return nil, nil, err
	}
	res, err := d.Search(ctx, r.env.Dir, app.SearchOptions{Query: query, Type: typ, Limit: searchPickLimit})
	if err != nil {
		return nil, nil, err
	}
	for _, h := range res.Hits {
		if ref := hitRef(h, source); ref != "" {
			choices = append(choices, h.Slug+" ("+h.Name+")")
			refs = append(refs, ref)
		}
	}
	if len(refs) == 0 {
		return nil, nil, &model.Error{Code: model.CodeNotFound, Message: "no projects found for " + query, Hint: "Try another search with packdex search", Entries: nil, Err: nil}
	}
	return choices, refs, nil
}

// searchPick asks which projects to add.
func (r *runner) searchPick(ctx context.Context, d *app.Deps, typ model.Type, source model.Source) ([]string, error) {
	choices, found, err := r.searchHits(ctx, d, typ, source)
	if err != nil {
		return nil, err
	}
	picked, err := r.prompts().SelectMany(ctx, "Projects to add:", choices)
	if err != nil {
		return nil, err
	}
	if len(picked) == 0 {
		return nil, cancelled()
	}
	refs := make([]string, len(picked))
	for i, j := range picked {
		refs[i] = found[j]
	}
	return refs, nil
}

// pickProject asks which project to describe.
func (r *runner) pickProject(ctx context.Context, d *app.Deps) (string, error) {
	choices, refs, err := r.searchHits(ctx, d, model.TypeMod, "")
	if err != nil {
		return "", err
	}
	i, err := r.prompts().Select(ctx, "Project:", choices)
	if err != nil {
		return "", err
	}
	return refs[i], nil
}

const askQuery = "What are you looking for?"

// askText asks for a line that has no default; an empty one cancels.
func (r *runner) askText(ctx context.Context, label string) (string, error) {
	answer, err := r.prompts().Input(ctx, label, "")
	if err == nil && answer == "" {
		err = cancelled()
	}
	return answer, err
}

// askPath asks for a path. No shell reads the answer, so ~/ is expanded here.
func (r *runner) askPath(ctx context.Context, label string) (string, error) {
	answer, err := r.askText(ctx, label)
	if rest, ok := strings.CutPrefix(answer, "~/"); ok && err == nil {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", cannotRead(err)
		}
		return filepath.Join(home, rest), nil
	}
	return answer, err
}

func entryChoices(entries []app.ListEntry) []string {
	choices := make([]string, len(entries))
	for i, e := range entries {
		choices[i] = e.Key + " (" + string(e.Type) + ")"
	}
	return choices
}

// pickEntry asks for one of the entries. none is the error when there are none.
func (r *runner) pickEntry(ctx context.Context, label string, entries []app.ListEntry, none string) (string, error) {
	if len(entries) == 0 {
		return "", &model.Error{Code: model.CodeNotFound, Message: none, Hint: "", Entries: nil, Err: nil}
	}
	i, err := r.prompts().Select(ctx, label, entryChoices(entries))
	if err != nil {
		return "", err
	}
	return entries[i].Key, nil
}

// pickPin asks which entry to pin, or which pin to release.
func (r *runner) pickPin(ctx context.Context, d *app.Deps, remove bool) (string, error) {
	entries, err := d.PinChoices(r.env.Dir, remove)
	if err != nil {
		return "", err
	}
	if remove {
		return r.pickEntry(ctx, "Pin to release:", entries, "no entry is pinned")
	}
	return r.pickEntry(ctx, "Entry to pin at its current version:", entries, "the pack has no entries to pin")
}

// pickWhy asks which locked entry to explain.
func (r *runner) pickWhy(ctx context.Context, d *app.Deps) (string, error) {
	res, _, err := d.List(app.ListRequest{WorkDir: r.env.Dir, Side: "", Type: ""})
	if err != nil {
		return "", err
	}
	locked := slices.DeleteFunc(res.Entries, func(e app.ListEntry) bool { return !e.Locked })
	return r.pickEntry(ctx, "Entry to explain:", locked, "the pack has no locked entries")
}

// pickCaptured asks which of the changed files to copy into the pack. None is
// an answer: then the files are only listed, as without prompts.
func (r *runner) pickCaptured(ctx context.Context, files []app.CapturedFile) ([]string, error) {
	choices := make([]string, len(files))
	for i, f := range files {
		choices[i] = f.Path + " (" + string(f.Status) + ")"
	}
	picked, err := r.prompts().SelectMany(ctx, "Files to copy into the pack (none: only list them):", choices)
	if err != nil {
		return nil, err
	}
	paths := make([]string, len(picked))
	for i, j := range picked {
		paths[i] = files[j].Path
	}
	return paths, nil
}

// pickSetting asks which setting to read or change.
func (r *runner) pickSetting(ctx context.Context) (string, error) {
	keys := userconfig.Keys()
	i, err := r.prompts().Select(ctx, "Setting:", keys)
	if err != nil {
		return "", err
	}
	return keys[i], nil
}

// hitRef gives the reference add takes for a hit: the Modrinth ID when it has
// one, else the CurseForge ID, else the slug. With --source it is the ID there,
// or "" when the project is not there.
func hitRef(h app.SearchHit, source model.Source) string {
	switch {
	case h.ModrinthID != "" && source != model.CurseForge:
		return "mr:" + h.ModrinthID
	case h.CurseForgeID != "" && source != model.Modrinth:
		return "cf:" + h.CurseForgeID
	case source == "":
		return h.Slug
	default:
		return ""
	}
}
