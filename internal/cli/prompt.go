package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

// prompter asks the user on stderr and reads the answers on stdin. packdex
// prompts only what a flag, argument, environment variable or pipe can also
// supply, and only when mayAsk says so.
type prompter interface {
	// Input asks for one line. An empty answer keeps the fallback.
	Input(ctx context.Context, label, fallback string) (string, error)
	// Select asks to pick one of the choices. It returns the index of the pick.
	Select(ctx context.Context, label string, choices []string) (int, error)
	// SelectMany asks to pick any number of the choices. It returns their
	// indexes in the order of choices; none is an answer too, not a cancel.
	SelectMany(ctx context.Context, label string, choices []string) ([]int, error)
	// Secret asks for a value that is not echoed back.
	Secret(ctx context.Context, label string) (string, error)
	// Confirm asks a yes or no question, which no is the default.
	Confirm(ctx context.Context, label string) (bool, error)
	// Init asks for a new pack in one screen when the prompter can, or one by
	// one. Only the values that no flag gave are asked. The prompter may offer
	// the loaders and the releases to pick from.
	Init(ctx context.Context, d *app.Deps, q *app.InitRequest) error
}

// plainPrompt is the prompter without huh: plain lines on stderr, one line of
// input at a time. The reader is shared, so answers left in it for later
// questions are not lost.
type plainPrompt struct {
	r  *runner
	in *bufio.Reader
}

// prompts returns the prompter of this run: huh when the terminal can drive it,
// else the plain prompter, which covers scripts, tests and every other stdin.
// One run has one prompter, so that answers left in the reader are not lost.
func (r *runner) prompts() prompter {
	if r.prompter == nil {
		if r.useHuh() {
			r.prompter = huhPrompt{r: r}
		} else {
			r.prompter = plainPrompt{r: r, in: bufio.NewReader(r.env.Stdin)}
		}
	}
	return r.prompter
}

// choose is the prompt of an ambiguous add: which of the matches to use.
func (r *runner) choose(ctx context.Context) func(string, []string) (string, error) {
	p := r.prompts()
	return func(name string, choices []string) (string, error) {
		i, err := p.Select(ctx, clean(name)+" matches several projects:", choices)
		if err != nil {
			if model.CodeOf(err) == model.CodeAmbiguous {
				err = &model.Error{Code: model.CodeAmbiguous, Message: "no project chosen for " + name,
					Hint: "Run add again with one of these", Entries: choices, Err: nil}
			}
			return "", err
		}
		return choices[i], nil
	}
}

// Init prompts for what no flag gave, one question at a time. An empty answer
// keeps the default. It needs no list of versions, so it fetches none.
func (p plainPrompt) Init(ctx context.Context, _ *app.Deps, q *app.InitRequest) error {
	for _, ask := range []struct {
		label, fallback string
		value           *string
	}{
		{"Pack name", filepath.Base(q.Dir), &q.Name},
		{"Pack version", app.DefaultPackVersion, &q.Version},
		{"Minecraft version", "", &q.Minecraft},
	} {
		if *ask.value != "" {
			continue
		}
		answer, err := p.Input(ctx, ask.label, ask.fallback)
		if err != nil {
			return err
		}
		*ask.value = answer
	}
	return nil
}

func (p plainPrompt) Input(ctx context.Context, label, fallback string) (string, error) {
	hint := ""
	if fallback != "" {
		hint = " [" + fallback + "]"
	}
	if _, err := fmt.Fprintf(p.r.env.Stderr, "%s%s: ", label, hint); err != nil {
		return "", cannotRead(err)
	}
	answer, err := p.readLine(ctx)
	if err != nil {
		return "", err
	}
	if answer == "" {
		return fallback, nil
	}
	return answer, nil
}

func (p plainPrompt) Select(ctx context.Context, label string, choices []string) (int, error) {
	_, _ = fmt.Fprintln(p.r.env.Stderr, label)
	for i, c := range choices {
		_, _ = fmt.Fprintf(p.r.env.Stderr, "  %d) %s\n", i+1, clean(c))
	}
	_, _ = fmt.Fprint(p.r.env.Stderr, "Number: ")
	answer, err := p.readLine(ctx)
	if err != nil {
		return 0, err
	}
	n, aerr := strconv.Atoi(answer)
	if aerr != nil || n < 1 || n > len(choices) {
		return 0, badPick
	}
	return n - 1, nil
}

