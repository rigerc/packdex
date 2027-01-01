package java

import (
	"context"
	"crypto/sha1" //nolint:gosec // as Mojang publishes it
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mclucy/lucy/java"
	"github.com/mclucy/lucy/javaruntime"

	"github.com/rigerc/packdex/internal/model"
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

// fakeJava answers a version probe, as the file "behaviour" next to it says.
func fakeJava(args []string) int {
	self, err := os.Executable()
	if err != nil {
		return 70
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(self), "behaviour"))
	if err != nil {
		return 70
	}
	does := map[string]string{}
	for line := range strings.SplitSeq(string(data), "\n") {
		key, value, _ := strings.Cut(line, "=")
		does[key] = value
	}
	if _, fail := does["fail"]; fail || !slices.Contains(args, "-version") {
		return 1
	}
	fmt.Fprintf(os.Stderr, "Property settings:\n    java.home = %s\n    java.version = %s\n",
		filepath.Dir(filepath.Dir(self)), does["version"])
	return 0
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

func TestRequiredJava(t *testing.T) {
	const at = "https://piston-meta.mojang.com/v1/packages/x/1.21.1.json"
	const body = `{"javaVersion":{"majorVersion":21}}`
	sum := sha1.Sum([]byte(body)) //nolint:gosec // as Mojang publishes it
	manifest := func(url, sha string) string {
		return `{"versions":[{"id":"1.21.1","url":"` + url + `","sha1":"` + sha + `"}]}`
	}
	good := manifest(at, hex.EncodeToString(sum[:]))
	limited := &model.Error{Code: model.CodeRateLimited, Message: "slow down", Hint: "", Entries: nil, Err: nil}
	for _, tt := range []struct {
		name, minecraft, manifest, body string
		fail                            map[string]error
		want                            int
		code                            model.Code
	}{
		{"found", "1.21.1", good, body, nil, 21, ""},
		{"unlisted", "1.20.4", good, body, nil, 0, model.CodeNoVersion},
		{"hostile version", "../x", good, body, nil, 0, model.CodeManifestInvalid},
		{"wrong hash", "1.21.1", good, body + " ", nil, 0, model.CodeIntegrity},
		{"other host", "1.21.1", manifest("https://example.com/v.json", ""), body, nil, 0, model.CodePlatform},
		{"plain http", "1.21.1", manifest(strings.Replace(at, "https", "http", 1), ""), body, nil, 0, model.CodePlatform},
		{"bad list", "1.21.1", "<html>", body, nil, 0, model.CodePlatform},
		{"source code kept", "1.21.1", good, body, map[string]error{at: limited}, 0, model.CodeRateLimited},
		{"plain error", "1.21.1", good, body, map[string]error{javaManifestURL: errors.New("boom")}, 0, model.CodeNetwork},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := &javaTestSource{files: map[string]string{javaManifestURL: tt.manifest, at: tt.body}, fail: tt.fail, calls: nil}
			got, err := RequiredJava(t.Context(), src, tt.minecraft)
			if got != tt.want || (err == nil) != (tt.code == "") || err != nil && model.CodeOf(err) != tt.code {
				t.Fatalf("got %d, %v", got, err)
			}
		})
	}
}

func javaTestRuntime(path string, major int) javaruntime.Runtime {
	return javaruntime.Runtime{
		Home: path, Executable: path, Version: strconv.Itoa(major) + ".0.1", Major: major,
		Distribution: java.DistributionAny, Implementor: "",
	}
}

