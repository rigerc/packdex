package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/desktop/internal/brand"
)

var logo = ui.MustParseSVG(brand.SVG)

// Logo is the icon of packdex in its own colors. It decorates: the name beside
// it, or the title under it, says what it is.
func Logo(side float32) ui.Element {
	return ui.Image(logo).Style(s.Width(Scaled(side)), s.Height(Scaled(side)), s.Shrink(0)).AccessHidden(true)
}

// Brand is the icon and the name of packdex, for the top of the sidebar.
func Brand() ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.Padding(14, 16, 4, 16), s.Gap(8), s.Align(s.Center), s.Shrink(0)).Children(func() {
		Logo(20)
		ui.Text("packdex").Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
}
