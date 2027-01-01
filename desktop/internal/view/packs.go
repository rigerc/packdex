package view

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/library"
	"github.com/rigerc/packdex/desktop/internal/tasks"
	"github.com/rigerc/packdex/desktop/internal/view/kit"
)

// The widths of the window from which the table of packs has room for its usual
// columns and for all of them, at the usual text size. Larger text needs more.
const (
	usualPacks = 900
	widePacks  = 1300
)

// fewPacks is the room for the table of packs, at the usual text size, under
// which it keeps only the name, the state and Play. The window has sidebarRoom
// less than its width for it, whatever the size of the text.
const (
	fewPacks    = 520
	sidebarRoom = 250
)

// packRowHeight has room for the Play button, at the usual text size.
const packRowHeight = 40

// The size of the card of a pack, at the usual text size.
const (
	cardWidth = 272
	cardArt   = 84
	// Under the art, the part that the text takes grows with it, and the room
	// around it does not.
	cardText = 54
	cardRoom = 54
)

// allPacksScreen shows every pack of the library, as cards or as a table.
func (a *App) allPacksScreen(l *launch) {
	a.nonePack = ui.NewMemo(func() bool { return len(findPacks(a.Library.Packs.Get(), a.packQuery.Get())) == 0 })
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Show(func() bool { return a.Library.Err.Get() != "" }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 16, 12, 16)).Children(func() {
				kit.ErrorBlock(func() kit.Problem { return kit.Problem{Message: a.Library.Err.Get()} })
			})
		})
		ui.Dynamic(func() {
			switch {
			case a.hasPacks():
				if a.nonePack.Get() {
					a.noPackMatches()
					return
				}
				if a.Library.Table.Get() {
					a.packsTable(l)
				} else {
					a.packCards(l)
				}
			case a.Library.Loading.Get():
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
					ui.Spinner().Label("Loading packs")
					ui.Text("Loading packs…").Style(kit.Muted)
				})
			case len(a.Library.Roots.Get()) == 0:
				kit.Empty(kit.IconPacks, "Add your first pack", "Choose a pack, a workspace, or a folder that has packs in it.", a.addFolderButton)
			default:
				kit.Empty(kit.IconFolder, "No packs found", "None of your folders has a packdex.toml, nor has a folder directly in them or in their packs folder.", a.addFolderButton)
			}
		})
	})
}

// shownPacks are the packs that the search finds.
func (a *App) shownPacks() *ui.Memo[[]library.PackInfo] {
	return ui.NewMemoFunc(func() []library.PackInfo {
		return findPacks(a.Library.Packs.Get(), a.packQuery.Get())
	}, nil)
}

// findPacks are the packs that have the words of the query in their name or
// versions.
func findPacks(packs []library.PackInfo, query string) []library.PackInfo {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return packs
	}
	var out []library.PackInfo
	for _, p := range packs {
		hay := strings.ToLower(p.DisplayName() + " " + p.Overview.Minecraft + " " + loaderLabel(p.Overview))
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(hay, w) }) {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) noPackMatches() {
	ui.Column().Style(s.Width(s.Fill), s.Padding(32, 16), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(func() string { return "No pack matches “" + strings.TrimSpace(a.packQuery.Get()) + "”." }).Style(kit.Muted)
		ui.Button("Show all packs").OnClick(func() { a.packQuery.Set("") })
	})
}

// hasPacks reports whether there are packs, and follows it.
func (a *App) hasPacks() bool { return len(a.Library.Packs.Get()) > 0 }

func (a *App) addFolderButton() {
	ui.PrimaryButton("Add folder…").OnClick(a.addFolder)
}

// libraryActions are the controls beside the title of the library. Without packs
// the screen itself has the button that adds them.
func (a *App) libraryActions() {
	c := ui.Current()
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Shrink(0)).Children(func() {
		ui.Show(a.hasPacks, func() {
			ui.SearchField(a.packQuery).Placeholder("Search").Label("Search packs").Style(s.Width(func() float32 {
				if c.Size().Get().Width < wideContent*kit.TextScale(c) {
					return 124
				}
				return 220
			}))
			now := 0
			if a.Library.Table.Peek() {
				now = 1
			}
			shown := ui.NewSignal(now)
			ui.Watch(shown.Get, func(now, _ int) {
				if err := a.Library.ShowTable(now == 1); err != nil {
					a.showError(err)
				}
			})
			ui.Segmented(shown, "Cards", "Table").Label("Show packs as")
		})
		ui.Show(func() bool { return len(a.Library.Roots.Get()) > 0 }, a.foldersMenu)
		ui.Show(a.hasPacks, a.addFolderButton)
	})
}

