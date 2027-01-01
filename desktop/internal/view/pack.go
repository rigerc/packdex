package view

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/library"
	"github.com/rigerc/packdex/desktop/internal/tasks"
	"github.com/rigerc/packdex/desktop/internal/view/kit"
)

// The size of the details of an entry until the user drags the divider, and the
// room that each side of it keeps.
const (
	detailsWidth, detailsHeight       = 300, 160
	minDetailsWidth, minDetailsHeight = 240, 64
	minListWidth, minListHeight       = 320, 80
)

// wideContent is the width of the window from which the details have room beside
// the list, and not below it.
const wideContent = 1040

// whyData is what needs an entry.
type whyData struct {
	Key      string
	Result   app.WhyResult
	Warnings []model.Warning
	Err      error
	Loaded   bool
}

// content is the screen of one pack: what it has, and how the list of it shows.
type content struct {
	a   *App
	au  *authoring
	dir string

	list *ui.Async[library.PackListResult]
	why  *ui.Async[whyData]

	tab    *ui.Signal[int] // tabContent or tabGame
	query  *ui.Signal[string]
	typ    *ui.Signal[int]    // an index of entryTypes
	order  *ui.Signal[string] // one of entryOrders
	chosen *ui.Set[string]    // keys of entries selected for bulk actions
}

// The tabs of a pack.
const (
	tabContent = iota
	tabGame
)

// contentScreen shows a pack: its banner, and its entries or its game.
func (a *App) contentScreen(l *launch, game *ui.Async[gameInfo]) {
	dir, rev := l.nav.Get(), a.Library.Revision
	first := tabContent
	if l.gamePack.Peek() == dir {
		first = tabGame
	}
	c := &content{
		a: a, au: nil, dir: dir, list: nil, why: nil,
		tab: ui.NewSignal(first), query: ui.NewSignal(""), typ: ui.NewSignal(0), order: ui.NewSignal(entryOrders[0]), chosen: ui.NewSet[string](),
	}
	c.list = ui.NewAsync(func() string {
		return dir + "\x00" + fmt.Sprint(rev.Get())
	}, func(context.Context, string) (library.PackListResult, error) {
		return a.Library.LoadList(dir, false), nil
	})
	c.why = ui.NewAsync(func() [2]string {
		return [2]string{c.selectedKey(), fmt.Sprint(rev.Get())}
	}, func(_ context.Context, k [2]string) (whyData, error) {
		if k[0] == "" {
			return whyData{}, nil
		}
		wr, ww, err := a.Library.LoadWhy(dir, k[0])
		return whyData{Key: k[0], Result: wr, Warnings: ww, Err: err, Loaded: true}, nil
	})
	c.au = a.newAuthoring(dir, func(key string) (app.ListEntry, bool) {
		return findEntry(c.list.Peek().List.Entries, key)
	})
	c.au.entries = func() []app.ListEntry {
		return c.list.Peek().List.Entries
	}
	c.au.afterRemove = func(keys []string) {
		for _, k := range keys {
			c.chosen.Delete(k)
		}
	}

	// Play turns to the game from anywhere, and the tabs do by hand.
	ui.Watch(c.tab.Get, func(now, _ int) {
		if now == tabGame {
			l.gamePack.Set(dir)
		} else if l.gamePack.Peek() == dir {
			l.gamePack.Set("")
		}
	})
	ui.Watch(l.gamePack.Get, func(now, _ string) {
		if now == dir {
			c.tab.Set(tabGame)
		}
	})

	// The lists of a pack are on a panel of their own, set into the window.
	panel := s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(12), s.Overflow(s.Clip),
	)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Padding(8, 8, 8, 0)).Children(func() {
		ui.Column().Style(panel).Children(func() {
			c.banner(l)
			a.problemBanner(s.Padding(12, 16, 4, 16))
			// What cannot be read cannot be changed either.
			ui.Show(func() bool {
				_ = a.Library.Packs.Get()
				p, _ := a.packByDir(dir)
				return p.Err == nil
			}, c.tabs)
			ui.Divider()
			c.au.dialogs()
			ui.Show(func() bool { return c.tab.Get() == tabGame }, func() { a.gamePane(dir, game) }, c.contentPane)
		})
	})
}

