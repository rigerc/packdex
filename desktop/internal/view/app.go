// Package view builds the desktop UI.
package view

import (
	"context"
	"fmt"
	"maps"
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

	// foldersOpen is whether the library folders dialog is open.
	foldersOpen *ui.Signal[bool]

	// How much of the pack screen the details take, beside the table and below
	// it. They outlive the screen, which is made anew for each pack.
	detailsWidth, detailsHeight *ui.Signal[float32]
	// moreDetails is whether the details of an entry show all there is.
	moreDetails *ui.Signal[bool]

	// TextScale is how much larger than usual text is. At 0 the desktop says so.
	TextScale float32

	// packOrder is how the table of packs is sorted.
	packOrder *ui.Signal[ui.SortOrder]
	// packQuery is what the library is searched for, and nonePack whether that
	// finds nothing.
	packQuery *ui.Signal[string]
	nonePack  *ui.Memo[bool]

	// running are the folders of the packs whose game runs.
	running *ui.Set[string]
	// crashes are the packs whose last game did not end well, by their folders,
	// and seenCrashes the ones of these that the user has looked at.
	crashes     *ui.Signal[map[string]crashMark]
	seenCrashes *ui.Signal[map[string]crashMark]

	// Set by View() for polling.
	Nav         *ui.Signal[string]
	GameRefresh *ui.Signal[int]
	TaskRev     *ui.Signal[int]
	// shownGame is the folder of the pack whose game shows, or "". It follows
	// what it reads.
	shownGame func() string
	// gamesRefresh looks again at which games run.
	gamesRefresh *ui.Signal[int]

	// refreshPackFn is a test hook. When set, it is called instead of the real
	// window-thread refresh.
	refreshPackFn func(dir string)
}

// New creates a desktop view app.
func New(lib *library.Model, eng engine.Engine, taskMgr *tasks.Manager) *App {
	return &App{
		Library: lib,
		Engine:  eng,
		Tasks:   taskMgr,
		problem: ui.NewSignal(kit.Problem{}),

		foldersOpen: ui.NewSignal(false),

		running:      ui.NewSet[string](),
		crashes:      ui.NewSignalFunc(map[string]crashMark{}, maps.Equal[map[string]crashMark, map[string]crashMark]),
		seenCrashes:  ui.NewSignalFunc(map[string]crashMark{}, maps.Equal[map[string]crashMark, map[string]crashMark]),
		gamesRefresh: ui.NewSignal(0),

		packOrder: ui.NewSignal(ui.SortOrder{Column: "Name"}),
		packQuery: ui.NewSignal(""),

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
// questions it may ask first, and the pack that shows its game.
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

	// The pack whose game shows, or "".
	a.shownGame = func() string {
		if dir := nav.Get(); isPack(dir) && l.gamePack.Get() == dir {
			return dir
		}
		return ""
	}
	game := ui.NewAsync(func() [2]string {
		return [2]string{a.shownGame(), fmt.Sprint(gameRefresh.Get())}
	}, func(_ context.Context, key [2]string) (gameInfo, error) { return a.readGame(key[0]), nil })

	if a.Tasks != nil {
		a.Tasks.SetOnChange(func() {
			a.post(func() {
				taskRev.Update(func(v int) int { return v + 1 })
			})
		})
	}
	// Progress alone, many times a second, says nothing new about the game.
	transitions := ui.NewMemo(func() int {
		_ = taskRev.Get()
		if a.Tasks == nil {
			return 0
		}
		return a.Tasks.Transitions()
	})
	ui.Watch(transitions.Get, func(_, _ int) {
		gameRefresh.Update(func(v int) int { return v + 1 })
	})
	a.watchGames(transitions, game)

	// The window has the light of the pack that is open.
	light := func() string {
		if dir := nav.Get(); isPack(dir) {
			_ = a.Library.Packs.Get()
			if p, ok := a.packByDir(dir); ok {
				return p.DisplayName()
			}
		}
		return ""
	}
	kit.Backdrop(ui.Row(), light).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(232), s.MinWidth(200), s.Height(s.Fill)).Children(func() {
			kit.Brand()
			a.sidebar(nav, taskRev)
		})
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0)).Children(func() {
			// A pack has a header of its own in place of the bar.
			ui.Show(func() bool { return !isPack(nav.Get()) }, func() {
				a.topBar(nav, taskRev)
				a.problemBanner(s.Padding(0, 16, 12, 16))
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
					default:
						a.contentScreen(l, game)
					}
				})
			})
		})
	})

	a.namePromptDialog(l)
	a.worldPromptDialog(l)
	a.foldersDialog()
}

