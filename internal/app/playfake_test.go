package app

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1" //nolint:gosec // Mojang publishes SHA-1
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/game"
	"github.com/rigerc/packdex/internal/java"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/userconfig"
)

// fakeClientInstaller stands for NeoForge's installer with --install-client.
func fakeClientInstaller(dir string) int {
	profile := filepath.Join(dir, "versions", "neoforge-21.1.200")
	if os.MkdirAll(profile, 0o750) != nil || // #nosec G703 -- a test program
		os.WriteFile(filepath.Join(profile, "neoforge-21.1.200.json"), []byte( // #nosec G703 -- as above
			`{"inheritsFrom":"1.21.1","mainClass":"cpw.mods.Launch","libraries":[],"arguments":{"jvm":[],"game":["--fml"]}}`), 0o600) != nil {
		return 1
	}
	return 0
}

// fakeGame stands for Java with the game. It notes its arguments in game.seen
// and does what FAKE_GAME says.
func fakeGame(args []string) int {
	if err := os.WriteFile("game.seen", []byte(strings.Join(args, "\n")+"\n"), 0o600); err != nil { // #nosec G703 -- the game folder of a test
		return 9
	}
	fmt.Println("up")
	report := func() {
		_ = os.MkdirAll("crash-reports", 0o750)
		_ = os.WriteFile(filepath.Join("crash-reports", "crash-client.txt"),
			[]byte("Description: Ticking\n\njava.lang.Error: \x1bboom\n"), 0o600)
	}
	switch os.Getenv("FAKE_GAME") {
	case "crash":
		report()
		return 3
	case "report":
		report()
	case "exit":
		return 4
	case "hang":
		time.Sleep(time.Minute) // a test that forgets it must not leave it for ever
	}
	return 0
}

// playServices answers for Mojang, NeoForge and one mod without a network, and
// counts the requests. With down, every request fails.
type playServices struct {
	mu     sync.Mutex
	bodies map[string][]byte
	asked  []string
	down   bool
}

func (s *playServices) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, r.URL.String())
	if s.down {
		return nil, errors.New("there is no network")
	}
	status := http.StatusOK
	body, ok := s.bodies[r.URL.String()]
	if !ok {
		status = http.StatusNotFound
	}
	return &http.Response{
		StatusCode: status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)), Request: r,
	}, nil
}

func (s *playServices) requests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.asked)
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for name, content := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

const (
	modURL           = "https://example.org/extra.jar"
	adoptiumAPIURL   = "https://api.adoptium.net/v3/assets/latest/21/hotspot?architecture=x64&image_type=jre&os=linux&vendor=eclipse"
	adoptiumArchive  = "https://github.com/adoptium/temurin21-binaries/releases/download/jdk-21.0.13.1%2B2/OpenJDK21U-jre_x64_linux_hotspot_21.0.13.1_2.tar.gz"
	adoptiumFileName = "OpenJDK21U-jre_x64_linux_hotspot_21.0.13.1_2.tar.gz"
)

// adoptium adds Eclipse Adoptium's answer for Java 21 on Linux x86-64 and a
// small archive that holds this test binary as bin/java. The binary acts as a
// Java that reports 21.0.2 when probed.
func (s *playServices) adoptium(t *testing.T) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(self) // #nosec G304 -- this test binary
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{
		Name: "jdk-21.0.13.1+2-jre/bin/java", Mode: 0o755, Size: int64(len(binary)), Typeflag: tar.TypeReg,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(binary); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	archive := out.Bytes()
	sum := sha256.Sum256(archive)
	body := fmt.Sprintf(`[{"binary":{"os":"linux","architecture":"x64","image_type":"jre",`+
		`"package":{"checksum":%q,"link":%q,"name":%q,"size":%d}},`+
		`"release_name":"jdk-21.0.13.1+2","version":{"major":21,"openjdk_version":"21.0.13.1+2-LTS"},"vendor":"eclipse"}]`,
		hex.EncodeToString(sum[:]), adoptiumArchive, adoptiumFileName, len(archive))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bodies[adoptiumAPIURL] = []byte(body)
	s.bodies[adoptiumArchive] = archive
}

