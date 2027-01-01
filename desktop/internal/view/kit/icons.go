package kit

import (
	_ "embed"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed icons/layout-grid.svg
var packsSVG []byte

//go:embed icons/package-open.svg
var packOpenSVG []byte

//go:embed icons/activity.svg
var activitySVG []byte

//go:embed icons/folder.svg
var folderSVG []byte

//go:embed icons/folder-plus.svg
var folderPlusSVG []byte

//go:embed icons/plus.svg
var plusSVG []byte

//go:embed icons/refresh-cw.svg
var updateSVG []byte

//go:embed icons/triangle-alert.svg
var warningSVG []byte

//go:embed icons/play.svg
var playSVG []byte

//go:embed icons/square.svg
var stopSVG []byte

//go:embed icons/check.svg
var checkSVG []byte

//go:embed icons/x.svg
var closeSVG []byte

//go:embed icons/chevron-down.svg
var chevronDownSVG []byte

//go:embed icons/ellipsis.svg
var moreSVG []byte

// The icons of the app, which take the color of the text around them. They are
// from Lucide 1.98.0 (https://lucide.dev), under third_party/lucide/LICENSE,
// and the files keep its names. Three differ from it: play and square are filled, and
// check has a wider line, for the small box that it is in.
var (
	IconPacks       = ui.MustParseSVG(packsSVG)
	IconPackOpen    = ui.MustParseSVG(packOpenSVG)
	IconActivity    = ui.MustParseSVG(activitySVG)
	IconFolder      = ui.MustParseSVG(folderSVG)
	IconFolderPlus  = ui.MustParseSVG(folderPlusSVG)
	IconPlus        = ui.MustParseSVG(plusSVG)
	IconUpdate      = ui.MustParseSVG(updateSVG)
	IconWarning     = ui.MustParseSVG(warningSVG)
	IconPlay        = ui.MustParseSVG(playSVG)
	IconStop        = ui.MustParseSVG(stopSVG)
	IconCheck       = ui.MustParseSVG(checkSVG)
	IconClose       = ui.MustParseSVG(closeSVG)
	IconChevronDown = ui.MustParseSVG(chevronDownSVG)
	IconMore        = ui.MustParseSVG(moreSVG)
)

// WithIcon puts an icon before the label of a button that is made without one. It
// is for what adds or changes something in the packs; other buttons are words alone.
func WithIcon(button ui.Element, icon *ui.SVG, label string) ui.Element {
	return button.Label(label).Children(func() {
		ui.Icon(icon)
		ui.Text(label).Style(s.NoWrap(true))
	})
}
