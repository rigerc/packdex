package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
)

func (r *runner) pinCommand() *cobra.Command {
	var remove bool
	cmd := &cobra.Command{
		Use:   "pin [key] [version]",
		Short: "Hold an entry at one version",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return r.minArgsOrAsk(1)(cmd, args)
			}
			return cobra.RangeArgs(1, 2)(cmd, args)
		},
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			if len(args) == 0 {
				picked, err := r.pickPin(ctx, d, remove)
				if err != nil {
					return Output{Data: nil, Text: nil, Warnings: nil}, err
				}
				args = []string{picked}
			}
			version := ""
			if len(args) > 1 {
				version = args[1]
			}
			res, warnings, err := d.Pin(ctx, r.env.Dir, args[0], version, remove)
			return result(res, warnings, err, func(p *printer, res app.PinResult) {
				changeLines(p, res.Changes)
				if res.Pin == "" {
					p.line("%s is no longer pinned", res.Key)
				} else {
					p.line("%s is pinned to %s", res.Key, clean(res.Pin))
				}
			})
		})
	}
	cmd.Flags().BoolVar(&remove, "remove", false, "release the pin without changing the version")
	return cmd
}
