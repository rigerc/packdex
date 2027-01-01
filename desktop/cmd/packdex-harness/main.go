// Command packdex-harness runs the real view of the desktop app on a fake engine
// and without a display, for an agent to drive with mygo-automation. It opens one
// of the states of internal/fixture in a temporary folder, so it reaches neither
// the network nor a pack of the user. scripts/ui-harness.sh starts and stops it.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
	_ "github.com/egoist/mygo/plugins/automation" // listens on $MYGO_AUTOMATION
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/desktop/internal/fixture"
	"github.com/rigerc/packdex/desktop/internal/view"
)

// options are what the command line asks for.
type options struct {
	fixture       string
	width, height int
	dark          bool
	text          float64
	life          time.Duration
	list          bool
	answers       answers
}

// answers are what the native dialogs return, in the order they are shown.
type answers struct {
	folders []string
	buttons []int
}

var errSize = errors.New("the size is WIDTHxHEIGHT, as 860x560")

func parseSize(s string) (width, height int, err error) {
	w, h, ok := strings.Cut(s, "x")
	if !ok {
		return 0, 0, errSize
	}
	width, errW := strconv.Atoi(w)
	height, errH := strconv.Atoi(h)
	if errW != nil || errH != nil || width <= 0 || height <= 0 {
		return 0, 0, errSize
	}
	return width, height, nil
}

func parse(args []string, out io.Writer) (options, error) {
	o := options{width: 1100, height: 720}
	f := flag.NewFlagSet("packdex-harness", flag.ContinueOnError)
	f.SetOutput(out)
	f.StringVar(&o.fixture, "fixture", "pack", "the state to open; -list shows them")
	f.BoolVar(&o.list, "list", false, "list the states and stop")
	f.BoolVar(&o.dark, "dark", false, "dark appearance")
	f.Float64Var(&o.text, "text", 1, "text size, as 1.5 for 150%")
	f.DurationVar(&o.life, "life", 30*time.Minute, "quit after this long, in case nobody does")
	f.Func("size", "size of the window (default 1100x720)", func(s string) (err error) {
		o.width, o.height, err = parseSize(s)
		return err
	})
	f.Func("folder", "a folder that the next folder dialog returns; repeat it for more", func(s string) error {
		o.answers.folders = append(o.answers.folders, s)
		return nil
	})
	f.Func("button", "the number, from 0, of the button that the next message dialog returns; repeat it for more", func(s string) error {
		n, err := strconv.Atoi(s)
		if err != nil {
			return err
		}
		o.answers.buttons = append(o.answers.buttons, n)
		return nil
	})
	if err := f.Parse(args); err != nil {
		return o, err
	}
	switch {
	case f.NArg() > 0:
		return o, fmt.Errorf("unknown argument %q", f.Arg(0))
	case o.text <= 0:
		return o, errors.New("the text size is more than 0")
	case o.life <= 0:
		return o, errors.New("the life is more than 0")
	}
	return o, nil
}

func main() {
	o, err := parse(os.Args[1:], os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err == nil {
		err = run(o, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "packdex-harness:", err)
		os.Exit(1)
	}
}

func run(o options, out io.Writer) error {
	if o.list {
		for _, s := range fixture.States() {
			if _, err := fmt.Fprintf(out, "%-14s %s\n", s.Name, s.About); err != nil {
				return err
			}
		}
		return nil
	}
	apptest.Install()
	root, err := os.MkdirTemp("", "packdex-ui-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(root) }()
	a, err := fixture.Open(root, o.fixture)
	if err != nil {
		return err
	}
	defer a.Close()

	for _, dir := range o.answers.folders {
		apptest.AnswerOpen([]string{dir})
	}
	for _, button := range o.answers.buttons {
		apptest.AnswerMessage(mygo.MessageResult{Button: button})
	}
	mygo.App.SetName("packdex-harness")
	if o.dark {
		mygo.Theme.SetSource(mygo.ThemeDark)
	}
	var pollMu sync.Mutex
	var pollCancel context.CancelFunc
	var pollDone chan struct{}
	stopping := false
	mygo.App.WhenReady(func() {
		v, w := show(a, o)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		pollMu.Lock()
		if stopping {
			pollMu.Unlock()
			cancel()
			return
		}
		pollCancel, pollDone = cancel, done
		go func() {
			defer close(done)
			v.PollGameStatus(ctx, w)
		}()
		pollMu.Unlock()
	})
	quit := time.AfterFunc(o.life, mygo.App.Quit)
	defer quit.Stop()
	err = mygo.App.Run()
	pollMu.Lock()
	stopping = true
	cancel, done := pollCancel, pollDone
	pollMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	return err
}

// show opens the window on the state, wired as main.go of the app does it.
func show(a *fixture.App, o options) (*view.App, *mygo.Window) {
	v := view.New(a.Library, a.Engine, a.Tasks)
	if o.text != 1 {
		v.TextScale = float32(o.text)
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "packdex", Width: o.width, Height: o.height,
		Content: ui.View(v.View),
	})
	v.Window = w
	a.Library.Start(func(fn func()) { w.Update(fn) })
	w.Update(func() {
		if v.Nav != nil {
			v.Nav.Set(a.Screen)
		}
		a.Begin()
	})
	return v, w
}
