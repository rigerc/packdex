package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
)

func (r *runner) updateCommand() *cobra.Command {
	var check, force bool
	cmd := &cobra.Command{
		Use:   "update [key...]",
		Short: "Move entries to their newest versions",
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			res, warnings, err := d.Update(ctx, r.env.Dir, args, check, force)
			return result(res, warnings, err, updateText)
		})
	}
	cmd.Flags().BoolVar(&check, "check", false, "only list updates; exit 7 when there are any")
	cmd.Flags().BoolVar(&force, "force", false, "accept declared incompatibilities and unmet loader or Minecraft requirements")
	return cmd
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
