package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
)

func (r *runner) pairCommand() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "pair [key]",
		Short: "Find the counterpart file on the other platform",
		Args:  cobra.MaximumNArgs(1),
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			key := ""
			if len(args) > 0 {
				key = args[0]
			}
			res, warnings, err := d.Pair(ctx, r.env.Dir, key, file)
			return result(res, warnings, err, func(p *printer, res app.PairResult) {
				if len(res.Entries) == 0 {
					p.line("Nothing to pair")
				}
				for _, e := range res.Entries {
					p.line("%s: %s -> %s", e.Key, e.From, e.To)
				}
			})
		})
	}
	cmd.Flags().StringVar(&file, "file", "", "counterpart version or file ID, to pair by hand")
	return cmd
}