func (a *App) post(fn func()) {
	if a.Window != nil {
		a.Window.Update(fn)
	}
}

// refreshPack has the library read the pack again on the window's thread.
func (a *App) refreshPack(dir string) {
	if a.refreshPackFn != nil {
		a.refreshPackFn(dir)
		return
	}
	if a.Library == nil || a.Window == nil {
		return
	}
	a.Window.Update(func() { a.Library.RefreshPack(dir) })
}

// How often the game that shows is looked at, and how many of these looks there
// are to one at the games of all packs.
const (
	gamePoll      = 2 * time.Second
	gamesPollEach = 5
)

// PollGameStatus looks again and again at whether games run: often at the one
// that shows, and now and then at all of them. It blocks and should be run in a
// goroutine.
func (a *App) PollGameStatus(ctx context.Context, win *mygo.Window) {
	ticker := time.NewTicker(gamePoll)
	defer ticker.Stop()
	for n := 1; ; n++ {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if win == nil {
			continue
		}
		// The view sets the signals, so they are only read on its thread.
		win.Update(func() {
			if a.GameRefresh == nil {
				return
			}
			if ui.Untrack(a.shownGame) != "" {
				a.GameRefresh.Update(func(v int) int { return v + 1 })
			}
			if n%gamesPollEach == 0 {
				a.gamesRefresh.Update(func(v int) int { return v + 1 })
			}
		})
	}
}

func (a *App) sidebar(nav *ui.Signal[string], taskRev *ui.Signal[int]) {
	chosen := func(id string) func() bool { return func() bool { return nav.Get() == id } }
	focused := ui.NewSignal(false)
	ui.Sidebar(nav, func() {
		ui.SidebarSection("Library", nil, func() {
			kit.SidebarIcon(ui.SidebarItem("all", nil, "All packs"), kit.IconPacks, chosen("all"), focused.Get)
			running := func() int {
				_ = taskRev.Get()
				if a.Tasks == nil {
					return 0
				}
				return a.Tasks.RunningCount()
			}
			kit.SidebarIcon(ui.SidebarItem("activity", nil, "Activity"), kit.IconActivity, chosen("activity"), focused.Get).Children(func() {
				ui.Show(func() bool { return running() > 0 }, func() {
					ui.Badge(func() string { return fmt.Sprint(running()) }).
						Style(s.Background(s.Palette.Text), s.TextColor(s.Palette.Background))
				})
			})
		})
		ui.Show(a.hasPacks, func() {
			// The first of its parent, which a section has no room above.
			ui.SidebarSection("Packs", nil, func() {
				ui.For(a.Library.Packs, func(p library.PackInfo) string { return p.Dir }, func(p library.PackInfo) {
					kit.SidebarTile(ui.SidebarItem(p.Dir, nil, p.DisplayName()), p.DisplayName(), chosen(p.Dir), focused.Get).Children(func() {
						ui.Show(func() bool { return a.running.Has(p.Dir) }, func() {
							ui.Icon(kit.IconPlay).Label("Running").Tooltip("Running").Style(s.Shrink(0), s.TextColor(s.Palette.Success))
						}, func() {
							ui.Show(func() bool { return a.crashed(p.Dir) }, func() {
								ui.Icon(kit.IconWarning).Label("Crashed").Tooltip("The last game crashed").Style(s.Shrink(0), s.TextColor(s.Palette.Danger))
							})
						})
						if p.Err != nil {
							ui.Icon(kit.IconWarning).Label("Error").Style(s.Shrink(0), s.TextColor(s.Palette.Danger))
						}
					})
				})
			}).Style(s.PaddingTop(12))
		})
	}).Label("Library").OnFocus(focused.Set).FocusRing(false).Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(s.Transparent))
}

