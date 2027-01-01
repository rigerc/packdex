package server

import (
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/java"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/testenv"
)

// javaTestEnv turns the test binary into a fake java. An init function rather
// than TestMain leaves TestMain to other tests of the package.
const javaTestEnv = "PACKDEX_FAKE_JAVA"

func init() {
	if os.Getenv(javaTestEnv) != "" && filepath.Base(os.Args[0]) == javaName() {
		os.Exit(fakeJava(os.Args[1:]))
	}
}

func javaName() string {
	if runtime.GOOS == "windows" {
		return "java.exe"
	}
	return "java"
}

// javaTestInstall puts a fake java into home/bin, behaving as the lines say.
func javaTestInstall(t *testing.T, home string, behaviour ...string) string {
	t.Helper()
	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0o750); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(bin, javaName())
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// A link, not a symlink, so that the fake finds its own folder.
	if err := os.Link(self, program); err != nil {
		in, err := os.Open(self) //nolint:gosec // the test binary
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = in.Close() }()
		out, err := os.OpenFile(program, os.O_CREATE|os.O_WRONLY, 0o700) //nolint:gosec // a test program
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(out, in); err != nil {
			t.Fatal(err)
		}
		if err := out.Close(); err != nil {
			t.Fatal(err)
		}
	}
	javaTestWrite(t, filepath.Join(bin, "behaviour"), strings.Join(behaviour, "\n"))
	return program
}

func javaTestWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// javaTestSource serves fixed answers.
type javaTestSource struct {
	files map[string]string
	fail  map[string]error
	calls []string
}

func (s *javaTestSource) Get(_ context.Context, url string, _ int64) ([]byte, error) {
	s.calls = append(s.calls, url)
	if err := s.fail[url]; err != nil {
		return nil, err
	}
	body, ok := s.files[url]
	if !ok {
		return nil, &model.Error{Code: model.CodeNotFound, Message: "no " + url, Hint: "", Entries: nil, Err: nil}
	}
	return []byte(body), nil
}

func (s *javaTestSource) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	body, err := s.Get(ctx, url, 0)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(strings.NewReader(string(body))), nil
}

// fakeJava acts as the installer, as the file "behaviour" next to it says.
func fakeJava(args []string) int {
	self, err := os.Executable()
	if err != nil {
		return 70
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(self), "behaviour"))
	if err != nil || slices.Contains(args, "sleep") {
		time.Sleep(time.Minute)
		return 0
	}
	does := map[string]string{}
	for line := range strings.SplitSeq(string(data), "\n") {
		key, value, _ := strings.Cut(line, "=")
		does[key] = value
	}
	has := func(key string) bool { _, ok := does[key]; return ok }
	switch {
	case slices.Contains(args, "-downloadMinecraft") && !has("noargs"):
		_ = os.MkdirAll(filepath.Join(args[4], "libraries"), 0o750)                                                      //nolint:gosec // test path
		_ = os.WriteFile(filepath.Join(args[4], "fabric-server-launch.jar"), []byte(strings.Join(args[5:], " ")), 0o600) //nolint:gosec // test path
		return 0
	case len(args) != 4 || args[0] != "-jar" || args[2] != "--install-server":
		return 64
	}
	return fakeInstaller(self, args[3], has, does)
}

func fakeInstaller(self, dir string, has func(string) bool, does map[string]string) int {
	write := func(path, content string) {
		_ = os.MkdirAll(filepath.Dir(path), 0o750)     //nolint:gosec // test paths
		_ = os.WriteFile(path, []byte(content), 0o600) //nolint:gosec // test paths
	}
	cwd, _ := os.Getwd()
	fmt.Println("installing in", cwd)
	write("installer.jar.log", "log")
	write(filepath.Join(dir, "user_jvm_args.txt"), "# default\n")
	versionDir := filepath.Join(dir, "libraries", "net", "neoforged", filepath.FromSlash(does["install"]))
	if !has("noargs") {
		write(filepath.Join(versionDir, "unix_args.txt"), "args")
		write(filepath.Join(versionDir, "win_args.txt"), "args")
	}
	if has("child") {
		child := exec.Command(self, "sleep")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			return 70
		}
		write(filepath.Join(dir, "child.pid"), strconv.Itoa(child.Process.Pid))
		time.Sleep(time.Minute)
	}
	if has("exit") {
		fmt.Println("\x1b[31mA problem installing was detected\x1b[0m")
		return 1
	}
	return 0
}

const (
	loaderTestURL = "https://maven.neoforged.net/releases/net/neoforged/neoforge/21.1.269/neoforge-21.1.269-installer.jar"
	loaderTestJar = "installer bytes"
)

func loaderTestSource(url, jar string) *javaTestSource {
	sum := sha512.Sum512([]byte(jar))
	return &javaTestSource{
		files: map[string]string{url: jar, url + ".sha512": hex.EncodeToString(sum[:])},
		fail:  map[string]error{}, calls: nil,
	}
}

