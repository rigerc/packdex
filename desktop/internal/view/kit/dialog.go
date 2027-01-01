package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DialogTitle is the heading of a dialog.
func DialogTitle(text string) ui.Element {
	return ui.Text(text).Style(Size(Heading), s.FontWeight(s.Semibold)).Role(ui.RoleHeading)
}

// Field is a labelled control of a dialog with a help text under it, and the
// problem with its value while there is one. Either can be left out, as "" and
// nil. The texts under a ui.Field keep one size however large the user's text is.
func Field(label, help string, problem *ui.Signal[string], control func()) {
	var helpText, problemText ui.Element
	f := ui.Field(label, func() {
		control()
		if help != "" {
			helpText = ui.Text(help).Style(Size(Caption), Muted)
		}
		if problem != nil {
			problemText = ui.Text(problem).Style(Size(Caption), s.TextColor(s.Palette.Danger)).
				Hidden(func() bool { return problem.Get() == "" })
		}
	})
	if help != "" {
		f.DescribedBy(helpText)
	}
	if problem != nil {
		f.ErrorMessage(problemText).Invalid(func() bool { return problem.Get() != "" })
	}
}

// Busy says what is going on, for as long as it does.
func Busy(text string) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Spinner().Label(text)
		ui.Text(text).Style(Muted)
	})
}

func dangerColors() (text, ground s.Color) {
	return s.Hex("#ffffff"), s.LightDark(s.Hex("#c01f2a"), s.Hex("#b3313a"))
}

// DangerButton is the button of a dialog that takes something away.
func DangerButton(label string) ui.Element {
	ink, ground := dangerColors()
	return ui.Button(label).Style(
		s.Background(ground), s.TextColor(ink), s.BorderWidth(0),
		s.Hover(s.Background(s.Hex("#a11822"))), s.Pressed(s.Background(s.Hex("#85121b"))),
	)
}

// Check shows whether a row that is chosen by a click is chosen. The row says so
// to assistive technology.
func Check(chosen func() bool) {
	ui.Column().Style(
		s.Width(Scaled(18)), s.Height(Scaled(18)), s.Shrink(0), s.Radius(5), s.BorderWidth(1.5), s.Align(s.Center), s.Justify(s.Center),
		s.BorderColor(func() s.Color {
			if chosen() {
				return s.Palette.Accent
			}
			return s.Palette.TextMuted
		}),
		s.Background(func() s.Color {
			if chosen() {
				return s.Palette.Accent
			}
			return s.Palette.Background
		}),
	).AccessHidden(true).Children(func() {
		ui.Show(chosen, func() {
			ui.Icon(IconCheck).Style(s.Width(Scaled(12)), s.Height(Scaled(12)), s.TextColor(s.Palette.AccentText))
		})
	})
}
