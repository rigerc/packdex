package cli

import (
	"context"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

func (r *runner) addCommand() *cobra.Command {
	var o app.AddOptions
	var typ, source, channel, side string
	var missing bool
	cmd := &cobra.Command{
		Use:   "add <ref...>",
		Short: "Add mods, resource packs or shaders",
		Long: "Add projects by slug, ID, mr: or cf: reference, Modrinth, CurseForge or GitHub URL,\n" +
			"direct https file URL, or the path of a local jar.\n\n" +
			"Without a reference and with prompts allowed, packdex asks what to look for and\n" +
			"which of the hits to add.\n\n" +
			"With --missing, name nothing: packdex looks for the projects that provide the mods\n" +
			"that jars in the pack need and it lacks. A project is added only after its file was\n" +
			"read and does bring the mod.",
		Args: func(cmd *cobra.Command, args []string) error {
			if missing {
				return cobra.NoArgs(cmd, args)
			}
			if r.mayAsk() && len(args) == 0 {
				return nil // the picker asks what to look for
			}
			return cobra.MinimumNArgs(1)(cmd, args)
		},
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			if len(args) == 0 && !missing && r.mayAsk() {
				// The search is for what fits the pack, so that comes first.
				if err := d.UsePack(r.env.Dir); err != nil {
					return Output{Data: nil, Text: nil, Warnings: nil}, err
				}
				picked, err := r.searchPick(ctx, d, model.Type(typ), model.Source(source))
				if err != nil {
					return Output{Data: nil, Text: nil, Warnings: nil}, err
				}
				args = picked
			}
			opts := o
			opts.Refs = args
			opts.Type, opts.Source = model.Type(typ), model.Source(source)
			opts.Channel, opts.Side = model.Channel(channel), model.Side(side)
			if r.mayAsk() {
				opts.Choose = r.choose(ctx)
			}
			if missing {
				res, warnings, err := d.AddMissing(ctx, r.env.Dir, opts)
				return result(res, warnings, err, addText)
			}
			res, warnings, err := d.Add(ctx, r.env.Dir, opts)
			return result(res, warnings, err, addText)
		})
	}
	f := cmd.Flags()
	f.StringVar(&typ, "type", "", "mod, resourcepack or shader")
	f.StringVar(&source, "source", "", "modrinth, curseforge or github; switches an existing entry")
	f.StringVar(&o.Pin, "pin", "", "exact version number, version ID or file ID")
	f.StringVar(&channel, "channel", "", "least stable release type: release, beta or alpha")
	f.StringVar(&side, "side", "", "override the side: both, client or server")
	f.BoolVar(&o.Optional, "optional", false, "players may turn it off")
	f.StringVar(&o.Asset, "asset", "", "GitHub: glob matching the release asset")
	f.StringVar(&o.Tag, "tag", "", "GitHub: release tag")
	f.BoolVar(&o.Force, "force", false, "accept declared incompatibilities and unmet loader or Minecraft requirements")
	f.BoolVar(&o.DryRun, "dry-run", false, "show what would change and write nothing")
	f.BoolVar(&missing, "missing", false, "add the projects that provide mods that jars in the pack need")
	return cmd
}

func addText(p *printer, res app.AddResult) {
	var named []string
	for _, e := range res.Entries {
		named = append(named, e.Key)
		switch e.Status {
		case app.StatusPresent:
			p.line("%s is already in the pack", e.Key)
		default:
			p.line("%-8s %s %s from %s, pairing %s", e.Status, e.Key, clean(e.Version), e.Source, e.Pairing)
		}
	}
	changeLines(p, slices.DeleteFunc(slices.Clone(res.Changes), func(c app.Change) bool { return slices.Contains(named, c.Key) }))
	for i, s := range res.Optional {
		if i > 0 && res.Optional[i-1].For == s.For {
			continue // listed with the first
		}
		var names []string
		for _, o := range res.Optional[i:] {
			if o.For == s.For {
				names = append(names, clean(o.Slug))
			}
		}
		p.line("optional for %s: %s", s.For, strings.Join(names, ", "))
	}
	for _, m := range res.Missing {
		needed := make([]string, len(m.NeededBy))
		for i, k := range m.NeededBy {
			needed[i] = clean(k)
		}
		switch len(m.Candidates) {
		case 0:
			p.line("missing mod %s, needed by %s: no project was found that provides it", clean(m.Mod), strings.Join(needed, ", "))
		default:
			var names []string
			for _, c := range m.Candidates {
				names = append(names, clean(c.Ref)+" ("+clean(c.Name)+")")
			}
			p.line("missing mod %s, needed by %s: add one of %s", clean(m.Mod), strings.Join(needed, ", "), strings.Join(names, ", "))
		}
	}
	if res.DryRun {
		p.line("Dry run: nothing was written")
	}
}
