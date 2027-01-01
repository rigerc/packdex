package brand

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

const root = "../../../"

func TestCopiesAreCurrent(t *testing.T) {
	source, err := os.ReadFile(root + "assets/icon.svg")
	if err != nil {
		t.Fatal(err)
	}
	favicon, err := os.ReadFile(root + "docs/public/favicon.svg")
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"icon.svg": SVG, "docs/public/favicon.svg": favicon} {
		if !bytes.Equal(data, source) {
			t.Errorf("%s is not assets/icon.svg: run just icon", name)
		}
	}
}

// Another processor may round a pixel in another way, so a small difference is
// not an old image.
func TestImageIsCurrent(t *testing.T) {
	const tolerance = 4
	got, err := png.Decode(bytes.NewReader(PNG))
	if err != nil {
		t.Fatal(err)
	}
	box := got.Bounds()
	if box.Dx() != 1024 || box.Dy() != 1024 {
		t.Fatalf("size = %v, want 1024x1024", box)
	}
	drawing, err := ui.ParseSVG(SVG)
	if err != nil {
		t.Fatal(err)
	}
	current := image.NewRGBA(box)
	draw.Draw(current, box, got, box.Min, draw.Src)
	want := drawing.Image(box.Dx(), box.Dy(), color.Black)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			g, w := current.RGBAAt(x, y), want.RGBAAt(x, y)
			if apart(g.R, w.R) > tolerance || apart(g.G, w.G) > tolerance || apart(g.B, w.B) > tolerance || apart(g.A, w.A) > tolerance {
				t.Fatalf("icon.png at %d,%d = %v, want %v: run just icon", x, y, g, w)
			}
		}
	}
}

func apart(a, b uint8) int {
	return max(int(a), int(b)) - min(int(a), int(b))
}