func loaderTestQuery(t *testing.T, behaviour ...string) (LoaderQuery, *javaTestSource, *bytes.Buffer) {
	t.Helper()
	program := javaTestInstall(t, t.TempDir(), append([]string{"install=neoforge/21.1.269"}, behaviour...)...)
	src := loaderTestSource(loaderTestURL, loaderTestJar)
	log := &bytes.Buffer{}
	return LoaderQuery{
		Dir: filepath.Join(t.TempDir(), "server"), Minecraft: "1.21.1", Loader: "neoforge", Version: "21.1.269",
		Java: java.Java{Path: program, Major: 21, Version: "21"}, CacheDir: t.TempDir(), Source: src,
		Env: []string{javaTestEnv + "=1", testenv.GORACE()}, Log: log,
	}, src, log
}

func loaderTestMarker(q LoaderQuery) string {
	return filepath.Join(q.Dir, "libraries", "net", "neoforged", "neoforge", "21.1.269", ".packdex-installed")
}

func TestInstallLoader(t *testing.T) {
	q, src, log := loaderTestQuery(t)
	custom := filepath.Join(q.Dir, "user_jvm_args.txt")
	javaTestWrite(t, custom, "-Xmx8G\n")

	got, err := InstallLoader(t.Context(), q)
	args := "libraries/net/neoforged/neoforge/21.1.269/unix_args.txt"
	if runtime.GOOS == "windows" {
		args = strings.Replace(args, "unix", "win", 1)
	}
	if err != nil || got != (Loader{LaunchFile: args, Installed: true}) {
		t.Fatal(got, err)
	}
	if data, err := os.ReadFile(custom); err != nil || string(data) != "-Xmx8G\n" { //nolint:gosec // test file
		t.Fatalf("user args: %q %v", data, err)
	}
	// It ran elsewhere: the installer's log is not in the server folder.
	if _, err := os.Stat(filepath.Join(q.Dir, "installer.jar.log")); err == nil || !strings.Contains(log.String(), "installing in") {
		t.Fatal("working folder", log.String())
	}

	calls := len(src.calls)
	got, err = InstallLoader(t.Context(), q)
	if err != nil || got.Installed || len(src.calls) != calls {
		t.Fatal("not recognised as installed", got, err)
	}

	// Without the marker the installation was interrupted. The cache is used.
	if err := os.Remove(loaderTestMarker(q)); err != nil {
		t.Fatal(err)
	}
	src.calls = nil
	got, err = InstallLoader(t.Context(), q)
	if err != nil || !got.Installed || !slices.Equal(src.calls, []string{loaderTestURL + ".sha512"}) {
		t.Fatal(got, src.calls, err)
	}

	// A damaged cached installer is downloaded again.
	javaTestWrite(t, filepath.Join(q.CacheDir, "neoforge-installers", "neoforge-21.1.269-installer.jar"), "damaged")
	if err := os.Remove(loaderTestMarker(q)); err != nil {
		t.Fatal(err)
	}
	src.calls = nil
	if _, err := InstallLoader(t.Context(), q); err != nil || !slices.Contains(src.calls, loaderTestURL) {
		t.Fatal(src.calls, err)
	}
}

func TestInstallLoaderForMinecraft1201(t *testing.T) {
	q, _, _ := loaderTestQuery(t, "install=forge/1.20.1-47.1.106")
	url := "https://maven.neoforged.net/releases/net/neoforged/forge/1.20.1-47.1.106/forge-1.20.1-47.1.106-installer.jar"
	q.Minecraft, q.Version, q.Source, q.CacheDir, q.Log = "1.20.1", "47.1.106", loaderTestSource(url, "old"), "", nil
	got, err := InstallLoader(t.Context(), q)
	if err != nil || !strings.HasPrefix(got.LaunchFile, "libraries/net/neoforged/forge/1.20.1-47.1.106/") {
		t.Fatal(got, err)
	}
}

// TestInstallFabric: the launch jar has the same name for every version, so the
// marker says which one it is for.
func TestInstallFabric(t *testing.T) {
	q, _, _ := loaderTestQuery(t)
	url := "https://maven.fabricmc.net/net/fabricmc/fabric-installer/2.0.1/fabric-installer-2.0.1.jar"
	q.Loader, q.Source = "fabric", loaderTestSource(url, "fabric")
	for _, step := range []struct {
		version   string
		installed bool
	}{{"0.20.1", true}, {"0.20.1", false}, {"0.19.5", true}, {"0.20.1", true}} {
		q.Version = step.version
		got, err := InstallLoader(t.Context(), q)
		if err != nil || got != (Loader{LaunchFile: "fabric-server-launch.jar", Installed: step.installed}) {
			t.Fatal(step, got, err)
		}
		made, err := os.ReadFile(filepath.Join(q.Dir, got.LaunchFile))
		if want := "-mcversion 1.21.1 -loader " + step.version + " -downloadMinecraft"; err != nil || string(made) != want {
			t.Fatalf("%q %v", made, err)
		}
	}
}