// open shows the screen of a pack.
func (l *launch) open(p library.PackInfo) { l.nav.Set(p.Dir) }

// packCards shows the packs as cards.
func (a *App) packCards(l *launch) {
	c := ui.Current()
	ui.Dynamic(func() {
		scale := kit.TextScale(c)
		packs := a.shownPacks()
		grid := ui.GridView(packs, func(p library.PackInfo) string { return p.Dir }, func(p library.PackInfo, r ui.ListRow) { a.packCard(l, p, r) }).
			CellSize(cardWidth*scale, cardArt+cardRoom+cardText*scale).
			Select(l.chosenPack).OnActivate(l.open).ItemLabel(library.PackInfo.DisplayName).
			Label("Packs").Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 12, 12, 12), s.Gap(8))
		grid.FocusRingOffset(-4) // it goes to the edges of the window, which would cut a ring off
		// The card that the keys are on has the ring. The whole has it while there is
		// none, so that the focus always shows.
		ui.Effect(func() {
			on := l.chosenPack.Get()
			grid.FocusRing(!slices.ContainsFunc(packs.Get(), func(p library.PackInfo) bool { return p.Dir == on }))
		})
	})
}

// packCard shows a pack. The chosen one has a stronger border, and a ring while
// the keys are on it: the accent that a cell has of its own is for what acts.
func (a *App) packCard(l *launch, p library.PackInfo, r ui.ListRow) {
	r.Element().Style(s.Background(s.Transparent))
	border := func() s.Color {
		if r.Selected() {
			return s.Palette.TextMuted
		}
		return s.Palette.Border
	}
	var card ui.Element
	ui.Effect(func() {
		_ = r.Focused()
		card.Repaint()
	})
	// A selected cell colors its text for its own ground, not for the card's.
	card = ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), s.TextColor(s.Palette.Text),
		s.BorderWidth(1), s.BorderColor(border), s.Radius(12), s.Overflow(s.Clip),
	).DrawOver(func(pt *ui.Painter, box ui.Rect) {
		if ui.Untrack(r.Focused) {
			pt.FocusRing(box, 12)
		}
	}).ContextMenu(func(m *ui.Menu) { a.packMenu(m, l, p) }).Children(func() {
		// The keys open a card through the grid, so Tab need not stop here too.
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.Surface))).
			Label("Open " + p.DisplayName()).Role(ui.RoleButton).TabStop(false).OnClick(func() { l.open(p) }).Children(func() {
			kit.Banner(p.DisplayName(), cardArt)
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12, 0, 12), s.Gap(3)).Children(func() {
				ui.Text(p.DisplayName()).Style(kit.Size(kit.Section), s.FontWeight(s.Semibold), s.SingleLine(true)).TooltipTruncated()
				ui.Text(packLine(p)).Style(kit.Size(kit.Caption), kit.Muted, s.SingleLine(true))
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, 10, 10, 12), s.Gap(6), s.Align(s.Center)).Children(func() {
			a.packStatus(p)
			ui.Spacer()
			a.packButtons(l, p)
		})
	})
}

// packButtons start a pack, or open one that cannot be read at its error.
func (a *App) packButtons(l *launch, p library.PackInfo) {
	if p.Err != nil {
		ui.Button("Show error").OnClick(func() { l.open(p) })
		return
	}
	button := func(icon *ui.SVG, label string, do func()) ui.Element {
		kind := ui.PrimaryButton[string]
		if icon != kit.IconPlay {
			kind = ui.Button[string]
		}
		return kind("").Label(label).OnClick(do).Children(func() {
			ui.Icon(icon)
			ui.Text(label).Style(s.NoWrap(true))
		})
	}
	ui.Show(func() bool { return a.running.Has(p.Dir) }, func() {
		button(kit.IconStop, "Stop", func() { a.stopGame(p.Dir, p.DisplayName()) })
	}, func() {
		button(kit.IconPlay, "Play", func() { a.requestPlay(l, p.Dir, p.DisplayName(), tasks.KindPlay, "", "") }).
			Disabled(func() bool { return a.starting(p.Dir) })
	})
	ui.Button("").Label("More").Tooltip("More").Children(func() { ui.Icon(kit.IconMore) }).
		Menu(func(m *ui.Menu) { a.packMenu(m, l, p) })
}

// packMenu is what can be done with a pack of the library.
func (a *App) packMenu(m *ui.Menu, l *launch, p library.PackInfo) {
	m.Item("Open").OnClick(func() { l.open(p) })
	if p.Err != nil {
		return
	}
	m.Separator()
	a.playItems(m, l, p.Dir, p.DisplayName())
}

