// Package view builds the desktop UI.
package view

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/engine"
	"github.com/rigerc/packdex/desktop/internal/library"
	"github.com/rigerc/packdex/desktop/internal/tasks"
)

// App is the desktop view state.
type App struct {
	Library    *library.Model
	Engine     engine.Engine
	Tasks      *tasks.Manager
	Window     *mygo.Window
	PickFolder func() (string, error)

	// Set by View() for polling.
	Nav         *ui.Signal[string]
	GameRefresh *ui.Signal[int]
	TaskRev     *ui.Signal[int]
}

// New creates a desktop view app.
func New(lib *library.Model, eng engine.Engine, taskMgr *tasks.Manager) *App {
	return &App{
		Library: lib,
		Engine:  eng,
		Tasks:   taskMgr,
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

type pendingPlay struct {
	kind     tasks.Kind
	dir      string
	name     string
	world    string
	launcher string // empty = default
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
	gamePack := ui.NewSignal("")
	taskRev := ui.NewSignal(0)
	gameRefresh := ui.NewSignal(0)
	a.Nav = nav
	a.GameRefresh = gameRefresh
	a.TaskRev = taskRev

	gameInfoAsync := ui.NewAsync(func() [2]string {
		return [2]string{gamePack.Get(), fmt.Sprint(gameRefresh.Get())}
	}, func(_ context.Context, key [2]string) (gameScreenInfo, error) {
		dir := strings.TrimSpace(key[0])
		if dir == "" || a.Engine == nil {
			return gameScreenInfo{}, nil
		}
		st, err := a.Engine.GameStatus(dir)
		if err != nil {
			return gameScreenInfo{Err: err, Dir: dir}, nil
		}
		info := gameScreenInfo{Status: st, Dir: dir}
		if strings.TrimSpace(st.Log) != "" {
			tail, tailErr := readLogTail(st.Log, 64*1024)
			if tailErr == nil {
				info.LogTail = tail
			}
		}
		return info, nil
	})

	namePromptOpen := ui.NewSignal(false)
	namePromptValue := ui.NewSignal("")
	namePromptErr := ui.NewSignal("")
	pending := ui.NewSignal(pendingPlay{})

	worldPromptOpen := ui.NewSignal(false)
	worldPromptValue := ui.NewSignal("")
	worldPromptErr := ui.NewSignal("")
	worldPromptPack := ui.NewSignal("")

	if a.Tasks != nil {
		a.Tasks.SetOnChange(func() {
			a.post(func() {
				taskRev.Update(func(v int) int { return v + 1 })
			})
		})
	}
	ui.Watch(nav.Get, func(n, _ string) {
		if n == "game" {
			gameRefresh.Update(func(v int) int { return v + 1 })
		}
	})
	ui.Watch(taskRev.Get, func(_, _ int) {
		if nav.Peek() == "game" {
			gameRefresh.Update(func(v int) int { return v + 1 })
		}
	})

	ui.Watch(nav.Get, func(n, _ string) {
		if n == "all" || n == "activity" || n == "game" || n == "" {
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
		a.sidebar(nav, taskRev)
		ui.Divider()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
			a.topBar(nav, taskRev)
			ui.Divider()
			ui.Dynamic(func() {
				switch nav.Get() {
				case "all", "":
					a.allPacksScreen(nav, chosenPack, gamePack, namePromptOpen, namePromptValue, namePromptErr, pending, worldPromptOpen, worldPromptValue, worldPromptErr, worldPromptPack)
				case "activity":
					a.activityScreen(taskRev)
				case "game":
					a.gameScreen(gamePack.Get(), taskRev, gameInfoAsync, nav)
				default:
					a.contentScreen(nav, query, typeFilter, selectedEntry, gamePack, namePromptOpen, namePromptValue, namePromptErr, pending, worldPromptOpen, worldPromptValue, worldPromptErr, worldPromptPack)
				}
			})
		})
	})

	a.namePromptDialog(namePromptOpen, namePromptValue, namePromptErr, pending, gamePack, nav)
	a.worldPromptDialog(worldPromptOpen, worldPromptValue, worldPromptErr, worldPromptPack, gamePack, nav, namePromptOpen, namePromptValue, namePromptErr, pending)
}

func (a *App) post(fn func()) {
	if a.Window != nil {
		a.Window.Update(fn)
	}
}

// PollGameStatus periodically refreshes game status while the Game screen is visible.
// It blocks and should be run in a goroutine.
func (a *App) PollGameStatus(win *mygo.Window) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		nav := a.Nav
		refresh := a.GameRefresh
		if nav == nil || refresh == nil || win == nil {
			continue
		}
		win.Update(func() {
			if nav.Get() == "game" {
				refresh.Update(func(v int) int { return v + 1 })
			}
		})
	}
}

