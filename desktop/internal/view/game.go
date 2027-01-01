package view

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/crash"

	"github.com/rigerc/packdex/desktop/internal/tasks"
	"github.com/rigerc/packdex/desktop/internal/view/kit"
)

// gameInfo is the state of the game of a pack, with the end of its log.
type gameInfo struct {
	Dir     string
	Status  app.GameStatusResult
	LogTail string
	Err     error
}

// logTailBytes is how much of the end of a log shows.
const logTailBytes = 64 * 1024

// readGame looks at the game of the pack in dir, which may be "" for none.
func (a *App) readGame(dir string) gameInfo {
	info := gameInfo{Dir: dir}
	if dir == "" || a.Engine == nil {
		return info
	}
	info.Status, info.Err = a.Engine.GameStatus(dir)
	if info.Err == nil && info.Status.Log != "" {
		// Before the first game there is no log, which is nothing to report.
		if tail, err := readLogTail(info.Status.Log, logTailBytes); err == nil {
			info.LogTail = cleanLog(tail)
		}
	}
	return info
}

// crashMark is a game that did not end well: when that was, and the first reason
// of it, if one is known.
type crashMark struct {
	Ended  time.Time
	Reason string
}

// crashOf is the crash that a status tells of.
func crashOf(st app.GameStatusResult) (crashMark, bool) {
	failed := st.Last != nil && st.Last.Failed || st.CrashReport != "" || len(st.Reasons) > 0
	if st.Running || !failed {
		return crashMark{}, false
	}
	var mark crashMark
	if st.Last != nil {
		mark.Ended = st.Last.Ended
	}
	if len(st.Reasons) > 0 {
		mark.Reason = st.Reasons[0]
	}
	return mark, true
}

// crashed reports whether the last game of a pack did not end well, and follows
// it. The next game that is played settles it.
func (a *App) crashed(dir string) bool {
	_, ok := a.crashes.Get()[dir]
	return ok
}

// seeCrash remembers that the user has looked at the crash of a pack, which needs
// no more pointing out on its screen.
func (a *App) seeCrash(dir string) {
	if mark, ok := a.crashes.Peek()[dir]; ok {
		seen := maps.Clone(a.seenCrashes.Peek())
		seen[dir] = mark
		a.seenCrashes.Set(seen)
	}
}

// noteGame keeps what the status of the game of a pack says of it.
func (a *App) noteGame(dir string, st app.GameStatusResult) {
	if st.Running {
		a.running.Add(dir)
	} else {
		a.running.Delete(dir)
	}
	crashes := maps.Clone(a.crashes.Peek())
	if mark, ok := crashOf(st); ok {
		crashes[dir] = mark
	} else {
		delete(crashes, dir)
	}
	a.crashes.Set(crashes)
}

// watchGames keeps how the games are up to date: after a task, when the packs
// change, and when shown or gamesRefresh says so.
func (a *App) watchGames(transitions *ui.Memo[int], shown *ui.Async[gameInfo]) {
	all := ui.NewAsync(func() [3]int {
		return [3]int{a.gamesRefresh.Get(), transitions.Get(), a.Library.Revision.Get()}
	}, func(ctx context.Context, _ [3]int) (map[string]app.GameStatusResult, error) {
		games := map[string]app.GameStatusResult{}
		for _, p := range a.Library.PacksSnapshot() {
			if ctx.Err() != nil || a.Engine == nil {
				break
			}
			// One that cannot be asked is not known to run; its own screen says why.
			if st, err := a.Engine.GameStatus(p.Dir); err == nil {
				games[p.Dir] = st
			}
		}
		return games, nil
	})
	ui.WatchFunc(all.Get, func(games, _ map[string]app.GameStatusResult) {
		for _, dir := range append(a.running.Keys(), slices.Collect(maps.Keys(a.crashes.Peek()))...) {
			if _, ok := games[dir]; !ok {
				a.noteGame(dir, app.GameStatusResult{})
			}
		}
		for dir, st := range games {
			a.noteGame(dir, st)
		}
	}, nil)
	ui.WatchFunc(shown.Get, func(now, _ gameInfo) {
		if now.Dir != "" && now.Err == nil {
			a.noteGame(now.Dir, now.Status)
			a.seeCrash(now.Dir) // its reason shows
		}
	}, nil)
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
	start := max(0, st.Size()-maxBytes)
	// Limited, because the game goes on writing.
	b, err := io.ReadAll(io.NewSectionReader(f, start, maxBytes))
	if err != nil {
		return "", err
	}
	text := string(b)
	if start > 0 {
		_, text, _ = strings.Cut(text, "\n") // the first line is cut off
		text = "…\n" + text
	}
	return text, nil
}

