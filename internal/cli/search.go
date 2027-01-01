package cli

import (
	"context"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

func (r *runner) searchCommand() *cobra.Command {
	var typ string
	var source string
	var limit int
	cmd := &cobra.Command{
		Use:   "search [query]",
		Short: "Search for projects that fit the pack",
		Args:  r.minArgsOrAsk(1),
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			switch model.Type(typ) {
			case model.TypeMod, model.TypeResourcePack, model.TypeShader:
			default:
				return Output{Data: nil, Text: nil, Warnings: nil}, &model.Error{Code: model.CodeUsage, Message: "--type must be mod, resourcepack or shader", Hint: "", Entries: nil, Err: nil}
			}
			if len(args) == 0 {
				picked, err := r.askText(ctx, askQuery)
				if err != nil {
					return Output{Data: nil, Text: nil, Warnings: nil}, err
				}
				args = []string{picked}
			}
			res, err := d.Search(ctx, r.env.Dir, app.SearchOptions{Query: strings.Join(args, " "), Type: model.Type(typ), Source: model.Source(source), Limit: limit})
			return result(res, nil, err, searchText)
		})
	}
	cmd.Flags().StringVar(&typ, "type", string(model.TypeMod), "mod, resourcepack or shader")
	cmd.Flags().StringVar(&source, "source", "", "modrinth, curseforge or github")
	cmd.Flags().IntVar(&limit, "limit", 10, "most results to show")
	return cmd
}

func ratingLine(p *printer, indent string, r *app.Rating) {
	if r == nil {
		p.line("%srating: unavailable", indent)
		return
	}
	p.line("%srating: %.1f (%d) - %s: %s", indent, r.Score, r.Count, r.Attribution, clean(r.URL))
}

func searchText(p *printer, res app.SearchResult) {
	if len(res.Hits) == 0 {
		p.line("No results")
	}
	for _, h := range res.Hits {
		p.line("%s  %s [%s]", clean(h.Slug), clean(h.Name), strings.Join(h.From, ", "))
		if h.Summary != "" {
			p.line("    %s", clean(h.Summary))
		}
		ratingLine(p, "    ", h.Rating)
	}
}