// isPack reports whether nav is the folder of a pack, and not a screen by name.
func isPack(nav string) bool {
	return nav != "" && nav != "all" && nav != "activity"
}

func (a *App) topBar(nav *ui.Signal[string], taskRev *ui.Signal[int]) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(16, 16, 14, 16), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.Column().Style(s.Gap(2), s.Grow(1), s.Shrink(0), s.NoWrap(true)).Children(func() {
			ui.Text(func() string {
				n := nav.Get()
				switch n {
				case "all", "":
					return "All packs"
				case "activity":
					return "Activity"
				default:
					return ""
				}
			}).Style(kit.Size(kit.Title), s.FontWeight(s.Bold))
			ui.Text(func() string {
				n := nav.Get()
				switch n {
				case "all", "":
					packs := a.Library.Packs.Get()
					return countLine(len(findPacks(packs, a.packQuery.Get())), len(packs), "pack", "packs")
				case "activity":
					_ = taskRev.Get()
					if a.Tasks == nil {
						return "No tasks"
					}
					return tasksLine(a.Tasks.Snapshots())
				default:
					return ""
				}
			}).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.TextMuted))
		})
		ui.Show(func() bool { return nav.Get() == "all" || nav.Get() == "" }, a.libraryActions)
	})
}

// foldersButton opens the library folder management dialog.
func (a *App) foldersButton() {
	ui.Button("Folders…").OnClick(func() { a.foldersOpen.Set(true) })
}

// foldersDialog manages the folders packdex scans for packs. Removing a folder
// only takes it out of the library; it deletes nothing on disk.
func (a *App) foldersDialog() {
	ui.Dialog(a.foldersOpen, func(panel ui.Element) {
		panel.Style(s.Width(600))
		ui.Column().Style(s.Gap(12)).Children(func() {
			kit.DialogTitle("Library folders")
			ui.Text("Packdex scans these folders for packs. Removing a folder only takes it out of this list.").Style(kit.Muted)
			ui.Dynamic(func() {
				roots := a.Library.Roots.Get()
				packs := a.Library.Packs.Get()
				if len(roots) == 0 {
					ui.Column().Style(s.Width(s.Fill), s.Padding(20, 0), s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.Text("No folders configured.").Style(kit.Muted)
						kit.WithIcon(ui.PrimaryButton(""), kit.IconFolderPlus, "Add folder…").OnClick(a.addFolder)
					})
					return
				}
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(room(360, 60, 240))).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						for _, root := range roots {
							root := root
							a.folderRow(root, rootPackCount(packs, root))
						}
					})
				})
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
				ui.Button("Refresh").OnClick(func() { a.Library.RefreshAll() })
				ui.Button("Close").OnClick(func() { a.foldersOpen.Set(false) })
				kit.WithIcon(ui.PrimaryButton(""), kit.IconFolderPlus, "Add folder…").OnClick(a.addFolder)
			})
		})
	})
}