// crashStrip points at the crash of the last game until the user has looked at it
// or dismisses it.
func (c *content) crashStrip() {
	a := c.a
	unseen := func() bool {
		mark, ok := a.crashes.Get()[c.dir]
		return ok && a.seenCrashes.Get()[c.dir] != mark
	}
	ui.Show(unseen, func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(10, 16, 0, 16), s.Gap(8), s.Align(s.Center), s.Shrink(0)).Children(func() {
			ui.Icon(kit.IconWarning).Style(s.Width(kit.Scaled(18)), s.Height(kit.Scaled(18)), s.Shrink(0), s.TextColor(s.Palette.Danger))
			ui.Text(func() string { return crashLine(a.crashes.Get()[c.dir]) }).
				Style(s.Grow(1), s.MinWidth(0), s.MaxLines(2), s.TextColor(s.Palette.Danger)).TooltipTruncated()
			ui.Button("See why").OnClick(func() { c.tab.Set(tabGame) })
			ui.Button("Dismiss").OnClick(func() { a.seeCrash(c.dir) })
		})
	})
}

func crashLine(mark crashMark) string {
	if mark.Reason == "" {
		return "The last game crashed."
	}
	return "The last game crashed: " + mark.Reason
}

// contentPane is what the pack has, with the controls that narrow it.
func (c *content) contentPane() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		c.crashStrip()
		c.au.taskStrip()
		ui.Loading(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
				ui.Spinner().Label("Loading the pack")
				ui.Text("Loading the pack…").Style(kit.Muted)
			})
		}, func() {
			// Outside of what is made anew with the list, so that a change of the
			// pack does not take the focus from the field.
			ui.Show(func() bool { return len(c.list.Get().List.Entries) > 0 }, c.filters)
			ui.Dynamic(c.body)
		})
	})
}

// banner names the pack over its colors, and has the button that starts it.
func (c *content) banner(l *launch) {
	a := c.a
	ui.Dynamic(func() {
		_ = a.Library.Packs.Get() // a change of the pack may be of its name
		p, ok := a.packByDir(c.dir)
		if !ok {
			p = library.PackInfo{Dir: c.dir}
		}
		name, running := p.DisplayName(), a.running.Has(c.dir)
		tone, state := a.stateOf(p)
		kit.Hero(name).Style(s.Width(s.Fill), s.Padding(18, 16), s.Gap(14), s.Align(s.Center), s.Shrink(0)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(name).Style(kit.Size(kit.Display), s.FontWeight(s.Bold), s.LetterSpacing(-0.5), s.SingleLine(true)).Role(ui.RoleHeading).TooltipTruncated()
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					if line := versionsLine(p.Overview); line != "" {
						ui.Text(line).Style(s.SingleLine(true)).TooltipTruncated()
					}
					if ok && tone != kit.Good {
						kit.Status(tone, state)
					}
				})
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Shrink(0)).Children(func() {
				switch {
				case running:
					kit.HeroPlay(kit.IconStop, "Stop game").OnClick(func() { a.stopGame(c.dir, name) })
				case p.Err == nil:
					kit.HeroPlay(kit.IconPlay, "Play").Disabled(func() bool { return a.starting(c.dir) }).
						OnClick(func() { a.requestPlay(l, c.dir, name, tasks.KindPlay, "", ownLauncher) })
				}
				kit.HeroButton("More").Tooltip("More").Children(func() { ui.Icon(kit.IconMore) }).
					Menu(func(m *ui.Menu) { c.packItems(m, l, p) })
			})
		})
	})
}

// packItems are what can be done with the pack as a whole.
func (c *content) packItems(m *ui.Menu, l *launch, p library.PackInfo) {
	if p.Err == nil {
		c.a.playItems(m, l, c.dir, p.DisplayName())
		m.Separator()
		m.Item("New versions…").OnClick(func() { c.au.versionsOpen.Set(true) })
		m.Item("Pack settings…").OnClick(func() { c.au.settingsOpen.Set(true) })
		m.Separator()
	}
	m.Item("Open pack folder").OnClick(func() { c.a.openPath(c.dir) })
}

