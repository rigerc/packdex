package cli

import (
	"context"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
)

func (r *runner) whyCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "why <key>",
		Short: "Show why an entry is in the pack",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return r.doLocal(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
				res, warnings, err := d.Why(ctx, r.env.Dir, args[0])
				return result(res, warnings, err, func(p *printer, res app.WhyResult) {
					if res.Requested {
						p.line("%s: requested", res.Key)
					}
					for _, path := range res.Paths {
						p.line("%s", strings.Join(path, " -> "))
					}
				})
			})
		},
	}
}
