// Package view builds the desktop UI.
package view

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/library"
)

// App is the desktop view state.
type App struct {
	Library    *library.Model
	PickFolder func() (string, error)
}

// New creates a desktop view app.
func New(lib *library.Model) *App {
	return &App{
		Library: lib,
		PickFolder: func() (string, error) {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Title:     "Add pack folder",
				Directory: true,
				Message:   "Choose a pack, workspace, or folder containing packs",
			})
			if err != nil || len(paths) == 0 {
				return "", err
			}
			return paths[0], nil
		},
	}
}

// View builds the desktop UI. It is meant to be passed to ui.View and runs
// once when the window opens.
func (a *App) View() {
	nav := ui.NewSignal("all")
	selectedPack := ui.NewSignal("")
	query := ui.NewSignal("")
	typeFilter := ui.NewSignal("all")
	selectedEntry := ui.NewSignal("")
	chosenPack := ui.NewSignal("")

	ui.Watch(nav.Get, func(n, _ string) {
		if n == "all" || n == "" {
			selectedPack.Set("")
			chosenPack.Set("")
			return
		}
		selectedPack.Set(n)
	})
	ui.Watch(selectedPack.Get, func(_, _ string) {
		selectedEntry.Set("")
		query.Set("")
		typeFilter.Set("all")
	})
	ui.Watch(chosenPack.Get, func(dir, _ string) {
		if dir != "" {
			nav.Set(dir)
		}
	})

	root := s.Of(s.Width(s.Fill), s.Height(s.Fill))
	ui.Row().Style(root).Children(func() {
		a.sidebar(nav)
		ui.Divider()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
			a.topBar(nav)
			ui.Divider()
			ui.Dynamic(func() {
				if nav.Get() == "all" {
					a.allPacksScreen(nav, chosenPack)
					return
				}
				a.contentScreen(nav, query, typeFilter, selectedEntry)
			})
		})
	})
}

func (a *App) sidebar(nav *ui.Signal[string]) {
	ui.Sidebar(nav, func() {
		ui.SidebarSection("Library", nil, func() {
			ui.SidebarItem("all", nil, "All packs")
		})
		ui.SidebarSection("Packs", nil, func() {
			ui.For(a.Library.Packs, func(p library.PackInfo) string { return p.Dir }, func(p library.PackInfo) {
				ui.SidebarItem(p.Dir, nil, p.DisplayName())
			})
		})
	}).Label("Library").Style(s.Width(240), s.MinWidth(200), s.Height(s.Fill))
}

func (a *App) topBar(nav *ui.Signal[string]) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(12), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Gap(2), s.Width(s.Fill)).Children(func() {
			ui.Text(func() string {
				n := nav.Get()
				if n == "all" || n == "" {
					return "All packs"
				}
				for _, p := range a.Library.Packs.Get() {
					if p.Dir == n {
						return p.DisplayName()
					}
				}
				return filepath.Base(n)
			}).Style(s.FontSize(20), s.FontWeight(s.Bold))
			ui.Text(func() string {
				n := nav.Get()
				if n == "all" || n == "" {
					count := len(a.Library.Packs.Get())
					if count == 1 {
						return "1 pack"
					}
					return fmt.Sprintf("%d packs", count)
				}
				return n
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		ui.Button("Add folder").OnClick(func() { a.addFolder() })
	})
}

func (a *App) addFolder() {
	if a.PickFolder == nil {
		return
	}
	dir, err := a.PickFolder()
	if err != nil {
		a.Library.Err.Set(err.Error())
		return
	}
	if dir == "" {
		return
	}
	_ = a.Library.AddRoot(dir)
}

func (a *App) allPacksScreen(nav, chosenPack *ui.Signal[string]) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
		ui.Show(func() bool { return a.Library.Loading.Get() }, func() {
			ui.Text("Loading packs…").Style(s.TextColor(s.Palette.TextMuted))
		})
		ui.Show(func() bool { return a.Library.Err.Get() != "" }, func() {
			a.errorBlock(func() string { return a.Library.Err.Get() })
		})

		ui.Show(func() bool { return len(a.Library.Roots.Get()) == 0 }, func() {
			a.emptyState()
		})
		ui.Show(func() bool {
			return len(a.Library.Roots.Get()) > 0 && len(a.Library.Packs.Get()) == 0 && !a.Library.Loading.Get()
		}, func() {
			a.noPacksState()
		})
		ui.Show(func() bool {
			return len(a.Library.Roots.Get()) > 0 && (len(a.Library.Packs.Get()) > 0 || a.Library.Loading.Get())
		}, func() {
			a.packsTable(nav, chosenPack)
		})
	})
}

