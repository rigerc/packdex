// Package kit contains small shared desktop UI helpers.
package kit

import (
	"errors"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/model"
)

// Problem is an error as the user sees it: what went wrong, what to do about it,
// and the entries it is about, one on each line.
type Problem struct {
	Message string
	Hint    string
	Entries string
}

// ProblemOf returns the parts of err, and an empty Problem for nil.
func ProblemOf(err error) Problem {
	if err == nil {
		return Problem{}
	}
	p := Problem{Message: err.Error()}
	if e, ok := errors.AsType[*model.Error](err); ok {
		p.Hint, p.Entries = e.Hint, strings.Join(e.Entries, "\n")
	}
	return p
}

// ErrorBlock shows a problem, and follows it. What actions adds is beside it, as
// the button that dismisses it.
func ErrorBlock(problem func() Problem, actions ...func()) {
	part := func(text func(Problem) string, style ...s.Attr) {
		get := func() string { return text(problem()) }
		ui.Show(func() bool { return get() != "" }, func() { ui.Text(get).Style(style...) })
	}
	ui.Row().Style(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(12), s.Align(s.Center), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(8), s.Shrink(0),
	).Children(func() {
		ui.Column().Style(s.Grow(1), s.Width(0), s.MinWidth(0), s.Gap(4)).Children(func() {
			part(func(p Problem) string { return p.Message }, s.TextColor(s.Palette.Danger))
			part(func(p Problem) string { return p.Entries }, Size(Caption))
			part(func(p Problem) string { return p.Hint }, Size(Caption), Muted)
		})
		for _, action := range actions {
			action()
		}
	})
}