// packLine says what a pack is for, in a line.
func packLine(p library.PackInfo) string {
	if p.Err != nil {
		return "Its files have an error"
	}
	ov := p.Overview
	parts := []string{ov.Minecraft}
	if ov.Loader.Name != "" {
		parts = append(parts, loader.Display(ov.Loader.Name))
	}
	mods := fmt.Sprintf("%d mods", ov.Mods)
	if ov.Mods == 1 {
		mods = "1 mod"
	}
	return strings.Join(append(parts, mods), " · ")
}

// packState says what the user should know of a pack first.
func packState(p library.PackInfo, running, crashed bool) (kit.Tone, string) {
	switch {
	case p.Err != nil:
		return kit.Bad, "Error"
	case running:
		return kit.Active, "Running"
	case crashed:
		return kit.Bad, "Crashed"
	case !p.Overview.HasLock:
		return kit.Attention, "Not locked yet"
	case p.Overview.Stale:
		return kit.Attention, "Lock out of date"
	default:
		return kit.Good, "Ready"
	}
}

// stateOf is packState for how the game of the pack is now, which it follows.
func (a *App) stateOf(p library.PackInfo) (kit.Tone, string) {
	return packState(p, a.running.Has(p.Dir), a.crashed(p.Dir))
}

func (a *App) packStatus(p library.PackInfo) {
	ui.Dynamic(func() { kit.Status(a.stateOf(p)) })
}

// packsTable shows the packs as a table, sorted by the column that the user
// chooses.
func (a *App) packsTable(l *launch) {
	// All columns need more than the window has when it opens; Play must not be
	// the one that is cut off.
	c := ui.Current()
	fit := ui.NewMemo(func() packsFit {
		scale := kit.TextScale(c)
		window := c.Size().Get().Width
		width := window / scale
		return packsFit{
			all: width >= widePacks, usual: width >= usualPacks,
			few: (window-sidebarRoom)/scale < fewPacks, scale: scale,
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Padding(0, 16, 16, 16)).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(12), s.Overflow(s.Clip),
		).Children(func() {
			ui.Dynamic(func() { a.packsColumns(l, fit.Get()) })
		})
	})
}

// packsFit is which columns the table of packs has room for, and how much wider
// than usual its text makes them.
type packsFit struct {
	all, usual, few bool
	scale           float32
}

// packColumn is a column of the table of packs. One without compare does not sort.
type packColumn struct {
	ui.TableColumn
	cell    func(library.PackInfo)
	compare func(x, y library.PackInfo) int
}

func textColumn(title string, width, least float32, value func(library.PackInfo) string) packColumn {
	return packColumn{
		TableColumn: ui.TableColumn{Title: title, Width: width, MinWidth: least, Sortable: true},
		cell:        func(p library.PackInfo) { ui.Text(value(p)).Style(s.SingleLine(true)).TooltipTruncated() },
		compare:     func(x, y library.PackInfo) int { return naturalCompare(value(x), value(y)) },
	}
}

func numberColumn(title string, width float32, value func(library.PackInfo) int) packColumn {
	return packColumn{
		TableColumn: ui.TableColumn{Title: title, Width: width, Align: s.End, Sortable: true},
		cell: func(p library.PackInfo) {
			if p.Err != nil {
				ui.Text("—") // not known, which is not none
				return
			}
			ui.Text(strconv.Itoa(value(p))).Style(kit.Figures)
		},
		compare: func(x, y library.PackInfo) int { return cmp.Compare(value(x), value(y)) },
	}
}

func (a *App) packColumns(l *launch, fit packsFit) []packColumn {
	name := textColumn("Name", 0, 120, library.PackInfo.DisplayName)
	label := name.cell
	name.cell = func(p library.PackInfo) {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			kit.Tile(p.DisplayName(), 22)
			label(p)
		})
	}
	minecraft := textColumn("Minecraft", 100, 0, func(p library.PackInfo) string { return valueOrDash(p.Overview.Minecraft) })
	status := packColumn{
		TableColumn: ui.TableColumn{Title: "Status", Width: 140, Sortable: true},
		cell:        a.packStatus,
		compare: func(x, y library.PackInfo) int {
			toneX, textX := a.stateOf(x)
			toneY, textY := a.stateOf(y)
			return cmp.Or(cmp.Compare(toneX, toneY), cmp.Compare(textX, textY))
		},
	}
	start := packColumn{
		TableColumn: ui.TableColumn{Title: "Play", Width: 140},
		cell: func(p library.PackInfo) {
			ui.Row().Style(s.Gap(6)).Children(func() { a.packButtons(l, p) })
		},
		compare: nil,
	}
	if fit.few {
		return []packColumn{name, status, start}
	}
	if !fit.usual {
		return []packColumn{name, minecraft, status, start}
	}
	columns := []packColumn{
		name, minecraft,
		textColumn("Loader", 150, 0, func(p library.PackInfo) string { return loaderLabel(p.Overview) }),
		numberColumn("Mods", 88, func(p library.PackInfo) int { return p.Overview.Mods }),
	}
	if fit.all {
		columns = append(columns,
			numberColumn("Resource packs", 150, func(p library.PackInfo) int { return p.Overview.ResourcePacks }),
			numberColumn("Shaders", 106, func(p library.PackInfo) int { return p.Overview.Shaders }),
			textColumn("Launcher", 0, 120, func(p library.PackInfo) string { return launcherLabel(p.Overview) }))
	}
	return append(columns, status, start)
}

