package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/crash"
	"github.com/rigerc/packdex/internal/java"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

// patience bounds waits that only run out when something is broken.
const patience = 20 * time.Second

// recorder is a console that tests can wait on.
type recorder struct {
	mu      sync.Mutex
	text    bytes.Buffer
	changed chan struct{}
}

func newRecorder() *recorder {
	return &recorder{mu: sync.Mutex{}, text: bytes.Buffer{}, changed: make(chan struct{})}
}

func (r *recorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.text.Write(p)
	close(r.changed)
	r.changed = make(chan struct{})
	return len(p), nil
}

func (r *recorder) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.text.String()
}

func (r *recorder) waitFor(t *testing.T, want string) {
	t.Helper()
	deadline := time.After(patience)
	for {
		r.mu.Lock()
		found, changed := strings.Contains(r.text.String(), want), r.changed
		r.mu.Unlock()
		if found {
			return
		}
		select {
		case <-changed:
		case <-deadline:
			t.Errorf("no %q in the console:\n%.2000s", want, r.String())
			return
		}
	}
}

func fakeQuery(t *testing.T, mode string) (RunQuery, *recorder) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := filepath.Abs("../crash/testdata/crash-missing-dependency.txt")
	if err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), helperEnv+"=server", fakeMode+"="+mode, fakeReport+"="+fixture,
		"GORACE=atexit_sleep_ms=0")
	console := newRecorder()
	return RunQuery{
		Dir: t.TempDir(), Java: java.Java{Path: self, Major: 21, Version: "21"}, Settings: model.JavaSettings{}, Loader: "neoforge", LaunchFile: "libraries/args.txt",
		Args: nil, Env: env, Stdin: nil, Console: console, Check: true, Timeout: patience, Grace: patience, Now: nil,
	}, console
}

// noLeftovers fails if a goroutine started by Run is still there.
func noLeftovers(t *testing.T) {
	t.Helper()
	stacks := make([]byte, 1<<20)
	deadline := time.Now().Add(patience)
	for {
		all := string(stacks[:runtime.Stack(stacks, true)])
		if !strings.Contains(all, "/server/process.go:") && !strings.Contains(all, "/server/process_unix.go:") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("goroutines left behind:\n%s", all)
		}
		time.Sleep(time.Millisecond) // polling; a finished goroutine takes a moment to go
	}
}

type outcome struct {
	result RunResult
	err    error
}

func begin(ctx context.Context, q RunQuery) <-chan outcome {
	done := make(chan outcome, 1)
	go func() {
		result, err := Run(ctx, q)
		done <- outcome{result: result, err: err}
	}()
	return done
}

func finish(t *testing.T, done <-chan outcome) (RunResult, error) {
	t.Helper()
	select {
	case o := <-done:
		return o.result, o.err
	case <-time.After(patience):
		t.Fatal("Run did not return")
		return RunResult{}, nil //nolint:exhaustruct // unreachable
	}
}

func run(t *testing.T, q RunQuery) RunResult {
	t.Helper()
	result, err := finish(t, begin(context.Background(), q))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	noLeftovers(t)
	return result
}

type flags struct{ ready, stopped, timedOut, killed bool }

func checkFlags(t *testing.T, r RunResult, want flags) {
	t.Helper()
	if got := (flags{ready: r.Ready, stopped: r.Stopped, timedOut: r.TimedOut, killed: r.Killed}); got != want {
		t.Errorf("got %+v, want %+v; tail %q", got, want, r.Tail)
	}
}

func TestRunCheckStopsOnceReady(t *testing.T) {
	q, console := fakeQuery(t, "ok")
	clock := time.Unix(0, 0)
	q.Now = func() time.Time { clock = clock.Add(time.Second); return clock }
	r := run(t, q)
	checkFlags(t, r, flags{ready: true, stopped: true, timedOut: false, killed: false})
	if r.Startup != time.Second || r.CrashReport != "" || r.Reasons != nil {
		t.Errorf("result %+v", r)
	}
	if want := []string{"booting", doneLine, "got: stop", "Stopping the server"}; !slices.Equal(r.Tail, want) {
		t.Errorf("tail %q", r.Tail)
	}
	if !strings.Contains(console.String(), "\x1b[32m"+doneLine) {
		t.Errorf("console was not passed through: %q", console.String())
	}
}

