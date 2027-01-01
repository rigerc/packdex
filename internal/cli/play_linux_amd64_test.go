package cli_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha1" //nolint:gosec // Mojang publishes SHA-1
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/game"
)

// gameHosts sends the hosts of the game's files to the fake service.
type gameHosts struct{ to *url.URL }

func (h gameHosts) RoundTrip(req *http.Request) (*http.Response, error) {
	switch req.URL.Host {
	case "piston-meta.mojang.com", "piston-data.mojang.com", "resources.download.minecraft.net", "maven.neoforged.net":
		req = req.Clone(req.Context())
		req.URL.Scheme, req.URL.Host, req.Host = h.to.Scheme, h.to.Host, ""
	case h.to.Host:
	default:
		return nil, errors.New("unexpected test HTTP host: " + req.URL.Host)
	}
	return http.DefaultTransport.RoundTrip(req)
}

func TestGameHostsRejectsUnexpectedHost(t *testing.T) {
	to, err := url.Parse("http://127.0.0.1:1234")
	if err != nil {
		t.Fatal(err)
	}
	_, err = (gameHosts{to: to}).RoundTrip(httptest.NewRequest(http.MethodGet, "https://unexpected.example/test", nil))
	if err == nil {
		t.Fatal("unexpected host was allowed through to the network")
	}
}