func (a *App) emptyState() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
		ui.Text("No folders added").Style(s.FontSize(22), s.FontWeight(s.Bold))
		ui.Text("Add a pack folder, a workspace, or a folder containing packs.").Style(s.TextColor(s.Palette.TextMuted))
		ui.Button("Add folder").OnClick(func() { a.addFolder() })
	})
}

func (a *App) noPacksState() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
		ui.Text("No packs found").Style(s.FontSize(20), s.FontWeight(s.Bold))
		ui.Text("The added folders do not contain packdex.toml packs yet.").Style(s.TextColor(s.Palette.TextMuted))
		ui.Text("If you selected a folder, make sure it is a pack, a workspace with packs/, or contains pack folders.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Button("Add folder").OnClick(func() { a.addFolder() })
	})
}

func (a *App) packsTable(nav, chosenPack *ui.Signal[string]) {
	cols := []ui.TableColumn{
		{Title: "Name", MinWidth: 180, Sortable: true},
		{Title: "Minecraft", Width: 100, Sortable: true},
		{Title: "Loader", Width: 170, Sortable: true},
		{Title: "Mods", Width: 70, Align: s.End, Sortable: true},
		{Title: "RP", Width: 60, Align: s.End, Sortable: true},
		{Title: "Shaders", Width: 80, Align: s.End, Sortable: true},
		{Title: "Lock", Width: 100, Sortable: true},
		{Title: "Launcher", MinWidth: 120, Sortable: true},
	}

	ui.Table(
		a.Library.Packs,
		func(p library.PackInfo) string { return p.Dir },
		cols,
		func(p library.PackInfo, col int) {
			switch col {
			case 0:
				ui.Text(p.DisplayName())
			case 1:
				ui.Text(p.Overview.Minecraft)
			case 2:
				ui.Text(loaderLabel(p.Overview))
			case 3:
				ui.Text(fmt.Sprintf("%d", p.Overview.Mods))
			case 4:
				ui.Text(fmt.Sprintf("%d", p.Overview.ResourcePacks))
			case 5:
				ui.Text(fmt.Sprintf("%d", p.Overview.Shaders))
			case 6:
				ui.Text(lockLabel(p)).Style(s.TextColor(lockColor(p)))
			case 7:
				ui.Text(launcherLabel(p.Overview))
			}
		},
	).Select(chosenPack).RowLabel(func(p library.PackInfo) string { return p.DisplayName() }).OnActivate(func(p library.PackInfo) {
		nav.Set(p.Dir)
	}).Label("Packs").Style(s.Width(s.Fill), s.Height(s.Fill))

	ui.Text("Select a pack to open it. Double-click or press Enter also works.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
}

type whyData struct {
	Key      string
	Result   app.WhyResult
	Warnings []model.Warning
	Err      error
	Loaded   bool
}

func (a *App) contentScreen(nav *ui.Signal[string], query, typeFilter, selectedEntry *ui.Signal[string]) {
	dir := nav.Get()
	rev := a.Library.Revision
	list := ui.NewAsync(func() string {
		return dir + "\x00" + fmt.Sprint(rev.Get())
	}, func(_ context.Context, _ string) (library.PackListResult, error) {
		r := a.Library.LoadList(dir, false)
		return r, nil
	})

	why := ui.NewAsync(func() [3]string {
		return [3]string{dir, selectedEntry.Get(), fmt.Sprint(rev.Get())}
	}, func(_ context.Context, k [3]string) (whyData, error) {
		key := k[1]
		if key == "" {
			return whyData{}, nil
		}
		wr, ww, err := a.Library.LoadWhy(k[0], key)
		return whyData{Key: key, Result: wr, Warnings: ww, Err: err, Loaded: true}, nil
	})

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.contentHeader(dir, query, typeFilter)
		ui.Divider()
		ui.Loading(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text("Loading content…").Style(s.TextColor(s.Palette.TextMuted))
			})
		}, func() {
			ui.Dynamic(func() {
				res := list.Get()
				if res.Err != nil {
					ui.Column().Style(s.Padding(16), s.Gap(8)).Children(func() {
						a.errorBlock(func() string { return errString(res.Err) })
					})
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					if len(res.Warnings) > 0 {
						ui.Column().Style(s.Padding(12, 16, 0, 16), s.Gap(4)).Children(func() {
							for _, w := range res.Warnings {
								msg := w.Message
								ui.Text(msg).Style(s.TextColor(s.Palette.Warning))
							}
						})
					}

					entries := func() []app.ListEntry {
						r := list.Get()
						return filterEntries(r.List.Entries, query.Get(), typeFilter.Get())
					}

					c := ui.Current()
					ui.Dynamic(func() {
						wide := c.Size().Get().Width >= 1040
						if wide {
							ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
								ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
									a.entriesTable(entries, selectedEntry)
								})
								ui.Divider()
								ui.Column().Style(s.Width(420), s.MinWidth(320), s.Height(s.Fill)).Children(func() {
									a.detailsPane(list, selectedEntry, why)
								})
							})
							return
						}
						ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
							ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(220), s.Padding(16), s.Gap(8)).Children(func() {
								a.entriesTable(entries, selectedEntry)
							})
							ui.Divider()
							ui.Column().Style(s.Width(s.Fill), s.MinHeight(180), s.MaxHeight(320)).Children(func() {
								a.detailsPane(list, selectedEntry, why)
							})
						})
					})
				})
			})
		})
	})
}

