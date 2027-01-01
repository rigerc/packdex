// Package brand has the icon of packdex. assets/icon.svg of the repository is
// its source; `just icon` makes the files here from it.
package brand

import _ "embed" // for the icon

// SVG is the icon as a drawing, for a view.
//
//go:embed icon.svg
var SVG []byte

// PNG is the icon as an image of 1024 by 1024 pixels, for the window and for
// the packages that mygo builds.
//
//go:embed icon.png
var PNG []byte
