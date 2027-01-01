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
	Display = 1.85
)

// Size is a size of text. Make it while a view is made.
func Size(rem float32) s.Attr {
	c := ui.Current()
	return s.FontSize(func() float32 { return c.Theme().Rem(rem) })
}

// TextScale is how much larger than usual the text of the user is. Read where it
// is followed, as in a memo.
func TextScale(c *ui.Context) float32 { return textScaleOf(c.Theme()) }

func textScaleOf(t *ui.Theme) float32 { return t.Rem(1) / ui.LightTheme().Rem(1) }

// Scaled is a length that grows with the text beside it. Make it while a view is
// made.
func Scaled(length float32) func() float32 {
	c := ui.Current()
	return func() float32 { return length * TextScale(c) }
}

// Muted colors supporting text.
var Muted = s.TextColor(s.Palette.TextMuted)

// Ground is under the whole window, below the panels and the cards.
var Ground = s.LightDark(s.Hex("#eceef2"), s.Hex("#0e0f12"))

// Figures keeps the digits of versions and counts under each other.
var Figures = s.FontFeatures("tnum")

// Light is the look of the app by day.
func Light() *ui.Theme {
	t := ui.LightTheme().WithAccent(s.Hex("#0f7a45"))
	t.Background = s.Hex("#ffffff")
	t.Surface = s.Hex("#f1f2f5")
	t.SurfaceHover = s.Hex("#e7e9ee")
	t.SurfacePressed = s.Hex("#dcdfe6")
	t.Border = s.Hex("#d8dbe2")
	t.Text = s.Hex("#15181e")
	t.TextMuted = s.Hex("#515967")
	t.Danger = s.Hex("#b81e29")
	t.Warning = s.Hex("#854d00")
	t.Success = s.Hex("#0f7a3d")
	t.Radius = 8
	return t
}

// Dark is the look of the app by night, and the one it is drawn for.
func Dark() *ui.Theme {
	t := ui.DarkTheme().WithAccent(s.Hex("#2fd07a"))
	t.AccentText = s.Hex("#04210f")
	t.Background = s.Hex("#17191e")
	t.Surface = s.Hex("#22252b")
	t.SurfaceHover = s.Hex("#2b2f37")
	t.SurfacePressed = s.Hex("#353a44")
	t.Border = s.Hex("#31353e")
	t.Text = s.Hex("#e9ebee")
	t.TextMuted = s.Hex("#a9b0bb")
	t.Danger = s.Hex("#ff7b80")
	t.Warning = s.Hex("#ffc04d")
	t.Success = s.Hex("#52d68a")
	t.Radius = 8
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
