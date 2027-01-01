package view

import (
	"context"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/view/kit"
)

// updateCheck is what an update would do.
type updateCheck struct {
	Result   app.UpdateResult
	Warnings []model.Warning
	Err      error
}

// updateDialog shows the updates there are, for one entry or for the whole pack,
// and makes them when asked.
func (au *authoring) updateDialog() {
	ui.Dialog(au.updateOpen, func(panel ui.Element) {
		panel.Style(s.Width(620), s.MaxWidth(s.Fill))
		keys := splitKeys(au.updateKeys.Peek())
		check := ui.NewAsync[struct{}, updateCheck](nil, func(ctx context.Context, _ struct{}) (updateCheck, error) {
			if au.a.Engine == nil {
				return updateCheck{}, nil
			}
			res, warnings, err := au.a.Engine.Update(ctx, au.dir, keys, true, false)
			return updateCheck{Result: res, Warnings: warnings, Err: err}, nil
		})
		title := au.name()
		switch len(keys) {
		case 0:
			title = au.name()
		case 1:
			title = au.nameOf(keys[0])
		default:
			title = fmt.Sprintf("%d entries", len(keys))
		}
		count := func() int { return len(check.Get().Result.Changes) }

		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			kit.DialogTitle("Update " + title)
			ui.Loading(func() { kit.Busy("Looking for updates…") }, func() {
				ui.Dynamic(func() {
					c := check.Get()
					if c.Err != nil {
						kit.ErrorBlock(func() kit.Problem { return kit.ProblemOf(c.Err) })
						return
					}
					ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(room(330, 120, 320))).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							ui.Show(len(c.Result.Changes) == 0, func() {
								ui.Text("Everything is up to date.").Style(s.TextColor(s.Palette.TextMuted))
							}, func() {
								ui.Text("These move to their newest files").Style(s.FontWeight(s.Semibold))
								kit.ChangeList(func() []app.Change { return c.Result.Changes })
							})
							for _, sk := range c.Result.Skipped {
								ui.Text(au.nameOf(sk.Key)+" stays: "+sk.Reason).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.TextMuted))
							}
							for _, w := range c.Warnings {
								ui.Text(w.Message).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.Warning))
							}
						})
					})
				})
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Button("New Minecraft or loader version…").OnClick(func() {
					au.updateOpen.Set(false)
					au.versionsOpen.Set(true)
				})
				// Together, and at the end of the line also when large text puts them on
				// one of their own.
				ui.Row().Style(s.Grow(1), s.Shrink(0), s.Gap(8), s.Justify(s.End)).Children(func() {
					ui.Button("Close").OnClick(func() { au.updateOpen.Set(false) })
					ui.PrimaryButton(func() string { return withCount("Update", count()) }).Disabled(func() bool {
						c := check.Get()
						return c.Err != nil || len(c.Result.Changes) == 0
					}).OnClick(func() {
						c := check.Peek()
						if c.Err != nil || len(c.Result.Changes) == 0 {
							return
						}
						au.updateOpen.Set(false)
						au.submitUpdate(keys)
					})
				})
			})
		})
	})
}

// versionLists is the versions to choose from.
type versionLists struct {
	Versions []string
	Err      error
}

// versionsKey is a question to ask about new versions. Again counts the
// questions; zero is none yet.
type versionsKey struct {
	Minecraft string
	Loader    string
	Drop      bool
	Again     int
}

// versionsCheck answers a versionsKey.
type versionsCheck struct {
	Key      versionsKey
	Result   app.VersionsResult
	Warnings []model.Warning
	Err      error
}

// versionsRequest is what moves the pack from its versions to the chosen ones.
// A version that is the pack's own is left out, so that it is not asked for.
func versionsRequest(ov app.OverviewResult, minecraft, loader string, drop bool) app.VersionsRequest {
	q := app.VersionsRequest{LoaderVersion: loader, DropMissing: drop}
	if minecraft != ov.Minecraft {
		q.Minecraft = minecraft
	}
	return q
}

// withCurrent is the versions with the one the pack has first, whether or not
// the list has it.
func withCurrent(current string, versions []string) []string {
	out := []string{current}
	for _, v := range versions {
		if v != current {
			out = append(out, v)
		}
	}
	return out
}

