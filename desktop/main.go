// Command packdex is the desktop app of packdex: a native window that shows
// the packs of the user and starts them, next to the packdex command line.
package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/desktop/internal/engine"
	"github.com/rigerc/packdex/desktop/internal/library"
	"github.com/rigerc/packdex/desktop/internal/tasks"
	"github.com/rigerc/packdex/desktop/internal/view"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/workspace"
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

// desktopApp holds what the window and the app's callbacks share.
type desktopApp struct {
	window  *mygo.Window
	library *library.Model
}

func main() {
	mygo.App.SetName(appName)
	mygo.App.SetVersion(appVersion)

	if !mygo.App.RequestSingleInstanceLock() {
		return // the running instance takes the launch over
	}

	a := &desktopApp{}
	mygo.App.OnSecondInstance(func(_ []string, _ string) {
		if a.window != nil {
			a.window.Restore()
			a.window.Focus()
		}
	})

	mygo.App.WhenReady(func() {
		dataDir, err := mygo.App.Path(mygo.PathUserData)
		if err != nil {
			log.Printf("packdex desktop: data dir: %v", err)
			dataDir = fallbackDataDir()
		}
		storePath := library.FilePath(dataDir)
		seedDefaultRoot(storePath)

		eng := engine.NewDefault(appVersion)
		a.library = library.NewModel(eng, storePath)
		taskMgr := tasks.NewManager(3)

		v := view.New(a.library, eng, taskMgr)

		a.window = mygo.NewWindow(mygo.WindowOptions{
			Title:     appName,
			Width:     defaultWidth,
			Height:    defaultHeight,
			MinWidth:  minWidth,
			MinHeight: minHeight,
			StateKey:  "main",
			Content:   ui.View(v.View),
		})

		v.Window = a.window
		a.library.Start(func(fn func()) {
			a.window.Update(fn)
		})

		a.window.OnClose(func(e *mygo.CloseEvent) {
			if !taskMgr.HasRunning() {
				return
			}
			res, err := mygo.Dialog.Message(mygo.MessageOptions{
				Parent:        a.window,
				Type:          mygo.MessageWarning,
				Title:         "Tasks are running",
				Message:       "Tasks are still running.",
				Detail:        "Quit anyway? Running tasks will be cancelled. A game that was already started will keep running.",
				Buttons:       []string{"Quit", "Keep running"},
				DefaultButton: 1,
				CancelButton:  1,
			})
			if err != nil || res.Button != 0 {
				e.PreventDefault()
			}
		})

		go v.PollGameStatus(a.window)
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	if a.library != nil {
		a.library.Stop()
	}
}

func fallbackDataDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "packdex-desktop")
	}
	return filepath.Join(dir, appName)
}

func seedDefaultRoot(storePath string) {
	f, err := library.Load(storePath)
	if err != nil || len(f.Roots) > 0 {
		return
	}
	cwd, err := os.Getwd()
	if err != nil || cwd == "" {
		return
	}
	if !looksLikePackRoot(cwd) {
		return
	}
	f.Roots = []string{cwd}
	_ = library.Save(storePath, f)
}

func looksLikePackRoot(dir string) bool {
	if info, err := os.Stat(filepath.Join(dir, manifest.Filename)); err == nil && !info.IsDir() {
		return true
	}
	if names := workspace.Packs(dir); len(names) > 0 {
		return true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, e.Name(), manifest.Filename)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}