func (a *App) sidebar(nav *ui.Signal[string], taskRev *ui.Signal[int]) {
	ui.Sidebar(nav, func() {
		ui.SidebarSection("Library", nil, func() {
			ui.SidebarItem("all", nil, "All packs")
			ui.SidebarItem("activity", nil, func() string {
				_ = taskRev.Get()
				if a.Tasks == nil {
					return "Activity"
				}
				n := a.Tasks.RunningCount()
				if n > 0 {
					return fmt.Sprintf("Activity (%d)", n)
				}
				return "Activity"
			})
			ui.SidebarItem("game", nil, "Game")
		})
		ui.SidebarSection("Packs", nil, func() {
			ui.For(a.Library.Packs, func(p library.PackInfo) string { return p.Dir }, func(p library.PackInfo) {
				ui.SidebarItem(p.Dir, nil, p.DisplayName())
			})
		})
	}).Label("Library").Style(s.Width(240), s.MinWidth(200), s.Height(s.Fill))
}

func (a *App) topBar(nav *ui.Signal[string], taskRev *ui.Signal[int]) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(12), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Gap(2), s.Width(s.Fill)).Children(func() {
			ui.Text(func() string {
				n := nav.Get()
				switch n {
				case "all", "":
					return "All packs"
				case "activity":
					return "Activity"
				case "game":
					return "Game"
				default:
					for _, p := range a.Library.Packs.Get() {
						if p.Dir == n {
							return p.DisplayName()
						}
					}
					return filepath.Base(n)
				}
			}).Style(s.FontSize(20), s.FontWeight(s.Bold))
			ui.Text(func() string {
				n := nav.Get()
				switch n {
				case "all", "":
					count := len(a.Library.Packs.Get())
					if count == 1 {
						return "1 pack"
					}
					return fmt.Sprintf("%d packs", count)
				case "activity":
					_ = taskRev.Get()
					if a.Tasks == nil {
						return "No tasks"
					}
					running := a.Tasks.RunningCount()
					total := len(a.Tasks.Snapshots())
					if running > 0 {
						return fmt.Sprintf("%d running, %d total", running, total)
					}
					if total == 1 {
						return "1 task"
					}
					return fmt.Sprintf("%d tasks", total)
				case "game":
					return "Prepare, play, and inspect the running game"
				default:
					return n
				}
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		ui.Show(func() bool {
			n := nav.Get()
			return n == "all" || n == ""
		}, func() {
			ui.Button("Add folder").OnClick(func() { a.addFolder() })
		})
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

func (a *App) allPacksScreen(nav, chosenPack, gamePack *ui.Signal[string], namePromptOpen *ui.Signal[bool], namePromptValue, namePromptErr *ui.Signal[string], pending *ui.Signal[pendingPlay], worldPromptOpen *ui.Signal[bool], worldPromptValue, worldPromptErr, worldPromptPack *ui.Signal[string]) {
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
			a.packsTable(nav, chosenPack, gamePack, namePromptOpen, namePromptValue, namePromptErr, pending, worldPromptOpen, worldPromptValue, worldPromptErr, worldPromptPack)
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

func (a *App) packsTable(nav, chosenPack, gamePack *ui.Signal[string], namePromptOpen *ui.Signal[bool], namePromptValue, namePromptErr *ui.Signal[string], pending *ui.Signal[pendingPlay], worldPromptOpen *ui.Signal[bool], worldPromptValue, worldPromptErr, worldPromptPack *ui.Signal[string]) {
	a.selectedPackActions(chosenPack, gamePack, nav, namePromptOpen, namePromptValue, namePromptErr, pending, worldPromptOpen, worldPromptValue, worldPromptErr, worldPromptPack)

	cols := []ui.TableColumn{
		{Title: "Name", MinWidth: 180, Sortable: true},
		{Title: "Minecraft", Width: 100, Sortable: true},
		{Title: "Loader", Width: 170, Sortable: true},
		{Title: "Mods", Width: 70, Align: s.End, Sortable: true},
		{Title: "RP", Width: 60, Align: s.End, Sortable: true},
		{Title: "Shaders", Width: 80, Align: s.End, Sortable: true},
		{Title: "Lock", Width: 100, Sortable: true},
		{Title: "Launcher", MinWidth: 120, Sortable: true},
		{Title: "Play", Width: 90, Sortable: false},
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
			case 8:
				ui.Button("Play").OnClick(func() {
					a.requestPlay(p.Dir, p.DisplayName(), tasks.KindPlay, "", "", gamePack, nav, namePromptOpen, namePromptValue, namePromptErr, pending)
				})
			}
		},
	).Select(chosenPack).RowLabel(func(p library.PackInfo) string { return p.DisplayName() }).OnActivate(func(p library.PackInfo) {
		nav.Set(p.Dir)
	}).Label("Packs").Style(s.Width(s.Fill), s.Height(s.Fill))

	ui.Text("Select a pack to open it. Double-click or press Enter also works.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
}

func (a *App) selectedPackActions(chosenPack, gamePack, nav *ui.Signal[string], namePromptOpen *ui.Signal[bool], namePromptValue, namePromptErr *ui.Signal[string], pending *ui.Signal[pendingPlay], worldPromptOpen *ui.Signal[bool], worldPromptValue, worldPromptErr, worldPromptPack *ui.Signal[string]) {
	ui.Dynamic(func() {
		dir := chosenPack.Get()
		if dir == "" {
			return
		}
		p, ok := a.packByDir(dir)
		if !ok {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(p.DisplayName()).Style(s.FontWeight(s.Bold))
			ui.Spacer()
			a.playMenu(dir, p.DisplayName(), gamePack, nav, namePromptOpen, namePromptValue, namePromptErr, pending, worldPromptOpen, worldPromptValue, worldPromptErr, worldPromptPack)
		})
	})
}

func (a *App) packByDir(dir string) (library.PackInfo, bool) {
	for _, p := range a.Library.Packs.Peek() {
		if p.Dir == dir {
			return p, true
		}
	}
	return library.PackInfo{}, false
}

func (a *App) playMenu(dir, name string, gamePack, nav *ui.Signal[string], namePromptOpen *ui.Signal[bool], namePromptValue, namePromptErr *ui.Signal[string], pending *ui.Signal[pendingPlay], worldPromptOpen *ui.Signal[bool], worldPromptValue, worldPromptErr, worldPromptPack *ui.Signal[string]) {
	ui.Button("Play").OnClick(func() {
		a.requestPlay(dir, name, tasks.KindPlay, "", string(model.LauncherPackdex), gamePack, nav, namePromptOpen, namePromptValue, namePromptErr, pending)
	})
	ui.MenuButton("More", func(m *ui.Menu) {
		m.Item("Play in a world...").OnClick(func() {
			worldPromptPack.Set(dir)
			worldPromptValue.Set("")
			worldPromptErr.Set("")
			worldPromptOpen.Set(true)
		})
		m.Item("Prepare for offline").OnClick(func() {
			a.requestPlay(dir, name, tasks.KindPrepare, "", string(model.LauncherPackdex), gamePack, nav, namePromptOpen, namePromptValue, namePromptErr, pending)
		})
		m.Item("Open game folder").OnClick(func() { a.openGameFolder(dir) })
		p, ok := a.packByDir(dir)
		if ok && p.Overview.Launcher != nil && strings.TrimSpace(p.Overview.Launcher.Name) != "" {
			m.Separator()
			label := "Play in linked launcher (" + p.Overview.Launcher.Name + ")"
			launcherName := p.Overview.Launcher.Name
			m.Item(label).OnClick(func() {
				a.requestPlay(dir, name, tasks.KindPlay, "", launcherName, gamePack, nav, namePromptOpen, namePromptValue, namePromptErr, pending)
			})
		}
	})
}

func (a *App) requestPlay(dir, name string, kind tasks.Kind, world, launcher string, gamePack, nav *ui.Signal[string], namePromptOpen *ui.Signal[bool], namePromptValue, namePromptErr *ui.Signal[string], pending *ui.Signal[pendingPlay]) {
	if a.Engine == nil || a.Tasks == nil {
		return
	}
	if launcher == "" {
		launcher = string(model.LauncherPackdex)
	}
	own := launcher == string(model.LauncherPackdex)
	if kind == tasks.KindPlay && own {
		entry, err := a.Engine.ConfigGet("player_name")
		if err != nil {
			a.showError(err)
			return
		}
		if strings.TrimSpace(entry.Value) == "" {
			pending.Set(pendingPlay{kind: kind, dir: dir, name: name, world: world, launcher: launcher})
			namePromptValue.Set("")
			namePromptErr.Set("")
			namePromptOpen.Set(true)
			return
		}
	}
	a.submitPlayTask(dir, name, kind, world, launcher, "", gamePack, nav)
}

func (a *App) showError(err error) {
	if err == nil {
		return
	}
	a.Library.Err.Set(err.Error())
}

func (a *App) submitPlayTask(dir, name string, kind tasks.Kind, world, launcher, player string, gamePack, nav *ui.Signal[string]) {
	if a.Engine == nil || a.Tasks == nil {
		return
	}
	dir = filepath.Clean(dir)
	display := name
	if strings.TrimSpace(display) == "" {
		display = filepath.Base(dir)
	}
	a.Library.Err.Set("")
	a.Tasks.Submit(kind, dir, display, func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
		req := app.PlayRequest{
			WorkDir:  dir,
			Launcher: launcher,
			World:    world,
			Prepare:  kind == tasks.KindPrepare,
			Detach:   kind == tasks.KindPlay && (launcher == "" || launcher == string(model.LauncherPackdex)),
			Player:   player,
			Progress: task.Progress(),
			Confirm: func(ctx context.Context, url string) (bool, error) {
				return a.confirmEULA(ctx, url)
			},
		}
		if launcher != "" && launcher != string(model.LauncherPackdex) {
			req.Detach = false
			req.Prepare = false
			req.World = world
		}
		if kind == tasks.KindPrepare {
			req.Detach = false
		}
		res, warnings, err := a.Engine.Play(ctx, req)
		for _, w := range warnings {
			task.Log("warning: " + w.Message)
		}
		if err != nil {
			return tasks.Result{}, err
		}
		switch {
		case res.Started:
			task.Log("Game started")
		case req.Prepare:
			task.Log("Ready for offline play")
		case res.Changed:
			task.Log("Installed")
		default:
			task.Log("Done")
		}
		return tasks.Result{Play: &res}, nil
	})
	gamePack.Set(dir)
	nav.Set("game")
}

func (a *App) confirmEULA(_ context.Context, url string) (bool, error) {
	// mygo.Dialog.Message is safe to call from any goroutine.
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:        a.Window,
		Type:          mygo.MessageWarning,
		Title:         "Accept Minecraft EULA",
		Message:       "Minecraft's EULA must be accepted before playing.",
		Detail:        "Read the EULA:\n" + url + "\n\nDo you accept the Minecraft EULA? Decline keeps the game from starting.",
		Buttons:       []string{"Accept", "Decline"},
		DefaultButton: 1,
		CancelButton:  1,
	})
	if err != nil {
		return false, err
	}
	return res.Button == 0, nil
}

