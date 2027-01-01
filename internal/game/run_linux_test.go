//go:build linux

package game

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/model"
)

const (
	modeEnv = "PACKDEX_TEST_GAME"
	// short is the grace of a game that does not obey.
	short = 100 * time.Millisecond
	long  = 20 * time.Second
)

func init() { helpers["game"] = fakeGame }

// fakeGame stands for Java with the game.
func fakeGame() {
	wait := func() {
		fmt.Println("up")
		time.Sleep(time.Minute) // a test that forgets it must not leave it for ever
	}
	switch os.Getenv(modeEnv) {
	case "crash":
		input, _ := io.ReadAll(os.Stdin)
		sid, _, _ := syscall.Syscall(syscall.SYS_GETSID, 0, 0, 0)
		natives, err := os.Stat(filepath.Join(".packdex", "natives"))
		fmt.Printf("own session: %v, input: %d, natives: %v\n",
			int(sid) == os.Getpid(), len(input), err == nil && natives.IsDir())
		fmt.Fprintln(os.Stderr, "\x1b[31mred\x1b[0m\x07 error")
		fmt.Println()
		_ = os.Mkdir("crash-reports", 0o750)
		_ = os.WriteFile(filepath.Join("crash-reports", "crash-new.txt"),
			[]byte("Description: Ticking entity\n\njava.lang.NullPointerException: boom\n"), 0o600)
		os.Exit(3)
	case "fabric":
		fmt.Println("net.fabricmc.loader.impl.FormattedException: Some mods are missing")
		fmt.Println("- install fabric-api")
		os.Exit(1)
	case "many":
		for i := range 200_000 {
			fmt.Println("line " + strconv.Itoa(i) + " of the game, which says a lot")
		}
		fmt.Print("the last line has no end")
	case "ignore":
		signal.Ignore(syscall.SIGTERM)
		wait()
	default:
		wait()
	}
}

func fakeCommand(t *testing.T, dir, mode string) Command {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Command{
		Path: exe, Args: []string{helperArg + "game"}, Dir: dir,
		Env: []string{
			modeEnv + "=" + mode, "GORACE=atexit_sleep_ms=0",
			// Or a binary built for coverage warns into the log when it exits.
			"GOCOVERDIR=" + t.TempDir(),
		},
	}
}

// start starts a fake game that is certainly gone when the test ends.
func start(t *testing.T, dir, mode string) *Game {
	t.Helper()
	g, err := Start(context.Background(), fakeCommand(t, dir, mode))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := g.Stop(short); err != nil {
			t.Error(err)
		}
	})
	return g
}

// up waits until the fake game is ready for signals.
func up(t *testing.T, dir string) {
	t.Helper()
	deadline := time.Now().Add(long)
	for !slices.Contains(logLines(dir), "up") {
		if time.Now().After(deadline) {
			t.Fatalf("the game did not start: %q", logLines(dir))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func await(t *testing.T, g *Game) Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), long)
	defer cancel()
	result, err := g.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func wantStatus(t *testing.T, dir string, running bool) Status {
	t.Helper()
	status, err := StatusOf(dir)
	if err != nil || status.Running != running || !running && (status.PID != 0 || status.Log != "" || !status.Started.IsZero()) || running && status.Last != nil {
		t.Errorf("status %+v, %v; want running %v", status, err, running)
	}
	return status
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCrash(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "crash-reports", "crash-old.txt"), "Description: from before\n")
	write(t, filepath.Join(dir, ".packdex", "game.log"), "from before\n")

	g := start(t, dir, "crash")
	got := await(t, g)
	if got.ExitCode != 3 || got.Stopped || got.CrashReport != "crash-reports/crash-new.txt" {
		t.Errorf("%+v", got)
	}
	if want := []string{"Ticking entity: java.lang.NullPointerException: boom"}; !slices.Equal(got.Reasons, want) {
		t.Errorf("reasons %q", got.Reasons)
	}
	// The order of the two streams is that of the writes.
	if want := []string{"own session: true, input: 0, natives: true", "red error"}; !slices.Equal(got.Tail, want) {
		t.Errorf("tail %q", got.Tail)
	}
	last := wantStatus(t, dir, false).Last
	if last == nil || !last.Exited || last.ExitCode != 3 || last.Stopped || !last.Failed() ||
		last.Started.IsZero() || last.Ended.Before(last.Started) {
		t.Errorf("last game %+v", last)
	}
	// The same again, and the caller cannot change it.
	got.Reasons[0] = "changed"
	if again := await(t, g); again.ExitCode != 3 || again.Reasons[0] == "changed" {
		t.Errorf("%+v", again)
	}
	if err := g.Stop(short); err != nil {
		t.Error(err)
	}
}

