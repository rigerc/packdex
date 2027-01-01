// Command packdex is the desktop app of packdex: a native window that shows
// the packs of the user and starts them, next to the packdex command line.
package main

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/desktop/internal/brand"
	"github.com/rigerc/packdex/desktop/internal/engine"
	"github.com/rigerc/packdex/desktop/internal/library"
	"github.com/rigerc/packdex/desktop/internal/tasks"
	"github.com/rigerc/packdex/desktop/internal/view"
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

	// quitWait is how long cancelled tasks may take to end. Stopping a game takes
	// up to 20 seconds.
	quitWait = 25 * time.Second
)

// desktopApp holds what the window and the app's callbacks share.
type desktopApp struct {
	window  *mygo.Window
	library *library.Model
	tasks   *tasks.Manager

	pollMu      sync.Mutex
	pollCancel  context.CancelFunc
	pollDone    chan struct{}
	pollStopped bool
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
		a.tasks = taskMgr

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

		// A build without mygo's packaging has no icon of its own.
		if err := a.window.SetIcon(brand.PNG); err != nil {
			log.Printf("packdex desktop: window icon: %v", err)
		}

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
				Detail:        "Quit anyway? Running tasks will be cancelled. A game that packdex's own launcher started keeps running.",
				Buttons:       []string{"Quit", "Keep running"},
				DefaultButton: 1,
				CancelButton:  1,
			})
			if err != nil || res.Button != 0 {
				e.PreventDefault()
			}
		})

		a.startGameStatusPoller(v, a.window)
	})

	runErr := mygo.App.Run()
	a.stopGameStatusPoller()
	if a.library != nil {
		a.library.Stop()
	}
	// An install that is cancelled leaves the game folder whole.
	if a.tasks != nil && !a.tasks.Shutdown(quitWait) {
		log.Print("packdex desktop: some tasks did not end in time")
	}
	if runErr != nil {
		log.Fatal(runErr)
	}
}

func (a *desktopApp) startGameStatusPoller(v *view.App, win *mygo.Window) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.pollMu.Lock()
	if a.pollStopped {
		a.pollMu.Unlock()
		cancel()
		return
	}
	a.pollCancel, a.pollDone = cancel, done
	go func() {
		defer close(done)
		v.PollGameStatus(ctx, win)
	}()
	a.pollMu.Unlock()
}

func (a *desktopApp) stopGameStatusPoller() {
	a.pollMu.Lock()
	a.pollStopped = true
	cancel, done := a.pollCancel, a.pollDone
	a.pollCancel, a.pollDone = nil, nil
	a.pollMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

func fallbackDataDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "packdex-desktop")
	}
	return filepath.Join(dir, appName)
}

// seedDefaultRoot starts the first library with the current folder when it has
// packs. An empty library that exists is the user's choice.
func seedDefaultRoot(storePath string) {
	if _, err := os.Stat(storePath); !errors.Is(err, fs.ErrNotExist) {
		return
	}
	cwd, err := os.Getwd()
	if err != nil || len(library.Discover([]string{cwd})) == 0 {
		return
	}
	_ = library.Save(storePath, library.File{Version: library.Version, Roots: []string{cwd}})
}