// modJar is a NeoForge mod that needs needs, when that is not "".
func modJar(t *testing.T, needs string) []byte {
	t.Helper()
	toml := "modLoader=\"javafml\"\nloaderVersion=\"[1,)\"\nlicense=\"MIT\"\n[[mods]]\nmodId=\"extra\"\nversion=\"1\"\n"
	if needs != "" {
		toml += "[[dependencies.extra]]\nmodId=\"" + needs + "\"\ntype=\"required\"\nversionRange=\"[1,)\"\nside=\"BOTH\"\n"
	}
	return zipOf(t, map[string]string{"META-INF/neoforge.mods.toml": toml})
}

func newPlayServices(t *testing.T, mod []byte) *playServices {
	t.Helper()
	remote := func(url, content string) string {
		sum := sha1.Sum([]byte(content)) //nolint:gosec // see the import
		return fmt.Sprintf(`"url":%q,"sha1":%q,"size":%d`, url, hex.EncodeToString(sum[:]), len(content))
	}
	const (
		versionURL = "https://piston-meta.mojang.com/v1/1.21.1.json"
		indexURL   = "https://piston-meta.mojang.com/v1/17.json"
		clientURL  = "https://piston-data.mojang.com/client.jar"
		installer  = "https://maven.neoforged.net/releases/net/neoforged/neoforge/21.1.200/neoforge-21.1.200-installer.jar"
	)
	assetSum := sha1.Sum([]byte("sound")) //nolint:gosec // see the import
	asset := hex.EncodeToString(assetSum[:])
	index := `{"objects":{"a.ogg":{"hash":"` + asset + `","size":5}}}`
	quickPlay := func(feature, flag, value string) string {
		return `{"rules":[{"action":"allow","features":{"` + feature + `":true}}],"value":["` + flag + `","${` + value + `}"]}`
	}
	version := `{"type":"release","mainClass":"net.minecraft.client.main.Main","javaVersion":{"majorVersion":21},` +
		`"downloads":{"client":{` + remote(clientURL, "client") + `}},"libraries":[],` +
		`"assetIndex":{"id":"17",` + remote(indexURL, index) + `},"arguments":{"jvm":["-Dmojang"],"game":[` +
		`"--fakeGame","--username","${auth_player_name}",` +
		quickPlay("is_quick_play_singleplayer", "--world", "quickPlaySingleplayer") + `,` +
		quickPlay("is_quick_play_multiplayer", "--server", "quickPlayMultiplayer") + `]}}`
	jar := zipOf(t, map[string]string{"install_profile.json": `{"data":{}}`})
	installerSum := sha512.Sum512(jar)
	versionSum := sha1.Sum([]byte(version)) //nolint:gosec // see the import
	return &playServices{mu: sync.Mutex{}, asked: nil, down: false, bodies: map[string][]byte{
		"https://piston-meta.mojang.com/mc/game/version_manifest_v2.json": []byte(
			`{"versions":[{"id":"1.21.1","url":"` + versionURL + `","sha1":"` + hex.EncodeToString(versionSum[:]) + `"}]}`),
		versionURL: []byte(version),
		indexURL:   []byte(index),
		clientURL:  []byte("client"),
		"https://resources.download.minecraft.net/" + asset[:2] + "/" + asset: []byte("sound"),
		installer:             jar,
		installer + ".sha512": []byte(hex.EncodeToString(installerSum[:])),
		modURL:                mod,
	}}
}

const playManifest = "format = 3\nname = \"T\"\nversion = \"1\"\nminecraft = \"1.21.1\"\n[loader]\nname = \"neoforge\"\nversion = \"21.1.200\"\n"

// playSetup is a pack, a shared game folder and a fake Java, all of their own.
type playSetup struct {
	t        *testing.T
	pack     string
	gameDir  string
	cache    string
	config   userconfig.Config
	services *playServices
	messages []string
	// findJava replaces the search for Java on this computer when it is set.
	findJava func(context.Context, java.Query) (java.Java, []model.Warning, error)
}