func TestLoaderRefusal(t *testing.T) {
	t.Parallel()
	got := await(t, start(t, t.TempDir(), "fabric"))
	if got.ExitCode != 1 || got.CrashReport != "" || !slices.Equal(got.Reasons, []string{"install fabric-api"}) {
		t.Errorf("%+v", got)
	}
}

func TestLongLog(t *testing.T) {
	t.Parallel()
	got := await(t, start(t, t.TempDir(), "many"))
	if got.ExitCode != 0 || got.Reasons != nil || len(got.Tail) != tailLines {
		t.Fatalf("%+v", got)
	}
	if got.Tail[0] != "line 199961 of the game, which says a lot" || got.Tail[tailLines-1] != "the last line has no end" {
		t.Errorf("tail from %q to %q", got.Tail[0], got.Tail[tailLines-1])
	}
}

func TestStop(t *testing.T) {
	t.Parallel()
	for mode, c := range map[string]struct {
		grace time.Duration
		exit  int
	}{
		"obey":   {long, 128 + int(syscall.SIGTERM)},
		"ignore": {short, 128 + int(syscall.SIGKILL)},
	} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			g := start(t, dir, mode)
			up(t, dir)
			status := wantStatus(t, dir, true)
			if status.PID != g.pid || status.Log != filepath.Join(dir, ".packdex", "game.log") || status.Started.IsZero() {
				t.Errorf("%+v", status)
			}
			if _, err := Start(context.Background(), fakeCommand(t, dir, mode)); model.CodeOf(err) != model.CodeConflict {
				t.Errorf("a second game: %v", err)
			}
			if err := g.Stop(c.grace); err != nil {
				t.Fatal(err)
			}
			wantStatus(t, dir, false)
			got := await(t, g)
			if got.ExitCode != c.exit || !got.Stopped || got.Reasons != nil || !slices.Equal(got.Tail, []string{"up"}) {
				t.Errorf("%+v", got)
			}
		})
	}
}

