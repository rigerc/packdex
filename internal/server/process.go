package server

import (
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rigerc/packdex/internal/crash"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

const (
	defaultGrace = 30 * time.Second
	// drainWait is how long output may still arrive after the whole process tree
	// was killed, in case something escaped it and holds the pipe.
	drainWait = 5 * time.Second
	lineLimit = 8 << 10  // bytes of a console line that are looked at
	inputMax  = 64 << 10 // bytes of a line typed by the user
	tailLines = 40
	userArgs  = "user_jvm_args.txt"
	stopLine  = "stop\n"
)

// secretVars are the variables that hold credentials packdex uses or could use.
var secretVars = []string{
	"CURSEFORGE_API_KEY", "MODDEX_TOKEN", "GITHUB_TOKEN",
	"CF_API_KEY", "MODRINTH_TOKEN", "GH_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN",
}

// ChildEnv is base without packdex's credentials. Mods are untrusted code, so no
// program started here may see them. The result is never nil, because os/exec
// takes a nil environment to mean "inherit everything".
func ChildEnv(base []string) []string {
	env := make([]string, 0, len(base))
	for _, entry := range base {
		name, _, _ := strings.Cut(entry, "=")
		// Windows ignores the case of variable names.
		if !slices.ContainsFunc(secretVars, func(secret string) bool { return strings.EqualFold(secret, name) }) {
			env = append(env, entry)
		}
	}
	return env
}

// Run starts the server and waits for it to end. The error is about running it at
// all; a server that crashed is a RunResult without Ready. Nothing Run starts is
// left running, except a read of q.Stdin that cannot be interrupted: that read
// ends with the next input and discards it.
func Run(ctx context.Context, q RunQuery) (RunResult, error) {
	result := RunResult{
		Ready: false, Stopped: false, TimedOut: false, Killed: false, CrashReport: "", Reasons: nil, Tail: nil, Startup: 0,
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	now := q.Now
	if now == nil {
		now = time.Now
	}
	grace := q.Grace
	if grace <= 0 {
		grace = defaultGrace
	}
	ctx, release := withHangup(ctx)
	defer release()

	before := crash.List(q.Dir)
	started := now()
	p, err := start(q)
	if err != nil {
		return result, err
	}
	defer p.close()

	var timeout, expired <-chan time.Time
	if q.Check && q.Timeout > 0 {
		timer := time.NewTimer(q.Timeout)
		defer timer.Stop()
		timeout = timer.C
	}
	stop := func() {
		if result.Stopped {
			return
		}
		result.Stopped = true
		close(p.stop)
		expired = time.After(grace)
	}
	ready, done, cancelled := p.output.ready, ctx.Done(), false
	markReady := func() {
		ready = nil
		// A server that was too slow stays failed even if it gets there now.
		if !result.TimedOut {
			result.Ready, result.Startup = true, now().Sub(started)
		}
	}
	var waitErr error
	for running := true; running; {
		select {
		case waitErr = <-p.exited:
			running = false
		case <-ready:
			markReady()
			if q.Check {
				stop()
			}
		case <-done:
			done, cancelled = nil, true
			stop()
		case <-timeout:
			timeout = nil
			select {
			case <-p.output.ready: // it made it; handled above
			default:
				result.TimedOut = true
				stop()
			}
		case <-expired:
			expired = nil
			result.Killed = true
			p.tree.kill()
		}
	}
	p.finish()
	select {
	case <-ready: // ready and gone before the loop saw it
		markReady()
	default:
	}

	result.Tail = p.output.tail
	result.Reasons = p.output.failure.Reasons()
	if result.CrashReport = crash.Newest(q.Dir, before); result.CrashReport != "" {
		if reasons := crash.Reasons(crash.Read(q.Dir, result.CrashReport)); len(reasons) > 0 {
			result.Reasons = reasons
		}
	}
	var exit *exec.ExitError
	switch {
	case errors.As(waitErr, &exit):
		// A JVM can die after being ready without leaving a report.
		if !result.Killed && len(result.Reasons) == 0 {
			result.Reasons = []string{"the server ended with " + exit.String()}
		}
	case waitErr != nil:
		return result, &model.Error{
			Code: model.CodeServerFailed, Message: "cannot wait for the server", Hint: "Try again", Entries: nil, Err: waitErr,
		}
	}
	if q.Check && cancelled {
		return result, ctx.Err()
	}
	return result, nil
}

// process is a started server and the goroutines that serve its pipes.
type process struct {
	tree     processTree
	exited   chan error
	stop     chan struct{} // closed to send "stop"
	quit     chan struct{} // closed when the server is gone
	fed      chan struct{} // closed when the writer of its input returned
	drained  chan struct{} // closed when all output was read
	output   *console
	pipe     *os.File
	input    io.Closer
	stdin    *userInput
	finished bool
}

// jvmArgs are the options for the settings. With only a starting heap, Java
// raises its default maximum to it when needed, so none is made up here.
func jvmArgs(s model.JavaSettings) []string {
	var args []string
	if s.MinMemory != 0 {
		args = append(args, "-Xms"+strconv.Itoa(s.MinMemory)+"M")
	}
	if s.Memory != 0 {
		args = append(args, "-Xmx"+strconv.Itoa(s.Memory)+"M")
	}
	return append(args, s.Flags...)
}

// SetsHeap reports whether the server's user_jvm_args.txt or a variable that Java
// reads sets a heap size. An -Xmx beside it could defeat a percentage, or be
// below a starting heap, and then Java does not start.
func SetsHeap(dir string, env []string) bool {
	sets := func(text string) bool {
		return slices.ContainsFunc(strings.Fields(text), func(option string) bool {
			return model.IsHeapOption(strings.Trim(option, `"'`))
		})
	}
	for _, entry := range env {
		name, value, _ := strings.Cut(entry, "=")
		if slices.Contains([]string{"JAVA_TOOL_OPTIONS", "JDK_JAVA_OPTIONS", "_JAVA_OPTIONS"}, strings.ToUpper(name)) && sets(value) {
			return true
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, userArgs)) //nolint:gosec // a file of the server folder
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist) // Java will say what is wrong with it
	}
	for line := range strings.Lines(string(data)) {
		line, _, _ = strings.Cut(line, "#")
		if sets(line) {
			return true
		}
	}
	return false
}