func (a *App) contentHeader(dir string, query, typeFilter *ui.Signal[string]) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text("Content").Style(s.FontSize(16), s.FontWeight(s.Bold))
			ui.Text(filepath.Base(dir)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		ui.Spacer()
		ui.Select(typeFilter, []string{"all", "mods", "resourcepacks", "shaders"}).Label("Type")
		ui.SearchField(query).Placeholder("Filter entries").Style(s.Width(260))
	})
}

func (a *App) entriesTable(entries func() []app.ListEntry, selectedEntry *ui.Signal[string]) {
	cols := []ui.TableColumn{
		{Title: "Name", MinWidth: 180, Sortable: true},
		{Title: "Key", MinWidth: 140, Sortable: true},
		{Title: "Version", Width: 120, Sortable: true},
		{Title: "Side", Width: 90, Sortable: true},
		{Title: "Source", Width: 100, Sortable: true},
		{Title: "Kind", Width: 100, Sortable: true},
	}
	ui.Table(
		entries,
		func(e app.ListEntry) string { return e.Key },
		cols,
		func(e app.ListEntry, col int) {
			switch col {
			case 0:
				name := e.Name
				if name == "" {
					name = e.Key
				}
				ui.Text(name)
			case 1:
				ui.Text(e.Key)
			case 2:
				ui.Text(e.Version)
			case 3:
				ui.Text(string(e.Side))
			case 4:
				ui.Text(string(e.Source))
			case 5:
				ui.Text(kindLabel(e))
			}
		},
	).Select(selectedEntry).RowLabel(func(e app.ListEntry) string {
		if e.Name != "" {
			return e.Name
		}
		return e.Key
	}).Label("Content").Style(s.Width(s.Fill), s.Height(s.Fill))
}

func (a *App) detailsPane(list *ui.Async[library.PackListResult], selectedEntry *ui.Signal[string], why *ui.Async[whyData]) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
		ui.Text("Details").Style(s.FontSize(15), s.FontWeight(s.Bold))
		ui.Dynamic(func() {
			key := selectedEntry.Get()
			if key == "" {
				ui.Text("Select an entry to see details.").Style(s.TextColor(s.Palette.TextMuted))
				return
			}
			res := list.Get()
			entry, ok := findEntry(res.List.Entries, key)
			if !ok {
				ui.Text("Selected entry is not in the current list.").Style(s.TextColor(s.Palette.TextMuted))
				return
			}
			a.entryDetails(entry)
			ui.Divider()
			a.whySection(why)
		})
	})
}

func (a *App) entryDetails(e app.ListEntry) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		name := e.Name
		if name == "" {
			name = e.Key
		}
		ui.Text(name).Style(s.FontSize(16), s.FontWeight(s.Bold))
		ui.Text(e.Key).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		detailRow("Version", valueOrDash(e.Version))
		detailRow("Type", string(e.Type))
		detailRow("Side", valueOrDash(string(e.Side)))
		detailRow("Source", valueOrDash(string(e.Source)))
		detailRow("Pairing", valueOrDash(string(e.Pairing)))
		detailRow("Kind", kindLabel(e))
		detailRow("Optional", boolLabel(e.Optional))
		detailRow("Locked", boolLabel(e.Locked))
		if e.Minecraft != "" {
			detailRow("Minecraft", e.Minecraft)
		}
	})
}

