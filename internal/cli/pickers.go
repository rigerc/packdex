package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/pkgio"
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
	choices := make([]string, len(res.Entries))
	for i, e := range res.Entries {
		choices[i] = e.Key + " (" + string(e.Type) + ")"
	}
	p := r.prompts()
	picked, err := p.SelectMany(ctx, "Entries to remove:", choices)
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
// the arguments, or asks for what is missing. For create the instance may be a
// new name to type; for link it is one of the instances the launcher has.
func (r *runner) askLauncherInstance(ctx context.Context, d *app.Deps, ask bool, args []string, create bool) (string, string, error) {
	if !ask {
		return args[0], args[1], nil
	}
	launcher, err := r.pickLauncher(ctx)
	if err != nil {
		return "", "", err
	}
	instance := ""
	switch {
	case len(args) == 2:
		instance = args[1]
	case create:
		instance, err = r.pickNewInstance(ctx)
	case len(args) == 1:
		// The launcher is given: only the instance is asked.
		instance, err = r.pickInstance(ctx, d, args[0])
		launcher = args[0]
	default:
		instance, err = r.pickInstance(ctx, d, launcher)
	}
	if err != nil {
		return "", "", err
	}
	return launcher, instance, nil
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
	choices := make([]string, len(res.Instances))
	for i, inst := range res.Instances {
		choices[i] = clean(inst.Name) + " (" + clean(inst.Path) + ")"
	}
	i, err := r.prompts().Select(ctx, "Instance of "+launcher+":", choices)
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

// searchPick asks what to look for and which of the hits to add. It gives the
// refs add takes: mr: or cf: plus the ID of the project.
func (r *runner) searchPick(ctx context.Context, d *app.Deps, typ model.Type) ([]string, error) {
	p := r.prompts()
	query, err := p.Input(ctx, "What are you looking for?", "")
	if err != nil {
		return nil, err
	}
	if query == "" {
		return nil, cancelled()
	}
	res, err := d.Search(ctx, r.env.Dir, app.SearchOptions{Query: query, Type: typ, Limit: searchPickLimit})
	if err != nil {
		return nil, err
	}
	if len(res.Hits) == 0 {
		return nil, &model.Error{Code: model.CodeNotFound, Message: "no projects found for " + query, Hint: "Try another search with packdex search", Entries: nil, Err: nil}
	}
	choices := make([]string, len(res.Hits))
	for i, h := range res.Hits {
		choices[i] = clean(h.Slug) + " (" + clean(h.Name) + ")"
	}
	picked, err := p.SelectMany(ctx, "Projects to add:", choices)
	if err != nil {
		return nil, err
	}
	if len(picked) == 0 {
		return nil, cancelled()
	}
	refs := make([]string, len(picked))
	for i, j := range picked {
		refs[i] = hitRef(res.Hits[j])
	}
	return refs, nil
}

// hitRef gives the reference add takes for a hit: the Modrinth ID when it has
// one, else the CurseForge ID, else the slug.
func hitRef(h app.SearchHit) string {
	switch {
	case h.ModrinthID != "":
		return "mr:" + h.ModrinthID
	case h.CurseForgeID != "":
		return "cf:" + h.CurseForgeID
	default:
		return h.Slug
	}
}
