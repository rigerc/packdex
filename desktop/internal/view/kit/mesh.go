package kit

import (
	"hash/fnv"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// meshFamily is the colors of one mesh gradient: a deep base, and the lights that
// melt into each other over it.
type meshFamily struct {
	base   s.Color
	lights [3]s.Color
}

var meshFamilies = []meshFamily{
	{s.Hex("#6b1a2a"), [3]s.Color{s.Hex("#f2603c"), s.Hex("#ffb05c"), s.Hex("#b3246e")}},
	{s.Hex("#0a4358"), [3]s.Color{s.Hex("#1fb6a6"), s.Hex("#5fd0f0"), s.Hex("#2b62d9")}},
	{s.Hex("#1a472a"), [3]s.Color{s.Hex("#6fbf4a"), s.Hex("#d6d65a"), s.Hex("#128a72")}},
	{s.Hex("#35265f"), [3]s.Color{s.Hex("#e0689a"), s.Hex("#f7a072"), s.Hex("#6a5be0")}},
	{s.Hex("#1b3f7a"), [3]s.Color{s.Hex("#8ecbf5"), s.Hex("#d3e6ff"), s.Hex("#4f7fe8")}},
	{s.Hex("#521a4e"), [3]s.Color{s.Hex("#d652b4"), s.Hex("#ff9bb0"), s.Hex("#7c49d6")}},
	{s.Hex("#5e2c12"), [3]s.Color{s.Hex("#e88a3a"), s.Hex("#f6d08a"), s.Hex("#b8433a")}},
	{s.Hex("#103a45"), [3]s.Color{s.Hex("#38c9b0"), s.Hex("#e7e08a"), s.Hex("#e8775a")}},
	{s.Hex("#3d1f6e"), [3]s.Color{s.Hex("#9b6bf2"), s.Hex("#f08fd0"), s.Hex("#2f9be0")}},
	{s.Hex("#6b1f14"), [3]s.Color{s.Hex("#f0503a"), s.Hex("#ff9f7a"), s.Hex("#7a2f8f")}},
	{s.Hex("#4a3a10"), [3]s.Color{s.Hex("#f2c230"), s.Hex("#fbe79a"), s.Hex("#d9702e")}},
	{s.Hex("#2b3244"), [3]s.Color{s.Hex("#8fa3c4"), s.Hex("#e4c9b0"), s.Hex("#5a6ea8")}},
}

// meshPlaces are where the lights of a mesh can be, as parts of its width and
// height. They keep apart, so that each color has room of its own.
var meshPlaces = [][3]ui.Point{
	{{X: 0.95, Y: 0.05}, {X: 0.62, Y: 1.1}, {X: 0.08, Y: 0.3}},
	{{X: 0.75, Y: 1.05}, {X: 0.98, Y: 0.1}, {X: 0.2, Y: 0.02}},
	{{X: 0.55, Y: 0.02}, {X: 1.02, Y: 0.85}, {X: 0.1, Y: 0.95}},
	{{X: 0.88, Y: 0.55}, {X: 0.5, Y: 1.1}, {X: 0.3, Y: 0.02}},
	{{X: 0.35, Y: 1.05}, {X: 0.8, Y: 0.0}, {X: 1.0, Y: 0.9}},
}

// mesh is the gradient of a name: always the same for the same name.
type mesh struct {
	family meshFamily
	places [3]ui.Point
}

func meshOf(name string) mesh {
	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	seed := h.Sum64()
	families, places := uint64(len(meshFamilies)), uint64(len(meshPlaces))
	return mesh{family: meshFamilies[seed%families], places: meshPlaces[seed/families%places]}
}

// paint fills r with the base and the lights.
func (m mesh) paint(p *ui.Painter, r ui.Rect, radius float32) {
	p.Fill(r, m.family.base, radius)
	m.glow(p, r, radius, 1)
}

// glow paints the lights alone over what is there, as strong as strength says.
func (m mesh) glow(p *ui.Painter, r ui.Rect, radius, strength float32) {
	if r.W <= 0 || r.H <= 0 || strength <= 0 {
		return
	}
	// A wide strip has its lights side by side, a square one over each other.
	reach := max(r.H, r.W*0.55)
	for i, light := range m.family.lights {
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: m.places[i], Radius: reach, Oklab: true,
			// Falls off as a bell, for a straight line shows its edge.
			Stops: []ui.GradientStop{
				{Color: light.Alpha(strength), At: 0},
				{Color: light.Alpha(strength * 0.82), At: 0.25},
				{Color: light.Alpha(strength * 0.4), At: 0.55},
				{Color: light.Alpha(strength * 0.1), At: 0.82},
				{Color: light.Alpha(0), At: 1},
			},
		}, radius)
	}
}

// Tile is the mesh of a pack as a small square.
func Tile(name string, side float32) ui.Element {
	m := meshOf(name)
	return ui.Box().Style(s.Width(Scaled(side)), s.Height(Scaled(side)), s.Shrink(0)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		m.paint(p, r, r.W/4)
	})
}

// Banner is the mesh of a pack as a strip as wide as its parent.
func Banner(name string, height float32) ui.Element {
	m := meshOf(name)
	return ui.Box().Style(s.Width(s.Fill), s.Height(height), s.Shrink(0)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		m.paint(p, r, 0)
	})
}

// How strong the lights of the backdrop are. Text is right on it, so they stay
// dim; TestTextOnMeshes measures them.
const (
	backdropDark  = 0.2
	backdropLight = 0.18
)