func TestInstallLoaderFailures(t *testing.T) {
	offline := &model.Error{Code: model.CodeRateLimited, Message: "slow down", Hint: "", Entries: nil, Err: nil}
	for _, tt := range []struct {
		name      string
		behaviour []string
		change    func(*LoaderQuery, *javaTestSource)
		code      model.Code
		hint      string
	}{
		{"wrong hash", nil, func(_ *LoaderQuery, s *javaTestSource) { s.files[loaderTestURL] = "tampered" }, model.CodeIntegrity, ""},
		{"not a hash", nil, func(_ *LoaderQuery, s *javaTestSource) { s.files[loaderTestURL+".sha512"] = "<html>" }, model.CodePlatform, ""},
		{"no checksum", nil, func(_ *LoaderQuery, s *javaTestSource) { s.fail[loaderTestURL+".sha512"] = offline }, model.CodeRateLimited, ""},
		{"no download", nil, func(_ *LoaderQuery, s *javaTestSource) { s.fail[loaderTestURL] = errors.New("reset") }, model.CodeNetwork, ""},
		{"installer fails", []string{"exit"}, nil, model.CodeServerFailed, "[31mA problem installing was detected"},
		{"installs nothing", []string{"noargs"}, nil, model.CodeServerFailed, ""},
		{"no java", nil, func(q *LoaderQuery, _ *javaTestSource) { q.Java.Path = filepath.Join(q.Dir, "none") }, model.CodeServerFailed, "nothing"},
		{"path in version", nil, func(q *LoaderQuery, _ *javaTestSource) { q.Version = "../x" }, model.CodeManifestInvalid, ""},
		{"dots in version", nil, func(q *LoaderQuery, _ *javaTestSource) { q.Version = "21.1..2" }, model.CodeManifestInvalid, ""},
		{"query in version", nil, func(q *LoaderQuery, _ *javaTestSource) { q.Version = "21.1.1?x=1" }, model.CodeManifestInvalid, ""},
		{"other line", nil, func(q *LoaderQuery, _ *javaTestSource) { q.Version = "20.6.88" }, model.CodeManifestInvalid, "21.1 line"},
		{"path in minecraft", nil, func(q *LoaderQuery, _ *javaTestSource) { q.Minecraft = "../x" }, model.CodeManifestInvalid, ""},
		{"no folder", nil, func(q *LoaderQuery, _ *javaTestSource) { q.Dir = "" }, model.CodeInternal, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			q, src, _ := loaderTestQuery(t, tt.behaviour...)
			if tt.change != nil {
				tt.change(&q, src)
			}
			got, err := InstallLoader(t.Context(), q)
			var e *model.Error
			if !errors.As(err, &e) || e.Code != tt.code || !strings.Contains(e.Hint, tt.hint) {
				t.Fatalf("got %+v, %v", got, err)
			}
			if _, err := os.Stat(loaderTestMarker(q)); err == nil {
				t.Fatal("a marker was left")
			}
			parts, err := filepath.Glob(filepath.Join(q.CacheDir, "*", "*.part-*"))
			if err != nil || len(parts) != 0 {
				t.Fatal("partial downloads left", parts, err)
			}
		})
	}
}

func TestInstallLoaderRefusesLinksOut(t *testing.T) {
	for _, name := range []string{"libraries", "libraries/net", "user_jvm_args.txt"} {
		t.Run(name, func(t *testing.T) {
			q, src, _ := loaderTestQuery(t)
			link := filepath.Join(q.Dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(link), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(t.TempDir(), link); err != nil {
				t.Skip("no symlinks:", err)
			}
			if _, err := InstallLoader(t.Context(), q); model.CodeOf(err) != model.CodeUnsafePath || len(src.calls) != 0 {
				t.Fatal(err)
			}
		})
	}
}

func TestInstallLoaderCancelled(t *testing.T) {
	q, _, _ := loaderTestQuery(t, "child")
	custom := filepath.Join(q.Dir, "user_jvm_args.txt")
	javaTestWrite(t, custom, "-Xmx8G\n")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if data, err := os.ReadFile(filepath.Join(q.Dir, "child.pid")); err == nil && len(data) > 0 {
				cancel()
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	started := time.Now()
	_, err := InstallLoader(ctx, q)
	// A surviving child would hold the output open for the whole WaitDelay.
	if !errors.Is(err, context.Canceled) || time.Since(started) > 4*time.Second {
		t.Fatal(time.Since(started), err)
	}
	if _, err := os.Stat(loaderTestMarker(q)); err == nil {
		t.Fatal("a marker was left")
	}
	if data, err := os.ReadFile(custom); err != nil || string(data) != "-Xmx8G\n" { //nolint:gosec // test file
		t.Fatalf("user args: %q %v", data, err)
	}
}