// versionsLine says which version of the pack is for which game.
func versionsLine(ov app.OverviewResult) string {
	var parts []string
	if ov.Version != "" {
		parts = append(parts, ov.Version)
	}
	if ov.Minecraft != "" {
		parts = append(parts, "Minecraft "+ov.Minecraft)
	}
	if ov.Loader.Name != "" {
		parts = append(parts, loaderLabel(ov))
	}
	return strings.Join(parts, " · ")
}

// entryTypes are the types of entries that the list can be limited to, after all
// of them.
var entryTypes = []model.Type{"", model.TypeMod, model.TypeResourcePack, model.TypeShader}

// tabs choose between the content and the game, beside what changes the content.
func (c *content) tabs() {
	ui.Row().Style(s.Width(s.Fill), s.Padding(8, 16), s.Gap(8), s.Align(s.Center), s.Wrap(true), s.Shrink(0)).Children(func() {
		ui.Segmented(c.tab, "Content", "Game").Label("Show").Style(s.Shrink(0))
		ui.Spacer()
		ui.Show(func() bool { return c.tab.Get() == tabContent }, func() {
			ui.Row().Style(s.Gap(8), s.Shrink(0)).Children(func() {
				kit.WithIcon(ui.Button(""), kit.IconUpdate, "Update all…").OnClick(func() { c.au.updateEntry("") })
				kit.WithIcon(ui.PrimaryButton(""), kit.IconPlus, "Add…").OnClick(func() { c.au.addOpen.Set(true) })
			})
		})
	})
}

// filters narrow the list, and sort it.
func (c *content) filters() {
	ui.Row().Style(s.Width(s.Fill), s.Padding(10, 16, 4, 16), s.Gap(8), s.Align(s.Center), s.Wrap(true), s.Shrink(0)).Children(func() {
		ui.Segmented(c.typ, "All", "Mods", "Resource packs", "Shaders").Label("Type").Style(s.Shrink(0))
		ui.SearchField(c.query).Placeholder("Filter").Label("Filter entries").Style(s.Grow(1), s.Width(100), s.MinWidth(100))
	})
}

// shown are the entries that the list shows, in its order.
func (c *content) shown() []app.ListEntry {
	return orderEntries(filterEntries(c.list.Get().List.Entries, c.query.Get(), entryTypes[c.typ.Get()]), c.order.Get())
}

// selectedKey is the one entry selected, or "" when none or several are.
func (c *content) selectedKey() string {
	entries := c.selectedEntries()
	if len(entries) != 1 {
		return ""
	}
	return entries[0].Key
}

func (c *content) selectedKeys() []string {
	keys := c.chosen.Keys()
	slices.Sort(keys)
	return keys
}

func (c *content) selectedEntries() []app.ListEntry {
	entries := c.list.Peek().List.Entries
	out := make([]app.ListEntry, 0, c.chosen.Len())
	for _, k := range c.selectedKeys() {
		if e, ok := findEntry(entries, k); ok {
			out = append(out, e)
		}
	}
	return out
}

func (c *content) clearSelection() { c.chosen.Clear() }

func (c *content) selectedEditableKeys() []string {
	out := make([]string, 0)
	for _, e := range c.selectedEntries() {
		if editable(e) {
			out = append(out, e.Key)
		}
	}
	return out
}

func (c *content) selectedUpdatableKeys() []string {
	out := make([]string, 0)
	for _, e := range c.selectedEntries() {
		if e.Locked {
			out = append(out, e.Key)
		}
	}
	return out
}

// body is the list and the details, or why the pack cannot be read.
func (c *content) body() {
	res := c.list.Get()
	if res.Err != nil {
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			kit.ErrorBlock(func() kit.Problem { return kit.ProblemOf(res.Err) })
		})
		return
	}
	// No taller than the room there is, however long the list in it.
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		if len(res.Warnings) > 0 {
			ui.Column().Style(s.Padding(12, 16, 0, 16), s.Gap(4)).Children(func() {
				for _, w := range res.Warnings {
					ui.Text(w.Message).Style(s.TextColor(s.Palette.Warning))
				}
			})
		}
		window := ui.Current().Size()
		wide := ui.NewMemo(func() bool { return window.Get().Width >= wideContent })
		ui.Dynamic(func() {
			fill := s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0))
			if wide.Get() {
				ui.Split(c.a.detailsWidth, c.entries, c.details).Second().Label("Width of the details").
					Limits(ui.SplitLimits{FirstMin: minListWidth, SecondMin: minDetailsWidth}).Style(fill)
				return
			}
			// Here the list needs the room, so the details come with a choice.
			ui.SplitVertical(c.a.detailsHeight, c.entries, c.details).Second().Label("Height of the details").
				Collapsed(func() bool { return c.chosen.Len() == 0 }).
				Limits(ui.SplitLimits{FirstMin: minListHeight, SecondMin: minDetailsHeight}).Style(fill)
		})
	})
}