func backdropStrength(dark bool) float32 {
	if dark {
		return backdropDark
	}
	return backdropLight
}

// Backdrop paints the ground of the window on el: a dim mesh of the name that
// name follows. One fades into the next.
func Backdrop(el ui.Element, name func() string) ui.Element {
	from, to := meshOf(ui.Untrack(name)), meshOf(ui.Untrack(name))
	fade := ui.NewAnimated(1, ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut})
	ui.Watch(name, func(now, _ string) {
		from, to = to, meshOf(now)
		fade.Jump(0)
		fade.Set(1)
	})
	ui.Effect(func() {
		_ = fade.Get()
		el.Repaint()
	})
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		strength := backdropStrength(p.Theme().Dark)
		p.Fill(r, Ground, 0)
		// A desktop that asks for contrast gets a plain ground.
		if p.Preferences().HighContrast {
			return
		}
		part := fade.Peek()
		from.glow(p, r, 0, strength*(1-part))
		to.glow(p, r, 0, strength*part)
	})
}

// The room that the mark before the label of an item of the sidebar takes, at the
// usual text size.
const (
	sidebarMark   = 16
	sidebarStart  = 8
	sidebarRadius = 8 // as the theme's
)

// sidebarItem gives an item of a sidebar a mark before its label. The chosen one
// has a neutral ground, for the accent is for what acts, and a ring while the keys
// move it.
func sidebarItem(item ui.Element, chosen, focused func() bool, mark func(*ui.Painter, ui.Rect)) ui.Element {
	ring := ui.NewMemo(func() bool { return chosen() && focused() })
	ui.Effect(func() {
		_ = ring.Get()
		item.Repaint()
	})
	c := ui.Current()
	return item.Style(
		s.PaddingLeft(func() float32 { return sidebarStart + sidebarMark*TextScale(c) + 8 }),
		s.When(chosen, s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text), s.Hover(s.Background(s.Palette.SurfacePressed))),
	).Draw(func(p *ui.Painter, r ui.Rect) {
		if ring.Peek() {
			p.FocusRing(r, sidebarRadius)
		}
		side := sidebarMark * textScaleOf(p.Theme())
		mark(p, ui.Rect{X: r.X + sidebarStart, Y: r.Y + (r.H-side)/2, W: side, H: side})
	})
}

// SidebarTile puts the mesh of a pack before the label of its item.
func SidebarTile(item ui.Element, name string, chosen, focused func() bool) ui.Element {
	m := meshOf(name)
	return sidebarItem(item, chosen, focused, func(p *ui.Painter, r ui.Rect) { m.paint(p, r, r.W/4) })
}

// SidebarIcon puts an icon before the label of an item.
func SidebarIcon(item ui.Element, icon *ui.SVG, chosen, focused func() bool) ui.Element {
	return sidebarItem(item, chosen, focused, func(p *ui.Painter, r ui.Rect) { p.Icon(icon, r, s.Palette.TextMuted) })
}

// Hero is the header of a pack: a row with light text over its mesh.
func Hero(name string) ui.Element {
	m := meshOf(name)
	return ui.Row().Style(s.TextColor(s.Hex("#ffffff"))).Draw(func(p *ui.Painter, r ui.Rect) {
		m.header(p, r)
	})
}

// shade darkens a header under its text. It lets the colors through, as the base
// would not.
var shade = s.Hex("#08090c")

// header paints the mesh of a header, darker where the text is.
func (m mesh) header(p *ui.Painter, r ui.Rect) {
	m.paint(p, r, 0)
	p.FillGradient(r, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
		{Color: shade.Alpha(0.62), At: 0}, {Color: shade.Alpha(0.6), At: 0.56}, {Color: shade.Alpha(0.46), At: 0.82}, {Color: shade.Alpha(0), At: 1},
	}}, 0)
}

// HeroPlay is the main button of a header, which plays or stops. It is white, for
// the accent would be lost on a mesh with green in it.
func HeroPlay(icon *ui.SVG, label string) ui.Element {
	return ui.Button("").Label(label).Style(
		s.Background(s.Hex("#ffffff")), s.TextColor(s.Hex("#15181e")), s.BorderWidth(0), s.FontWeight(s.Semibold), s.Padding(8, 18),
		s.Hover(s.Background(s.Hex("#e9ebee"))), s.Pressed(s.Background(s.Hex("#d3d7de"))),
	).Children(func() {
		ui.Icon(icon)
		ui.Text(label).Style(s.NoWrap(true))
	})
}

// HeroButton is another button of a header, without a look that competes. Its
// label names it; what it shows is for the caller to add.
func HeroButton(label string) ui.Element {
	return ui.Button("").Label(label).Style(
		s.Background(s.RGBA(14, 15, 18, 0.55)), s.TextColor(s.Hex("#ffffff")), s.BorderWidth(0), s.Padding(8, 12),
		s.Hover(s.Background(s.RGBA(14, 15, 18, 0.7))), s.Pressed(s.Background(s.RGBA(14, 15, 18, 0.85))),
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
	return ui.Column().Style(
		s.Width(Scaled(side)), s.Height(Scaled(side)), s.Shrink(0), s.Radius(side/4), s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.TextMuted),
		s.Align(s.Center), s.Justify(s.Center),
	).AccessHidden(true).Children(func() {
		ui.Text(first).Style(s.FontSize(Scaled(side*0.5)), s.FontWeight(s.Semibold))
	})
}