func (a *App) namePromptDialog(open *ui.Signal[bool], value, errMsg *ui.Signal[string], pending *ui.Signal[pendingPlay], gamePack, nav *ui.Signal[string]) {
	ui.Dialog(open, func(panel ui.Element) {
		panel.Style(s.Width(440))
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Text("Player name").Style(s.FontSize(18), s.FontWeight(s.Bold))
			ui.Text("Choose a name for offline play. Use 3-16 letters, numbers, or underscores.").Style(s.TextColor(s.Palette.TextMuted))
			ui.Text("Offline mode uses this name without a Microsoft account. Public servers that require accounts will not work.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(value).Placeholder("Player name").Label("Name")
			ui.Show(func() bool { return strings.TrimSpace(errMsg.Get()) != "" }, func() {
				ui.Text(errMsg.Get).Style(s.TextColor(s.Palette.Danger))
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").OnClick(func() {
					errMsg.Set("")
					open.Set(false)
				})
				ui.Button("Save and play").OnClick(func() {
					name := strings.TrimSpace(value.Get())
					if err := model.CheckPlayerName(name); err != nil {
						errMsg.Set(err.Error())
						return
					}
					if a.Engine != nil {
						if _, err := a.Engine.ConfigSet(context.Background(), "player_name", name); err != nil {
							errMsg.Set(err.Error())
							return
						}
					}
					errMsg.Set("")
					open.Set(false)
					p := pending.Get()
					pending.Set(pendingPlay{})
					if strings.TrimSpace(p.dir) != "" {
						a.submitPlayTask(p.dir, p.name, p.kind, p.world, p.launcher, name, gamePack, nav)
					}
				})
			})
		})
	})
}

