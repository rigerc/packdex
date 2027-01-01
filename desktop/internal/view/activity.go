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
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 16, 16, 16), s.Gap(12)).Children(func() {
		ui.Show(func() bool { return len(ids()) > 0 }, func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					// By ID, so that progress changes a row and never makes it anew:
					// a button that is made anew loses the click on it.
					ui.For(ids, func(id int64) int64 { return id }, func(id int64) { a.taskRow(id, taskRev) })
				})
			})
		}, func() {
			kit.Empty(kit.IconActivity, "No tasks yet", "Play, prepare or change a pack to see its progress here.", nil)
		})
	})
}

// tasksLine counts the tasks, and first the ones that are not done.
func tasksLine(all []tasks.View) string {
	var running, waiting int
	for _, t := range all {
		switch t.Status {
		case tasks.StatusRunning:
			running++
		case tasks.StatusWaiting:
			waiting++
		}
	}
	var parts []string
	if running > 0 {
		parts = append(parts, fmt.Sprintf("%d running", running))
	}
	if waiting > 0 {
		parts = append(parts, fmt.Sprintf("%d waiting", waiting))
	}
	if len(parts) > 0 {
		return strings.Join(append(parts, fmt.Sprintf("%d total", len(all))), ", ")
	}
	return countLine(len(all), len(all), "task", "tasks")
}

// card is the frame of a task, or of a part of the game of a pack.
func card(content func()) {
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(14), s.Gap(8), s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(12), s.Shrink(0),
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
			name := task.Peek().PackName
			kit.Tile(name, 26)
			ui.Text(task.Peek().Kind.Label()).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
			ui.Text(name).Style(kit.Muted, s.SingleLine(true))
			ui.Spacer()
			taskStatus(task.Get)
			ui.Show(func() bool { return !task.Get().Status.IsTerminal() }, func() {
				ui.Button("Cancel").OnClick(func() { a.Tasks.Cancel(id) })
			})
		})
		taskDetails(task.Get, 8)
	})
}

// taskStatus is the state of a task as a badge.
func taskStatus(task func() tasks.View) {
	status := ui.NewMemo(func() tasks.Status { return task().Status })
	ui.Dynamic(func() { kit.Status(taskState(status.Get())) })
}

func taskState(status tasks.Status) (kit.Tone, string) {
	switch status {
	case tasks.StatusWaiting:
		return kit.Neutral, "Waiting"
	case tasks.StatusRunning:
		return kit.Active, "Running"
	case tasks.StatusSucceeded:
		return kit.Good, "Done"
	case tasks.StatusFailed:
		return kit.Bad, "Failed"
	case tasks.StatusCancelled:
		return kit.Neutral, "Cancelled"
	default:
		return kit.Neutral, string(status)
	}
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
		ui.Text(message).Style(kit.Size(kit.Caption))
	})
	ui.Show(func() bool { return task().Progress.Total > 0 }, func() {
		ui.ProgressBar(func() float64 { return progressPart(task().Progress) }).Label("Download")
		ui.Text(func() string { return progressText(task().Progress) }).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.TextMuted))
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
		ui.Text(log).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.TextMuted))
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
