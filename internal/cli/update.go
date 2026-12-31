package cli

import (
	"context"
	"slices"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

func (r *runner) updateCommand() *cobra.Command {
	var check, force, drop bool
	var minecraft, loaderVersion string
	cmd := &cobra.Command{
		Use:   "update [key...]",
		Short: "Move entries to their newest versions",
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		versions := minecraft != "" || loaderVersion != ""
		return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			if versions && len(args) > 0 || drop && !versions {
				return Output{Data: nil, Text: nil, Warnings: nil}, &model.Error{
					Code: model.CodeUsage, Message: "--minecraft, --loader-version and --drop-missing change the whole pack",
					Hint: "Leave out the keys, and use --drop-missing only with one of the others", Entries: nil, Err: nil,
				}
			}
			if versions {
				res, warnings, err := d.UpdateVersions(ctx, app.VersionsRequest{
					WorkDir: r.env.Dir, Minecraft: minecraft, LoaderVersion: loaderVersion, Check: check, DropMissing: drop, Force: force,
				})
				out, err := result(res, warnings, err, versionsText)
				if out.Text == nil && check && len(res.Blocked) > 0 {
					out.Text = text(func(p *printer) { versionsText(p, res) })
				}
				return out, err
			}
			res, warnings, err := d.Update(ctx, r.env.Dir, args, check, force)
			return result(res, warnings, err, updateText)
		})
	}
	cmd.Flags().BoolVar(&check, "check", false, "only list updates; exit 7 when there are any")
	cmd.Flags().BoolVar(&force, "force", false, "accept declared incompatibilities and unmet loader or Minecraft requirements")
	cmd.Flags().StringVar(&minecraft, "minecraft", "", "move the pack to this Minecraft version, with the newest loader for it")
	cmd.Flags().StringVar(&loaderVersion, "loader-version", "", "move the pack to this loader version, or latest")
	cmd.Flags().BoolVar(&drop, "drop-missing", false, "with new versions: remove entries that have no file for them")
	return cmd
}

func versionsText(p *printer, res app.VersionsResult) {
	changed := false
	for _, v := range []struct {
		name   string
		change app.VersionChange
	}{{"Minecraft", res.Minecraft}, {loader.Display(res.LoaderName), res.Loader}} {
		if v.change.From != v.change.To {
			changed = true
			p.line("%s %s -> %s", v.name, v.change.From, v.change.To)
		}
	}
	if !changed {
		p.line("The pack already has these versions")
		return
	}
	dropped := func(key string) bool { return slices.Contains(res.Dropped, key) }
	blocked := func(key string) bool {
		return slices.ContainsFunc(res.Blocked, func(b app.Blocked) bool { return b.Key == key })
	}
	var others []app.Change
	for _, c := range res.Changes {
		if c.Action != app.ActionRemoved || !dropped(c.Key) && !blocked(c.Key) {
			others = append(others, c)
		}
	}
	changeLines(p, others)
	for _, key := range res.Dropped {
		p.line("dropped  %s: no file for these versions", key)
	}
	for _, b := range res.Blocked {
		p.line("blocked  %s: %s", b.Key, b.Kind)
	}
}

func updateText(p *printer, res app.UpdateResult) {
	for _, s := range res.Skipped {
		p.line("skipped  %s: %s", s.Key, clean(s.Reason))
	}
	changeLines(p, res.Changes)
	if len(res.Changes) == 0 {
		p.line("Everything is up to date")
	}
}