func gameServices(t *testing.T) *url.URL {
	t.Helper()
	sha := func(content string) string {
		sum := sha1.Sum([]byte(content)) //nolint:gosec // see the import
		return hex.EncodeToString(sum[:])
	}
	remote := func(at, content string) string {
		return fmt.Sprintf(`"url":%q,"sha1":%q,"size":%d`, at, sha(content), len(content))
	}
	index := `{"objects":{"a.ogg":{"hash":"` + sha("sound") + `","size":5}}}`
	version := `{"type":"release","mainClass":"net.minecraft.client.main.Main","javaVersion":{"majorVersion":21},` +
		`"downloads":{"client":{` + remote("https://piston-data.mojang.com/client.jar", "client") + `}},"libraries":[],` +
		`"assetIndex":{"id":"17",` + remote("https://piston-meta.mojang.com/v1/17.json", index) + `},` +
		`"arguments":{"jvm":[],"game":["--fakeGame","--username","${auth_player_name}"]}}`
	var jar bytes.Buffer
	z := zip.NewWriter(&jar)
	w, err := z.Create("install_profile.json")
	if err == nil {
		_, err = io.WriteString(w, `{"data":{}}`)
	}
	if err != nil || z.Close() != nil {
		t.Fatal(err)
	}
	sum := sha512.Sum512(jar.Bytes())
	installer := "/releases/net/neoforged/neoforge/21.1.200/neoforge-21.1.200-installer.jar"
	bodies := map[string]string{
		"/mc/game/version_manifest_v2.json": `{"versions":[{"id":"1.21.1","url":"https://piston-meta.mojang.com/v1/1.21.1.json","sha1":"` +
			sha(version) + `"}]}`,
		"/v1/1.21.1.json": version,
		"/v1/17.json":     index,
		"/client.jar":     "client",
		"/" + sha("sound")[:2] + "/" + sha("sound"): "sound",
		installer:             jar.String(),
		installer + ".sha512": hex.EncodeToString(sum[:]),
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := bodies[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	to, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return to
}

// playPack is a pack that play can start: fake services, a fake Java and a data
// folder of its own. FAKE_GAME says how the game behaves.
func playPack(t *testing.T, config, mode string) (editPack, string) {
	t.Helper()
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	fake, err := exec.LookPath("java") // testscript.Main put this test binary there
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(fake) // #nosec G304 -- the test binary
	if err != nil {
		t.Fatal(err)
	}
	java := filepath.Join(t.TempDir(), "bin", "java")
	writeFile(t, java, string(binary))
	if err := os.Chmod(java, 0o700); err != nil { // #nosec G302 -- a program
		t.Fatal(err)
	}
	p := newEditPack(t)
	p.env.Endpoints.Transport = gameHosts{gameServices(t)}
	p.env.Environ = append(os.Environ(), "FAKE_GAME="+mode, "GORACE=atexit_sleep_ms=0")
	writeFile(t, p.env.ConfigPath, "format = 1\ncache_dir = '"+cache+"'\njava_paths = ['"+java+"']\n"+config)
	t.Cleanup(func() {
		if err := game.StopRunning(filepath.Join(p.dir, "run", "client"), 100*time.Millisecond); err != nil {
			t.Error(err)
		}
	})
	return p, filepath.Join(data, "packdex", "game")
}

type playData struct {
	Data struct {
		Launcher string `json:"launcher"`
		Path     string `json:"path"`
		Started  bool   `json:"started"`
		Game     *struct {
			Player      string   `json:"player"`
			Log         string   `json:"log"`
			PID         int      `json:"pid"`
			ExitCode    *int     `json:"exit_code"`
			Stopped     *bool    `json:"stopped"`
			CrashReport string   `json:"crash_report"`
			Reasons     []string `json:"reasons"`
		} `json:"game"`
	} `json:"data"`
}

func playResult(t *testing.T, stdout string) (result, playData) {
	t.Helper()
	got := one(t, stdout)
	var data playData
	if err := json.Unmarshal([]byte(stdout), &data); err != nil {
		t.Fatal(err)
	}
	return got, data
}

func TestPlayOwnJSON(t *testing.T) {
	p, _ := playPack(t, "player_name = \"Steve\"\n", "")
	code, stdout, stderr := p.run("play", "--json", "--accept-eula")
	got, data := playResult(t, stdout)
	if code != 0 || !got.OK || data.Data.Launcher != "packdex" || !data.Data.Started || data.Data.Game == nil ||
		data.Data.Game.Player != "Steve" || data.Data.Game.ExitCode == nil || *data.Data.Game.ExitCode != 0 ||
		data.Data.Game.Stopped == nil || data.Data.Game.PID <= 1 {
		t.Fatalf("exit %d: %s\n%s", code, stdout, stderr)
	}

	p.env.Environ = append(p.env.Environ, "FAKE_GAME=crash")
	code, stdout, stderr = p.run("play", "--json", "--player", "Alex")
	got, data = playResult(t, stdout)
	if code != 8 || got.OK || got.Error.Code != "game_failed" || data.Data.Game == nil || data.Data.Game.Player != "Alex" ||
		*data.Data.Game.ExitCode != 3 || data.Data.Game.CrashReport == "" || len(data.Data.Game.Reasons) == 0 {
		t.Fatalf("exit %d: %s\n%s", code, stdout, stderr)
	}
	code, stdout, stderr = p.run("play")
	if code != 8 || stdout != "" || !strings.Contains(stderr, "crash report:") || !strings.Contains(stderr, "boom") {
		t.Fatalf("exit %d: %s\n%s", code, stdout, stderr)
	}
}

func TestPlayOwnText(t *testing.T) {
	p, _ := playPack(t, "accept_eula = true\nplayer_name = \"Steve\"\n", "")
	p.env.Interactive = true
	code, stdout, stderr := p.run("play", "--prepare")
	if code != 0 || !strings.Contains(stdout, "starts without a network") || !strings.Contains(stderr, "getting Minecraft 1.21.1 (") {
		t.Fatalf("exit %d: %s\n%s", code, stdout, stderr)
	}
	code, stdout, stderr = p.run("play")
	if code != 0 || !strings.Contains(stdout, "The game ended; its output is in ") ||
		!strings.Contains(stderr, "starting Minecraft 1.21.1 as Steve") || strings.Contains(stderr, "getting Minecraft") {
		t.Fatalf("exit %d: %s\n%s", code, stdout, stderr)
	}
	p.env.Environ = append(p.env.Environ, "FAKE_GAME=hang")
	code, stdout, stderr = p.run("play", "--detach")
	if code != 0 || !strings.Contains(stdout, "Started Minecraft as Steve (process ") {
		t.Fatalf("exit %d: %s\n%s", code, stdout, stderr)
	}
	code, _, stderr = p.run("play")
	if code != 4 || !strings.Contains(stderr, "already runs") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	code, _, stderr = p.run("install")
	if code != 4 || !strings.Contains(stderr, "the game runs in") {
		t.Fatalf("install: exit %d: %s", code, stderr)
	}
}

// The name is asked once and saved; the EULA is asked until it is accepted.
func TestPlayOwnPrompts(t *testing.T) {
	p, dir := playPack(t, "", "")
	p.env.Interactive, p.env.StdinTerminal = true, true
	p.env.Stdin = strings.NewReader("Steve\nn\n")
	code, _, stderr := p.run("play")
	if code != 7 || !strings.Contains(stderr, "Player name") || !strings.Contains(stderr, "Do you accept it? [y/N]") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(readFile(t, p.env.ConfigPath), "player_name = 'Steve'") {
		t.Error("the name was not saved")
	}
	// --yes does not answer for the user.
	p.env.Stdin = strings.NewReader("y\n")
	if code, _, stderr := p.run("play", "--yes"); code != 7 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	p.env.Stdin = strings.NewReader("y\n")
	code, stdout, stderr := p.run("play")
	if code != 0 || strings.Contains(stderr, "Player name") {
		t.Fatalf("exit %d: %s\n%s", code, stdout, stderr)
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "eula.txt")), "eula=true") {
		t.Error("the yes was not remembered")
	}
	p.env.Stdin = tripwire{t: t}
	if code, _, stderr := p.run("play"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
}

// Both answers come through one reader, so the second is not lost.
func TestPlayOwnPromptsInOneRun(t *testing.T) {
	p, _ := playPack(t, "", "")
	p.env.Interactive, p.env.StdinTerminal = true, true
	p.env.Stdin = strings.NewReader("Steve\ny\n")
	if code, _, stderr := p.run("play"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
}

func TestPlayOwnUsage(t *testing.T) {
	p, dir := playPack(t, "", "")
	for _, c := range []struct {
		code int
		args []string
		want string
	}{
		{2, []string{"play"}, "packdex config set player_name"},
		{2, []string{"play", "--player", ""}, "--player is empty"},
		{2, []string{"play", "--prepare", "--detach"}, "does not start the game"},
		{2, []string{"play", "--launcher", "prism"}, "packdex launcher link"},
		{7, []string{"play", "--player", "Steve"}, "--accept-eula"},
		{7, []string{"play", "--prepare"}, "--accept-eula"},
	} {
		code, _, stderr := p.run(c.args...)
		if code != c.code || !strings.Contains(stderr, c.want) {
			t.Errorf("%q: exit %d, want %d with %q: %s", c.args, code, c.code, c.want, stderr)
		}
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("something was downloaded", err)
	}
	// With --frozen a stale lock is refused before anything is downloaded.
	writeFile(t, filepath.Join(p.dir, "packdex.toml"),
		readFile(t, filepath.Join(p.dir, "packdex.toml"))+"\n[mods]\nexample = {}\n")
	writeFile(t, filepath.Join(p.dir, "packdex.lock"),
		`{"entries":{},"loader":{"name":"neoforge","version":"21.1.200"},"lock_version":3,"minecraft":"1.21.1"}`)
	if code, _, stderr := p.run("play", "--player", "Steve", "--accept-eula", "--frozen"); code != 3 ||
		!strings.Contains(stderr, "lock") {
		t.Errorf("frozen: exit %d: %s", code, stderr)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("the frozen play downloaded something", err)
	}
	// A bad answer to the name is refused and not saved.
	p.env.Interactive, p.env.StdinTerminal = true, true
	p.env.Stdin = strings.NewReader("no way\n")
	if code, _, stderr := p.run("play"); code != 2 || strings.Contains(readFile(t, p.env.ConfigPath), "player_name") {
		t.Errorf("exit %d: %s", code, stderr)
	}
}

// A pack that packdex cannot start itself still asks which instance to link.
func TestPlayFabricAsksForInstance(t *testing.T) {
	p, _ := playPack(t, "", "")
	writeFile(t, filepath.Join(p.dir, "packdex.toml"),
		"format = 1\nname = \"T\"\nversion = \"1\"\nminecraft = \"1.21.1\"\n[loader]\nname = \"fabric\"\nversion = \"0.16.9\"\n")
	prism := t.TempDir()
	writeFile(t, filepath.Join(prism, "instances", "mine", "instance.cfg"), "name=mine\n")
	writeFile(t, filepath.Join(prism, "instances", "mine", "mmc-pack.json"),
		`{"formatVersion":1,"components":[{"uid":"net.minecraft","version":"1.21.1"},{"uid":"net.fabricmc.fabric-loader","version":"0.16.9"}]}`)
	writeFile(t, p.env.ConfigPath, "format = 1\n[launchers.prism]\ndir = '"+prism+"'\ncommand = ['true']\n")
	code, _, stderr := p.run("play")
	if code != 2 || !strings.Contains(stderr, "cannot start Fabric yet") || !strings.Contains(stderr, "launcher link") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	// The flags of packdex's own launcher ask for it, so nothing is linked.
	p.env.Interactive, p.env.StdinTerminal = true, true
	p.env.Stdin = tripwire{t: t}
	if code, _, stderr := p.run("play", "--prepare"); code != 2 || !strings.Contains(stderr, "cannot start Fabric yet") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	p.env.Stdin = strings.NewReader("1\n2\n")
	code, stdout, stderr := p.run("play")
	if code != 0 || !strings.Contains(stderr, "no linked instance") || !strings.Contains(stdout, "Started prism instance mine") {
		t.Fatalf("exit %d: %s\n%s", code, stdout, stderr)
	}
}