// versionsDialog moves the pack to another Minecraft or loader version, after
// showing what that does to every entry.
func (au *authoring) versionsDialog() {
	ui.Dialog(au.versionsOpen, func(panel ui.Element) {
		panel.Style(s.Width(660), s.MaxWidth(s.Fill))
		ov := au.overview()
		minecraft := ui.NewSignal(ov.Minecraft)
		loader := ui.NewSignal(ov.Loader.Version)
		drop := ui.NewSignal(false)
		ask := ui.NewSignal(versionsKey{})

		minecrafts := ui.NewAsync[struct{}, versionLists](nil, func(ctx context.Context, _ struct{}) (versionLists, error) {
			if au.a.Engine == nil {
				return versionLists{}, nil
			}
			v, err := au.a.Engine.MinecraftVersions(ctx)
			return versionLists{Versions: v, Err: err}, nil
		})
		loaders := ui.NewAsync(minecraft.Get, func(ctx context.Context, m string) (versionLists, error) {
			if au.a.Engine == nil {
				return versionLists{}, nil
			}
			v, err := au.a.Engine.LoaderVersions(ctx, ov.Loader.Name, m)
			return versionLists{Versions: v, Err: err}, nil
		})
		// A new Minecraft version needs its own loader; the newest is the start.
		ui.Watch(minecraft.Get, func(m, _ string) {
			if m == ov.Minecraft {
				loader.Set(ov.Loader.Version)
			} else {
				loader.Set(app.LatestLoader)
			}
		})
		check := ui.NewAsync(ask.Get, func(ctx context.Context, k versionsKey) (versionsCheck, error) {
			if k.Again == 0 || au.a.Engine == nil {
				return versionsCheck{Key: k}, nil
			}
			q := versionsRequest(ov, k.Minecraft, k.Loader, k.Drop)
			q.WorkDir, q.Check = au.dir, true
			res, warnings, err := au.a.Engine.UpdateVersions(ctx, q)
			return versionsCheck{Key: k, Result: res, Warnings: warnings, Err: err}, nil
		})
		asked := func() versionsKey {
			return versionsKey{Minecraft: minecraft.Get(), Loader: loader.Get(), Drop: drop.Get(), Again: ask.Get().Again}
		}
		// What the dialog shows now has been checked, and can be done.
		canApply := func() bool {
			c := check.Get()
			if c.Key.Again == 0 || c.Key != asked() || c.Err != nil {
				return false
			}
			r := c.Result
			return r.Minecraft.From != r.Minecraft.To || r.Loader.From != r.Loader.To
		}

		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			kit.DialogTitle("New versions for " + au.name())
			ui.Text(fmt.Sprintf("Now Minecraft %s with %s. Every entry is resolved again for the new versions, and nothing is written until you apply.", ov.Minecraft, loaderLabel(ov))).
				Style(kit.Size(kit.Caption), s.TextColor(s.Palette.TextMuted))
			ui.Loading(func() { kit.Busy("Reading the versions…") }, func() {
				ui.Dynamic(func() {
					l := minecrafts.Get()
					if l.Err != nil {
						ui.Text("The list of Minecraft versions did not load: "+l.Err.Error()).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.Warning))
					}
					ui.Field("Minecraft", func() { ui.Select(minecraft, withCurrent(ov.Minecraft, l.Versions)) })
				})
				ui.Field(loaderName(ov.Loader.Name), func() {
					ui.Select(loader, func() []string {
						return append([]string{app.LatestLoader}, withCurrent(ov.Loader.Version, loaders.Get().Versions)...)
					})
				})
			})
			ui.Checkbox(drop, "Drop entries that have no file for the new versions")
			ui.Row().Children(func() {
				ui.Button("Check what this does").OnClick(func() {
					ask.Set(versionsKey{Minecraft: minecraft.Get(), Loader: loader.Get(), Drop: drop.Get(), Again: ask.Peek().Again + 1})
				})
			})

			ui.Dynamic(func() {
				if ask.Get().Again == 0 {
					return
				}
				ui.Loading(func() { kit.Busy("Resolving every entry…") }, func() {
					ui.Dynamic(func() { au.versionsResult(check.Get(), asked) })
				})
			})

			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").OnClick(func() { au.versionsOpen.Set(false) })
				ui.PrimaryButton("Apply").Disabled(func() bool { return !canApply() }).OnClick(func() {
					if !canApply() {
						return
					}
					q := versionsRequest(ov, minecraft.Peek(), loader.Peek(), drop.Peek())
					au.versionsOpen.Set(false)
					au.submitVersions(q)
				})
			})
		})
	})
}

// versionsResult shows what moving the pack would do, or what is in the way.
func (au *authoring) versionsResult(c versionsCheck, asked func() versionsKey) {
	if c.Key != asked() {
		ui.Text("Choose Check again: the versions changed.").Style(s.TextColor(s.Palette.TextMuted))
		return
	}
	r := c.Result
	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(room(430, 80, 240))).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			if r.Minecraft.From != r.Minecraft.To {
				ui.Text("Minecraft " + r.Minecraft.From + " → " + r.Minecraft.To).Style(s.FontWeight(s.Semibold))
			}
			if r.Loader.From != r.Loader.To {
				ui.Text(loaderName(r.LoaderName) + " " + r.Loader.From + " → " + r.Loader.To).Style(s.FontWeight(s.Semibold))
			}
			if c.Err != nil {
				kit.ErrorBlock(func() kit.Problem { return kit.ProblemOf(c.Err) })
			} else if r.Minecraft.From == r.Minecraft.To && r.Loader.From == r.Loader.To {
				ui.Text("The pack is at these versions already.").Style(s.TextColor(s.Palette.TextMuted))
			}
			for _, b := range r.Blocked {
				ui.Text(fmt.Sprintf("In the way: %s (%s): %s", au.nameOf(b.Key), b.Kind, b.Reason)).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.Warning))
			}
			if len(r.Dropped) > 0 {
				ui.Text("Dropped: "+strings.Join(slices.Clone(r.Dropped), ", ")).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.Danger))
			}
			if len(r.Changes) > 0 {
				kit.ChangeList(func() []app.Change { return r.Changes })
			}
			for _, w := range c.Warnings {
				ui.Text(w.Message).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.Warning))
			}
		})
	})
}