func TestFindJavaSelection(t *testing.T) {
	root := t.TempDir()
	at := func(name string) string { return filepath.Join(root, name) }
	for _, tt := range []struct {
		name       string
		configured []string // "name" or "name:major"; without a major it is broken
		discovered []string
		want       string
		warnings   []model.Code
		code       model.Code
	}{
		{"configured first", []string{"c:21"}, []string{"a:21"}, "c", nil, ""},
		{"discovered in order", nil, []string{"a:25", "b:21", "d:21"}, "b", nil, ""},
		{"exact beyond a newer configured one", []string{"c:25"}, []string{"a:21"}, "a", nil, ""},
		{"closest newer", nil, []string{"a:25", "b:22", "d:17"}, "b", []model.Code{javaWarnNewer}, ""},
		{"configured wins a tie", []string{"c:22"}, []string{"a:22"}, "c", []model.Code{javaWarnNewer}, ""},
		{"broken configured path", []string{"c", "d:21"}, nil, "d", []model.Code{javaWarnPath}, ""},
		{"only older", []string{"c"}, []string{"a:17"}, "", []model.Code{javaWarnPath}, model.CodeJavaMissing},
		{"nothing", nil, nil, "", nil, model.CodeJavaMissing},
		{"many older", nil, []string{"a:8", "b:8", "c:8", "d:8", "e:8", "f:8", "g:8", "h:8", "i:8"}, "", nil, model.CodeJavaMissing},
	} {
		t.Run(tt.name, func(t *testing.T) {
			parse := func(specs []string) (paths []string, runtimes map[string]javaruntime.Runtime, list []javaruntime.Runtime) {
				runtimes = map[string]javaruntime.Runtime{}
				for _, spec := range specs {
					name, major, ok := strings.Cut(spec, ":")
					paths = append(paths, at(name))
					if n, err := strconv.Atoi(major); ok && err == nil {
						runtimes[at(name)] = javaTestRuntime(at(name), n)
						list = append(list, runtimes[at(name)])
					}
				}
				return paths, runtimes, list
			}
			paths, configured, _ := parse(tt.configured)
			_, _, discovered := parse(tt.discovered)
			look := javaLookup{
				configured: func(_ context.Context, path string) (javaruntime.Runtime, error) {
					r, ok := configured[path]
					if !ok {
						return r, errors.New("broken")
					}
					return r, nil
				},
				discover: func(context.Context) ([]javaruntime.Runtime, error) { return discovered, nil },
			}
			got, warnings, err := findJava(t.Context(), Query{Major: 21, Paths: paths}, look)
			if (tt.code == "") != (err == nil) || err != nil && model.CodeOf(err) != tt.code {
				t.Fatalf("error %v", err)
			}
			if tt.want != "" && got.Path != at(tt.want) {
				t.Fatalf("got %+v", got)
			}
			var codes []model.Code
			for _, w := range warnings {
				codes = append(codes, w.Code)
			}
			if !slices.Equal(codes, tt.warnings) {
				t.Fatalf("warnings %v", warnings)
			}
		})
	}
}

func TestFindJavaFailures(t *testing.T) {
	boom := errors.New("boom")
	look := javaLookup{
		configured: probeConfiguredJava,
		discover:   func(context.Context) ([]javaruntime.Runtime, error) { return nil, boom },
	}
	if _, _, err := findJava(t.Context(), Query{Major: 21, Paths: nil}, look); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if _, _, err := findJava(t.Context(), Query{Major: 0, Paths: nil}, look); model.CodeOf(err) != model.CodeInternal {
		t.Fatal(err)
	}
}

// javaTestIsolate keeps the real library away from the user's probe cache.
func javaTestIsolate(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(key, home)
	}
	t.Setenv(javaTestEnv, "1")
}

// With the real library: homes, programs, broken and relative entries.
func TestFindJavaConfiguredPaths(t *testing.T) {
	javaTestIsolate(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	good, broken := filepath.Join(home, "good"), filepath.Join(home, "broken")
	program := javaTestInstall(t, good, "version=21.0.3")
	javaTestInstall(t, broken, "fail")
	for _, entry := range []string{good, program} {
		query := Query{Major: 21, Paths: []string{"bin", broken, filepath.Join(home, "missing"), entry}}
		got, warnings, err := FindJava(t.Context(), query)
		if err != nil || got != (Java{Path: program, Major: 21, Version: "21.0.3"}) || len(warnings) != 3 {
			t.Fatal(got, warnings, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := FindJava(ctx, Query{Major: 21, Paths: []string{good}}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestDiscoverJavaPrefersJavaHome(t *testing.T) {
	javaTestIsolate(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// A major no real installation has, so the machine's own do not interfere.
	javaTestInstall(t, filepath.Join(home, "a"), "version=99")
	chosen := javaTestInstall(t, filepath.Join(home, "b"), "version=99")
	javaTestInstall(t, filepath.Join(home, ".sdkman", "candidates", "java", "c"), "version=99")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SDKMAN_DIR", "")
	t.Setenv("JAVA_HOME", filepath.Join(home, "b"))
	t.Setenv("PATH", filepath.Join(home, "a", "bin"))
	got, _, err := FindJava(t.Context(), Query{Major: 99, Paths: nil})
	if err != nil || got.Path != chosen {
		t.Fatal(got, err)
	}
}
