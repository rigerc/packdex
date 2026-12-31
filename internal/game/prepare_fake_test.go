package game

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // the fake publishes what Mojang publishes
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/java"
)

const (
	// fakeModeEnv makes the re-executed test binary act as Java running a loader's
	// installer. Its value says what it does.
	fakeModeEnv = "PACKDEX_TEST_PREPARE"
	// fakeRunsEnv names a file that gets a line for each run of the installer.
	fakeRunsEnv = "PACKDEX_TEST_PREPARE_RUNS"
)

// The fake runs before the tests, without a TestMain that other tests of this
// package may want for themselves.
func init() {
	if mode := os.Getenv(fakeModeEnv); mode != "" {
		os.Exit(fakeJava(mode, os.Args[1:]))
	}
}

// fakePlan is what the fake installer finds in its jar.
type fakePlan struct {
	Needs []string
	Files map[string]string
}

// fakeJava is "java -jar <installer> <option> <dir>". The installer jar says in
// fake.json which files it makes.
func fakeJava(mode string, args []string) int {
	if len(args) != 4 || args[0] != "-jar" {
		fmt.Println("unexpected arguments", args)
		return 2
	}
	jar, option, dir := args[1], args[2], args[3]
	runs, err := os.OpenFile(os.Getenv(fakeRunsEnv), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the test's own file
	if err != nil {
		return 3
	}
	_, err = runs.WriteString(option + "\n")
	if closeErr := runs.Close(); err != nil || closeErr != nil {
		return 3
	}
	switch mode {
	case "fail":
		fmt.Println("the installer is broken")
		return 1
	case "sleep":
		fmt.Println("started")
		time.Sleep(time.Minute)
		return 1
	}
	archive, err := zip.OpenReader(jar)
	if err != nil {
		return 4
	}
	defer func() { _ = archive.Close() }()
	f, err := archive.Open("fake.json")
	if err != nil {
		return 5
	}
	var plan fakePlan
	if err := json.NewDecoder(f).Decode(&plan); err != nil {
		return 6
	}
	for _, rel := range plan.Needs {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err != nil { //nolint:gosec // the test's own folder
			fmt.Println("missing", rel)
			return 7
		}
	}
	if mode == "half" {
		// As the real one: files are written in place, and it is killed on the way.
		for rel := range plan.Files {
			target := filepath.Join(dir, filepath.FromSlash(rel))
			_ = os.MkdirAll(filepath.Dir(target), 0o750)    //nolint:gosec // the test's own folder
			_ = os.WriteFile(target, []byte("half"), 0o600) //nolint:gosec // as above
		}
		fmt.Println("half way")
		time.Sleep(time.Minute)
		return 1
	}
	for rel, content := range plan.Files {
		target := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil { //nolint:gosec // as above
			return 8
		}
		if err := os.WriteFile(target, []byte(content), 0o600); err != nil { //nolint:gosec // as above
			return 9
		}
	}
	return 0
}

// fakeServer serves Mojang's and NeoForge's data from memory.
type fakeServer struct {
	mu       sync.Mutex
	bodies   map[string][]byte
	requests []string
	down     bool
	// broken serves other bytes for a URL, this many times.
	broken map[string]int
	// opening, if set, is called before a body is opened.
	opening func(url string)
}

func (s *fakeServer) body(url string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, url)
	body, ok := s.bodies[url]
	if s.down || !ok {
		return nil, errors.New("no such file: " + url)
	}
	if s.broken[url] > 0 {
		s.broken[url]--
		return bytes.Repeat([]byte("x"), len(body)), nil
	}
	return body, nil
}

func (s *fakeServer) Get(_ context.Context, url string, limit int64) ([]byte, error) {
	body, err := s.body(url)
	if err == nil && int64(len(body)) > limit {
		err = errors.New("too large")
	}
	return body, err
}

func (s *fakeServer) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	if s.opening != nil {
		s.opening(url)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	body, err := s.body(url)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(body)), nil
}

func (s *fakeServer) count(url string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.requests {
		if url == "" || r == url {
			n++
		}
	}
	return n
}

// spec is the made-up data that a world is built from, as JSON. Tests change it
// before building.
type spec struct {
	minecraft, loader, profile, artifact, artifactVersion string
	// The parts of Mojang's version JSON. assetIndex is made from objects when
	// it is "".
	mainClass, libraries, arguments, assetIndex, objects string
	// The parts of the loader's profile; no inheritsFrom means no profile.
	inheritsFrom, profileLibraries string
	// installed are the files that the installer makes, without the profile.
	installed map[string]string
	data      string // of install_profile.json
}

