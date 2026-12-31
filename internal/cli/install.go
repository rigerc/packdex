package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

func (r *runner) installCommand() *cobra.Command {
	q := app.InstallRequest{
		WorkDir: "", Source: "", To: "", Ref: "", Side: "", Frozen: false, Overwrite: false, Force: false, DryRun: false, Progress: nil,
	}
	var side string
	cmd := &cobra.Command{
		Use:   "install [git-url, folder or archive]",
		Short: "Install or update an instance or server",
		Long: "Install or update a game folder. Inside a pack folder the target is run/<side>,\n" +
			"or the folder last given with --to. With a Git URL, a pack folder or a\n" +
			"packdex archive the current folder is the target; a folder installed that way\n" +
			"updates with no argument.",
		Args: cobra.MaximumNArgs(1),
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			q.WorkDir, q.Side, q.Progress = r.env.Dir, model.Side(side), r.progress()
			if len(args) == 1 {
				q.Source = args[0]
			}
			res, warnings, err := d.Install(ctx, q)
			if err != nil {
				return Output{Data: nil, Text: nil, Warnings: warnings}, err
			}
			return Output{Data: JSON[app.InstallResult]{res}, Text: text(func(p *printer) { installText(p, res) }), Warnings: warnings}, nil
		})
	}
	f := cmd.Flags()
	f.StringVar(&q.To, "to", "", "game folder to install into")
	f.StringVar(&q.Ref, "ref", "", "tag, branch or commit of a Git source")
	f.StringVar(&side, "side", "", "client or server (default: as installed, else client)")
	f.BoolVar(&q.Frozen, "frozen", false, "fail instead of updating a stale lock")
	f.BoolVar(&q.Overwrite, "overwrite", false, "replace files you edited")
	f.BoolVar(&q.Force, "force", false, "accept declared incompatibilities and unmet loader or Minecraft requirements")
	f.BoolVar(&q.DryRun, "dry-run", false, "show what would change")
	return cmd
}

func installText(p *printer, res app.InstallResult) {
	if res.Interrupted {
		p.line("An interrupted install in %s would be finished first", res.Target)
		return
	}
	for _, a := range res.Actions {
		p.line("%-8s %s", a.Op, a.Path)
	}
	switch {
	case !res.Changed:
		p.line("No changes: %s is up to date (%s)", res.Target, res.Side)
	case res.DryRun:
		p.line("Dry run: %d changes to %s (%s)", len(res.Actions), res.Target, res.Side)
	default:
		p.line("Installed into %s (%s), %d changes", res.Target, res.Side, len(res.Actions))
	}
}
