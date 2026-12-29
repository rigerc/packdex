package cli

import (
	"context"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
)

func (r *runner) rmCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "rm <key...>",
		Aliases: []string{"remove"},
		Short:   "Remove entries and the dependencies nothing else needs",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
				res, warnings, err := d.Remove(ctx, r.env.Dir, args)
				return result(res, warnings, err, func(p *printer, res app.RemoveResult) {
					changeLines(p, res.Changes)
					for _, k := range res.Kept {
						p.line("%s stays as a dependency of %s", k.Key, strings.Join(k.NeededBy, ", "))
					}
				})
			})
		},
	}
}