// JVMRefused reports whether the last lines of a server say that Java itself did
// not start, as with two garbage collectors or a heap that does not fit.
func JVMRefused(tail []string) bool {
	return slices.ContainsFunc(tail, func(line string) bool {
		return strings.HasPrefix(line, "Error occurred during initialization of VM") ||
			strings.HasPrefix(line, "Error: Could not create the Java Virtual Machine") ||
			strings.HasPrefix(line, "# There is insufficient memory for the Java Runtime Environment")
	})
}

func start(q RunQuery) (*process, error) {
	installed, err := loader.Server(q.Loader)
	if err != nil {
		return nil, err
	}
	// Java uses the last value of an option given twice.
	args := jvmArgs(q.Settings)
	if _, err := os.Stat(filepath.Join(q.Dir, userArgs)); !errors.Is(err, fs.ErrNotExist) {
		args = append(args, "@"+userArgs)
	}
	args = append(append(args, installed.LaunchArgs(q.LaunchFile)...), "--nogui")
	args = append(args, q.Args...)

	env := q.Env
	if env == nil {
		env = os.Environ()
	}
	cmd := exec.Command(q.Java.Path, args...) // #nosec G204 -- the chosen Java, without a shell
	cmd.Dir = q.Dir
	cmd.Env = ChildEnv(env)
	isolate(cmd)

	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, startError(err)
	}
	// Our own pipe, so that waiting for the server does not wait for whatever it
	// started and left holding the output.
	read, write, err := os.Pipe()
	if err != nil {
		return nil, startError(errors.Join(err, input.Close()))
	}
	cmd.Stdout, cmd.Stderr = write, write
	if err := cmd.Start(); err != nil {
		return nil, startError(errors.Join(err, write.Close(), read.Close()))
	}
	_ = write.Close() // the child has its own

	tree, err := adopt(cmd.Process)
	if err != nil {
		err = errors.Join(err, cmd.Process.Kill(), cmd.Wait(), read.Close())
		return nil, startError(err)
	}
	out := q.Console
	if out == nil {
		out = io.Discard
	}
	p := &process{
		tree: tree, exited: make(chan error, 1), stop: make(chan struct{}), quit: make(chan struct{}),
		fed: make(chan struct{}), drained: make(chan struct{}),
		output: &console{out: out, ready: make(chan struct{}), readyLine: installed.ReadyLine(), found: false, line: nil, tail: nil, failure: crash.FailureReader{}},
		pipe:   read, input: input, stdin: readInput(q.Stdin), finished: false,
	}
	go func() { p.exited <- cmd.Wait() }()
	go func() {
		defer close(p.drained)
		p.output.copyFrom(read)
	}()
	go func() {
		defer close(p.fed)
		feed(input, p.stdin.lines, p.stop, p.quit)
	}()
	return p, nil
}

