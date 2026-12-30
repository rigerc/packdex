package cli

import (
	"context"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
)

func (r *runner) initCommand() *cobra.Command {
	q := app.InitRequest{Dir: "", Name: "", Version: "", Minecraft: "", LoaderVersion: ""}
	cmd := &cobra.Command{
		Use:   "init [dir]",
		Short: "Start a new pack",
		Long: "Start a new pack. With prompts allowed, packdex asks for what no flag gave, and\n" +
			"offers the Minecraft versions Mojang publishes and the NeoForge releases of the\n" +
			"chosen line to pick from.",
		Args: cobra.MaximumNArgs(1),
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return r.doLocal(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			q.Dir = filepath.Clean(r.env.Dir)
			if len(args) == 1 {
				q.Dir = args[0]
				if !filepath.IsAbs(q.Dir) {
					q.Dir = filepath.Join(r.env.Dir, q.Dir)
				}
			}
			if r.mayAsk() {
				// The Minecraft versions Mojang publishes are what the pick
				// offers; without them the version is asked as text.
				var versions []string
				if q.Minecraft == "" {
					versions, _ = d.MinecraftVersions(ctx)
				}
				if err := r.prompts().Init(ctx, d, &q, versions); err != nil {
					return Output{Data: nil, Text: nil, Warnings: nil}, err
				}
			}
			res, err := d.Init(ctx, q)
			if err != nil {
				return Output{Data: nil, Text: nil, Warnings: nil}, err
			}
			return Output{
				Data: JSON[app.InitResult]{res},
				Text: text(func(p *printer) {
					p.line("Created %s %s in %s (Minecraft %s, NeoForge %s)", res.Name, res.Version, res.Dir, res.Minecraft, res.LoaderVersion)
					if res.LoaderNotice != "" {
						p.line("Note: %s", res.LoaderNotice)
					}
				}),
				Warnings: nil,
			}, nil
		})
	}
	f := cmd.Flags()
	f.StringVar(&q.Name, "name", "", "pack name (default: the folder name)")
	f.StringVar(&q.Version, "pack-version", "", "pack version (default "+app.DefaultPackVersion+")")
	f.StringVar(&q.Minecraft, "minecraft", "", "Minecraft version, such as 1.21.1")
	f.StringVar(&q.LoaderVersion, "loader-version", "", "NeoForge version (default: the newest release for --minecraft)")
	return cmd
}