func TestRunOutcomes(t *testing.T) {
	const reason = "Mod jei requires mezz_config 0.6.10 or above, and below 1.0.0; Currently, mezz_config is not installed"
	const suspected = "Suspected mod: jei (jei-1.21.1-neoforge-19.76.1.484.jar)"
	const report = "crash-reports/crash-2026-12-29_21.11.35-fml.txt"
	for _, tc := range []struct {
		mode    string
		want    flags
		report  string
		reasons []string
		tail    string
	}{
		{"missing", flags{ready: false, stopped: false, timedOut: false, killed: false}, report, []string{reason, suspected}, "Failed to start"},
		{"crash-on-stop", flags{ready: true, stopped: true, timedOut: false, killed: false}, report, []string{reason, suspected}, "Stopping"},
		{"exit-on-stop", flags{ready: true, stopped: true, timedOut: false, killed: false}, "",
			[]string{"the server ended with exit status 3"}, "Stopping"},
		{"jvm", flags{ready: false, stopped: false, timedOut: false, killed: false}, "",
			[]string{"the server ended with exit status 1"}, "Unrecognized VM option 'Bogus'"},
		{"spoof", flags{ready: false, stopped: false, timedOut: false, killed: false}, "", nil, "half a line"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			q, _ := fakeQuery(t, tc.mode)
			r := run(t, q)
			checkFlags(t, r, tc.want)
			if r.CrashReport != tc.report || !slices.Equal(r.Reasons, tc.reasons) {
				t.Errorf("report %q reasons %q", r.CrashReport, r.Reasons)
			}
			if !strings.Contains(strings.Join(r.Tail, "\n"), tc.tail) {
				t.Errorf("tail %q", r.Tail)
			}
		})
	}
}

func TestRunIgnoresAnEarlierReport(t *testing.T) {
	q, _ := fakeQuery(t, "ok")
	old := filepath.Join(q.Dir, "crash-reports", "crash-old-fml.txt")
	write(t, old, "\tFailure message: from last week\n")
	// Newer than anything written during the run: the clock must not decide.
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(old, future, future); err != nil {
		t.Fatal(err)
	}
	if r := run(t, q); r.CrashReport != "" || r.Reasons != nil {
		t.Errorf("result %+v", r)
	}
	q.Env = append(q.Env, fakeMode+"=missing")
	if r := run(t, q); r.CrashReport != "crash-reports/crash-2026-12-29_21.11.35-fml.txt" {
		t.Errorf("report %q", r.CrashReport)
	}
}

func TestRunTimeout(t *testing.T) {
	q, _ := fakeQuery(t, "slow")
	q.Timeout = 50 * time.Millisecond
	checkFlags(t, run(t, q), flags{ready: false, stopped: true, timedOut: true, killed: false})

	q, _ = fakeQuery(t, "deaf")
	q.Timeout, q.Grace = 50*time.Millisecond, 50*time.Millisecond
	checkFlags(t, run(t, q), flags{ready: false, stopped: true, timedOut: true, killed: true})
}

func TestRunKillsAServerThatIgnoresStop(t *testing.T) {
	q, _ := fakeQuery(t, "deaf-ready")
	q.Grace = 50 * time.Millisecond
	r := run(t, q)
	checkFlags(t, r, flags{ready: true, stopped: true, timedOut: false, killed: true})
	if r.Reasons != nil {
		t.Errorf("reasons %q", r.Reasons)
	}
}

// watch accepts the connection of a grandchild; gone waits for it to break.
func watch(t *testing.T, q *RunQuery) (gone func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	accepted := make(chan net.Conn, 1)
	go func() {
		if conn, err := listener.Accept(); err == nil {
			accepted <- conn
		}
		close(accepted)
	}()
	q.Env = append(q.Env, fakeAddr+"="+listener.Addr().String())
	return func() {
		t.Helper()
		conn, ok := <-accepted
		if !ok {
			t.Fatal("no grandchild")
		}
		defer func() { _ = conn.Close() }()
		if err := conn.SetReadDeadline(time.Now().Add(patience)); err != nil {
			t.Fatal(err)
		}
		_, err := conn.Read(make([]byte, 1))
		var timeout net.Error
		if err == nil || errors.As(err, &timeout) && timeout.Timeout() {
			t.Errorf("the grandchild is still alive: %v", err)
		}
	}
}

