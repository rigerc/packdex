package cli_test

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // Mojang publishes SHA-1
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/cli"
	"github.com/rigerc/packdex/internal/model"
)

// hosts sends the fixed hosts of run server to the fake service.
type hosts struct{ to *url.URL }

func (h hosts) RoundTrip(req *http.Request) (*http.Response, error) {
	switch req.URL.Host {
	case "piston-meta.mojang.com", "maven.neoforged.net":
		req = req.Clone(req.Context())
		req.URL.Scheme, req.URL.Host, req.Host = h.to.Scheme, h.to.Host, ""
	case h.to.Host:
	default:
		return nil, errors.New("unexpected test HTTP host: " + req.URL.Host)
	}
	return http.DefaultTransport.RoundTrip(req)
}

func TestHostsRejectsUnexpectedHost(t *testing.T) {
	to, err := url.Parse("http://127.0.0.1:1234")
	if err != nil {
		t.Fatal(err)
	}
	_, err = (hosts{to: to}).RoundTrip(httptest.NewRequest(http.MethodGet, "https://unexpected.example/test", nil))
	if err == nil {
		t.Fatal("unexpected host was allowed through to the network")
	}
}

func serverServices(t *testing.T) *httptest.Server {
	t.Helper()
	const version = `{"javaVersion":{"majorVersion":21}}`
	sum := sha1.Sum([]byte(version)) //nolint:gosec // see the import
	installer := sha512.Sum512([]byte("installer"))
	mux := http.NewServeMux()
	mux.HandleFunc("/mc/game/version_manifest_v2.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"versions":[{"id":"1.21.1","url":"https://piston-meta.mojang.com/v1/1.21.1.json","sha1":"`+hex.EncodeToString(sum[:])+`"}]}`)
	})
	mux.HandleFunc("/v1/1.21.1.json", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, version) })
	jar := "/releases/net/neoforged/neoforge/21.1.200/neoforge-21.1.200-installer.jar"
	mux.HandleFunc(jar, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "installer") })
	mux.HandleFunc(jar+".sha512", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, hex.EncodeToString(installer[:]))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