// newPlaySetup makes a pack with one mod that needs the mod needs, or none.
func newPlaySetup(t *testing.T, manifest, needs string) *playSetup {
	t.Helper()
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LocalAppData", cache)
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
	javaPath := filepath.Join(t.TempDir(), "bin", name)
	pack := t.TempDir()
	mod := modJar(t, needs)
	sum := sha512.Sum512(mod)
	manifest += "[mods]\nextra = { source = \"url\", url = \"" + modURL + "\", sha512 = \"" + hex.EncodeToString(sum[:]) + "\" }\n"
	writeTest(t, javaPath, binary, 0o700)
	writeTest(t, filepath.Join(pack, "packdex.toml"), []byte(manifest), 0o600)
	writeTest(t, filepath.Join(pack, "files", "client", "hello.txt"), []byte("hello"), 0o600)
	return &playSetup{
		t: t, pack: pack, gameDir: filepath.Join(t.TempDir(), "game"), cache: t.TempDir(),
		config: userconfig.Config{
			Format: 1, Catalog: "direct", CacheDir: "", Concurrency: 2,
			Credentials: userconfig.Credentials{CurseForgeAPIKey: "", ModrinthToken: "", ModDexToken: "", GitHubToken: ""},
			Keyring:     nil, InFile: userconfig.Credentials{CurseForgeAPIKey: "", ModrinthToken: "", ModDexToken: "", GitHubToken: ""},
			JavaPaths: []string{javaPath}, AcceptEULA: false, PlayerName: "Steve", Launchers: nil,
		},
		services: newPlayServices(t, mod), messages: nil,
	}
}

func writeTest(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil { // #nosec G703 -- a test file
		t.Fatal(err)
	}
}

// deps are new for each command, as in the program.
func (s *playSetup) deps() *Deps {
	s.t.Helper()
	cfg := s.config
	cfg.CacheDir = s.cache
	d, err := NewDeps("test", cfg, "", Endpoints{ModDex: "", Modrinth: "", CurseForge: "", GitHub: "", Transport: s.services})
	if err != nil {
		s.t.Fatal(err)
	}
	d.GameDir, d.gameOS, d.gameArch = s.gameDir, "linux", "amd64"
	if s.findJava != nil {
		d.findJava = s.findJava
	}
	return d
}

// request accepts the EULA; mode is what the game does.
func (s *playSetup) request(mode string) PlayRequest {
	s.messages = nil
	return PlayRequest{
		WorkDir: s.pack, Launcher: "", World: "", Server: "", Frozen: false, Player: "", AcceptEULA: true,
		Prepare: false, Detach: false, Confirm: nil, IgnoreMissingMods: false,
		Streams: LauncherStreams{Stdin: nil, Stdout: io.Discard, Stderr: io.Discard},
		Environ: append(os.Environ(), "FAKE_GAME="+mode, "GORACE=atexit_sleep_ms=0"),
		Progress: func(e Event) {
			if e.Message != "" {
				s.messages = append(s.messages, e.Message)
			}
		},
	}
}

func (s *playSetup) said(part string) bool {
	return strings.Contains(strings.Join(s.messages, "\n"), part)
}

func (s *playSetup) folder() string { return filepath.Join(s.pack, "run", "client") }

func (s *playSetup) seen() []string {
	s.t.Helper()
	data, err := os.ReadFile(filepath.Join(s.folder(), "game.seen"))
	if err != nil {
		s.t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// play runs one play and ends a game that it left running when the test ends.
func (s *playSetup) play(q PlayRequest) (PlayResult, error) {
	s.t.Helper()
	s.t.Cleanup(func() {
		if err := game.StopRunning(s.folder(), 100*time.Millisecond); err != nil {
			s.t.Error(err)
		}
	})
	res, _, err := s.deps().Play(context.Background(), q)
	return res, err
}