// entries is the list of what the pack has.
func (c *content) entries() {
	shown := ui.NewMemoFunc(c.shown, nil)
	all := len(c.list.Peek().List.Entries) // body makes this anew with the list
	if all == 0 {
		kit.Empty(kit.IconPackOpen, "Nothing in this pack yet", "Add mods, resource packs and shaders from Modrinth and CurseForge.", nil)
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(4, 8, 4, 16), s.Align(s.Center), s.Shrink(0)).Children(func() {
			ui.Text(func() string { return countLine(len(shown.Get()), all, "entry", "entries") }).Style(kit.Size(kit.Caption), kit.Muted, s.SingleLine(true))
			ui.Spacer()
			ui.Button("").Label("Sort").Tooltip("Sort").
				Style(kit.Size(kit.Caption), kit.Muted, s.Background(s.Palette.Background), s.BorderWidth(0), s.Padding(2, 8), s.Hover(s.Background(s.Palette.Surface))).
				Children(func() {
					ui.Text(func() string { return "Sorted by " + c.order.Get() }).Style(s.NoWrap(true))
					ui.Icon(kit.IconChevronDown).Style(s.Width(kit.Scaled(12)), s.Height(kit.Scaled(12)), s.Shrink(0))
				}).
				Menu(func(m *ui.Menu) {
					for _, by := range entryOrders {
						m.Item("By " + by).Checked(c.order.Peek() == by).OnClick(func() { c.order.Set(by) })
					}
				})
		})
		c.selectionBar()
		ui.Show(func() bool { return len(shown.Get()) == 0 }, c.noMatch, func() {
			list := ui.List(shown, func(e app.ListEntry) string { return e.Key }, c.row)
			// The details may open over the row that was chosen.
			ui.Watch(func() string { return strings.Join(c.selectedKeys(), "\x00") }, func(_, _ string) {
				selected := c.selectedKeys()
				if len(selected) != 1 {
					return
				}
				key := selected[0]
				ui.AfterFrame(func() {
					if i := slices.IndexFunc(shown.Peek(), func(e app.ListEntry) bool { return e.Key == key }); i >= 0 {
						list.ScrollTo(i, 0)
					}
				})
			})
			list.SelectMany(c.chosen).Toggles().SelectionColor(s.Palette.SurfacePressed).RowLabel(entryName).
				Label("Content").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0))
		})
	})
}

func (c *content) selectionBar() {
	ui.Show(func() bool { return len(c.selectedEntries()) > 0 }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 16), s.Gap(8), s.Align(s.Center), s.Wrap(true), s.Shrink(0),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(8)).Children(func() {
			ui.Text(func() string {
				n := len(c.selectedEntries())
				if n == 1 {
					return "1 entry selected"
				}
				return fmt.Sprintf("%d entries selected", n)
			}).Style(s.FontWeight(s.Medium))
			ui.Spacer()
			ui.Button("Update selected").Disabled(func() bool { return len(c.selectedUpdatableKeys()) == 0 }).OnClick(func() {
				keys := c.selectedUpdatableKeys()
				if len(keys) == 0 {
					return
				}
				c.au.updateEntries(keys)
			})
			kit.DangerButton("Remove selected").Disabled(func() bool { return len(c.selectedEditableKeys()) == 0 }).OnClick(func() {
				keys := c.selectedEditableKeys()
				if len(keys) == 0 {
					return
				}
				c.au.askRemove(keys)
			})
			ui.Button("Clear selection").OnClick(c.clearSelection)
		})
	})
}

