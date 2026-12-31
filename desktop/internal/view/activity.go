package view

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"

	"github.com/rigerc/packdex/desktop/internal/tasks"
	"github.com/rigerc/packdex/desktop/internal/view/kit"
)

func (a *App) activityScreen(taskRev *ui.Signal[int]) {
	ids := func() []int64 {
		_ = taskRev.Get()
		if a.Tasks == nil {
			return nil
		}
		return a.Tasks.IDs()
	}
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
				return fmt.Sprintf("%d running", n)
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		ui.Show(func() bool { return len(ids()) > 0 }, func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					// By ID, so that progress changes a row and never makes it anew:
					// a button that is made anew loses the click on it.
					ui.For(ids, func(id int64) int64 { return id }, func(id int64) { a.taskRow(id, taskRev) })
				})
			})
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
				ui.Text("No tasks yet").Style(s.FontSize(20), s.FontWeight(s.Bold))
				ui.Text("Play or prepare a pack to see task progress here.").Style(s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

// card is the frame of a task or of a part of the Game screen.
func card(content func()) {
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(12), s.Gap(6), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6),
	).Children(content)
}

func (a *App) taskRow(id int64, taskRev *ui.Signal[int]) {
	task := ui.NewMemoFunc(func() tasks.View {
		_ = taskRev.Get()
		v, _ := a.Tasks.Get(id)
		return v
	}, nil)
	card(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { return task.Get().Kind.Label() }).Style(s.FontWeight(s.Bold))
			ui.Text(func() string { return task.Get().PackName }).Style(s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
			taskStatus(task.Get)
			ui.Show(func() bool { return !task.Get().Status.IsTerminal() }, func() {
				ui.Button("Cancel").OnClick(func() { a.Tasks.Cancel(id) })
			})
		})
		taskDetails(task.Get, 8)
	})
}

func taskStatus(task func() tasks.View) {
	ui.Text(func() string { return string(task().Status) }).
		Style(s.TextColor(func() s.Color { return taskStatusColor(task().Status) }))
}

// taskDetails shows what a task does, how far it is, why it failed, and its last
// lines.
func taskDetails(task func() tasks.View, lines int) {
	// The error has its message already.
	message := func() string {
		if t := task(); t.Err == "" {
			return strings.TrimSpace(t.Message)
		}
		return ""
	}
	ui.Show(func() bool { return message() != "" }, func() {
		ui.Text(message).Style(s.FontSize(12))
	})
	ui.Show(func() bool { return task().Progress.Total > 0 }, func() {
		ui.ProgressBar(func() float64 { return progressPart(task().Progress) }).Label("Download")
		ui.Text(func() string { return progressText(task().Progress) }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
	ui.Show(func() bool { return task().Status == tasks.StatusFailed }, func() {
		kit.ErrorBlock(func() kit.Problem {
			t := task()
			return kit.Problem{Message: t.Err, Hint: t.Hint, Entries: strings.Join(t.Entries, "\n")}
		})
	})
	log := func() string {
		t := task()
		said := t.Log
		// The last line is the message above.
		if n := len(said); n > 0 && said[n-1] == message() {
			said = said[:n-1]
		}
		return strings.Join(said[max(0, len(said)-lines):], "\n")
	}
	ui.Show(func() bool { return log() != "" }, func() {
		ui.Text(log).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
}

// progressPart is how much of a download is there, from 0 to 1.
func progressPart(e app.Event) float64 {
	switch {
	case e.TotalBytes > 0:
		return min(1, float64(e.Bytes)/float64(e.TotalBytes))
	case e.Total > 0:
		return min(1, float64(e.Done)/float64(e.Total))
	default:
		return 0
	}
}

func progressText(e app.Event) string {
	text := fmt.Sprintf("%d of %d files", e.Done, e.Total)
	if e.TotalBytes > 0 {
		const mb = 1_000_000
		text += fmt.Sprintf(" · %.1f of %.1f MB", float64(e.Bytes)/mb, float64(e.TotalBytes)/mb)
	}
	return text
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