func TestRunKillsTheWholeTree(t *testing.T) {
	q, console := fakeQuery(t, "tree")
	q.Check, q.Grace = false, 50*time.Millisecond
	gone := watch(t, &q)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := begin(ctx, q)
	console.waitFor(t, "booting")
	cancel()
	r, err := finish(t, done)
	if err != nil {
		t.Fatal(err)
	}
	checkFlags(t, r, flags{ready: false, stopped: true, timedOut: false, killed: true})
	gone()
	noLeftovers(t)
}

func TestRunKillsWhatTheServerLeftBehind(t *testing.T) {
	q, _ := fakeQuery(t, "leave")
	q.Check = false
	gone := watch(t, &q)
	r := run(t, q)
	checkFlags(t, r, flags{ready: true, stopped: false, timedOut: false, killed: false})
	gone()
}

func TestRunCancel(t *testing.T) {
	for _, tc := range []struct {
		name, mode, after string
		check             bool
		want              flags
		err               error
	}{
		{"before ready", "slow", "booting", false, flags{ready: false, stopped: true, timedOut: false, killed: false}, nil},
		{"after ready", "ok", "Done (", false, flags{ready: true, stopped: true, timedOut: false, killed: false}, nil},
		{"check", "slow", "booting", true, flags{ready: false, stopped: true, timedOut: false, killed: false}, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, console := fakeQuery(t, tc.mode)
			q.Check = tc.check
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := begin(ctx, q)
			console.waitFor(t, tc.after)
			cancel()
			r, err := finish(t, done)
			if !errors.Is(err, tc.err) {
				t.Errorf("error %v, want %v", err, tc.err)
			}
			checkFlags(t, r, tc.want)
			noLeftovers(t)
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	q, console := fakeQuery(t, "ok")
	if _, err := Run(ctx, q); !errors.Is(err, context.Canceled) || console.String() != "" {
		t.Errorf("cancelled before the start: %v %q", err, console.String())
	}
}

func TestRunForwardsInput(t *testing.T) {
	q, console := fakeQuery(t, "ok")
	q.Check = false
	input, typed := io.Pipe()
	q.Stdin = input
	done := begin(context.Background(), q)
	console.waitFor(t, "Done (")
	for _, line := range []string{"say hi", "stop"} {
		if _, err := io.WriteString(typed, line+"\n"); err != nil {
			t.Fatal(err)
		}
		console.waitFor(t, "got: "+line)
	}
	r, err := finish(t, done)
	if err != nil {
		t.Fatal(err)
	}
	checkFlags(t, r, flags{ready: true, stopped: false, timedOut: false, killed: false})
	_ = typed.Close() // lets the read of a plain io.Reader end
	noLeftovers(t)
}

func TestRunInputThatEnds(t *testing.T) {
	q, console := fakeQuery(t, "ok")
	q.Check = false
	q.Stdin = strings.NewReader(strings.Repeat("y", 3*inputMax) + "\nsay a\r\nsay b")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := begin(ctx, q)
	console.waitFor(t, "got: say b\n")
	cancel()
	if _, err := finish(t, done); err != nil {
		t.Fatal(err)
	}
	if got := console.String(); !strings.Contains(got, "got: say a\n") || strings.Contains(got, "yyy") {
		t.Errorf("console %.500q", got)
	}
	noLeftovers(t)
}

// silent is input on which nobody ever types, until the test is over.
type silent struct{ over chan struct{} }

func (s silent) Read([]byte) (int, error) {
	<-s.over
	return 0, io.EOF
}

func TestRunDoesNotWaitForInput(t *testing.T) {
	q, _ := fakeQuery(t, "ok")
	source := silent{over: make(chan struct{})}
	q.Stdin = source
	if _, err := finish(t, begin(context.Background(), q)); err != nil {
		t.Fatal(err)
	}
	close(source.over) // such a read cannot be interrupted; it ends with its input
	noLeftovers(t)
}

func TestRunReleasesAFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a console read cannot be interrupted on Windows")
	}
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = read.Close(), write.Close() }()
	q, _ := fakeQuery(t, "ok")
	q.Stdin = read
	run(t, q) // includes that no goroutine still reads the file
	if _, err := io.WriteString(write, "next"); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 4)
	if _, err := io.ReadFull(read, got); err != nil || string(got) != "next" {
		t.Errorf("later input was taken: %q %v", got, err)
	}
}

