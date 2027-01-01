// Package view builds the desktop UI.
package view

import (
	"context"
	"fmt"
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
	"github.com/rigerc/packdex/desktop/internal/view/kit"
)

// App is the desktop view state.
type App struct {
	Library    *library.Model
	Engine     engine.Engine
	Tasks      *tasks.Manager
	Window     *mygo.Window
	PickFolder func() (string, error)

	// problem is the last thing that went wrong outside a task. Every screen
	// shows it until it is dismissed or the next play starts.
	problem *ui.Signal[kit.Problem]

	// How much of the pack screen the details take, beside the table and below
	// it. They outlive the screen, which is made anew for each pack.
	detailsWidth, detailsHeight *ui.Signal[float32]
	// moreDetails is whether the details of an entry show all there is.
	moreDetails *ui.Signal[bool]

	// TextScale is how much larger than usual text is. At 0 the desktop says so.
	TextScale float32

	// packOrder is how the table of packs is sorted.
	packOrder *ui.Signal[ui.SortOrder]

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
		problem: ui.NewSignal(kit.Problem{}),

		packOrder: ui.NewSignal(ui.SortOrder{Column: "Name"}),

		detailsWidth:  ui.NewSignal[float32](detailsWidth),
		detailsHeight: ui.NewSignal[float32](detailsHeight),
		moreDetails:   ui.NewSignal(false),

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

// launch is what starting a game goes through: where it is started from, the
// questions it may ask first, and the pack that the Game screen shows.
type launch struct {
	nav, chosenPack, gamePack *ui.Signal[string]

	nameOpen           *ui.Signal[bool]
	nameValue, nameErr *ui.Signal[string]
	pending            *ui.Signal[pendingPlay] // waits for the name

	worldOpen                       *ui.Signal[bool]
	worldValue, worldErr, worldPack *ui.Signal[string]
}

func newLaunch(nav *ui.Signal[string]) *launch {
	return &launch{
		nav: nav, chosenPack: ui.NewSignal(""), gamePack: ui.NewSignal(""),
		nameOpen: ui.NewSignal(false), nameValue: ui.NewSignal(""), nameErr: ui.NewSignal(""),
		pending:   ui.NewSignal(pendingPlay{}),
		worldOpen: ui.NewSignal(false), worldValue: ui.NewSignal(""), worldErr: ui.NewSignal(""), worldPack: ui.NewSignal(""),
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
	l := newLaunch(nav)
	taskRev := ui.NewSignal(0)
	gameRefresh := ui.NewSignal(0)
	a.Nav = nav
	kit.UseThemes(a.TextScale)
	a.GameRefresh = gameRefresh
	a.TaskRev = taskRev

	gameInfoAsync := ui.NewAsync(func() [2]string {
		return [2]string{l.gamePack.Get(), fmt.Sprint(gameRefresh.Get())}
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
				info.LogTail = cleanLog(tail)
			}
		}
		return info, nil
	})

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
	// Progress alone, many times a second, says nothing new about the game.
	ui.Watch(func() int {
		_ = taskRev.Get()
		if a.Tasks == nil {
			return 0
		}
		return a.Tasks.Transitions()
	}, func(_, _ int) {
		if nav.Peek() == "game" {
			gameRefresh.Update(func(v int) int { return v + 1 })
		}
	})

	root := s.Of(s.Width(s.Fill), s.Height(s.Fill))
	ui.Row().Style(root).Children(func() {
		a.sidebar(nav, taskRev)
		ui.Divider()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
			// A pack has a banner of its own in place of the bar.
			ui.Show(func() bool { return !isPack(nav.Get()) }, func() {
				a.topBar(nav, taskRev)
				ui.Divider()
				a.problemBanner()
			})
			// The room below the top bar, and no more, however much a screen has to
			// show: what scrolls in it would hide its end below the window.
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
				ui.Dynamic(func() {
					switch nav.Get() {
					case "all", "":
						a.allPacksScreen(l)
					case "activity":
						a.activityScreen(taskRev)
					case "game":
						a.gameScreen(l.gamePack.Get(), taskRev, gameInfoAsync, nav)
					default:
						a.contentScreen(l)
					}
				})
			})
		})
	})

	a.namePromptDialog(l)
	a.worldPromptDialog(l)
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
		if win == nil {
			continue
		}
		// The view sets the signals, so they are only read on its thread.
		win.Update(func() {
			if a.Nav != nil && a.GameRefresh != nil && a.Nav.Peek() == "game" {
				a.GameRefresh.Update(func(v int) int { return v + 1 })
			}
		})
	}
}