type world struct {
	t      *testing.T
	spec   spec
	server *fakeServer
	dir    string
	cache  string
	runs   string
}

func sum1(data string) string {
	sum := sha1.Sum([]byte(data)) //nolint:gosec // see the import
	return hex.EncodeToString(sum[:])
}

// remote is the JSON of a file that can be downloaded, without braces.
func remote(url, content string) string {
	return fmt.Sprintf(`"url":%q,"sha1":%q,"size":%d`, url, sum1(content), len(content))
}

func lib(name, path, url, content string) string {
	return fmt.Sprintf(`{"name":%q,"downloads":{"artifact":{"path":%q,%s}}}`, name, path, remote(url, content))
}

func list(items ...string) string { return "[" + strings.Join(items, ",") + "]" }

const (
	clientURL  = "https://piston-data.mojang.com/client.jar"
	plainURL   = "https://libraries.minecraft.net/a/plain/1/plain-1.jar"
	oldURL     = "https://libraries.minecraft.net/a/shared/1/shared-1.jar"
	macURL     = "https://libraries.minecraft.net/a/mac/1/mac-1.jar"
	indexURL   = "https://piston-meta.mojang.com/17.json"
	versionURL = "https://piston-meta.mojang.com/version.json"
)

func newSpec(minecraft, loaderVersion string) spec {
	mac := strings.TrimSuffix(lib("a:mac:1", "a/mac/1/mac-1.jar", macURL, "mac"), "}") +
		`,"rules":[{"action":"allow","os":{"name":"osx"}}]}`
	sound := fmt.Sprintf(`{"hash":%q,"size":5}`, sum1("sound"))
	s := spec{
		minecraft: minecraft, loader: loaderVersion,
		profile: "neoforge-" + loaderVersion, artifact: "neoforge", artifactVersion: loaderVersion,
		mainClass: "net.minecraft.client.main.Main",
		libraries: list(
			lib("a:plain:1", "a/plain/1/plain-1.jar", plainURL, "plain"),
			lib("a:shared:1", "a/shared/1/shared-1.jar", oldURL, "old shared"),
			mac,
		),
		arguments: `{
			"default-user-jvm": ["-Xmx99G"],
			"jvm": ["-Dmojang", {"rules": [{"action": "allow", "os": {"name": "osx"}}], "value": "-XstartOnFirstThread"}],
			"game": ["--username", "${auth_player_name}",
				{"rules": [{"action": "allow", "features": {"is_demo_user": true}}], "value": ["--demo"]}]
		}`,
		assetIndex:   "",
		objects:      `{"one":` + sound + `,"two":` + sound + `,"three":{"hash":"` + sum1("empty") + `","size":5}}`,
		inheritsFrom: minecraft,
		profileLibraries: list(
			lib("a:shared:2", "b/shared/2/shared-2.jar", "", "new shared"),
			lib("b:loader:1", "b/loader/1/loader-1.jar", "https://maven.neoforged.net/releases/x", "loader"),
			`{"name":"b:unnamed:1"}`,
		),
		installed: map[string]string{
			"libraries/b/shared/2/shared-2.jar":                     "new shared",
			"libraries/b/loader/1/loader-1.jar":                     "loader",
			"libraries/b/unnamed/1/unnamed-1.jar":                   "unnamed",
			"libraries/net/minecraft/client/1/client-1-patched.jar": "patched",
		},
		data: `{
			"PATCHED": {"client": "[net.minecraft:client:1:patched]"},
			"LITERAL": {"client": "'abc'"},
			"INSIDE": {"client": "/data/client.lzma"},
			"ABSENT": {"client": "[net.minecraft:client:1:absent@txt]"}
		}`,
	}
	if minecraft == "1.20.1" {
		s.profile, s.artifact, s.artifactVersion = "1.20.1-forge-"+loaderVersion, "forge", "1.20.1-"+loaderVersion
	}
	return s
}

func assetURL(content string) string {
	return assetsBaseURL + sum1(content)[:2] + "/" + sum1(content)
}

func (s spec) installerURL() string {
	return "https://maven.neoforged.net/releases/net/neoforged/" + s.artifact + "/" + s.artifactVersion + "/" +
		s.artifact + "-" + s.artifactVersion + "-installer.jar"
}

