package cli

import (
	"context"
	"maps"
	"slices"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
)

func (r *runner) infoCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "info [mod]",
		Short: "Describe a project",
		Args:  r.exactArgsOrAsk(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
				if len(args) == 0 {
					picked, err := r.pickProject(ctx, d)
					if err != nil {
						return Output{Data: nil, Text: nil, Warnings: nil}, err
					}
					args = []string{picked}
				}
				res, err := d.Info(ctx, r.env.Dir, args[0])
				return result(res, nil, err, infoText)
			})
		},
	}
}

func infoText(p *printer, res app.InfoResult) {
	p.line("%s (%s, %s)", clean(res.Name), clean(res.Slug), res.Type)
	if res.Summary != "" {
		p.line("%s", clean(res.Summary))
	}
	license := res.License
	if license == "" {
		license = "unknown"
	}
	p.line("license: %s", clean(license))
	for _, s := range slices.Sorted(maps.Keys(res.Pages)) {
		p.line("%s: %s", s, clean(res.Pages[s]))
	}
	if res.Archived {
		p.line("archived: yes")
	}
	if res.InPack != nil {
		p.line("in pack: %s %s from %s, pairing %s", res.InPack.Key, clean(res.InPack.Version), res.InPack.Source, res.InPack.Pairing)
	}
	ratingLine(p, "", res.Rating)
	if !res.ModDexAvailable {
		p.line("disclosures: unavailable")
		p.line("delisted: unavailable")
		return
	}
	if res.Delisted != nil && *res.Delisted {
		p.line("delisted: yes")
	}
	if len(res.Disclosures) == 0 {
		p.line("disclosures: none listed")
	}
	for _, x := range res.Disclosures {
		p.line("disclosure: %s: %s", clean(x.Kind), clean(x.Text))
	}
}