// runPack is a pack folder that run server can work on, with a fake Java named
// in java_paths.
func runPack(t *testing.T, config string, files map[string]string) editPack {
	t.Helper()
	// The Java library caches what it learns in the user's cache folder.
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LocalAppData", cache)
	if runtime.GOOS == "darwin" {
		t.Setenv("HOME", cache)
	}

	fake, err := exec.LookPath("java") // testscript.Main put this test binary there
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(fake) // #nosec G304 -- the test binary
	if err != nil {
		t.Fatal(err)
	}
	java := filepath.Join(t.TempDir(), "bin", filepath.Base(fake))
	writeFile(t, java, string(binary))
	if err := os.Chmod(java, 0o700); err != nil { // #nosec G302 -- a program
		t.Fatal(err)
	}

	p := newEditPack(t)
	server := serverServices(t)
	to, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	p.env.Endpoints.Transport = hosts{to}
	writeFile(t, p.env.ConfigPath, "format = 1\ncache_dir = '"+t.TempDir()+"'\njava_paths = ['"+java+"']\n"+config)
	for name, content := range files {
		writeFile(t, filepath.Join(p.dir, filepath.FromSlash(name)), content)
	}
	return p
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil { // #nosec G703 -- a file of the test pack
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- a file of the test pack
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// fake sets how the fake server behaves and gives packdex credentials to hide.
func (p editPack) fake(mode string) editPack {
	p.env.Environ = append(os.Environ(), "FAKE_SERVER="+mode,
		"CURSEFORGE_API_KEY=s3cret", "MODDEX_TOKEN=s3cret", "GITHUB_TOKEN=s3cret")
	return p
}

type serverData struct {
	Folder         string  `json:"folder"`
	Ready          bool    `json:"ready"`
	StartupSeconds float64 `json:"startup_seconds"`
	CrashReport    string  `json:"crash_report"`
	Reasons        []string
	Java           struct {
		Major int `json:"major"`
	} `json:"java"`
}

// serverResult requires one JSON object and returns its data.
func serverResult(t *testing.T, stdout string) (result, serverData) {
	t.Helper()
	got := one(t, stdout)
	var all struct {
		Data serverData `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &all); err != nil {
		t.Fatal(err)
	}
	return got, all.Data
}

func TestRunServerCheck(t *testing.T) {
	p := runPack(t, "", map[string]string{
		"files/server/server.properties": "motd=hi\nlevel-type=minecraft\\:flat\nserver-ip=0.0.0.0\nx=${y}\n",
	}).fake("ready")
	check := filepath.Join(p.dir, "run", "check")

	code, stdout, stderr := p.run("run", "server", "--check", "--accept-eula", "--json")
	got, data := serverResult(t, stdout)
	if code != 0 || !got.OK || !data.Ready || data.Java.Major != 21 || data.Folder != check {
		t.Fatalf("exit %d: %s\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "got stop") || !strings.Contains(stderr, "Done (") {
		t.Errorf("console is not on stderr: %s", stderr)
	}
	properties := readFile(t, filepath.Join(check, "server.properties"))
	for _, want := range []string{"motd=hi", "level-type=minecraft:flat", "server-ip=127.0.0.1", "x=${y}"} {
		if !strings.Contains(properties, want) {
			t.Errorf("server.properties lacks %q: %s", want, properties)
		}
	}
	for _, name := range []string{"installer.seen", "server.seen"} {
		seen := readFile(t, filepath.Join(check, name))
		if strings.Contains(seen, "s3cret") || !strings.Contains(seen, "FAKE_SERVER=ready") {
			t.Errorf("%s: wrong environment: %s", name, seen)
		}
	}
	if !strings.Contains(readFile(t, filepath.Join(check, "server.seen")), "--port\n") {
		t.Error("no free port was given")
	}
	if strings.Contains(stdout+stderr, "s3cret") {
		t.Error("a credential was printed")
	}

	// A second check starts from an empty folder but keeps NeoForge, and removes
	// links without following them.
	writeFile(t, filepath.Join(check, "world", "level.dat"), "old")
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "keep"), "mine")
	for _, link := range []string{"linked", filepath.Join("world", "out"), filepath.Join(".packdex", "other")} {
		if err := os.Symlink(outside, filepath.Join(check, link)); err != nil {
			t.Log("no symlinks here:", err)
		}
	}
	if err := os.Remove(filepath.Join(check, "installer.seen")); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = p.run("run", "server", "--check", "--accept-eula", "--port", "25570")
	if code != 0 || !strings.Contains(stdout, "got stop") || !strings.Contains(stdout, "has been stopped") {
		t.Fatalf("exit %d: %s\n%s", code, stdout, stderr)
	}
	for _, gone := range []string{"world", "linked", "installer.seen"} {
		if _, err := os.Lstat(filepath.Join(check, gone)); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", gone, err)
		}
	}
	if readFile(t, filepath.Join(outside, "keep")) != "mine" {
		t.Error("a file outside was touched")
	}
	if !strings.Contains(readFile(t, filepath.Join(check, "server.seen")), "--port\n25570\n") {
		t.Error("--port was not used")
	}
	// The check folder is never remembered.
	if _, err := os.Stat(filepath.Join(p.dir, ".packdex", "local.toml")); !os.IsNotExist(err) {
		t.Error("local.toml was written")
	}
}

// javaArgs are the arguments of the last fake server, up to NeoForge's file.
func javaArgs(t *testing.T, folder string) string {
	t.Helper()
	args, _, found := strings.Cut(readFile(t, filepath.Join(folder, "server.seen")), "@libraries/")
	if !found {
		t.Fatalf("no NeoForge arguments: %s", args)
	}
	return strings.ReplaceAll(args, "\n", " ")
}

func TestRunServerJavaSettings(t *testing.T) {
	const userFile = "-Xmx1G\n"
	p := runPack(t, "accept_eula = true\n", map[string]string{"files/server/user_jvm_args.txt": userFile}).fake("ready-exit")
	p.env.Interactive = true // progress lines
	set := func(args ...string) {
		t.Helper()
		if code, _, stderr := p.run(append([]string{"java", "set", "--server"}, args...)...); code != 0 {
			t.Fatal(stderr)
		}
	}
	runBoth := func(want, progress string) {
		t.Helper()
		for folder, args := range map[string][]string{"server": {"run", "server"}, "check": {"run", "server", "--check"}} {
			code, stdout, stderr := p.run(args...)
			if code != 0 {
				t.Fatalf("%v: exit %d: %s%s", args, code, stdout, stderr)
			}
			dir := filepath.Join(p.dir, "run", folder)
			if got := javaArgs(t, dir); got != want+"@user_jvm_args.txt " {
				t.Errorf("%v: arguments %q, want %q", args, got, want)
			}
			if !strings.Contains(stderr, "starting the server"+progress+"\n") {
				t.Errorf("%v: no %q in %s", args, progress, stderr)
			}
			if readFile(t, filepath.Join(dir, "user_jvm_args.txt")) != userFile {
				t.Errorf("%v: user_jvm_args.txt was changed", args)
			}
		}
	}
	runBoth("", "")
	if code, _, stderr := p.run("java", "set", "--memory", "9G"); code != 0 { // the client's, which must not matter
		t.Fatal(stderr)
	}
	set("--memory", "8G", "--min-memory", "1G", "--", "-XX:+UseZGC")
	runBoth("-Xms1024M -Xmx8192M -XX:+UseZGC ", " with memory 8G (pack), min_memory 1G (pack), JVM flags -XX:+UseZGC (pack)")
	set("--local", "--memory", "6G", "--")
	runBoth("-Xms1024M -Xmx6144M ", " with memory 6G (local), min_memory 1G (pack), no JVM flags (local)")

	code, stdout, stderr := p.run("run", "server", "--check", "--json")
	var got struct {
		Data struct {
			Settings app.JavaView `json:"java_settings"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil || code != 0 {
		t.Fatalf("exit %d, %v: %s%s", code, err, stdout, stderr)
	}
	if s := got.Data.Settings; s.Memory != (app.JavaMemory{Value: "6G", From: app.JavaLocal}) ||
		s.MinMemory != (app.JavaMemory{Value: "1G", From: app.JavaPack}) || s.Flags.From != app.JavaLocal || len(s.Flags.Value) != 0 {
		t.Errorf("settings %+v", s)
	}

	const hint = "packdex java set --local --server --"
	if code, _, stderr := p.fake("collectors").run("run", "server"); code != 8 ||
		!strings.Contains(stderr, "Multiple garbage collectors selected") || !strings.Contains(stderr, hint) {
		t.Errorf("two collectors: exit %d: %s", code, stderr)
	}
}

// TestRunServerEstimate needs a computer with 4 GiB: the pack is so small that
// its estimate is the least, 2 GiB.
func TestRunServerEstimate(t *testing.T) {
	p := runPack(t, "accept_eula = true\n", nil).fake("ready-exit")
	p.env.Interactive = true // progress lines
	run := func(want, progress string) {
		t.Helper()
		for folder, args := range map[string][]string{"server": {"run", "server"}, "check": {"run", "server", "--check"}} {
			code, stdout, stderr := p.run(args...)
			if got := javaArgs(t, filepath.Join(p.dir, "run", folder)); code != 0 || got != want || !strings.Contains(stderr, progress) {
				t.Errorf("%v: exit %d, arguments %q, want %q: %s%s", args, code, got, want, stdout, stderr)
			}
		}
	}
	run("-Xmx2048M ", "starting the server with memory 2G (estimate)")
	if code, _, stderr := p.run("java", "set", "--server", "--min-memory", "3G"); code != 0 {
		t.Fatal(stderr)
	}
	run("-Xms3072M -Xmx3072M ", "memory 3G (estimate), min_memory 3G (pack)")
	// A variable that sets the heap is the user's choice.
	p.env.Environ = append(p.env.Environ, "JDK_JAVA_OPTIONS=-Xmx5G")
	run("-Xms3072M ", "starting the server with min_memory 3G (pack)")
}

func TestRunServerJavaSettingsDoNotFit(t *testing.T) {
	p := runPack(t, "accept_eula = true\n", nil).fake("ready-exit")
	for _, args := range [][]string{
		{"java", "set", "--server", "--local", "--memory", "2G"}, {"java", "set", "--server", "--min-memory", "4G"},
	} {
		if code, _, stderr := p.run(args...); code != 0 {
			t.Fatal(stderr)
		}
	}
	p.env.Endpoints.Transport = noNetwork{t}
	for _, args := range [][]string{{"run", "server"}, {"run", "server", "--check"}} {
		code, stdout, stderr := p.run(args...)
		if code != 3 || !strings.Contains(stderr, "do not fit together") {
			t.Errorf("%v: exit %d: %s%s", args, code, stdout, stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(p.dir, "run")); !os.IsNotExist(err) {
		t.Errorf("something was installed: %v", err)
	}
}

// noNetwork fails the test on any request.
type noNetwork struct{ t *testing.T }

func (n noNetwork) RoundTrip(req *http.Request) (*http.Response, error) {
	n.t.Errorf("request to %s", req.URL)
	return nil, http.ErrHandlerTimeout
}

func TestRunServerFails(t *testing.T) {
	p := runPack(t, "accept_eula = true\n", nil)
	for _, mode := range []string{"crash", "hang"} {
		args := []string{"run", "server", "--check", "--json"}
		if mode == "hang" {
			args = append(args, "--timeout", "1s")
		}
		code, stdout, stderr := p.fake(mode).run(args...)
		got, data := serverResult(t, stdout)
		if code != 8 || got.Error == nil || got.Error.Code != model.CodeServerFailed || data.Ready {
			t.Fatalf("%s: exit %d: %s\n%s", mode, code, stdout, stderr)
		}
		if strings.ContainsAny(stdout, "\x1b\a") || strings.Contains(stdout, `\u001b`) || strings.Contains(stdout, `\u0007`) {
			t.Errorf("%s: control characters in %q", mode, stdout)
		}
		switch mode {
		case "crash":
			if len(data.Reasons) != 1 || !strings.Contains(data.Reasons[0], "broken needs") || data.CrashReport == "" {
				t.Errorf("crash: %s", stdout)
			}
		case "hang":
			if !strings.Contains(stdout, "timed out") {
				t.Errorf("hang: %s", stdout)
			}
		}
	}
	// A normal run that ends before it is ready fails too, also as text.
	code, stdout, stderr := p.fake("crash").run("run", "server")
	if code != 8 || !strings.Contains(stderr, "crash report: ") || !strings.Contains(stderr, "last lines:") ||
		strings.ContainsAny(stderr, "\x1b\a") || !strings.Contains(stdout, "loading") {
		t.Fatalf("exit %d: %q\n%q", code, stdout, stderr)
	}
}

func TestRunServerEULA(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"nothing":     nil,
		"pack server": {"files/server/eula.txt": "eula=true\n"},
		"pack common": {"files/common/eula.txt": "eula=true\n"},
	} {
		p := runPack(t, "", files).fake("ready-exit")
		for _, args := range [][]string{
			{"run", "server", "--yes"}, {"run", "server", "--check", "--yes"}, {"run", "server", "--json"},
		} {
			code, stdout, stderr := p.run(args...)
			if code != 7 || !strings.Contains(stdout+stderr, "EULA") {
				t.Errorf("%s %v: exit %d: %s%s", name, args, code, stdout, stderr)
			}
		}
		// The pack's file does not count once it is installed either.
		if code, _, stderr := p.run("install", "--side", "server"); code != 0 {
			t.Fatal(stderr)
		}
		if code, stdout, stderr := p.run("run", "server"); code != 7 {
			t.Errorf("%s after install: exit %d: %s%s", name, code, stdout, stderr)
		}
		// The user's acceptance does, and is remembered in the folder.
		if code, stdout, stderr := p.run("run", "server", "--accept-eula"); code != 0 {
			t.Fatalf("%s: exit %d: %s%s", name, code, stdout, stderr)
		}
		for range 2 {
			if code, stdout, stderr := p.run("run", "server"); code != 0 {
				t.Fatalf("%s: forgot the acceptance: exit %d: %s%s", name, code, stdout, stderr)
			}
		}
	}
}

func TestRunServerAsksForEULA(t *testing.T) {
	p := runPack(t, "", nil).fake("ready-exit")
	p.env.Interactive, p.env.StdinTerminal = true, true
	for answer, want := range map[string]int{"\n": 7, "n\n": 7, "": 7, "y\n": 0} {
		p.env.Stdin = strings.NewReader(answer)
		args := []string{"run", "server", "--yes"}
		if want == 0 {
			args = []string{"run", "server"}
		}
		if answer != "y\n" {
			code, _, stderr := p.run(args...)
			if code != want || !strings.Contains(stderr, "aka.ms/MinecraftEULA") {
				t.Errorf("%q: exit %d: %s", answer, code, stderr)
			}
		}
	}
	p.env.Stdin = strings.NewReader("yes\n")
	if code, _, stderr := p.run("run", "server"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
}

func TestRunServerRefusesFolders(t *testing.T) {
	p := runPack(t, "accept_eula = true\n", nil).fake("ready")
	check := filepath.Join(p.dir, "run", "check")
	writeFile(t, filepath.Join(check, "libraries", "mine"), "mine")
	code, stdout, stderr := p.run("run", "server", "--check")
	if code != 4 || !strings.Contains(stderr, "did not install") || readFile(t, filepath.Join(check, "libraries", "mine")) != "mine" {
		t.Fatalf("foreign folder: exit %d: %s%s", code, stdout, stderr)
	}
	if _, err := os.Stat(filepath.Join(check, ".packdex")); !os.IsNotExist(err) {
		t.Error("the foreign folder was changed")
	}

	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "keep"), "mine")
	for _, link := range []string{check, filepath.Join(p.dir, "run")} {
		if err := os.RemoveAll(filepath.Join(p.dir, "run")); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(link), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, link); err != nil {
			t.Skip("no symlinks here:", err)
		}
		if code, stdout, stderr := p.run("run", "server", "--check"); code != 6 {
			t.Fatalf("%s is a link: exit %d: %s%s", link, code, stdout, stderr)
		}
		if readFile(t, filepath.Join(outside, "keep")) != "mine" {
			t.Fatal("a file outside was touched")
		}
	}
}

// watched is a writer that tells when the server is ready.
type watched struct {
	mu    sync.Mutex
	text  bytes.Buffer
	ready chan struct{}
	once  sync.Once
	mark  string
}

func (w *watched) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.text.Write(p)
	if strings.Contains(w.text.String(), w.mark) {
		w.once.Do(func() { close(w.ready) })
	}
	return len(p), nil
}

func TestRunServerHoldsLock(t *testing.T) {
	p := runPack(t, "accept_eula = true\n", nil).fake("ready")
	input, typed := io.Pipe()
	console := &watched{mu: sync.Mutex{}, text: bytes.Buffer{}, ready: make(chan struct{}), once: sync.Once{}, mark: "Done ("}
	env := p.env
	env.Stdin, env.Stdout, env.Stderr = input, console, io.Discard
	done := make(chan int, 1)
	go func() { done <- cli.Run(context.Background(), env, []string{"run", "server"}) }()
	select {
	case <-console.ready:
	case code := <-done:
		t.Fatalf("ended early with %d: %s", code, console.text.String())
	}
	code, _, stderr := p.run("install", "--side", "server")
	if code != 4 || !strings.Contains(stderr, "another packdex is working") {
		t.Errorf("install while running: exit %d: %s", code, stderr)
	}
	if _, err := io.WriteString(typed, "stop\n"); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code != 0 {
		t.Fatalf("exit %d", code)
	}
	if code, _, stderr := p.run("install", "--side", "server"); code != 0 {
		t.Errorf("install after: %d: %s", code, stderr)
	}
}

func TestRunServerInterrupted(t *testing.T) {
	p := runPack(t, "accept_eula = true\n", nil)
	for mode, want := range map[string]int{"ready": 0, "hang": 8} {
		env := p.fake(mode).env
		console := &watched{mu: sync.Mutex{}, text: bytes.Buffer{}, ready: make(chan struct{}), once: sync.Once{}, mark: "loading"}
		if mode == "ready" {
			console.mark = "Done ("
		}
		env.Stdin, env.Stdout, env.Stderr = nil, console, io.Discard
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan int, 1)
		go func() { done <- cli.Run(ctx, env, []string{"run", "server"}) }()
		select {
		case <-console.ready: // what Ctrl+C does
			cancel()
		case code := <-done:
			t.Fatalf("%s: ended early with %d: %s", mode, code, console.text.String())
		}
		if code := <-done; code != want {
			t.Errorf("%s: exit %d, want %d: %s", mode, code, want, console.text.String())
		}
		cancel()
	}
}