func (a *App) sidebar(nav *ui.Signal[string], taskRev *ui.Signal[int]) {
	ui.Sidebar(nav, func() {
		ui.SidebarSection("Library", nil, func() {
			ui.SidebarItem("all", kit.IconPacks, "All packs")
			running := func() int {
				_ = taskRev.Get()
				if a.Tasks == nil {
					return 0
				}
				return a.Tasks.RunningCount()
			}
			ui.SidebarItem("activity", kit.IconActivity, "Activity").Children(func() {
				ui.Show(func() bool { return running() > 0 }, func() {
					ui.Badge(func() string { return fmt.Sprint(running()) }).
						Style(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))
				})
			})
			ui.SidebarItem("game", kit.IconGame, "Game")
		})
		ui.SidebarSection("Packs", nil, func() {
			ui.For(a.Library.Packs, func(p library.PackInfo) string { return p.Dir }, func(p library.PackInfo) {
				kit.SidebarTile(ui.SidebarItem(p.Dir, nil, p.DisplayName()), p.DisplayName()).Children(func() {
					if p.Err != nil {
						ui.Icon(kit.IconWarning).Label("Error").Style(s.TextColor(s.Palette.Danger), s.Shrink(0))
					}
				})
			})
		})
	}).Label("Library").Style(s.Width(240), s.MinWidth(200), s.Height(s.Fill))
}

// isPack reports whether nav is the folder of a pack, and not a screen by name.
func isPack(nav string) bool {
	return nav != "" && nav != "all" && nav != "activity" && nav != "game"
}

func (a *App) topBar(nav *ui.Signal[string], taskRev *ui.Signal[int]) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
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
					return ""
				}
			}).Style(kit.Size(kit.Title), s.FontWeight(s.Bold))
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
					return ""
				}
			}).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.TextMuted))
		})
		ui.Show(func() bool { return nav.Get() == "all" || nav.Get() == "" }, a.libraryActions)
	})
}

// foldersMenu takes folders out of the library. It deletes nothing on disk.
func (a *App) foldersMenu() {
	ui.MenuButton("Folders", func(m *ui.Menu) {
		for _, root := range a.Library.Roots.Peek() {
			m.Item("Remove from list: " + root).OnClick(func() {
				if err := a.Library.RemoveRoot(root); err != nil {
					a.showError(err)
				}
			})
		}
	})
}

// problemBanner shows what went wrong, on every screen.
func (a *App) problemBanner() {
	ui.Show(func() bool { return a.problem.Get() != kit.Problem{} }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(12, 16, 0, 16), s.Gap(8), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() { kit.ErrorBlock(a.problem.Get) })
			ui.Button("Dismiss").OnClick(func() { a.problem.Set(kit.Problem{}) })
		})
	})
}

func (a *App) addFolder() {
	if a.PickFolder == nil {
		return
	}
	dir, err := a.PickFolder()
	if err != nil {
		a.showError(err)
		return
	}
	if dir == "" {
		return
	}
	if err := a.Library.AddRoot(dir); err != nil {
		a.showError(err)
	}
}

func (a *App) packByDir(dir string) (library.PackInfo, bool) {
	for _, p := range a.Library.Packs.Peek() {
		if p.Dir == dir {
			return p, true
		}
	}
	return library.PackInfo{}, false
}

// playItems are the other ways to start a pack.
func (a *App) playItems(m *ui.Menu, l *launch, dir, name string) {
	m.Item("Play in a world…").OnClick(func() {
		l.worldPack.Set(dir)
		l.worldValue.Set("")
		l.worldErr.Set("")
		l.worldOpen.Set(true)
	})
	m.Item("Prepare for offline").OnClick(func() {
		a.requestPlay(l, dir, name, tasks.KindPrepare, "", ownLauncher)
	})
	m.Item("Open game folder").OnClick(func() { a.openGameFolder(dir) })
	p, ok := a.packByDir(dir)
	if ok && p.Overview.Launcher != nil && strings.TrimSpace(p.Overview.Launcher.Name) != "" {
		m.Separator()
		label := "Play in linked launcher (" + p.Overview.Launcher.Name + ")"
		launcherName := p.Overview.Launcher.Name
		m.Item(label).OnClick(func() {
			a.requestPlay(l, dir, name, tasks.KindPlay, "", launcherName)
		})
	}
}