func newWorld(t *testing.T, s spec) *world {
	t.Helper()
	index := `{"objects":` + s.objects + `}`
	assetIndex := s.assetIndex
	if assetIndex == "" {
		assetIndex = `{"id":"17",` + remote(indexURL, index) + `}`
	}
	versionBody := fmt.Sprintf(
		`{"type":"release","mainClass":%q,"javaVersion":{"majorVersion":21},"downloads":{"client":{%s}},`+
			`"libraries":%s,"arguments":%s,"assetIndex":%s}`,
		s.mainClass, remote(clientURL, "client jar"), s.libraries, s.arguments, assetIndex)

	profilePath := "versions/" + s.profile + "/" + s.profile + ".json"
	files := map[string]string{}
	for rel, content := range s.installed {
		files[rel] = content
	}
	if s.inheritsFrom != "" {
		files[profilePath] = fmt.Sprintf(
			`{"inheritsFrom":%q,"mainClass":"cpw.mods.Launch","libraries":%s,"arguments":{"jvm":["-Dloader"],"game":["--fml"]}}`,
			s.inheritsFrom, s.profileLibraries)
	}
	plan, err := json.Marshal(fakePlan{Files: files, Needs: []string{
		"launcher_profiles.json",
		"versions/" + s.minecraft + "/" + s.minecraft + ".jar",
		"versions/" + s.minecraft + "/" + s.minecraft + ".json",
	}})
	if err != nil {
		t.Fatal(err)
	}
	var jar bytes.Buffer
	archive := zip.NewWriter(&jar)
	for name, content := range map[string]string{
		"install_profile.json": `{"data":` + s.data + `}`,
		"fake.json":            string(plan),
	} {
		w, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha512.Sum512(jar.Bytes())

	manifest := fmt.Sprintf(`{"versions":[{"id":%q,"url":%q,"sha1":%q}]}`, s.minecraft, versionURL, sum1(versionBody))
	server := &fakeServer{
		mu: sync.Mutex{}, requests: nil, down: false, broken: map[string]int{}, opening: nil,
		bodies: map[string][]byte{
			"https://piston-meta.mojang.com/mc/game/version_manifest_v2.json": []byte(manifest),
			versionURL:                   []byte(versionBody),
			indexURL:                     []byte(index),
			clientURL:                    []byte("client jar"),
			plainURL:                     []byte("plain"),
			oldURL:                       []byte("old shared"),
			macURL:                       []byte("mac"),
			assetURL("sound"):            []byte("sound"),
			assetURL("empty"):            []byte("empty"),
			s.installerURL():             jar.Bytes(),
			s.installerURL() + ".sha512": []byte(hex.EncodeToString(sum[:])),
		},
	}
	root := t.TempDir()
	return &world{
		t: t, spec: s, server: server, dir: filepath.Join(root, "game"), cache: filepath.Join(root, "cache"),
		runs: filepath.Join(root, "runs"),
	}
}

func (w *world) query(mode string) PrepareQuery {
	program, err := os.Executable()
	if err != nil {
		w.t.Fatal(err)
	}
	return PrepareQuery{
		Dir: w.dir, CacheDir: w.cache, Minecraft: w.spec.minecraft, Loader: "neoforge", LoaderVersion: w.spec.loader,
		Source: w.server,
		Java: func(_ context.Context, major int) (java.Java, error) {
			return java.Java{Path: program, Major: major, Version: "fake"}, nil
		},
		Env: []string{fakeModeEnv + "=" + mode, fakeRunsEnv + "=" + w.runs}, Log: nil,
		System: System{OS: "linux", Arch: "x86_64"}, Concurrency: 3, Progress: nil, Offline: false,
	}
}

func (w *world) installs() []string {
	w.t.Helper()
	data, err := os.ReadFile(w.runs)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		w.t.Fatal(err)
	}
	return strings.Fields(string(data))
}

func (w *world) path(rel string) string { return filepath.Join(w.dir, filepath.FromSlash(rel)) }

// partFiles lists the temporary files that are left.
func (w *world) partFiles() []string {
	var out []string
	_ = filepath.WalkDir(w.dir, func(p string, _ os.DirEntry, err error) error {
		if err == nil && strings.Contains(filepath.Base(p), ".part-") {
			out = append(out, p)
		}
		return nil
	})
	slices.Sort(out)
	return out
}
