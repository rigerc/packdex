package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

func (r *runner) importCommand() *cobra.Command {
	var to string
	cmd := &cobra.Command{
		Use:   "import [path]",
		Short: "Make a pack from a packdex archive, .mrpack, CurseForge zip or packwiz pack",
		Args:  r.exactArgsOrAsk(1),
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			if len(args) == 0 {
				picked, err := r.askPath(ctx, "Path of the packdex archive, .mrpack, CurseForge zip or packwiz pack")
				if err != nil {
					return Output{Data: nil, Text: nil, Warnings: nil}, err
				}
				args = []string{picked}
			}
			res, warnings, err := d.Import(ctx, app.ImportRequest{WorkDir: r.env.Dir, Source: args[0], To: to, Progress: r.progress()})
			if err != nil {
				return Output{Data: nil, Text: nil, Warnings: warnings}, err
			}
			return Output{
				Data: JSON[app.ImportResult]{res},
				Text: text(func(p *printer) {
					p.line("Imported %s %s into %s", res.Name, res.Version, res.Dir)
					p.line("%d mods, %d resource packs, %d shaders, %d files", res.Mods, res.ResourcePacks, res.Shaders, res.Files)
					if n := len(res.Unlocked); n > 0 {
						p.line("%d of them not locked yet", n)
					}
					key := res.NeedsKey
					if d.Platforms[model.CurseForge] != nil {
						key = nil // there is one
					}
					needsKeyText(p, key, res.Manual)
				}),
				Warnings: warnings,
			}, nil
		})
	}
	cmd.Flags().StringVar(&to, "to", "", "folder for the new pack (default: named after the pack)")
	return cmd
}