func (a *App) worldPromptDialog(open *ui.Signal[bool], value, errMsg, packDir *ui.Signal[string], gamePack, nav *ui.Signal[string], namePromptOpen *ui.Signal[bool], namePromptValue, namePromptErr *ui.Signal[string], pending *ui.Signal[pendingPlay]) {
	ui.Dialog(open, func(panel ui.Element) {
		panel.Style(s.Width(440))
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Text("Play in a world").Style(s.FontSize(18), s.FontWeight(s.Bold))
			ui.Text("Enter the world folder name to open.").Style(s.TextColor(s.Palette.TextMuted))
			ui.TextInput(value).Placeholder("World name").Label("World")
			ui.Show(func() bool { return strings.TrimSpace(errMsg.Get()) != "" }, func() {
				ui.Text(errMsg.Get).Style(s.TextColor(s.Palette.Danger))
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").OnClick(func() {
					errMsg.Set("")
					open.Set(false)
				})
				ui.Button("Play").OnClick(func() {
					world := strings.TrimSpace(value.Get())
					if world == "" {
						errMsg.Set("World name is required")
						return
					}
					dir := packDir.Get()
					display := filepath.Base(dir)
					if p, ok := a.packByDir(dir); ok {
						display = p.DisplayName()
					}
					errMsg.Set("")
					open.Set(false)
					a.requestPlay(dir, display, tasks.KindPlay, world, string(model.LauncherPackdex), gamePack, nav, namePromptOpen, namePromptValue, namePromptErr, pending)
				})
			})
		})
	})
}

