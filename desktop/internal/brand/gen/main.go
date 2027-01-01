// Command gen makes the copies of the icon of packdex from assets/icon.svg: the
// ones that the desktop app embeds, and the favicon of the documentation. Its
// argument is the root of the repository.
package main

import (
	"bytes"
	"fmt"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

const side = 1024 // pixels, as mygo.json asks for

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gen <root of the repository>")
		os.Exit(2)
	}
	if err := generate(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

func generate(root string) error {
	source, err := os.ReadFile(filepath.Join(root, "assets", "icon.svg")) //nolint:gosec // the path is the developer's own
	if err != nil {
		return err
	}
	drawing, err := ui.ParseSVG(source)
	if err != nil {
		return fmt.Errorf("parse assets/icon.svg: %w", err)
	}
	if missing := drawing.Unsupported(); len(missing) > 0 {
		return fmt.Errorf("assets/icon.svg uses what MyGo does not draw: %q", missing)
	}
	var image bytes.Buffer
	if err := png.Encode(&image, drawing.Image(side, side, color.Black)); err != nil {
		return err
	}
	brand := filepath.Join(root, "desktop", "internal", "brand")
	for path, data := range map[string][]byte{
		filepath.Join(brand, "icon.svg"):                     source,
		filepath.Join(brand, "icon.png"):                     image.Bytes(),
		filepath.Join(root, "docs", "public", "favicon.svg"): source,
	} {
		if err := os.WriteFile(path, data, 0o644); err != nil { //nolint:gosec // files of the repository, for all to read
			return err
		}
	}
	return nil
}