func TestLeftRunningAndStoppedByAnother(t *testing.T) {
	t.Parallel()
	for mode, grace := range map[string]time.Duration{"obey": long, "ignore": short} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			ctx, cancel := context.WithCancel(context.Background())
			g, err := Start(ctx, fakeCommand(t, dir, mode))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = g.Stop(short) })
			up(t, dir)
			cancel()
			if _, err := g.Wait(ctx); !errors.Is(err, context.Canceled) {
				t.Errorf("wait: %v", err)
			}
			wantStatus(t, dir, true)
			if err := StopRunning(dir, grace); err != nil {
				t.Fatal(err)
			}
			wantStatus(t, dir, false)
			// Whoever waits learns that the game did not just end.
			if got := await(t, g); !got.Stopped {
				t.Errorf("%+v", got)
			}
			// A canceled ctx does not matter for a game that has ended.
			if _, err := g.Wait(ctx); err != nil {
				t.Error(err)
			}
			if err := StopRunning(dir, grace); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestRecordsThatDoNotCount(t *testing.T) {
	t.Parallel()
	own := strconv.Itoa(os.Getpid())
	identity, ok, err := processIdentity(os.Getpid())
	if err != nil || !ok {
		t.Fatal(identity, ok, err)
	}
	for name, text := range map[string]string{
		"gone":           `{"format":1,"pid":2147483646,"process":"x:1"}`,
		"reused ID":      `{"format":1,"pid":` + own + `,"process":"another-boot:1"}`,
		"empty":          "",
		"not JSON":       "{",
		"wrong type":     `{"format":1,"pid":"x"}`,
		"newer format":   `{"format":2,"pid":` + own + `,"process":"` + identity + `"}`,
		"every process":  `{"format":1,"pid":-1,"process":"x"}`,
		"the first":      `{"format":1,"pid":1,"process":"x"}`,
		"no identity":    `{"format":1,"pid":` + own + `}`,
		"cut off, large": `{"format":1,"process":"` + strings.Repeat("x", recordLimit),
	} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, ".packdex", "game.json"), text)
		wantStatus(t, dir, false)
		if err := StopRunning(dir, short); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if status, _ := StatusOf(dir); status.Running {
			t.Errorf("%s counts as running", name)
		}
		// Nor does it keep a game from starting.
		if got := await(t, start(t, dir, "fabric")); got.ExitCode != 1 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	wantStatus(t, t.TempDir(), false)
}

func TestRecordThatIsNoFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".packdex", "game.json", "x"), 0o750); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, dir, false)
	// The record cannot be written, so the game must not be left running.
	g, err := Start(context.Background(), fakeCommand(t, dir, "obey"))
	if g != nil || err == nil {
		t.Fatalf("started: %v", err)
	}
	left, err := filepath.Glob(filepath.Join(dir, ".packdex", "*.tmp"))
	if err != nil || len(left) != 0 {
		t.Errorf("left %q, %v", left, err)
	}
}

func TestParallelStarts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := fakeCommand(t, dir, "obey")
	games := make([]*Game, 8)
	errs := make([]error, len(games))
	var wg sync.WaitGroup
	for i := range games {
		wg.Go(func() { games[i], errs[i] = Start(context.Background(), c) })
	}
	wg.Wait()
	started := 0
	for i, g := range games {
		if g != nil {
			started++
			t.Cleanup(func() { _ = g.Stop(short) })
		} else if model.CodeOf(errs[i]) != model.CodeConflict {
			t.Error(errs[i])
		}
	}
	if started != 1 {
		t.Errorf("%d games started", started)
	}
}

func TestStartRefusesLinks(t *testing.T) {
	t.Parallel()
	for _, name := range []string{".packdex", ".packdex/natives", ".packdex/game.lock"} {
		dir, elsewhere := t.TempDir(), t.TempDir()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(elsewhere, path); err != nil {
			t.Fatal(err)
		}
		g, err := Start(context.Background(), fakeCommand(t, dir, "obey"))
		if g != nil || model.CodeOf(err) != model.CodeUnsafePath {
			t.Errorf("%s: %v", name, err)
		}
		wantStatus(t, dir, false)
		if found, err := os.ReadDir(elsewhere); err != nil || len(found) != 0 {
			t.Errorf("%s: wrote through the link: %v, %v", name, found, err)
		}
	}
}