func (a *App) openGameFolder(dir string) {
	if a.Engine == nil {
		return
	}
	status, err := a.Engine.GameStatus(dir)
	if err != nil {
		a.showError(err)
		return
	}
	if strings.TrimSpace(status.Dir) == "" {
		a.showError(fmt.Errorf("game folder is not known yet"))
		return
	}
	if err := mygo.Shell.OpenPath(status.Dir); err != nil {
		a.showError(err)
	}
}

func (a *App) contentScreen(nav *ui.Signal[string], query, typeFilter, selectedEntry *ui.Signal[string], gamePack *ui.Signal[string], namePromptOpen *ui.Signal[bool], namePromptValue, namePromptErr *ui.Signal[string], pending *ui.Signal[pendingPlay], worldPromptOpen *ui.Signal[bool], worldPromptValue, worldPromptErr, worldPromptPack *ui.Signal[string]) {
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
		a.contentHeader(dir, query, typeFilter, gamePack, nav, namePromptOpen, namePromptValue, namePromptErr, pending, worldPromptOpen, worldPromptValue, worldPromptErr, worldPromptPack)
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

func (a *App) contentHeader(dir string, query, typeFilter *ui.Signal[string], gamePack, nav *ui.Signal[string], namePromptOpen *ui.Signal[bool], namePromptValue, namePromptErr *ui.Signal[string], pending *ui.Signal[pendingPlay], worldPromptOpen *ui.Signal[bool], worldPromptValue, worldPromptErr, worldPromptPack *ui.Signal[string]) {
	display := filepath.Base(dir)
	if p, ok := a.packByDir(dir); ok {
		display = p.DisplayName()
	}
	ui.Row().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text("Content").Style(s.FontSize(16), s.FontWeight(s.Bold))
			ui.Text(display).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		ui.Spacer()
		a.playMenu(dir, display, gamePack, nav, namePromptOpen, namePromptValue, namePromptErr, pending, worldPromptOpen, worldPromptValue, worldPromptErr, worldPromptPack)
		ui.Button("Open game").OnClick(func() {
			gamePack.Set(dir)
			nav.Set("game")
		})
		ui.Select(typeFilter, []string{"all", "mods", "resourcepacks", "shaders"}).Label("Type")
		ui.SearchField(query).Placeholder("Filter entries").Style(s.Width(260))
	})
}

