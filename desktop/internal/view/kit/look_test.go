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
		for _, f := range meshFamilies {
			check("the header of a pack", s.Hex("#ffffff"), f.base)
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

func TestMeshBelongsToItsName(t *testing.T) {
	if meshOf("Skyward") != meshOf("Skyward") {
		t.Error("the same name has another mesh")
	}
	seen := map[mesh]bool{}
	for _, name := range []string{"Skyward", "Skyward 2", "Cobblestone Frontier", "Blank Slate", "Vanilla Plus Lite", "broken"} {
		seen[meshOf(name)] = true
	}
	if len(seen) < 5 {
		t.Errorf("six names have only %d meshes", len(seen))
	}
}

// Text is right on the meshes, whose colors change from place to place, so this
// measures what is drawn. A mesh grows with its box, so a third of the size will do.
func TestTextOnMeshes(t *testing.T) {
	const least = 4.5
	// worst is the least contrast of ink with what draw paints left of part.
	worst := func(theme *ui.Theme, w, h, part float32, ink s.Color, draw func(*ui.Painter, ui.Rect)) float64 {
		ui.TakeTurn(t)
		tt := ui.NewTester(func() { ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(draw) }, w, h)
		defer tt.Close()
		tt.SetDark(theme.Dark)
		tt.Frame()
		img, low := tt.Image(), math.Inf(1)
		for y := 2; y < img.Bounds().Dy()-2; y += 2 {
			for x := 2; x < int(float32(img.Bounds().Dx())*part); x += 2 {
				c := img.RGBAAt(x, y)
				low = min(low, contrast(theme.Resolve(ink), s.RGB(c.R, c.G, c.B)))
			}
		}
		return low
	}
	for f, family := range meshFamilies {
		for i, places := range meshPlaces {
			m := mesh{family: family, places: places}
			// The line of versions under the name ends before this part of the header
			// in the smallest window.
			if got := worst(Dark(), 217, 29, 0.55, s.Hex("#ffffff"), m.header); got < least {
				t.Errorf("header, family %d at %d: contrast %.2f", f, i, got)
			}
			// A long name goes on to the buttons. It is large and bold, so 3 will do.
			if got := worst(Dark(), 297, 29, 0.81, s.Hex("#ffffff"), m.header); got < 3 {
				t.Errorf("long name, family %d at %d: contrast %.2f", f, i, got)
			}
			for look, theme := range map[string]*ui.Theme{"light": Light(), "dark": Dark()} {
				if got := worst(theme, 143, 93, 1, theme.TextMuted, func(p *ui.Painter, r ui.Rect) {
					p.Fill(r, Ground, 0)
					m.glow(p, r, 0, backdropStrength(theme.Dark))
				}); got < least {
					t.Errorf("backdrop, %s, family %d at %d: contrast %.2f", look, f, i, got)
				}
			}
		}
	}
}