func (c *content) selectionDetails() {
	entries := c.selectedEntries()
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(func() string {
				n := len(c.selectedEntries())
				if n == 1 {
					return "1 entry selected"
				}
				return fmt.Sprintf("%d entries selected", n)
			}).Style(kit.Size(kit.Section), s.FontWeight(s.Semibold)).Role(ui.RoleHeading)
			ui.Text("Use the bar above the list to update or remove the selected entries.").Style(kit.Size(kit.Caption), kit.Muted)
		})
		ui.Button("").Label("Clear selection").Tooltip("Clear selection").OnClick(c.clearSelection).
			Style(s.Shrink(0), s.Padding(6), s.BorderWidth(0), s.Background(s.Palette.Background), s.Hover(s.Background(s.Palette.Surface))).
			Children(func() { ui.Icon(kit.IconClose) })
	})
	locked, editableCount, deps := 0, 0, 0
	for _, e := range entries {
		if e.Locked {
			locked++
		}
		if editable(e) {
			editableCount++
		} else {
			deps++
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		fact("Selected", fmt.Sprintf("%d", len(entries)))
		fact("Can update", fmt.Sprintf("%d", locked))
		fact("Can remove", fmt.Sprintf("%d", editableCount))
		if deps > 0 {
			fact("Dependencies", fmt.Sprintf("%d (not removable)", deps))
		}
	})
	if len(entries) > 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, entryName(e))
		}
		slices.Sort(names)
		fact("Entries", strings.Join(names, ", "))
	}
}

func (c *content) noMatch() {
	ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(func() string {
			if q := strings.TrimSpace(c.query.Get()); q != "" {
				return "Nothing matches “" + q + "”."
			}
			return "The pack has none of these."
		}).Style(kit.Muted)
		ui.Button("Show everything").OnClick(func() {
			c.query.Set("")
			c.typ.Set(0)
		})
	})
}

// countLine says how many things show, and of how many.
func countLine(shown, all int, one, many string) string {
	what := many
	if all == 1 {
		what = one
	}
	if shown != all {
		return fmt.Sprintf("%d of %d %s", shown, all, what)
	}
	return fmt.Sprintf("%d %s", all, what)
}

// The columns of an entry after its name, at the usual text size, and the width
// of the window from which there is room for them.
const (
	entryLineWidth    = 150
	entryVersionWidth = 160
	columnEntries     = 800
)

// row shows an entry: what it is, where it is from, and its version. Larger text
// has where it is from under the name.
func (c *content) row(e app.ListEntry, r ui.ListRow) {
	r.Element().ContextMenu(func(m *ui.Menu) { c.au.entryItems(m, e) })
	win := ui.Current()
	columns := ui.NewMemo(func() bool { return win.Size().Get().Width >= columnEntries*kit.TextScale(win) })
	line := func(style ...s.Attr) {
		ui.Text(entryLine(e)).Style(kit.Size(kit.Caption), kit.Muted, s.SingleLine(true)).Style(style...).TooltipTruncated()
	}
	scaled := func(width float32) func() float32 { return func() float32 { return width * kit.TextScale(win) } }
	ui.Row().Style(s.Width(s.Fill), s.Padding(6, 16), s.Gap(10), s.Align(s.Center)).Children(func() {
		kit.Letter(entryName(e), 24)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(entryName(e)).Style(s.FontWeight(s.Medium), s.SingleLine(true)).TooltipTruncated()
				for _, b := range entryBadges(e) {
					kit.Status(b.tone, b.text)
				}
			})
			ui.Show(func() bool { return !columns.Get() }, func() { line() })
		})
		ui.Show(columns.Get, func() { line(s.Width(scaled(entryLineWidth)), s.Shrink(0)) })
		ui.Text(e.Version).Style(kit.Size(kit.Caption), kit.Muted, s.SingleLine(true), s.Width(scaled(entryVersionWidth)), s.TextAlign(s.End), s.Shrink(0)).TooltipTruncated()
	})
}

type badge struct {
	tone kit.Tone
	text string
}

// entryBadges are what sets an entry apart from most others.
func entryBadges(e app.ListEntry) []badge {
	var out []badge
	if !e.Locked {
		out = append(out, badge{kit.Attention, "Not locked yet"})
	}
	if e.Pin != "" {
		out = append(out, badge{kit.Neutral, "Pinned"})
	}
	if e.Dependency {
		out = append(out, badge{kit.Neutral, "Dependency"})
	}
	if e.Optional {
		out = append(out, badge{kit.Neutral, "Optional"})
	}
	return out
}