type whyData struct {
	Key      string
	Result   app.WhyResult
	Warnings []model.Warning
	Err      error
	Loaded   bool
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

func kindLabel(e app.ListEntry) string {
	if !e.Locked {
		return "unlocked"
	}
	if e.Dependency {
		return "dependency"
	}
	return "direct"
}

func boolLabel(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func valueOrDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return v
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func loaderLabel(ov app.OverviewResult) string {
	if ov.Loader.Name == "" {
		return "—"
	}
	if ov.Loader.Version == "" {
		return ov.Loader.Name
	}
	return ov.Loader.Name + " " + ov.Loader.Version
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

func launcherLabel(ov app.OverviewResult) string {
	if ov.Launcher == nil || strings.TrimSpace(ov.Launcher.Name) == "" {
		return "—"
	}
	if ov.Launcher.Instance != "" {
		return ov.Launcher.Name + " · " + ov.Launcher.Instance
	}
	return ov.Launcher.Name
}

func (a *App) activityScreen(taskRev *ui.Signal[int]) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("Running and finished tasks").Style(s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
			ui.Text(func() string {
				_ = taskRev.Get()
				if a.Tasks == nil {
					return ""
				}
				n := a.Tasks.RunningCount()
				if n == 0 {
					return "No running tasks"
				}
				if n == 1 {
					return "1 running"
				}
				return fmt.Sprintf("%d running", n)
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})

		ui.Dynamic(func() {
			_ = taskRev.Get()
			if a.Tasks == nil || len(a.Tasks.Snapshots()) == 0 {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
					ui.Text("No tasks yet").Style(s.FontSize(20), s.FontWeight(s.Bold))
					ui.Text("Play or prepare a pack to see task progress here.").Style(s.TextColor(s.Palette.TextMuted))
				})
				return
			}
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.For(func() []tasks.View {
						_ = taskRev.Get()
						if a.Tasks == nil {
							return nil
						}
						return a.Tasks.Snapshots()
					}, func(t tasks.View) int64 { return t.ID }, func(t tasks.View) {
						a.taskRow(t)
					})
				})
			})
		})
	})
}