func (a *App) whySection(why *ui.Async[whyData]) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text("Why").Style(s.FontWeight(s.Bold))
		ui.Loading(func() {
			ui.Text("Loading reason…").Style(s.TextColor(s.Palette.TextMuted))
		}, func() {
			ui.Dynamic(func() {
				data := why.Get()
				if !data.Loaded || data.Key == "" {
					ui.Text("No reason loaded.").Style(s.TextColor(s.Palette.TextMuted))
					return
				}
				if data.Err != nil {
					a.errorBlock(func() string { return errString(data.Err) })
					return
				}
				for _, w := range data.Warnings {
					msg := w.Message
					ui.Text(msg).Style(s.TextColor(s.Palette.Warning))
				}
				if data.Result.Requested {
					ui.Text("Requested directly in the manifest.").Style(s.TextColor(s.Palette.TextMuted))
					return
				}
				if len(data.Result.Paths) == 0 {
					ui.Text("No dependency path found.").Style(s.TextColor(s.Palette.TextMuted))
					return
				}
				ui.For(func() []string {
					out := make([]string, 0, len(data.Result.Paths))
					for _, p := range data.Result.Paths {
						out = append(out, strings.Join(p, " -> "))
					}
					return out
				}, func(s string) string { return s }, func(path string) {
					ui.Text(path).Style(s.FontSize(12))
				})
			})
		})
	})
}

func (a *App) errorBlock(msg func() string) {
	ui.Column().Style(s.Padding(10), s.Gap(4), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6)).Children(func() {
		ui.Text(msg).Style(s.TextColor(s.Palette.Danger))
	})
}

func detailRow(label, value string) {
	ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
		ui.Text(label+":").Style(s.Width(90), s.MinWidth(90), s.TextColor(s.Palette.TextMuted))
		ui.Text(value).Style(s.Width(s.Fill))
	})
}

func filterEntries(entries []app.ListEntry, query, typeFilter string) []app.ListEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]app.ListEntry, 0, len(entries))
	for _, e := range entries {
		if !matchTypeFilter(e, typeFilter) {
			continue
		}
		if q != "" {
			hay := strings.ToLower(e.Key + " " + e.Name + " " + e.Version + " " + string(e.Source))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, e)
	}
	return out
}

func matchTypeFilter(e app.ListEntry, filter string) bool {
	switch filter {
	case "", "all":
		return true
	case "mods":
		return e.Type == model.TypeMod
	case "resourcepacks":
		return e.Type == model.TypeResourcePack
	case "shaders":
		return e.Type == model.TypeShader
	default:
		return true
	}
}

func findEntry(entries []app.ListEntry, key string) (app.ListEntry, bool) {
	if key == "" {
		return app.ListEntry{}, false
	}
	for _, e := range entries {
		if e.Key == key {
			return e, true
		}
	}
	return app.ListEntry{}, false
}

func lockLabel(p library.PackInfo) string {
	if p.Err != nil {
		return "error"
	}
	if !p.Overview.HasLock {
		return "missing"
	}
	if p.Overview.Stale {
		return "stale"
	}
	return "current"
}

func lockColor(p library.PackInfo) s.Color {
	if p.Err != nil {
		return s.Palette.Danger
	}
	if !p.Overview.HasLock || p.Overview.Stale {
		return s.Palette.Warning
	}
	return s.Palette.Success
}

func loaderLabel(o app.OverviewResult) string {
	if o.Loader.Name == "" {
		return ""
	}
	if o.Loader.Version == "" {
		return o.Loader.Name
	}
	return o.Loader.Name + " " + o.Loader.Version
}

func launcherLabel(o app.OverviewResult) string {
	if o.Launcher == nil || o.Launcher.Name == "" {
		return ""
	}
	if o.Launcher.Instance == "" {
		return o.Launcher.Name
	}
	return o.Launcher.Name + " · " + o.Launcher.Instance
}

func valueOrDash(v string) string {
	if v == "" {
		return "-"
	}
	return v
}

func boolLabel(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func kindLabel(e app.ListEntry) string {
	if !e.Locked {
		return "unlocked"
	}
	if e.Dependency {
		return "dependency"
	}
	return "direct"
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
