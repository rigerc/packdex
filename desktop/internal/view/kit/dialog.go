package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DialogTitle is the heading of a dialog.
func DialogTitle(text string) ui.Element {
	return ui.Text(text).Style(Size(Heading), s.FontWeight(s.Semibold)).Role(ui.RoleHeading)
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
		s.Width(18), s.Height(18), s.Shrink(0), s.Radius(5), s.BorderWidth(1.5), s.Align(s.Center), s.Justify(s.Center),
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
			ui.Icon(IconCheck).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.AccentText))
		})
	})
}