func (a *App) taskRow(t tasks.View) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(6), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(t.Kind.Label()).Style(s.FontWeight(s.Bold))
			ui.Text(t.PackName).Style(s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
			ui.Text(string(t.Status)).Style(s.TextColor(taskStatusColor(t.Status)))
			if t.Status == tasks.StatusWaiting || t.Status == tasks.StatusRunning {
				id := t.ID
				ui.Button("Cancel").OnClick(func() {
					if a.Tasks != nil {
						a.Tasks.Cancel(id)
					}
				})
			}
		})
		if strings.TrimSpace(t.Message) != "" {
			ui.Text(t.Message).Style(s.FontSize(12))
		}
		if strings.TrimSpace(t.Err) != "" {
			ui.Text(t.Err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		}
		if len(t.Log) > 0 {
			ui.Column().Style(s.Gap(2), s.Padding(4, 0, 0, 0)).Children(func() {
				start := 0
				if len(t.Log) > 8 {
					start = len(t.Log) - 8
				}
				for _, line := range t.Log[start:] {
					line := line
					ui.Text(line).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
			})
		}
	})
}

func taskStatusColor(status tasks.Status) s.Color {
	switch status {
	case tasks.StatusRunning:
		return s.Palette.Accent
	case tasks.StatusSucceeded:
		return s.Palette.Success
	case tasks.StatusFailed:
		return s.Palette.Danger
	case tasks.StatusCancelled:
		return s.Palette.Warning
	default:
		return s.Palette.TextMuted
	}
}

type gameScreenInfo struct {
	Dir     string
	Status  app.GameStatusResult
	LogTail string
	Err     error
}

func readLogTail(path string, maxBytes int64) (string, error) {
	f, err := os.Open(path) // #nosec G304 -- log path comes from local game status
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	size := st.Size()
	start := int64(0)
	if size > maxBytes {
		start = size - maxBytes
	}
	if _, err := f.Seek(start, 0); err != nil {
		return "", err
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return "", err
	}
	s := string(b)
	if start > 0 {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
		s = "...(truncated)...\n" + s
	}
	return s, nil
}

func (a *App) gameScreen(dir string, taskRev *ui.Signal[int], infoAsync *ui.Async[gameScreenInfo], _ *ui.Signal[string]) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			a.gameEmptyState()
			return
		}

		display := filepath.Base(dir)
		if p, ok := a.packByDir(dir); ok {
			display = p.DisplayName()
		}

		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Gap(2), s.Width(s.Fill)).Children(func() {
				ui.Text(display).Style(s.FontSize(18), s.FontWeight(s.Bold))
				ui.Text(dir).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			ui.Button("Refresh").OnClick(func() {
				if a.GameRefresh != nil {
					a.GameRefresh.Update(func(v int) int { return v + 1 })
				}
			})
			ui.Button("Open folder").OnClick(func() { a.openGameFolder(dir) })
			ui.Button("Stop").OnClick(func() { a.stopGame(dir, display) })
		})

		ui.Divider()

		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				a.gameTaskCard(dir, taskRev)
				a.gameStatusCard(infoAsync)
				a.gameLogCard(infoAsync)
			})
		})
	})
}

func (a *App) gameEmptyState() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
		ui.Text("No game selected").Style(s.FontSize(20), s.FontWeight(s.Bold))
		ui.Text("Play or prepare a pack to see its game status here.").Style(s.TextColor(s.Palette.TextMuted))
	})
}