func (a *App) packsColumns(l *launch, fit packsFit) {
	columns := a.packColumns(l, fit)
	shown := make([]ui.TableColumn, 0, len(columns))
	for _, c := range columns {
		c.Width *= fit.scale
		c.MinWidth *= fit.scale
		shown = append(shown, c.TableColumn)
	}
	found := a.shownPacks()
	sorted := ui.NewMemoFunc(func() []library.PackInfo {
		return sortPacks(found.Get(), columns, a.packOrder.Get())
	}, nil)
	table := ui.Table(
		sorted,
		func(p library.PackInfo) string { return p.Dir },
		shown,
		func(p library.PackInfo, col int) { columns[col].cell(p) },
	).Sort(a.packOrder).Select(l.chosenPack).RowLabel(library.PackInfo.DisplayName).OnActivate(l.open).
		Label("Packs").RowHeight(packRowHeight*fit.scale).Style(s.Width(s.Fill), s.Height(s.Fill))
	// Green is for what acts, as Play in the row.
	table.Rows.SelectionColor(s.Palette.SurfacePressed)
}

// sortPacks is the packs in the order, or as they are when no column has it.
func sortPacks(packs []library.PackInfo, columns []packColumn, order ui.SortOrder) []library.PackInfo {
	i := slices.IndexFunc(columns, func(c packColumn) bool { return c.Title == order.Column && c.compare != nil })
	if i < 0 {
		return packs
	}
	out := slices.Clone(packs)
	slices.SortStableFunc(out, func(x, y library.PackInfo) int {
		if order.Descending {
			x, y = y, x
		}
		return columns[i].compare(x, y)
	})
	return out
}

// naturalCompare orders text as people do: without regard to case, and the
// numbers in it by their value, so that 1.9 comes before 1.21.
func naturalCompare(x, y string) int {
	x, y = strings.ToLower(x), strings.ToLower(y)
	for x != "" && y != "" {
		numberX, restX := leadingDigits(x)
		numberY, restY := leadingDigits(y)
		if numberX != "" && numberY != "" {
			numberX, numberY = strings.TrimLeft(numberX, "0"), strings.TrimLeft(numberY, "0")
			if c := cmp.Or(cmp.Compare(len(numberX), len(numberY)), cmp.Compare(numberX, numberY)); c != 0 {
				return c
			}
			x, y = restX, restY
			continue
		}
		if x[0] != y[0] {
			return cmp.Compare(x[0], y[0])
		}
		x, y = x[1:], y[1:]
	}
	return cmp.Compare(len(x), len(y))
}

// leadingDigits splits text after the digits that it starts with.
func leadingDigits(text string) (digits, rest string) {
	rest = strings.TrimLeft(text, "0123456789")
	return text[:len(text)-len(rest)], rest
}

// loaderName is the name of a loader as it writes it itself.
func loaderName(name string) string { return loader.Display(name) }

func loaderLabel(ov app.OverviewResult) string {
	if ov.Loader.Name == "" {
		return "—"
	}
	return strings.TrimSpace(loader.Display(ov.Loader.Name) + " " + ov.Loader.Version)
}

func launcherLabel(ov app.OverviewResult) string {
	if ov.Launcher == nil || strings.TrimSpace(ov.Launcher.Name) == "" {
		return "—"
	}
	name := launcherName(ov.Launcher.Name)
	if ov.Launcher.Instance != "" {
		return name + " · " + ov.Launcher.Instance
	}
	return name
}

// launcherName is the name of a launcher as it writes it itself.
func launcherName(name string) string {
	switch model.LauncherName(name) {
	case model.LauncherPrism:
		return "Prism Launcher"
	case model.LauncherPandora:
		return "Pandora Launcher"
	default:
		return name
	}
}

// ownLauncher is the launcher of packdex itself, which Play uses.
const ownLauncher = string(model.LauncherPackdex)