func (a *App) folderRow(root string, packCount int) {
	missing := rootMissing(root)
	ui.Row().Style(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(12), s.Align(s.Center),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(8),
	).Children(func() {
		ui.Icon(kit.IconFolder).Style(s.Width(18), s.Height(18), s.Shrink(0), s.TextColor(s.Palette.TextMuted))
		ui.Column().Style(s.Grow(1), s.Width(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(root).Style(s.SingleLine(true)).TooltipTruncated()
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				if missing {
					ui.Text("Missing").Style(kit.Size(kit.Caption), s.TextColor(s.Palette.Danger))
				}
				ui.Text(folderPackCountLabel(packCount)).Style(kit.Size(kit.Caption), kit.Muted)
			})
		})
		ui.Row().Style(s.Gap(8), s.Shrink(0), s.Align(s.Center)).Children(func() {
			open := ui.Button("Open folder").Label("Open folder: " + root)
			open.OnClick(func() { a.openPath(root) })
			open.Disabled(func() bool { return missing })
			ui.Button("Remove from list").Label("Remove from list: " + root).OnClick(func() {
				if err := a.Library.RemoveRoot(root); err != nil {
					a.showError(err)
				}
			})
		})
	})
}

func rootPackCount(packs []library.PackInfo, root string) int {
	n := 0
	for _, p := range packs {
		if p.Root == root {
			n++
		}
	}
	return n
}

func folderPackCountLabel(n int) string {
	switch n {
	case 0:
		return "No packs found"
	case 1:
		return "1 pack"
	default:
		return fmt.Sprintf("%d packs", n)
	}
}

func rootMissing(root string) bool {
	_, err := os.Stat(root)
	return err != nil
}

// problemBanner shows what went wrong, on every screen, with the room around it
// that its place asks for.
func (a *App) problemBanner(around s.Attr) {
	ui.Show(func() bool { return a.problem.Get() != kit.Problem{} }, func() {
		ui.Column().Style(s.Width(s.Fill), around, s.Shrink(0)).Children(func() {
			kit.ErrorBlock(a.problem.Get, func() {
				ui.Button("Dismiss").OnClick(func() { a.problem.Set(kit.Problem{}) })
			})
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
		label := "Play in linked launcher (" + launcherName(p.Overview.Launcher.Name) + ")"
		linked := p.Overview.Launcher.Name
		m.Item(label).OnClick(func() {
			a.requestPlay(l, dir, name, tasks.KindPlay, "", linked)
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
		if kind == tasks.KindPlay || kind == tasks.KindPrepare {
			// Play can sync a stale lock and save it, so the pack files may have
			// changed even when it later fails.
			a.refreshPack(dir)
		}
		if err != nil {
			return tasks.Result{Play: &res}, err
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
	l.nav.Set(dir)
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
	save := func() {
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
	}
	ui.Dialog(l.nameOpen, func(panel ui.Element) {
		panel.Style(s.Width(440))
		ui.Column().Style(s.Gap(12)).Children(func() {
			kit.DialogTitle("Player name")
			ui.Text("The game starts offline with this name, without a Microsoft account. Public servers that ask for an account do not let it in.").Style(kit.Muted)
			kit.Field("Name", "3 to 16 letters, numbers or underscores", l.nameErr, func() {
				ui.TextInput(l.nameValue).OnSubmit(save).AutoFocus()
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").OnClick(func() {
					l.nameErr.Set("")
					l.nameOpen.Set(false)
				})
				ui.PrimaryButton("Save and play").OnClick(save)
			})
		})
	})
}

func (a *App) worldPromptDialog(l *launch) {
	play := func() {
		world := strings.TrimSpace(l.worldValue.Get())
		if world == "" {
			l.worldErr.Set("Enter the name of a world.")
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
	}
	ui.Dialog(l.worldOpen, func(panel ui.Element) {
		panel.Style(s.Width(440))
		ui.Column().Style(s.Gap(12)).Children(func() {
			kit.DialogTitle("Play in a world")
			kit.Field("World", "The name of its folder in saves. The game opens it at once.", l.worldErr, func() {
				ui.TextInput(l.worldValue).OnSubmit(play).AutoFocus()
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").OnClick(func() {
					l.worldErr.Set("")
					l.worldOpen.Set(false)
				})
				ui.PrimaryButton("Play").OnClick(play)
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