func (a *App) gameTaskCard(dir string, taskRev *ui.Signal[int]) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("Task").Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Dynamic(func() {
				_ = taskRev.Get()
				if a.Tasks == nil {
					return
				}
				t, ok := a.Tasks.ActiveForPack(dir)
				if !ok {
					return
				}
				id := t.ID
				ui.Button("Cancel task").OnClick(func() { a.Tasks.Cancel(id) })
			})
		})
		ui.Dynamic(func() {
			_ = taskRev.Get()
			if a.Tasks == nil {
				ui.Text("No task system.").Style(s.TextColor(s.Palette.TextMuted))
				return
			}
			t, ok := a.Tasks.LatestForPack(dir)
			if !ok {
				ui.Text("No task for this pack yet.").Style(s.TextColor(s.Palette.TextMuted))
				return
			}
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(t.Kind.Label())
					ui.Text(string(t.Status)).Style(s.TextColor(taskStatusColor(t.Status)))
				})
				if strings.TrimSpace(t.Message) != "" {
					ui.Text(t.Message).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
				if strings.TrimSpace(t.Err) != "" {
					ui.Text(t.Err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				}
				if len(t.Log) > 0 {
					ui.Column().Style(s.Gap(2), s.Padding(4, 0, 0, 0)).Children(func() {
						start := 0
						if len(t.Log) > 10 {
							start = len(t.Log) - 10
						}
						for _, line := range t.Log[start:] {
							line := line
							ui.Text(line).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						}
					})
				}
			})
		})
	})
}

func (a *App) gameStatusCard(infoAsync *ui.Async[gameScreenInfo]) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6)).Children(func() {
		ui.Text("Game status").Style(s.FontWeight(s.Bold))
		ui.Loading(func() {
			ui.Text("Loading status…").Style(s.TextColor(s.Palette.TextMuted))
		}, func() {
			ui.Dynamic(func() {
				info := infoAsync.Get()
				if info.Err != nil {
					a.errorBlock(func() string { return errString(info.Err) })
					return
				}
				st := info.Status
				ui.Column().Style(s.Gap(4)).Children(func() {
					if st.Running {
						ui.Text("Running").Style(s.TextColor(s.Palette.Success))
						if st.PID > 0 {
							ui.Text(fmt.Sprintf("PID: %d", st.PID)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						}
						if !st.Started.IsZero() {
							ui.Text("Started: "+st.Started.Format("2006-01-02 15:04:05")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						}
					} else {
						ui.Text("Not running").Style(s.TextColor(s.Palette.TextMuted))
					}
					if strings.TrimSpace(st.Log) != "" {
						ui.Text("Log: "+st.Log).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					}
					if strings.TrimSpace(st.CrashReport) != "" {
						ui.Text("Crash report: "+st.CrashReport).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
					}
					if len(st.Reasons) > 0 {
						ui.Text("Crash reasons:").Style(s.FontSize(12), s.FontWeight(s.Bold))
						for _, r := range st.Reasons {
							r := r
							ui.Text("• "+r).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
						}
					}
				})
			})
		})
	})
}

func (a *App) gameLogCard(infoAsync *ui.Async[gameScreenInfo]) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6)).Children(func() {
		ui.Text("Log tail").Style(s.FontWeight(s.Bold))
		ui.Loading(func() {
			ui.Text("Loading log…").Style(s.TextColor(s.Palette.TextMuted))
		}, func() {
			ui.Dynamic(func() {
				info := infoAsync.Get()
				logText := strings.TrimSpace(info.LogTail)
				if logText == "" {
					ui.Text("No log output yet.").Style(s.TextColor(s.Palette.TextMuted))
					return
				}
				// Show log as selectable-ish text block; simple Text is fine.
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(360)).Children(func() {
					ui.Text(logText).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
			})
		})
	})
}

func (a *App) stopGame(dir, display string) {
	if a.Engine == nil || a.Tasks == nil {
		return
	}
	dir = filepath.Clean(dir)
	if strings.TrimSpace(display) == "" {
		display = filepath.Base(dir)
	}
	a.Tasks.Submit(tasks.KindStop, dir, display, func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
		stopped, err := a.Engine.StopGame(ctx, dir)
		if err != nil {
			return tasks.Result{}, err
		}
		if stopped {
			task.Log("Game stopped")
		} else {
			task.Log("Game was not running")
		}
		return tasks.Result{Stopped: stopped}, nil
	})
}
