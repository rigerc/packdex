package kit

import (
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// contrast is the ratio of WCAG between two colors.
func contrast(x, y s.Color) float64 {
	light := func(c s.Color) float64 {
		part := func(v uint8) float64 {
			f := float64(v) / 255
			if f <= 0.04045 {
				return f / 12.92
			}
			return math.Pow((f+0.055)/1.055, 2.4)
		}
		return 0.2126*part(c.R) + 0.7152*part(c.G) + 0.0722*part(c.B)
	}
	a, b := light(x), light(y)
	return (max(a, b) + 0.05) / (min(a, b) + 0.05)
}

func TestTextCanBeRead(t *testing.T) {
	const least = 4.5
	for look, theme := range map[string]*ui.Theme{"light": Light(), "dark": Dark()} {
		check := func(what string, ink, ground s.Color) {
			if got := contrast(theme.Resolve(ink), theme.Resolve(ground)); got < least {
				t.Errorf("%s, %s: contrast %.2f, want %.1f", look, what, got, least)
			}
		}
		check("text on a selected row", theme.Text, theme.SurfacePressed)
		check("muted text on a selected row", theme.TextMuted, theme.SurfacePressed)
		for _, f := range artFamilies {
			check("the banner of a pack", s.Hex("#ffffff"), f.shade)
		}
		for name, ground := range map[string]s.Color{"background": theme.Background, "surface": theme.Surface} {
			check("text on the "+name, theme.Text, ground)
			check("muted text on the "+name, theme.TextMuted, ground)
			check("danger on the "+name, theme.Danger, ground)
			check("warning on the "+name, theme.Warning, ground)
			check("success on the "+name, theme.Success, ground)
		}
		ink, ground := dangerColors()
		check("a button that takes away", ink, ground)
		check("a primary button", theme.AccentText, theme.Accent)
		for tone, name := range map[Tone]string{Neutral: "neutral", Active: "active", Good: "good", Attention: "attention", Bad: "bad"} {
			ink, ground := toneColors(tone)
			check("a badge, "+name, ink, ground)
		}
	}
}

func TestArtBelongsToItsName(t *testing.T) {
	blocks := func(name string) (out [tileRows * tileRows]s.Color) {
		a := artOf(name)
		for i := range out {
			out[i] = a.block(i%tileRows, i/tileRows)
		}
		return out
	}
	first, again := blocks("Skyward"), blocks("Skyward")
	if first != again {
		t.Error("the same name has other art")
	}
	if first == blocks("Skyward 2") {
		t.Error("two names have the same art")
	}
}
