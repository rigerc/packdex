package app

import (
	"context"
	"crypto/sha1" //nolint:gosec // Mojang publishes SHA-1
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/testenv"
	"github.com/rigerc/packdex/internal/userconfig"
)

// TestMain makes this test binary, when copied to a file named java, a Java that
// installs a pretend NeoForge and plays its server.
func TestMain(m *testing.M) {
	testenv.FastChildren()
	if strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") != "java" {
		os.Exit(m.Run())
	}
	os.Exit(fakeJava(os.Args[1:]))
}

func fakeJava(args []string) int {
	self, err := os.Executable()
	if err != nil {
		return 1
	}
	switch {
	case len(args) > 0 && args[len(args)-1] == "-version":
		fmt.Printf("    java.version = 21.0.2\n    java.home = %s\n", filepath.Dir(filepath.Dir(self)))
	case len(args) == 4 && args[0] == "-jar" && args[2] == "--install-client":
		return fakeClientInstaller(args[3])
	case slices.Contains(args, "--fakeGame"):
		return fakeGame(args)
	case len(args) == 4 && args[0] == "-jar":
		libraries := filepath.Join(args[3], "libraries", "net", "neoforged", "neoforge", "21.1.200")
		if os.MkdirAll(libraries, 0o750) != nil || // #nosec G703 -- a test program
			os.WriteFile(filepath.Join(libraries, "unix_args.txt"), nil, 0o600) != nil || // #nosec G703 -- a test program
			os.WriteFile(filepath.Join(libraries, "win_args.txt"), nil, 0o600) != nil { // #nosec G703 -- as above
			return 1
		}
	case os.Getenv("FAKE_SERVER") == "crash":
		report := "Description: Ticking\n\njava.lang.Error: \x1bboom\n"
		if os.MkdirAll("crash-reports", 0o750) != nil || os.WriteFile("crash-reports/crash-server.txt", []byte(report), 0o600) != nil {
			return 1
		}
	default:
		// Ready, then a crash after it in the second mode.
		fmt.Println(`[12:00:00] [Server thread/INFO] [minecraft/DedicatedServer]: Done (1.0s)! For help, type "help"`)
		if os.Getenv("FAKE_SERVER") == "late" {
			return 3
		}
	}
	return 0
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// runServices answers for Mojang and NeoForge without a network.
func runServices() roundTrip {
	const version = `{"javaVersion":{"majorVersion":21}}`
	sum := sha1.Sum([]byte(version)) //nolint:gosec // see the import
	installer := sha512.Sum512([]byte("installer"))
	return roundTrip(func(r *http.Request) (*http.Response, error) {
		status, body := http.StatusOK, "installer"
		switch {
		case strings.HasSuffix(r.URL.Path, "version_manifest_v2.json"):
			body = `{"versions":[{"id":"1.21.1","url":"https://piston-meta.mojang.com/1.21.1.json","sha1":"` + hex.EncodeToString(sum[:]) + `"}]}`
		case strings.HasSuffix(r.URL.Path, "1.21.1.json"):
			body = version
		case strings.HasSuffix(r.URL.Path, ".sha512"):
			body = hex.EncodeToString(installer[:])
		case strings.HasSuffix(r.URL.Path, "-installer.jar"):
		default:
			status = http.StatusNotFound
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
}

// runSetup is a pack and dependencies whose java_paths names the fake Java.
func runSetup(t *testing.T) (*Deps, RunServerRequest) {
	t.Helper()
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LocalAppData", cache)
	if runtime.GOOS == "darwin" {
		t.Setenv("HOME", cache)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(self) // #nosec G304 -- this test binary
	if err != nil {
		t.Fatal(err)
	}
	name := "java"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	java := filepath.Join(t.TempDir(), "bin", name)
	pack := t.TempDir()
	for path, data := range map[string][]byte{
		java:                                binary,
		filepath.Join(pack, "packdex.toml"): []byte("format = 1\nname = \"T\"\nversion = \"1\"\nminecraft = \"1.21.1\"\n[loader]\nname = \"neoforge\"\nversion = \"21.1.200\"\n"),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o700); err != nil { // #nosec G306 -- one of them is a program
			t.Fatal(err)
		}
	}
	cfg := userconfig.Config{
		Format: 1, Catalog: "direct", CacheDir: t.TempDir(), Concurrency: 1,
		Credentials: userconfig.Credentials{CurseForgeAPIKey: "", ModrinthToken: "", ModDexToken: "", GitHubToken: ""},
		JavaPaths:   []string{java}, AcceptEULA: false,
	}
	d, err := NewDeps("test", cfg, "", Endpoints{ModDex: "", Modrinth: "", CurseForge: "", GitHub: "", Transport: runServices()})
	if err != nil {
		t.Fatal(err)
	}
	return d, RunServerRequest{
		WorkDir: pack, Check: false, AcceptEULA: false, Frozen: false, Timeout: time.Minute, Port: 0,
		Environ: os.Environ(), Confirm: nil, Stdin: nil, Console: io.Discard, Progress: nil,
	}
}

func TestRunServer(t *testing.T) {
	d, q := runSetup(t)
	ctx := context.Background()
	if _, _, err := d.RunServer(ctx, q); model.CodeOf(err) != model.CodeEULA {
		t.Fatalf("without acceptance: %v", err)
	}
	asked := errors.New("asked")
	q.Confirm = func(context.Context, string) (bool, error) { return false, asked }
	if _, _, err := d.RunServer(ctx, q); !errors.Is(err, asked) {
		t.Fatalf("confirm: %v", err)
	}
	q.Confirm, q.AcceptEULA = nil, true
	for _, check := range []bool{false, true, true} {
		q.Check = check
		res, _, err := d.RunServer(ctx, q)
		if err != nil || !res.Ready || res.Java.Major != 21 {
			t.Fatalf("check %v: %+v %v", check, res, err)
		}
	}
	// The folder's own eula.txt is enough for the next normal run.
	q.Check, q.AcceptEULA = false, false
	q.Environ = append(q.Environ, "FAKE_SERVER=late")
	res, warnings, err := d.RunServer(ctx, q)
	if err != nil || !res.Ready || len(warnings) != 1 || warnings[0].Code != WarnServerCrashed {
		t.Fatalf("crash after ready: %+v %+v %v", res, warnings, err)
	}
	q.Environ = append(q.Environ, "FAKE_SERVER=crash")
	res, _, err = d.RunServer(ctx, q)
	if model.CodeOf(err) != model.CodeServerFailed || res.Ready || res.CrashReport == "" ||
		len(res.Reasons) != 1 || strings.ContainsRune(res.Reasons[0]+err.Error(), 0x1b) {
		t.Fatalf("crash: %+v %v", res, err)
	}
}

func TestRunServerPackEULA(t *testing.T) {
	d, q := runSetup(t)
	ctx := context.Background()
	shipped := filepath.Join(q.WorkDir, "files", "server", "eula.txt")
	installed := filepath.Join(q.WorkDir, "run", "server", "eula.txt")
	for _, path := range []string{shipped, installed} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("eula=true\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := d.RunServer(ctx, q); model.CodeOf(err) != model.CodeEULA {
		t.Fatalf("the pack's file counted: %v", err)
	}
	q.AcceptEULA = true
	if _, _, err := d.RunServer(ctx, q); err != nil {
		t.Fatal(err)
	}
	q.AcceptEULA = false
	if _, _, err := d.RunServer(ctx, q); err != nil {
		t.Fatalf("the acceptance was forgotten: %v", err)
	}
}

func TestRunServerFolders(t *testing.T) {
	d, q := runSetup(t)
	ctx := context.Background()
	q.AcceptEULA, q.Check = true, true
	check := filepath.Join(q.WorkDir, "run", "check")
	mine := filepath.Join(check, "mine")
	if err := os.MkdirAll(mine, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.RunServer(ctx, q); model.CodeOf(err) != model.CodeConflict {
		t.Fatalf("foreign folder: %v", err)
	}
	// A remembered game folder is never emptied, even one packdex installed into.
	if err := os.RemoveAll(check); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Install(ctx, InstallRequest{
		WorkDir: q.WorkDir, Source: "", To: check, Ref: "", Side: model.SideServer, Frozen: false, Overwrite: false,
		DryRun: false, Progress: nil,
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.RunServer(ctx, q); model.CodeOf(err) != model.CodeConflict {
		t.Fatalf("remembered folder: %v", err)
	}
	q.WorkDir = t.TempDir()
	if _, _, err := d.RunServer(ctx, q); model.CodeOf(err) != model.CodePackNotFound {
		t.Fatalf("outside a pack: %v", err)
	}
}

func TestServerSource(t *testing.T) {
	d, _ := runSetup(t)
	source := serverSource{d.files}
	if _, err := source.Get(context.Background(), "https://maven.neoforged.net/x.sha512", 4); model.CodeOf(err) != model.CodePlatform {
		t.Errorf("too large: %v", err)
	}
	if _, err := source.Get(context.Background(), "https://maven.neoforged.net/missing", 4); model.CodeOf(err) != model.CodePlatform {
		t.Errorf("missing: %v", err)
	}
	if _, err := source.Get(context.Background(), "http://maven.neoforged.net/x", 4); model.CodeOf(err) != model.CodeUsage {
		t.Errorf("plain http: %v", err)
	}
}