func TestRunServerIgnoresCommittedEULA(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	p := runPack(t, "", map[string]string{"run/server/eula.txt": "eula=true\n"}).fake("ready-exit")
	for _, args := range [][]string{{"init", "--quiet"}, {"add", "-f", "run/server/eula.txt"}} {
		cmd := exec.Command("git", args...) // #nosec G204 -- fixed arguments
		cmd.Dir = p.dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	if code, stdout, stderr := p.run("run", "server"); code != 7 {
		t.Fatalf("committed eula.txt: exit %d: %s%s", code, stdout, stderr)
	}
}

func TestRunServerUsage(t *testing.T) {
	p := newEditPack(t)
	for _, args := range [][]string{
		{"run", "server", "--port", "0"},
		{"run", "server", "--port", "70000"},
		{"run", "server", "--timeout", "1m"},
		{"run", "server", "--check", "--timeout", "0s"},
		{"run", "server", "extra"},
		{"run", "--json"},
	} {
		if code, stdout, stderr := p.run(args...); code != 2 {
			t.Errorf("%v: exit %d: %s%s", args, code, stdout, stderr)
		}
	}
	p.env.Dir = t.TempDir()
	if code, stdout, stderr := p.run("run", "server"); code != 3 {
		t.Errorf("outside a pack: exit %d: %s%s", code, stdout, stderr)
	}
}
