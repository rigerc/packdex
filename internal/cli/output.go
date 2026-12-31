package cli

import (
	"fmt"
	"io"

	"github.com/rigerc/packdex/internal/app"
)

// progress writes to stderr, and only when someone is watching.
func (r *runner) progress() app.Progress {
	if !r.env.Interactive || r.json {
		return nil
	}
	return func(e app.Event) {
		// Number-only updates are for a progress bar, which this output has not.
		if e.Message != "" {
			_, _ = fmt.Fprintln(r.env.Stderr, e.Message)
		}
	}
}

// printer collects the first write error of a command's text output.
type printer struct {
	w   io.Writer
	err error
}

func (p *printer) line(format string, a ...any) {
	if p.err == nil {
		_, p.err = fmt.Fprintf(p.w, format+"\n", a...)
	}
}

func text(write func(p *printer)) func(io.Writer) error {
	return func(w io.Writer) error {
		p := &printer{w: w, err: nil}
		write(p)
		return p.err
	}
}
