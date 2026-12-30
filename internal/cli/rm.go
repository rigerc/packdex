package cli

import (
	"context"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
)

func (r *runner) rmCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "rm [key...]",
		Aliases: []string{"remove"},
		Short:   "Remove entries and the dependencies nothing else needs",
		Args:    r.minArgsOrAsk(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
				if len(args) == 0 {
					keys, err := r.pickKeys(ctx, d)
					if err != nil {
						return Output{Data: nil, Text: nil, Warnings: nil}, err
					}
					if len(keys) == 0 {
						return Output{
							Data: JSON[app.RemoveResult]{app.RemoveResult{Removed: []string{}, Kept: []app.Kept{}, Changes: []app.Change{}}},
							Text: text(func(p *printer) { p.line("Nothing was removed") }),
						}, nil
					}
					args = keys
				}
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
