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
		return pair("#1d4f91", "#b9dbff"), pair("#dcebfb", "#1d3a5c")
	case Good:
		return pair("#0b6231", "#8ff0b8"), pair("#dcf3e5", "#123a2b")
	case Attention:
		return pair("#7a4700", "#ffd58a"), pair("#fdeccd", "#45330f")
	case Bad:
		return pair("#96161c", "#ffb3b6"), pair("#fbdddd", "#4d1a26")
	default:
		return pair("#3f4653", "#c9ced7"), pair("#e7e9ee", "#2b2f37")
	}
}

// Status is a short word about the state of something, in the color of its tone.
// What needs nothing from the user is plain text, so that the rest stands out.
func Status(tone Tone, text string) ui.Element {
	if tone == Good || tone == Neutral {
		return ui.Text(text).Style(Size(Caption), Muted, s.NoWrap(true), s.Shrink(0))
	}
	ink, ground := toneColors(tone)
	return ui.Badge(text).Style(s.Background(ground), s.TextColor(ink), s.Shrink(0))
}

// Empty fills a screen that has nothing to show yet: what goes here, and under it
// what the caller adds, as the button that brings the first one.
func Empty(icon *ui.SVG, title, explain string, more func()) {
	empty(func() { ui.Icon(icon).Style(s.Width(36), s.Height(36), Muted) }, title, explain, more)
}

// Welcome is Empty for the first screen of a new user, with the icon of packdex.
func Welcome(title, explain string, more func()) {
	empty(func() { Logo(64) }, title, explain, more)
}

func empty(picture func(), title, explain string, more func()) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(24)).Children(func() {
		picture()
		ui.Text(title).Style(Size(Title), s.FontWeight(s.Bold)).Role(ui.RoleHeading)
		ui.Text(explain).Style(Muted, s.MaxWidth(420), s.TextAlign(s.Center))
		if more != nil {
			ui.Column().Style(s.Padding(8, 0, 0, 0)).Children(more)
		}
	})
}
