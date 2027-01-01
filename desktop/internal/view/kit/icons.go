package kit

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

//go:embed icons/packs.svg
var packsSVG []byte

//go:embed icons/activity.svg
var activitySVG []byte

//go:embed icons/game.svg
var gameSVG []byte

//go:embed icons/folder.svg
var folderSVG []byte

//go:embed icons/warning.svg
var warningSVG []byte

//go:embed icons/play.svg
var playSVG []byte

//go:embed icons/stop.svg
var stopSVG []byte

//go:embed icons/check.svg
var checkSVG []byte

//go:embed icons/close.svg
var closeSVG []byte

//go:embed icons/chevron-down.svg
var chevronDownSVG []byte

//go:embed icons/more.svg
var moreSVG []byte

// The icons of the app. They take the color of the text around them.
var (
	IconPacks       = ui.MustParseSVG(packsSVG)
	IconActivity    = ui.MustParseSVG(activitySVG)
	IconGame        = ui.MustParseSVG(gameSVG)
	IconFolder      = ui.MustParseSVG(folderSVG)
	IconWarning     = ui.MustParseSVG(warningSVG)
	IconPlay        = ui.MustParseSVG(playSVG)
	IconStop        = ui.MustParseSVG(stopSVG)
	IconCheck       = ui.MustParseSVG(checkSVG)
	IconClose       = ui.MustParseSVG(closeSVG)
	IconChevronDown = ui.MustParseSVG(chevronDownSVG)
	IconMore        = ui.MustParseSVG(moreSVG)
)
