package kit

import (
	"hash/fnv"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// artFamily is the colors of one piece of block art: most blocks are the base,
// some are in its shade, and a few are lit.
type artFamily struct{ base, shade, light s.Color }

// artFamilies are built on the colors that the packs have on the front page that
// packdex makes (internal/site).
var artFamilies = []artFamily{
	{s.Hex("#b5281a"), s.Hex("#75160d"), s.Hex("#f0705f")},
	{s.Hex("#a86e00"), s.Hex("#6b4500"), s.Hex("#f2b632")},
	{s.Hex("#0b7479"), s.Hex("#074a52"), s.Hex("#2bb8b6")},
	{s.Hex("#6a42d6"), s.Hex("#43279a"), s.Hex("#a78bfa")},
	{s.Hex("#0f7a3d"), s.Hex("#0a4f2a"), s.Hex("#45b873")},
	{s.Hex("#b0246a"), s.Hex("#701343"), s.Hex("#ec6ba6")},
	{s.Hex("#2b4fd8"), s.Hex("#172e8a"), s.Hex("#6f92f7")},
	{s.Hex("#a34a12"), s.Hex("#692c08"), s.Hex("#ee9350")},
}

// art is the block art of a name: always the same for the same name.
type art struct {
	family artFamily
	seed   uint64
}

func artOf(name string) art {
	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	seed := h.Sum64()
	return art{family: artFamilies[seed%uint64(len(artFamilies))], seed: seed}
}

// block is the color of the block at a place.
func (a art) block(column, row int) s.Color {
	// The mixing step of SplitMix64, so that neighbours have nothing in common.
	x := a.seed + uint64(row*64+column+1)*0x9e3779b97f4a7c15 // #nosec G115 -- a place is never negative
	x = (x ^ x>>30) * 0xbf58476d1ce4e5b9
	x = (x ^ x>>27) * 0x94d049bb133111eb
	switch (x ^ x>>31) % 8 {
	case 0, 1, 2:
		return a.family.shade
	case 3:
		return a.family.light
	default:
		return a.family.base
	}
}

// paint fills r with blocks, rows of them high and as many wide as fit.
func (a art) paint(p *ui.Painter, r ui.Rect, rows int, radius float32) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	p.Clip(r, radius, func() {
		p.Fill(r, a.family.base, 0)
		// About square, and whole up to the right edge.
		high := r.H / float32(rows)
		columns := max(1, int(r.W/high+0.5))
		wide := r.W / float32(columns)
		for row := range rows {
			for column := range columns {
				if c := a.block(column, row); c != a.family.base {
					p.Fill(ui.Rect{X: r.X + float32(column)*wide, Y: r.Y + float32(row)*high, W: wide, H: high}, c, 0)
				}
			}
		}
	})
}

// tileRows is how many blocks a tile has on each side.
const tileRows = 4

// Tile is the block art of a pack as a small square.
func Tile(name string, side float32) ui.Element {
	a := artOf(name)
	return ui.Box().Style(s.Width(side), s.Height(side), s.Shrink(0)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		a.paint(p, r, tileRows, side/5)
	})
}

// Banner is the block art of a pack as a strip as wide as its parent.
func Banner(name string, height float32) ui.Element {
	a := artOf(name)
	return ui.Box().Style(s.Width(s.Fill), s.Height(height), s.Shrink(0)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		a.paint(p, r, tileRows, 0)
	})
}

// The room that the tile of a pack takes in its item of the sidebar.
const (
	sidebarTile  = 16
	sidebarStart = 8
)

// SidebarTile puts the tile of a pack before the label of its item in a sidebar,
// whose own icons have a single color.
func SidebarTile(item ui.Element, name string) ui.Element {
	a := artOf(name)
	return item.Style(s.PaddingLeft(sidebarStart + sidebarTile + 8)).Draw(func(p *ui.Painter, r ui.Rect) {
		a.paint(p, ui.Rect{X: r.X + sidebarStart, Y: r.Y + (r.H-sidebarTile)/2, W: sidebarTile, H: sidebarTile}, tileRows, 4)
	})
}

// night is the ground of the banners, as of the web page of a pack.
const night = "#0a1a4a"

// Hero is the banner of a pack: a row with light text, from the night into the
// colors of its art.
func Hero(name string) ui.Element {
	shade := artOf(name).family.shade
	return ui.Row().Style(s.TextColor(s.Hex("#ffffff")), ui.GradientFill(ui.LinearGradient{
		Angle: 100, Oklab: true,
		Stops: []ui.GradientStop{{Color: s.Hex(night), At: 0.35}, {Color: shade, At: 1}},
	}))
}

// HeroPlay is the main button of a banner, which plays or stops.
func HeroPlay(icon *ui.SVG, label string) ui.Element {
	return ui.Button("").Label(label).Style(
		s.Background(s.Hex("#ffffff")), s.TextColor(s.Hex(night)), s.BorderWidth(0), s.FontWeight(s.Semibold), s.Padding(8, 18),
		s.Hover(s.Background(s.Hex("#dfe7ff"))), s.Pressed(s.Background(s.Hex("#c5d3ff"))),
	).Children(func() {
		ui.Icon(icon)
		ui.Text(label).Style(s.NoWrap(true))
	})
}

// HeroButton is another button of a banner, without a look that competes. Its
// label names it; what it shows is for the caller to add.
func HeroButton(label string) ui.Element {
	return ui.Button("").Label(label).Style(
		s.Background(s.RGBA(255, 255, 255, 0.14)), s.TextColor(s.Hex("#ffffff")), s.BorderWidth(0), s.Padding(8, 12),
		s.Hover(s.Background(s.RGBA(255, 255, 255, 0.24))), s.Pressed(s.Background(s.RGBA(255, 255, 255, 0.32))),
	)
}

// Letter stands for a project without a picture: its first letter on a tile.
func Letter(name string, side float32) ui.Element {
	first := "?"
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			first = string(unicode.ToUpper(r))
			break
		}
	}
	ink, ground := toneColors(Neutral)
	return ui.Column().Style(
		s.Width(side), s.Height(side), s.Shrink(0), s.Radius(side/4), s.Background(ground), s.TextColor(ink),
		s.Align(s.Center), s.Justify(s.Center),
	).AccessHidden(true).Children(func() {
		ui.Text(first).Style(s.FontSize(side*0.45), s.FontWeight(s.Bold))
	})
}