// entryLine is the second line of an entry.
func entryLine(e app.ListEntry) string {
	parts := []string{typeLabel(e.Type)}
	if e.Source != "" {
		parts = append(parts, sourceLabel(e.Source))
	}
	if e.Side == model.SideClient || e.Side == model.SideServer {
		parts = append(parts, sideLabel(e.Side))
	}
	return strings.Join(parts, " · ")
}

// details shows the selected entry, or the pack itself when none is.
func (c *content) details() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Label("Details").Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
			ui.Dynamic(func() {
				n := len(c.selectedEntries())
				if n > 1 {
					c.selectionDetails()
					return
				}
				e, ok := findEntry(c.list.Get().List.Entries, c.selectedKey())
				if !ok {
					c.packDetails()
					return
				}
				c.entryDetails(e)
			})
		})
	})
}

// packDetails says what the pack is, for as long as no entry is selected.
func (c *content) packDetails() {
	_ = c.a.Library.Packs.Get()
	ov := c.au.overview()
	ui.Text("About this pack").Style(kit.Size(kit.Section), s.FontWeight(s.Semibold)).Role(ui.RoleHeading)
	if ov.Summary != "" {
		ui.Text(ov.Summary)
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		fact("Folder", c.dir)
		if ov.Launcher != nil {
			fact("Linked launcher", launcherLabel(ov))
		}
	})
	if len(c.list.Get().List.Entries) > 0 {
		ui.Text("Select an entry to see its details.").Style(kit.Size(kit.Caption), kit.Muted)
	}
}

func (c *content) entryDetails(e app.ListEntry) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		kit.Letter(entryName(e), 38)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(entryName(e)).Style(kit.Size(kit.Section), s.FontWeight(s.Semibold)).Role(ui.RoleHeading)
			c.reason()
		})
		ui.Button("").Label("Close details").Tooltip("Close details").OnClick(func() { c.clearSelection() }).
			Style(s.Shrink(0), s.Padding(6), s.BorderWidth(0), s.Background(s.Palette.Background), s.Hover(s.Background(s.Palette.Surface))).
			Children(func() { ui.Icon(kit.IconClose) })
	})
	c.au.entryActions(e)
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		fact("Version", valueOrDash(e.Version))
		if e.Minecraft != "" {
			fact("Made for", "Minecraft "+e.Minecraft+", not the version of the pack")
		}
		if e.Pin != "" {
			fact("Pinned to", e.Pin)
		}
		fact("Runs on", sideLabel(e.Side))
		fact("Source", valueOrDash(sourceLabel(e.Source)))
		if e.Channel != "" {
			fact("Release channel", sentence(string(e.Channel)))
		}
		if e.Optional {
			fact("Optional", "Players can switch it off")
		}
	})
	ui.Collapsible("All details", c.a.moreDetails, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10), s.Padding(8, 0, 0, 0)).Children(func() {
			fact("Key in packdex.toml", e.Key)
			fact("Type", typeLabel(e.Type))
			fact("On the other platform", pairingLabel(e.Pairing))
			c.paths()
		})
	})
}

// reason says in a line why the selected entry is in the pack.
func (c *content) reason() {
	ui.Loading(func() { ui.Text("…").Style(kit.Muted) }, func() {
		ui.Dynamic(func() {
			data := c.why.Get()
			if data.Err != nil {
				ui.Text("What needs it is not known: "+data.Err.Error()).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.Danger))
				return
			}
			if data.Loaded {
				ui.Text(reasonLine(data.Result, c.nameOf)).Style(kit.Size(kit.Caption), kit.Muted)
			}
			for _, w := range data.Warnings {
				ui.Text(w.Message).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.Warning))
			}
		})
	})
}

// nameOf is the name of an entry of the pack, or its key when it is not there.
func (c *content) nameOf(key string) string {
	if e, ok := findEntry(c.list.Peek().List.Entries, key); ok {
		return entryName(e)
	}
	return key
}