func (p plainPrompt) SelectMany(ctx context.Context, label string, choices []string) ([]int, error) {
	_, _ = fmt.Fprintln(p.r.env.Stderr, label)
	for i, c := range choices {
		_, _ = fmt.Fprintf(p.r.env.Stderr, "  %d) %s\n", i+1, clean(c))
	}
	_, _ = fmt.Fprint(p.r.env.Stderr, "Numbers, separated by commas (empty: nothing): ")
	answer, err := p.readLine(ctx)
	if err != nil {
		return nil, err
	}
	var out []int
	for _, field := range strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' }) {
		n, aerr := strconv.Atoi(field)
		if aerr != nil || n < 1 || n > len(choices) {
			return nil, badPick
		}
		if !slices.Contains(out, n-1) {
			out = append(out, n-1)
		}
	}
	slices.Sort(out)
	return out, nil
}

func (p plainPrompt) Secret(ctx context.Context, label string) (string, error) {
	f, ok := p.r.env.Stdin.(*os.File)
	if !ok {
		return "", &model.Error{Code: model.CodeUsage, Message: "cannot read the value", Hint: "Pipe it in instead", Entries: nil, Err: nil}
	}
	fd := int(f.Fd()) // #nosec G115 -- file descriptors are small
	before, err := term.GetState(fd)
	if err != nil {
		return "", cannotRead(err)
	}
	if _, err := fmt.Fprintf(p.r.env.Stderr, "%s: ", label); err != nil {
		return "", cannotRead(err)
	}
	type answer struct {
		value []byte
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		typed, err := term.ReadPassword(fd)
		done <- answer{typed, err}
	}()
	var a answer
	select {
	case <-ctx.Done():
		if resetDeadline, ok := interruptRead(f); ok {
			<-done
			resetDeadline()
		}
		// For a terminal without deadline support, the read remains until the
		// process ends; restore echo before returning either way.
		_ = term.Restore(fd, before)
		_, _ = fmt.Fprintln(p.r.env.Stderr)
		return "", cancelled()
	case a = <-done:
	}
	_, _ = fmt.Fprintln(p.r.env.Stderr)
	if a.err != nil {
		return "", cannotRead(a.err)
	}
	return string(a.value), nil
}

func (p plainPrompt) Confirm(ctx context.Context, label string) (bool, error) {
	if _, err := fmt.Fprintf(p.r.env.Stderr, "%s [y/N] ", label); err != nil {
		return false, cannotRead(err)
	}
	answer, err := p.readLine(ctx)
	if err != nil {
		return false, err
	}
	answer = strings.ToLower(answer)
	return answer == "y" || answer == "yes", nil
}

// readLine reads one line. At end of input the answer is empty, so the default
// stands and the command reports what is missing. A cancelled context stops the
// wait and cancels the command.
func (p plainPrompt) readLine(ctx context.Context) (string, error) {
	type answer struct {
		line string
		err  error
	}
	done := make(chan answer, 1)
	go func() {
		line, err := p.in.ReadString('\n')
		done <- answer{line, err}
	}()
	select {
	case <-ctx.Done():
		if resetDeadline, ok := interruptRead(p.r.env.Stdin); ok {
			<-done
			resetDeadline()
		}
		return "", cancelled()
	case a := <-done:
		if a.err != nil && !errors.Is(a.err, io.EOF) {
			return "", cannotRead(a.err)
		}
		return strings.TrimSpace(a.line), nil
	}
}

// badPick is the error when an answer is not one of the choices. The caller
// that knows what was being picked may reword it.
var badPick = &model.Error{Code: model.CodeAmbiguous, Message: "the answer is not one of the choices", Hint: "", Entries: nil, Err: nil}

// interruptRead makes a blocked read return when its reader supports deadlines.
// A generic io.Reader has no cancellation method; in that case its read ends
// when the input arrives or the owning CLI process exits.
func interruptRead(reader io.Reader) (func(), bool) {
	deadliner, ok := reader.(interface{ SetReadDeadline(time.Time) error })
	if !ok || deadliner.SetReadDeadline(time.Now()) != nil {
		return nil, false
	}
	return func() { _ = deadliner.SetReadDeadline(time.Time{}) }, true
}

// cancelled is the error when the user or the context ended the prompt.
func cancelled() error {
	return &model.Error{Code: model.CodeCancelled, Message: "cancelled", Hint: "", Entries: nil, Err: nil}
}

func cannotRead(err error) error {
	return &model.Error{Code: model.CodeUsage, Message: "cannot read the answer", Hint: "", Entries: nil, Err: err}
}
