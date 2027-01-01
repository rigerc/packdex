package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Sizes of text, as parts of the theme's own size, so that they follow the text
// size of the user. Text without one is the theme's size.
const (
	Caption = 0.86
	Section = 1.15
	Heading = 1.3
	Title   = 1.55
)

// Size is a size of text. Make it while a view is made.
func Size(rem float32) s.Attr {
	c := ui.Current()
	return s.FontSize(func() float32 { return c.Theme().Rem(rem) })
}

// Muted colors supporting text.
var Muted = s.TextColor(s.Palette.TextMuted)

// Light is the look of the app by day: white and navy, as the web page that
// packdex makes of a pack.
func Light() *ui.Theme {
	t := ui.LightTheme().WithAccent(s.Hex("#2b4fd8"))
	t.Background = s.Hex("#ffffff")
	t.Surface = s.Hex("#f2f5fc")
	t.SurfaceHover = s.Hex("#e6ebf9")
	t.SurfacePressed = s.Hex("#d9e1f5")
	t.Border = s.Hex("#d3dcf0")
	t.Text = s.Hex("#0f1a3a")
	t.TextMuted = s.Hex("#515f85")
	t.Danger = s.Hex("#c01f2a")
	t.Warning = s.Hex("#8a5000")
	t.Success = s.Hex("#0f7a3d")
	t.Radius = 7
	return t
}

// Dark is the look of the app by night.
func Dark() *ui.Theme {
	t := ui.DarkTheme().WithAccent(s.Hex("#4668ea"))
	t.Background = s.Hex("#0c1228")
	t.Surface = s.Hex("#161f3f")
	t.SurfaceHover = s.Hex("#1f2a52")
	t.SurfacePressed = s.Hex("#293665")
	t.Border = s.Hex("#2f3c6c")
	t.Text = s.Hex("#eef2ff")
	t.TextMuted = s.Hex("#a7b3d9")
	t.Danger = s.Hex("#ff7b80")
	t.Warning = s.Hex("#ffc04d")
	t.Success = s.Hex("#52d68a")
	t.Radius = 7
	return t
}

// UseThemes gives the window the looks of the app. They follow the appearance,
// the contrast and the text size of the desktop, but keep the accent of the app.
// A textScale above 0 is used in place of the desktop's.
func UseThemes(textScale float32) {
	c := ui.Current()
	ui.Effect(func() {
		p := c.Preferences()
		p.Accent = s.Color{}
		if textScale > 0 {
			p.TextScale = textScale
		}
		c.SetThemes(Light().WithPreferences(p), Dark().WithPreferences(p))
	})
}
