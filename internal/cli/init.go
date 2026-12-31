package cli

import (
	"context"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/loader"
)

func (r *runner) initCommand() *cobra.Command {
	q := app.InitRequest{Dir: "", Name: "", Version: "", Minecraft: "", Loader: "", LoaderVersion: ""}
	cmd := &cobra.Command{
		Use:   "init [dir]",
		Short: "Start a new pack",
		Long: "Start a new pack. With prompts allowed, packdex asks for what no flag gave, and\n" +
			"offers the loaders, the Minecraft versions Mojang publishes and the loader's\n" +
			"releases to pick from.",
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
				if err := r.prompts().Init(ctx, d, &q); err != nil {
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
					p.line("Created %s %s in %s (Minecraft %s, %s %s)", res.Name, res.Version, res.Dir, res.Minecraft,
						loader.Display(res.Loader), res.LoaderVersion)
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
	f.StringVar(&q.Loader, "loader", "", "mod loader: neoforge, fabric or quilt (default "+loader.Default+")")
	f.StringVar(&q.LoaderVersion, "loader-version", "", "loader version (default: the newest release for --minecraft)")
	_ = cmd.RegisterFlagCompletionFunc("loader", cobra.FixedCompletions(loaderNames(), cobra.ShellCompDirectiveNoFileComp))
	return cmd
}

func loaderNames() []string {
	var out []string
	for _, l := range loader.All() {
		out = append(out, l.Name())
	}
	return out
}