func (a *App) requestPlay(l *launch, dir, name string, kind tasks.Kind, world, launcher string) {
	if a.Engine == nil || a.Tasks == nil {
		return
	}
	if launcher == "" {
		launcher = ownLauncher
	}
	own := launcher == ownLauncher
	if kind == tasks.KindPlay && own {
		entry, err := a.Engine.ConfigGet("player_name")
		if err != nil {
			a.showError(err)
			return
		}
		if strings.TrimSpace(entry.Value) == "" {
			l.pending.Set(pendingPlay{kind: kind, dir: dir, name: name, world: world, launcher: launcher})
			l.nameValue.Set("")
			l.nameErr.Set("")
			l.nameOpen.Set(true)
			return
		}
	}
	a.submitPlayTask(l, dir, name, kind, world, launcher, "")
}

func (a *App) showError(err error) {
	if err == nil {
		return
	}
	a.problem.Set(kit.ProblemOf(err))
}

func (a *App) submitPlayTask(l *launch, dir, name string, kind tasks.Kind, world, launcher, player string) {
	if a.Engine == nil || a.Tasks == nil {
		return
	}
	dir = filepath.Clean(dir)
	display := name
	if strings.TrimSpace(display) == "" {
		display = filepath.Base(dir)
	}
	a.problem.Set(kit.Problem{})
	a.Tasks.Submit(kind, dir, display, func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
		req := app.PlayRequest{
			WorkDir:  dir,
			Launcher: launcher,
			World:    world,
			Prepare:  kind == tasks.KindPrepare,
			Detach:   kind == tasks.KindPlay && (launcher == "" || launcher == ownLauncher),
			Player:   player,
			Environ:  os.Environ(),
			Progress: task.Progress(),
			Confirm: func(ctx context.Context, url string) (bool, error) {
				return a.confirmEULA(ctx, url)
			},
		}
		if launcher != "" && launcher != ownLauncher {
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
	l.gamePack.Set(dir)
	l.nav.Set("game")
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

func (a *App) namePromptDialog(l *launch) {
	ui.Dialog(l.nameOpen, func(panel ui.Element) {
		panel.Style(s.Width(440))
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Text("Player name").Style(kit.Size(kit.Heading), s.FontWeight(s.Bold))
			ui.Text("Choose a name for offline play. Use 3-16 letters, numbers, or underscores.").Style(s.TextColor(s.Palette.TextMuted))
			ui.Text("Offline mode uses this name without a Microsoft account. Public servers that require accounts will not work.").Style(kit.Size(kit.Caption), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(l.nameValue).Placeholder("Player name").Label("Name")
			ui.Show(func() bool { return strings.TrimSpace(l.nameErr.Get()) != "" }, func() {
				ui.Text(l.nameErr.Get).Style(s.TextColor(s.Palette.Danger))
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").OnClick(func() {
					l.nameErr.Set("")
					l.nameOpen.Set(false)
				})
				ui.Button("Save and play").OnClick(func() {
					name := strings.TrimSpace(l.nameValue.Get())
					if err := model.CheckPlayerName(name); err != nil {
						l.nameErr.Set(err.Error())
						return
					}
					if a.Engine != nil {
						if _, err := a.Engine.ConfigSet(context.Background(), "player_name", name); err != nil {
							l.nameErr.Set(err.Error())
							return
						}
					}
					l.nameErr.Set("")
					l.nameOpen.Set(false)
					p := l.pending.Get()
					l.pending.Set(pendingPlay{})
					if strings.TrimSpace(p.dir) != "" {
						a.submitPlayTask(l, p.dir, p.name, p.kind, p.world, p.launcher, name)
					}
				})
			})
		})
	})
}

func (a *App) worldPromptDialog(l *launch) {
	ui.Dialog(l.worldOpen, func(panel ui.Element) {
		panel.Style(s.Width(440))
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Text("Play in a world").Style(kit.Size(kit.Heading), s.FontWeight(s.Bold))
			ui.Text("Enter the world folder name to open.").Style(s.TextColor(s.Palette.TextMuted))
			ui.TextInput(l.worldValue).Placeholder("World name").Label("World")
			ui.Show(func() bool { return strings.TrimSpace(l.worldErr.Get()) != "" }, func() {
				ui.Text(l.worldErr.Get).Style(s.TextColor(s.Palette.Danger))
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").OnClick(func() {
					l.worldErr.Set("")
					l.worldOpen.Set(false)
				})
				ui.Button("Play").OnClick(func() {
					world := strings.TrimSpace(l.worldValue.Get())
					if world == "" {
						l.worldErr.Set("World name is required")
						return
					}
					dir := l.worldPack.Get()
					display := filepath.Base(dir)
					if p, ok := a.packByDir(dir); ok {
						display = p.DisplayName()
					}
					l.worldErr.Set("")
					l.worldOpen.Set(false)
					a.requestPlay(l, dir, display, tasks.KindPlay, world, ownLauncher)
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