// finish ends everything once the server has exited.
func (p *process) finish() {
	p.finished = true
	p.tree.kill() // whatever it started and left behind
	close(p.quit)
	_ = p.input.Close() // unblocks a write the server never read
	<-p.fed
	p.stdin.close()
	select {
	case <-p.drained:
	case <-time.After(drainWait):
		_ = p.pipe.Close()
		<-p.drained
	}
}

// close releases the process; it also ends it if Run is left early, by a panic.
func (p *process) close() {
	if !p.finished {
		p.finish()
	}
	_ = p.pipe.Close()
	p.tree.release()
}

func startError(err error) error {
	return &model.Error{
		Code: model.CodeServerFailed, Message: "cannot start the server", Hint: "Check the Java installation and the server folder",
		Entries: nil, Err: err,
	}
}

// feed writes the server's input: the user's lines, and "stop" when asked.
func feed(server io.Writer, lines <-chan string, stop, quit <-chan struct{}) {
	for {
		// Errors are ignored: a server that no longer reads is killed in time.
		select {
		case <-stop:
			stop = nil
			_, _ = io.WriteString(server, stopLine)
		case line, ok := <-lines:
			if !ok {
				lines = nil // the server keeps running without input
				continue
			}
			_, _ = io.WriteString(server, line)
		case <-quit:
			return
		}
	}
}

// userInput reads the user's lines on its own goroutine.
type userInput struct {
	lines  chan string
	quit   chan struct{}
	done   chan struct{}
	cancel func() bool // interrupts a blocked read; false if it cannot
}

func readInput(source io.Reader) *userInput {
	in := &userInput{
		lines: make(chan string), quit: make(chan struct{}), done: make(chan struct{}),
		cancel: func() bool { return false },
	}
	if source == nil {
		close(in.done)
		return in
	}
	reader, cancel, release := interruptible(source)
	in.cancel = cancel
	go func() {
		defer close(in.done)
		defer release()
		defer close(in.lines)
		in.read(reader)
	}()
	return in
}

func (in *userInput) read(source io.Reader) {
	reader := bufio.NewReaderSize(source, inputMax)
	overlong := false
	for {
		line, err := reader.ReadSlice('\n')
		select {
		case <-in.quit:
			return
		default:
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			overlong = true // no command is that long; drop all of it
			continue
		}
		text := strings.TrimRight(string(line), "\r\n")
		if !overlong && len(line) > 0 {
			select {
			case in.lines <- text + "\n":
			case <-in.quit:
				return
			}
		}
		overlong = false
		if err != nil {
			return
		}
	}
}

func (in *userInput) close() {
	close(in.quit)
	if in.cancel() {
		<-in.done
	}
}

// console passes the server's output on and watches it. Its fields other than
// ready belong to the goroutine that copies, until that has ended.
type console struct {
	out   io.Writer
	ready chan struct{} // closed when the server reports that it is ready
	// readyLine matches the line that reports it.
	readyLine *regexp.Regexp
	// failure collects why the loader refused to start.
	failure crash.FailureReader
	found   bool
	line    []byte // the start of the current line, at most lineLimit
	tail    []string
}

func (c *console) copyFrom(source io.Reader) {
	buf := make([]byte, 32<<10)
	for {
		n, err := source.Read(buf)
		if n > 0 {
			// Passed on at once, so that a prompt without a newline shows. A
			// failing writer must not stop the draining, or the server blocks.
			_, _ = c.out.Write(buf[:n])
			c.scan(string(buf[:n]))
		}
		if err != nil {
			if len(c.line) > 0 {
				c.endLine()
			}
			return
		}
	}
}

func (c *console) scan(chunk string) {
	for {
		part, rest, newline := strings.Cut(chunk, "\n")
		c.line = append(c.line, part[:min(len(part), lineLimit-len(c.line))]...)
		if !newline {
			return
		}
		c.endLine()
		chunk = rest
	}
}

func (c *console) endLine() {
	line := crash.CleanText(string(c.line))
	c.line = c.line[:0]
	if line == "" {
		return
	}
	if !c.found && c.readyLine.MatchString(line) {
		c.found = true
		close(c.ready)
	}
	c.failure.Read(line)
	if len(c.tail) == tailLines {
		c.tail = append(c.tail[:0], c.tail[1:]...)
	}
	c.tail = append(c.tail, line)
}