// cleanLog makes the output of the game safe to show: without colour codes and
// control characters, empty lines, and more than a line can hold.
func cleanLog(text string) string {
	var lines []string
	for line := range strings.Lines(text) {
		if clean := crash.CleanText(line); clean != "" {
			lines = append(lines, clean)
		}
	}
	return strings.Join(lines, "\n")
}

// ofGame reports whether a task is about the game, and not about the files of the
// pack.
func ofGame(k tasks.Kind) bool {
	return k == tasks.KindPlay || k == tasks.KindPrepare || k == tasks.KindStop
}

// starting reports whether a task starts or stops the game of a pack, and
// follows it.
func (a *App) starting(dir string) bool {
	_ = a.TaskRev.Get()
	if a.Tasks == nil {
		return false
	}
	t, ok := a.Tasks.ActiveForPack(dir)
	return ok && ofGame(t.Kind)
}

// gamePane shows the game of a pack: what is being done to start it, how it is or
// how it ended, and its log.
func (a *App) gamePane(dir string, game *ui.Async[gameInfo]) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Label("Game").Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
			a.gameTask(dir)
			ui.Loading(func() { kit.Busy("Looking at the game…") }, func() {
				info := ui.NewMemoFunc(game.Get, nil)
				ui.Show(func() bool { return info.Get().Dir == dir }, func() {
					ui.Dynamic(func() { a.gameState(info.Get()) })
					a.gameLog(info.Get)
				}, func() { kit.Busy("Looking at the game…") })
			})
		})
	})
}

// gameTask shows the newest task of the pack while it has something to say that
// the state of the game does not.
func (a *App) gameTask(dir string) {
	task := ui.NewMemoFunc(func() tasks.View {
		_ = a.TaskRev.Get()
		if a.Tasks == nil {
			return tasks.View{}
		}
		v, _ := a.Tasks.LatestForPack(dir)
		return v
	}, nil)
	shows := func() bool {
		t := task.Get()
		return t.ID != 0 && ofGame(t.Kind) && (t.Kind != tasks.KindPlay || t.Status != tasks.StatusSucceeded)
	}
	ui.Show(shows, func() {
		card(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return task.Get().Kind.Label() }).Style(s.FontWeight(s.Semibold))
				taskStatus(task.Get)
				ui.Spacer()
				ui.Show(func() bool { return !task.Get().Status.IsTerminal() }, func() {
					ui.Button("Cancel").OnClick(func() { a.cancelStart(dir) })
				})
			})
			taskDetails(task.Get, 10)
		})
	})
}

// cancelStart ends what a pack is doing to start its game. A play may have
// started the game just now, so it is stopped too.
func (a *App) cancelStart(dir string) {
	t, ok := a.Tasks.ActiveForPack(dir)
	switch {
	case !ok:
	case t.Kind == tasks.KindPlay:
		a.stopGame(dir, t.PackName)
	default:
		a.Tasks.Cancel(t.ID)
	}
}

// gameState says how the game is, or how the last one ended and why.
func (a *App) gameState(info gameInfo) {
	st := info.Status
	_, crashed := crashOf(st)
	switch {
	case info.Err != nil:
		kit.ErrorBlock(func() kit.Problem { return kit.ProblemOf(info.Err) })
	case st.Running:
		card(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				kit.Status(kit.Active, "Running")
				ui.Text("The game is running").Style(kit.Size(kit.Section), s.FontWeight(s.Semibold))
			})
			if !st.Started.IsZero() {
				ui.Text("Since " + st.Started.Local().Format(timeLayout)).Style(kit.Muted)
			}
		})
	case crashed:
		a.gameFailed(st)
	case st.Last != nil:
		text, _ := lastGame(st.Last)
		card(func() {
			ui.Text("Not running").Style(kit.Size(kit.Section), s.FontWeight(s.Semibold))
			ui.Text(text).Style(kit.Muted)
		})
	default:
		card(func() {
			ui.Text("Not running").Style(kit.Size(kit.Section), s.FontWeight(s.Semibold))
			ui.Text("Play starts the game. The first time, it downloads Minecraft and the mods.").Style(kit.Muted)
		})
	}
}

