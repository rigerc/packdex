package cli

import (
	"bufio"
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
)

func (r *runner) initCommand() *cobra.Command {
	q := app.InitRequest{Dir: "", Name: "", Version: "", Minecraft: "", LoaderVersion: ""}
	cmd := &cobra.Command{
		Use:   "init [dir]",
		Short: "Start a new pack",
		Args:  cobra.MaximumNArgs(1),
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
			if r.env.Interactive && !r.yes && !r.json {
				r.askInit(&q)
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

// askInit prompts for what no flag gave. An empty answer keeps the default.
func (r *runner) askInit(q *app.InitRequest) {
	in := bufio.NewReader(r.env.Stdin)
	ask := func(label, fallback string, dst *string) {
		if *dst != "" {
			return
		}
		if fallback != "" {
			label += " [" + fallback + "]"
		}
		_, _ = fmt.Fprint(r.env.Stderr, label+": ")
		// At end of input the default stands and the command reports what is missing.
		answer, _ := in.ReadString('\n')
		*dst = strings.TrimSpace(answer)
		if *dst == "" {
			*dst = fallback
		}
	}
	ask("Pack name", filepath.Base(q.Dir), &q.Name)
	ask("Pack version", app.DefaultPackVersion, &q.Version)
	ask("Minecraft version", "", &q.Minecraft)
}
