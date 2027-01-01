package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Tone is what a status means for the user.
type Tone int

// The tones, from nothing to do to something broken.
const (
	Neutral Tone = iota
	Active       // it goes on now
	Good
	Attention
	Bad
)

// toneColors are the text and the ground of a badge. The ground is opaque, so
// that the badge reads the same on a selected row.
func toneColors(t Tone) (text, ground s.Color) {
	pair := func(light, dark string) s.Color { return s.LightDark(s.Hex(light), s.Hex(dark)) }
	switch t {
	case Active:
		return pair("#1f3fb5", "#c9d5ff"), pair("#dfe7ff", "#24388a")
	case Good:
		return pair("#0b6231", "#8ff0b8"), pair("#dcf3e5", "#123a2b")
	case Attention:
		return pair("#7a4700", "#ffd58a"), pair("#fdeccd", "#45330f")
	case Bad:
		return pair("#96161c", "#ffb3b6"), pair("#fbdddd", "#4d1a26")
	default:
		return pair("#3c4766", "#c6d0f0"), pair("#e6ebf8", "#293665")
	}
}

// Status is a short word about the state of something, in the color of its tone.
func Status(tone Tone, text string) ui.Element {
	ink, ground := toneColors(tone)
	return ui.Badge(text).Style(s.Background(ground), s.TextColor(ink), s.Shrink(0))
}

// Empty fills a screen that has nothing to show yet: what goes here, and under it
// what the caller adds, as the button that brings the first one.
func Empty(icon *ui.SVG, title, explain string, more func()) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(24)).Children(func() {
		ui.Column().Style(s.Width(64), s.Height(64), s.Radius(18), s.Background(s.Palette.Surface), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(icon).Style(s.Width(30), s.Height(30), s.TextColor(s.Palette.Accent))
		})
		ui.Text(title).Style(Size(Title), s.FontWeight(s.Semibold)).Role(ui.RoleHeading)
		ui.Text(explain).Style(Muted, s.MaxWidth(420), s.TextAlign(s.Center))
		if more != nil {
			ui.Column().Style(s.Padding(8, 0, 0, 0)).Children(more)
		}
	})
}