func TestRunStreamsAPrompt(t *testing.T) {
	q, console := fakeQuery(t, "prompt")
	q.Check = false
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := begin(ctx, q)
	console.waitFor(t, "Do you agree? ")
	cancel()
	if _, err := finish(t, done); err != nil {
		t.Fatal(err)
	}
	noLeftovers(t)
}

func TestRunLongLine(t *testing.T) {
	q, console := fakeQuery(t, "long")
	r := run(t, q)
	checkFlags(t, r, flags{ready: true, stopped: true, timedOut: false, killed: false})
	if n := len(console.String()); n < 4<<20 {
		t.Errorf("console has %d bytes", n)
	}
	if len(r.Tail[0]) != crash.MaxText {
		t.Errorf("first tail line has %d bytes", len(r.Tail[0]))
	}
}

func TestRunCommandAndEnvironment(t *testing.T) {
	q, _ := fakeQuery(t, "inspect")
	q.Args = []string{"--port", "1"}
	q.Env = append(q.Env, "CURSEFORGE_API_KEY=secret", "github_token=secret", "JAVA_TOOL_OPTIONS=-Dmine")
	r := run(t, q)
	for _, want := range []string{"args: @libraries/args.txt --nogui --port 1", "CURSEFORGE_API_KEY=", "GITHUB_TOKEN=",
		"JAVA_TOOL_OPTIONS=-Dmine"} {
		if !slices.Contains(r.Tail, want) {
			t.Errorf("no %q in %q", want, r.Tail)
		}
	}
	write(t, filepath.Join(q.Dir, userArgs), "")
	if r := run(t, q); !slices.Contains(r.Tail, "args: @user_jvm_args.txt @libraries/args.txt --nogui --port 1") {
		t.Errorf("tail %q", r.Tail)
	}
}

func TestRunJavaSettings(t *testing.T) {
	for name, tt := range map[string]struct {
		settings model.JavaSettings
		want     string
	}{
		"none":        {model.JavaSettings{}, ""},
		"memory":      {model.JavaSettings{Memory: 8192}, "-Xmx8192M "},
		"min memory":  {model.JavaSettings{MinMemory: 512}, "-Xms512M "},
		"flags":       {model.JavaSettings{Flags: []string{"-XX:+UseZGC", "-XX:ParallelGCThreads=2"}}, "-XX:+UseZGC -XX:ParallelGCThreads=2 "},
		"empty flags": {model.JavaSettings{Flags: []string{}}, ""},
		"all":         {model.JavaSettings{Memory: 2048, MinMemory: 1024, Flags: []string{"-XX:+UseZGC"}}, "-Xms1024M -Xmx2048M -XX:+UseZGC "},
	} {
		t.Run(name, func(t *testing.T) {
			for _, check := range []bool{false, true} {
				q, _ := fakeQuery(t, "inspect")
				q.Check, q.Settings = check, tt.settings
				write(t, filepath.Join(q.Dir, userArgs), "")
				want := "args: " + tt.want + "@user_jvm_args.txt @libraries/args.txt --nogui"
				if r := run(t, q); !slices.Contains(r.Tail, want) {
					t.Errorf("check %v: no %q in %q", check, want, r.Tail)
				}
			}
		})
	}
}

func TestJVMRefused(t *testing.T) {
	for line, want := range map[string]bool{
		"Error occurred during initialization of VM":                                     true,
		"Error: Could not create the Java Virtual Machine.":                              true,
		"# There is insufficient memory for the Java Runtime Environment to continue.":   true,
		"[12:00:00] [main/INFO]: Error occurred during initialization of VM":             false,
		"[12:00:00] [main/ERROR] [minecraft/Main]: Failed to start the minecraft server": false,
	} {
		if got := JVMRefused([]string{"first", line, "last"}); got != want {
			t.Errorf("%q: %v", line, got)
		}
	}
}