// gameFailed says why the last game did not end well, before anything else.
func (a *App) gameFailed(st app.GameStatusResult) {
	card(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(kit.IconWarning).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.Danger))
			ui.Text("The last game did not end well").Style(kit.Size(kit.Section), s.FontWeight(s.Semibold)).Role(ui.RoleHeading)
		})
		for _, r := range st.Reasons {
			ui.Text(r).Style(s.Width(s.Fill), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Danger)).Selectable()
		}
		if len(st.Reasons) > 0 {
			ui.Text("Put that right in the content of the pack, and play again.")
		} else {
			ui.Text("packdex found no reason. The end of the log may have it.")
		}
		if text, _ := lastGame(st.Last); text != "" {
			ui.Text(text).Style(kit.Size(kit.Caption), kit.Muted)
		}
		if st.CrashReport != "" {
			ui.Row().Children(func() {
				ui.Button("Open crash report").OnClick(func() { a.openPath(st.CrashReport) }).Tooltip(st.CrashReport)
			})
		}
	})
}

func (a *App) openPath(path string) {
	if err := mygo.Shell.OpenPath(path); err != nil {
		a.showError(err)
	}
}

// gameLog shows the end of the log, once there is one.
func (a *App) gameLog(info func() gameInfo) {
	text := ui.NewMemo(func() string { return info().LogTail })
	// The scroll view stays while its text changes, and so its position. It
	// follows the end until the user scrolls away from it.
	ui.Show(func() bool { return text.Get() != "" }, func() {
		card(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("Log").Style(s.FontWeight(s.Semibold))
				ui.Spacer()
				ui.Button("Open log").OnClick(func() { a.openPath(info().Status.Log) })
			})
			ui.ScrollView().FollowEnd().Style(
				s.Width(s.Fill), s.MaxHeight(room(430, 140, 480)), s.Padding(10), s.Background(s.Palette.Surface), s.Radius(6),
			).Label("Game log").Children(func() {
				ui.Text(text).Style(s.Font("monospace"), kit.Size(kit.Caption)).Selectable()
			})
		})
	})
}

// timeLayout is how the app writes a moment.
const timeLayout = "2006-01-02 15:04"

// lastGame says how the last game ended, and whether that was bad.
func lastGame(last *app.GameEnd) (text string, failed bool) {
	if last == nil {
		return "", false
	}
	at := ""
	if !last.Ended.IsZero() {
		at = " at " + last.Ended.Local().Format(timeLayout)
	}
	switch {
	case last.Stopped:
		return "The last game was stopped" + at, false
	case last.Failed && last.ExitCode != nil && *last.ExitCode != 0:
		return fmt.Sprintf("The last game failed%s with exit code %d", at, *last.ExitCode), true
	case last.Failed:
		return "The last game crashed" + at, true
	case last.ExitCode != nil:
		return "The last game ended normally" + at, false
	default:
		return "The last game ended while packdex was closed", false
	}
}

// stopGame ends what goes on for a pack: a play that still prepares is cancelled,
// for it would only start the game to have it stopped, and a game is closed.
func (a *App) stopGame(dir, display string) {
	if a.Engine == nil || a.Tasks == nil {
		return
	}
	dir = filepath.Clean(dir)
	if strings.TrimSpace(display) == "" {
		display = filepath.Base(dir)
	}
	cancelled := a.Tasks.CancelPack(dir, tasks.KindPlay, tasks.KindPrepare)
	a.Tasks.Submit(tasks.KindStop, dir, display, func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
		// The game may have started just before the cancel.
		stopped, err := a.Engine.StopGame(ctx, dir)
		if err != nil {
			return tasks.Result{}, err
		}
		switch {
		case stopped:
			task.Log("Game stopped")
		case cancelled:
			task.Log("Cancelled before the game started")
		default:
			task.Log("Game was not running")
		}
		return tasks.Result{Stopped: stopped}, nil
	})
}