func TestLinkedFilesAreReplaced(t *testing.T) {
	t.Parallel()
	dir, precious := t.TempDir(), filepath.Join(t.TempDir(), "precious")
	write(t, precious, "keep me")
	if err := os.Mkdir(filepath.Join(dir, ".packdex"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"game.log", "game.json"} {
		if err := os.Symlink(precious, filepath.Join(dir, ".packdex", name)); err != nil {
			t.Fatal(err)
		}
	}
	wantStatus(t, dir, false)
	await(t, start(t, dir, "fabric"))
	data, err := os.ReadFile(precious) //nolint:gosec // a file of this test
	if err != nil || string(data) != "keep me" {
		t.Errorf("%q, %v", data, err)
	}
}

func TestStartWaitsForTheLock(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".packdex"), 0o750); err != nil {
		t.Fatal(err)
	}
	held, release := make(chan struct{}), make(chan struct{})
	finished := make(chan error)
	go func() {
		finished <- withRecordLock(context.Background(), dir, func() error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	// Still held when ctx ends.
	ctx, cancel := context.WithTimeout(context.Background(), short)
	defer cancel()
	if _, err := Start(ctx, fakeCommand(t, dir, "fabric")); model.CodeOf(err) != model.CodeConflict {
		t.Errorf("while locked: %v", err)
	}
	time.AfterFunc(short, func() { close(release) })
	await(t, start(t, dir, "fabric"))
	if err := <-finished; err != nil {
		t.Error(err)
	}
}

func TestStartFails(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Start(cancelled, fakeCommand(t, dir, "obey")); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	c := fakeCommand(t, dir, "obey")
	c.Path = filepath.Join(dir, "no-java")
	if _, err := Start(context.Background(), c); err == nil {
		t.Error("started without Java")
	}
	wantStatus(t, dir, false)
	c.Dir = "relative"
	if _, err := Start(context.Background(), c); err == nil {
		t.Error("started in a relative folder")
	}
	c.Dir = filepath.Join(dir, "not", "there")
	if _, err := Start(context.Background(), c); err == nil {
		t.Error("started in a folder that is not there")
	}
}

// Nobody waits for a detached game, and its end is known all the same.
func TestEndOfADetachedGame(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	g := start(t, dir, "fabric")
	<-g.done
	deadline := time.Now().Add(long)
	for {
		status, err := StatusOf(dir)
		if err != nil {
			t.Fatal(err)
		}
		if last := status.Last; last != nil && last.Exited {
			if last.ExitCode != 1 || !last.Failed() || last.Ended.IsZero() {
				t.Errorf("last game %+v", last)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the end was not noted")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := LoaderReasons(dir); !slices.Equal(got, []string{"install fabric-api"}) {
		t.Errorf("reasons %q", got)
	}
}

func TestStoppedGameDidNotFail(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	g := start(t, dir, "obey")
	up(t, dir)
	if err := StopRunning(dir, long); err != nil {
		t.Fatal(err)
	}
	last := wantStatus(t, dir, false).Last
	if last == nil || !last.Stopped || last.Failed() || last.Ended.IsZero() {
		t.Errorf("last game %+v", last)
	}
	if got := await(t, g); !got.Stopped {
		t.Errorf("%+v", got)
	}
}

func TestLogIsCut(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := LogPath(dir)
	write(t, path, "")
	game, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0) //nolint:gosec // a file of this test
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = game.Close() }()
	say := func(text string) {
		t.Helper()
		if _, err := game.WriteString(text); err != nil {
			t.Fatal(err)
		}
	}
	say("the cause\n")
	cutLog(path, 100, 10)
	say(strings.Repeat("again\n", 1<<20))
	say("the end\n")
	cutLog(path, 100, 10)
	say("and on\n")
	data, err := os.ReadFile(path) //nolint:gosec // a file of this test
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.HasPrefix(text, "the cause\n") || !strings.HasSuffix(text, "the end\nand on\n") ||
		!strings.Contains(text, "a part is left out here") || len(data) > logEnd+200 {
		t.Errorf("%d bytes, from %q to %q", len(data), text[:60], text[len(text)-40:])
	}
	// A link in its place is not followed.
	precious := filepath.Join(t.TempDir(), "precious")
	write(t, precious, strings.Repeat("x", 200))
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(precious, path); err != nil {
		t.Fatal(err)
	}
	cutLog(path, 100, 10)
	if info, err := os.Stat(precious); err != nil || info.Size() != 200 {
		t.Errorf("%v %v", info, err)
	}
}