func TestRunCannotStart(t *testing.T) {
	q, _ := fakeQuery(t, "ok")
	q.Java.Path = filepath.Join(q.Dir, "no-java")
	_, err := Run(context.Background(), q)
	if model.CodeOf(err) != model.CodeServerFailed {
		t.Errorf("error %v", err)
	}
	noLeftovers(t)
}

func TestChildEnv(t *testing.T) {
	base := []string{"PATH=/bin", "CurseForge_Api_Key=a", "MODDEX_TOKEN=b", "GITHUB_TOKEN=c", "GH_TOKEN=d",
		"GITHUB_TOKEN_DOCS=keep", "=C:=C:\\x", "JAVA_TOOL_OPTIONS=-Xss1m"}
	want := []string{"PATH=/bin", "GITHUB_TOKEN_DOCS=keep", "=C:=C:\\x", "JAVA_TOOL_OPTIONS=-Xss1m"}
	if got := ChildEnv(base); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	if got := ChildEnv(nil); got == nil || len(got) != 0 {
		t.Errorf("nil would inherit everything: %#v", got)
	}
}

func TestReadyLine(t *testing.T) {
	installed, err := loader.Server(model.LoaderNeoForge)
	if err != nil {
		t.Fatal(err)
	}
	readyLine := installed.ReadyLine()
	const prefix = "[21:12:46] [Server thread/INFO] [minecraft/DedicatedServer]: "
	for line, want := range map[string]bool{
		doneLine: true,
		prefix + `Done (12,5s)! For help, type "help"`:                                  true,
		"[29Dec2026 21:12:46.123]" + doneLine[len("[21:12:46]"):]:                       true,
		`Done (1.0s)! For help, type "help"`:                                            false,
		prefix + `Done (s)! For help, type "help"`:                                      false,
		prefix + `Done (1.0s)! For help, type "help" or not`:                            false,
		prefix + `<Steve> Done (1.0s)! For help, type "help"`:                           false,
		`[21:12:46] [Server thread/INFO] [minecraft/MinecraftServer]: <S> ` + doneLine:  false,
		`[21:12:46] [Server thread/INFO] [STDOUT/]: Done (1.0s)! For help, type "help"`: false,
	} {
		if got := readyLine.MatchString(line); got != want {
			t.Errorf("%q: %v", line, got)
		}
	}
	for _, name := range []string{"testdata/run/ready-1.20.1.log", "testdata/run/ready-1.21.1.log"} {
		c := &console{out: io.Discard, ready: make(chan struct{}), readyLine: readyLine, found: false, line: nil, tail: nil}
		data, err := os.ReadFile(name) //nolint:gosec // the fixtures named above
		if err != nil {
			t.Fatal(err)
		}
		c.copyFrom(bytes.NewReader(bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n"))))
		if !c.found {
			t.Errorf("%s: not ready", name)
		}
	}
}

func write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSetsHeap(t *testing.T) {
	for name, c := range map[string]struct {
		file string
		env  []string
		want bool
	}{
		"nothing":          {},
		"comments":         {file: "# -Xmx4G\n# a word\n-XX:+UseZGC # -Xms1G\n"},
		"maximum":          {file: "# text\n-XX:+UseZGC -Xmx4G\n", want: true},
		"start, CRLF":      {file: "-Xms4G\r\n", want: true},
		"quoted":           {file: "\"-Xmx4G\"", want: true},
		"percentage":       {file: "-XX:MaxRAMPercentage=50", want: true},
		"aggressive":       {file: "-XX:+AggressiveHeap", want: true},
		"variable":         {env: []string{"A=-Xmx1G", "JDK_JAVA_OPTIONS=-Dx=y -Xmx1G"}, want: true},
		"variable without": {env: []string{"JAVA_TOOL_OPTIONS=-Dx=y"}},
	} {
		dir := t.TempDir()
		if c.file != "" {
			if err := os.WriteFile(filepath.Join(dir, "user_jvm_args.txt"), []byte(c.file), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := SetsHeap(dir, c.env); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "user_jvm_args.txt"), 0o750); err != nil {
		t.Fatal(err)
	}
	if !SetsHeap(dir, nil) {
		t.Error("an unreadable file counts as unset")
	}
}
