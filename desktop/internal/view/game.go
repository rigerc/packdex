package view

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/crash"

	"github.com/rigerc/packdex/desktop/internal/tasks"
	"github.com/rigerc/packdex/desktop/internal/view/kit"
)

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
	start := max(0, st.Size()-maxBytes)
	// Limited, because the game goes on writing.
	b, err := io.ReadAll(io.NewSectionReader(f, start, maxBytes))
	if err != nil {
		return "", err
	}
	text := string(b)
	if start > 0 {
		_, text, _ = strings.Cut(text, "\n") // the first line is cut off
		text = "...(truncated)...\n" + text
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
			ui.Column().Style(s.Gap(2), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
				ui.Text(display).Style(s.FontSize(18), s.FontWeight(s.Bold))
				ui.Text(dir).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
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
	task := ui.NewMemoFunc(func() tasks.View {
		_ = taskRev.Get()
		if a.Tasks == nil {
			return tasks.View{}
		}
		v, _ := a.Tasks.LatestForPack(dir)
		return v
	}, nil)
	active := func() (tasks.View, bool) {
		_ = taskRev.Get()
		if a.Tasks == nil {
			return tasks.View{}, false
		}
		return a.Tasks.ActiveForPack(dir)
	}
	card(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("Task").Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Show(func() bool { _, ok := active(); return ok }, func() {
				ui.Button("Cancel task").OnClick(func() {
					if t, ok := a.Tasks.ActiveForPack(dir); ok {
						a.Tasks.Cancel(t.ID)
					}
				})
			})
		})
		ui.Show(func() bool { return task.Get().ID != 0 }, func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return task.Get().Kind.Label() })
				taskStatus(task.Get)
			})
			taskDetails(task.Get, 10)
		}, func() {
			ui.Text("No task for this pack yet.").Style(s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (a *App) gameStatusCard(infoAsync *ui.Async[gameScreenInfo]) {
	small := s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	card(func() {
		ui.Text("Game status").Style(s.FontWeight(s.Bold))
		ui.Loading(func() {
			ui.Text("Loading status…").Style(s.TextColor(s.Palette.TextMuted))
		}, func() {
			ui.Dynamic(func() {
				info := infoAsync.Get()
				if info.Err != nil {
					kit.ErrorBlock(func() kit.Problem { return kit.ProblemOf(info.Err) })
					return
				}
				st := info.Status
				ui.Column().Style(s.Gap(4)).Children(func() {
					if st.Running {
						ui.Text("Running").Style(s.TextColor(s.Palette.Success))
						if st.PID > 0 {
							ui.Text(fmt.Sprintf("PID: %d", st.PID)).Style(small)
						}
						if !st.Started.IsZero() {
							ui.Text("Started: " + st.Started.Local().Format("2006-01-02 15:04:05")).Style(small)
						}
					} else {
						ui.Text("Not running").Style(s.TextColor(s.Palette.TextMuted))
					}
					if text, failed := lastGame(st.Last); text != "" {
						color := s.Palette.TextMuted
						if failed {
							color = s.Palette.Danger
						}
						ui.Text(text).Style(s.TextColor(color))
					}
					if strings.TrimSpace(st.Log) != "" {
						ui.Text("Log: " + st.Log).Style(small)
					}
					if strings.TrimSpace(st.CrashReport) != "" {
						ui.Text("Crash report: "+st.CrashReport).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
					}
					if len(st.Reasons) > 0 {
						ui.Text("Reasons:").Style(s.FontSize(12), s.FontWeight(s.Bold))
						for _, r := range st.Reasons {
							ui.Text("• "+r).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
						}
					}
				})
			})
		})
	})
}

// lastGame says how the last game ended, and whether that was bad.
func lastGame(last *app.GameEnd) (text string, failed bool) {
	if last == nil {
		return "", false
	}
	at := ""
	if !last.Ended.IsZero() {
		at = " at " + last.Ended.Local().Format("2006-01-02 15:04:05")
	}
	switch {
	case last.Stopped:
		return "The last game was stopped" + at, false
	case last.Failed && last.ExitCode != nil && *last.ExitCode != 0:
		return fmt.Sprintf("The last game failed%s with exit code %d; its log is below", at, *last.ExitCode), true
	case last.Failed:
		return "The last game crashed" + at, true
	case last.ExitCode != nil:
		return "The last game ended normally" + at, false
	default:
		return "The last game ended while packdex was closed", false
	}
}

func (a *App) gameLogCard(infoAsync *ui.Async[gameScreenInfo]) {
	card(func() {
		ui.Text("Log tail").Style(s.FontWeight(s.Bold))
		ui.Loading(func() {
			ui.Text("Loading log…").Style(s.TextColor(s.Palette.TextMuted))
		}, func() {
			text := func() string { return infoAsync.Get().LogTail }
			// The scroll view stays while its text changes, and so its position. It
			// follows the end until the user scrolls away from it.
			ui.Show(func() bool { return text() != "" }, func() {
				ui.ScrollView().FollowEnd().Style(s.Width(s.Fill), s.MaxHeight(360)).Label("Game log").Children(func() {
					ui.Text(text).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
			}, func() {
				ui.Text("No log output yet.").Style(s.TextColor(s.Palette.TextMuted))
			})
		})
	})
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
