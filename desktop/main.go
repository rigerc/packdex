// Command packdex is the desktop app of packdex: a native window that shows
// the packs of the user and starts them, next to the packdex command line.
package main

import (
	"log"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	appName    = "packdex"
	appVersion = "0.1.0"

	// The window opens at the plan's default size and never below its
	// smallest size of 860 × 560.
	defaultWidth  = 1100
	defaultHeight = 720
	minWidth      = 860
	minHeight     = 560
)

// app holds what the window and the app's callbacks share.
type app struct {
	window *mygo.Window
}

var (
	page  = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Padding(24))
	title = s.Of(s.FontSize(32), s.FontWeight(s.Bold))
	muted = s.Of(s.FontSize(16), s.TextColor(s.Palette.TextMuted))
)

// view makes the window's content once, when the window opens.
func (a *app) view() {
	ui.Column().Style(page).Children(func() {
		ui.Text(appName).Style(title)
		ui.Text("The pack library comes next.").Style(muted)
	})
}

func main() {
	mygo.App.SetName(appName)
	mygo.App.SetVersion(appVersion)

	if !mygo.App.RequestSingleInstanceLock() {
		return // the running instance takes the launch over
	}

	a := &app{}
	mygo.App.OnSecondInstance(func(_ []string, _ string) {
		if a.window != nil {
			a.window.Restore()
			a.window.Focus()
		}
	})

	mygo.App.WhenReady(func() {
		a.window = mygo.NewWindow(mygo.WindowOptions{
			Title:     appName,
			Width:     defaultWidth,
			Height:    defaultHeight,
			MinWidth:  minWidth,
			MinHeight: minHeight,
			StateKey:  "main",
			Content:   ui.View(a.view),
		})
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