// reasonLine says why an entry is in the pack: a path ends at it, so what is
// just before the end is what needs it. nameOf names an entry by its key.
func reasonLine(r app.WhyResult, nameOf func(key string) string) string {
	if r.Requested {
		return "You added this"
	}
	var by []string
	for _, p := range r.Paths {
		if len(p) < 2 {
			continue
		}
		if name := nameOf(p[len(p)-2]); !slices.Contains(by, name) {
			by = append(by, name)
		}
	}
	if len(by) == 0 {
		return "Nothing in the pack needs it"
	}
	return "Needed by " + strings.Join(by, ", ")
}

// paths are all the ways by which the selected entry came into the pack, when
// they say more than reasonLine.
func (c *content) paths() {
	ui.Dynamic(func() {
		var lines []string
		for _, p := range c.why.Get().Result.Paths {
			if len(p) > 2 {
				lines = append(lines, strings.Join(p, " → "))
			}
		}
		if len(lines) > 0 {
			fact("Came in by", strings.Join(lines, "\n"))
		}
	})
}

// fact is a value with its name above it.
func fact(name, value string) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
		ui.Text(name).Style(kit.Size(kit.Caption), kit.Muted)
		ui.Text(value).Style(s.Width(s.Fill)).Selectable()
	})
}

// The orders of the list of entries.
const (
	byName       = "name"
	byType       = "type"
	byAddedFirst = "what you added"
)

var entryOrders = []string{byName, byType, byAddedFirst}

// orderEntries sorts entries, which are its own to change.
func orderEntries(entries []app.ListEntry, order string) []app.ListEntry {
	rank := func(e app.ListEntry) int {
		switch {
		case order == byType:
			return slices.Index(entryTypes, e.Type)
		case order == byAddedFirst && e.Dependency:
			return 1
		default:
			return 0
		}
	}
	slices.SortStableFunc(entries, func(x, y app.ListEntry) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), naturalCompare(entryName(x), entryName(y)))
	})
	return entries
}

// filterEntries is a copy of the entries of a type, or of any for "", that have
// the words of the query in what names them.
func filterEntries(entries []app.ListEntry, query string, typ model.Type) []app.ListEntry {
	words := strings.Fields(strings.ToLower(query))
	out := make([]app.ListEntry, 0, len(entries))
	for _, e := range entries {
		if typ != "" && e.Type != typ {
			continue
		}
		hay := strings.ToLower(strings.Join([]string{e.Key, e.Name, e.Version, string(e.Source)}, " "))
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(hay, w) }) {
			out = append(out, e)
		}
	}
	return out
}

func findEntry(entries []app.ListEntry, key string) (app.ListEntry, bool) {
	i := slices.IndexFunc(entries, func(e app.ListEntry) bool { return key != "" && e.Key == key })
	if i < 0 {
		return app.ListEntry{}, false
	}
	return entries[i], true
}

func entryName(e app.ListEntry) string { return valueOr(e.Name, e.Key) }

func typeLabel(t model.Type) string {
	switch t {
	case model.TypeMod:
		return "Mod"
	case model.TypeResourcePack:
		return "Resource pack"
	case model.TypeShader:
		return "Shader"
	default:
		return string(t)
	}
}

func sourceLabel(source model.Source) string {
	switch source {
	case model.Modrinth:
		return "Modrinth"
	case model.CurseForge:
		return "CurseForge"
	case model.GitHub:
		return "GitHub"
	case model.URL:
		return "Web address"
	case model.Local:
		return "Local file"
	default:
		return string(source)
	}
}

func sideLabel(side model.Side) string {
	switch side {
	case model.SideBoth:
		return "Client and server"
	case model.SideClient:
		return "Client only"
	case model.SideServer:
		return "Server only"
	default:
		return "Not known"
	}
}

// pairingLabel says how sure it is that the other platform has the same file.
func pairingLabel(p model.Pairing) string {
	switch p {
	case model.PairSHA1, model.PairFingerprint:
		return "The same file"
	case model.PairManual:
		return "Paired by hand"
	case model.PairSize:
		return "A file of the same size"
	case model.PairPending:
		return "Not looked for yet"
	case model.PairNone:
		return "Not there"
	default:
		return "—"
	}
}

func valueOrDash(v string) string { return valueOr(v, "—") }
