package prism

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/testenv"
)

func TestMain(m *testing.M) {
	testenv.FastChildren()
	base := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if strings.HasPrefix(base, "fake-prism") {
		os.Exit(fakePrismMain(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakePrismMain(args []string) int {
	if raw := os.Getenv("FAKE_EXIT"); raw != "" {
		var code int
		if _, err := fmt.Sscan(raw, &code); err != nil {
			return 2
		}
		return code
	}
	for _, arg := range args {
		fmt.Println("arg:" + arg)
	}
	if v := os.Getenv("GITHUB_TOKEN"); v != "" {
		fmt.Println("leak:" + v)
	}
	return 0
}

func fakePrismProgram(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(self) // #nosec G304 -- this test binary
	if err != nil {
		t.Fatal(err)
	}
	name := "fake-prism"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, binary, 0o700); err != nil { // #nosec G306 G703 -- a test program
		t.Fatal(err)
	}
	return path
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// readJSON reads any mmc-pack.json in the tests; its extra fields are dynamic,
// so encoding/json needs the map.
func readJSON(t *testing.T, path string) packDocument {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- a test file
	if err != nil {
		t.Fatal(err)
	}
	var doc packDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// componentVersion reads one component's version out of a decoded
// mmc-pack.json.
func componentVersion(doc packDocument, uid string) string {
	components, _ := doc["components"].([]any)
	for _, raw := range components {
		comp, _ := raw.(map[string]any)
		if comp["uid"] == uid {
			version, _ := comp["version"].(string)
			return version
		}
	}
	return ""
}

func instanceDir(t *testing.T, data, name, pack string, gameFolder string) string {
	t.Helper()
	dir := filepath.Join(data, "instances", name)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if pack != "" {
		write(t, filepath.Join(dir, "mmc-pack.json"), pack)
	}
	if gameFolder != "" {
		if err := os.MkdirAll(filepath.Join(dir, gameFolder), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func newTestPrism(data string, procs launcher.ProcessLister) *Prism {
	if procs == nil {
		procs = func() ([]launcher.Process, error) { return nil, nil }
	}
	return newPrism(launcher.Runtime{Options: launcher.Options{Dir: data}, Stdout: nil, Stderr: nil}, procs)
}

func TestNameAndInstances(t *testing.T) {
	data := t.TempDir()
	p := newTestPrism(data, nil)
	if p.Name() != model.LauncherPrism {
		t.Fatalf("Name = %s", p.Name())
	}
	write(t, filepath.Join(data, "prismlauncher.cfg"), "; comment\n[Other]\nInstanceDir=nope\n[General]\nInstanceDir = \"custom\"\n")
	custom := filepath.Join(data, "custom")
	write(t, filepath.Join(custom, "zeta", "mmc-pack.json"), `{"components":[{"uid":"net.minecraft","version":"1.21.1"},{"uid":"net.neoforged","version":"21.1.200"}]}`)
	if err := os.MkdirAll(filepath.Join(custom, "zeta", "minecraft"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(custom, "zeta", ".minecraft"), 0o750); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(custom, "alpha", "mmc-pack.json"), `{"components":[]}`)
	if err := os.MkdirAll(filepath.Join(custom, "alpha", ".minecraft"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(custom, "beta"), 0o750); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(custom, "file.txt"), "not an instance")
	instances, err := p.Instances(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(instances) != 3 {
		t.Fatalf("instances = %+v", instances)
	}
	wantNames := []string{"alpha", "beta", "zeta"}
	for i, name := range wantNames {
		if instances[i].Name != name {
			t.Fatalf("names = %+v", instances)
		}
	}
	byName := map[string]launcher.Instance{}
	for _, inst := range instances {
		byName[inst.Name] = inst
	}
	if byName["zeta"].Minecraft != "1.21.1" || byName["zeta"].Loader != "neoforge" || byName["zeta"].LoaderVersion != "21.1.200" ||
		byName["zeta"].Path != filepath.Join(custom, "zeta", "minecraft") {
		t.Errorf("zeta = %+v", byName["zeta"])
	}
	if byName["alpha"].Path != filepath.Join(custom, "alpha", ".minecraft") || byName["alpha"].Minecraft != "" {
		t.Errorf("alpha = %+v", byName["alpha"])
	}
	if byName["beta"].Path != filepath.Join(custom, "beta", "minecraft") {
		t.Errorf("beta = %+v", byName["beta"])
	}

	// No config uses instances/; a missing instances folder is empty.
	plain := t.TempDir()
	p = newTestPrism(plain, nil)
	if got, err := p.Instances(context.Background()); err != nil || len(got) != 0 {
		t.Fatalf("missing instances dir: %+v %v", got, err)
	}
	write(t, filepath.Join(plain, "instances", "one", "mmc-pack.json"), `{"components":[{"uid":"net.minecraft","version":"1.20.1"}]}`)
	if err := os.MkdirAll(filepath.Join(plain, "instances", "one", "minecraft"), 0o750); err != nil {
		t.Fatal(err)
	}
	if got, err := p.Instances(context.Background()); err != nil || len(got) != 1 || got[0].Path != filepath.Join(plain, "instances", "one", "minecraft") {
		t.Fatalf("default instances dir: %+v %v", got, err)
	}

	// Invalid instance metadata is reported.
	write(t, filepath.Join(plain, "instances", "bad", "mmc-pack.json"), `{`)
	if _, err := p.Instances(context.Background()); model.CodeOf(err) != model.CodeStateInvalid {
		t.Fatalf("bad pack: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Instances(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
}

func TestInstancesDataDirErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent")
	if _, err := newTestPrism(missing, nil).Instances(context.Background()); model.CodeOf(err) != model.CodeNotFound {
		t.Fatalf("missing data dir: %v", err)
	}
	file := filepath.Join(t.TempDir(), "file")
	write(t, file, "x")
	if _, err := newTestPrism(file, nil).Instances(context.Background()); model.CodeOf(err) != model.CodeNotFound {
		t.Fatalf("data dir is a file: %v", err)
	}
	relative := newPrism(launcher.Runtime{Options: launcher.Options{Dir: "relative"}}, nil)
	if _, err := relative.Instances(context.Background()); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("relative data dir: %v", err)
	}
}

func TestReadInstanceDir(t *testing.T) {
	tests := map[string]struct {
		content string
		want    string
	}{
		"quoted relative":  {"[General]\nInstanceDir=\"custom dir\"\n", "custom dir"},
		"single quoted":    {"[General]\nInstanceDir='custom'\n", "custom"},
		"absolute":         {"[General]\nInstanceDir=/abs/path\n", "/abs/path"},
		"case insensitive": {"[General]\ninstancedir=foo\n", "foo"},
		"empty value":      {"[General]\nInstanceDir=\n", ""},
		"empty quotes":     {"[General]\nInstanceDir=\"\"\n", ""},
		"other section":    {"[Other]\nInstanceDir=foo\n", ""},
		"no equals":        {"[General]\nInstanceDir\n", ""},
		"broken header":    {"[General\nInstanceDir=foo\n", ""},
		"crlf":             {"[General]\r\nInstanceDir=foo\r\n", "foo"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, filepath.Join(dir, "prismlauncher.cfg"), tt.content)
			got, err := readInstanceDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			want := tt.want
			if want != "" && !filepath.IsAbs(want) {
				want = filepath.Join(dir, want)
			}
			if got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
	if got, err := readInstanceDir(t.TempDir()); err != nil || got != "" {
		t.Errorf("no config: %q %v", got, err)
	}
}

func TestCreate(t *testing.T) {
	data := t.TempDir()
	p := newTestPrism(data, nil)
	spec := launcher.Spec{Name: "pack-one", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.200"}
	inst, err := p.Create(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	wantDir := filepath.Join(data, "instances", "pack-one")
	if inst.Name != spec.Name || inst.Path != filepath.Join(wantDir, "minecraft") || inst.Minecraft != spec.Minecraft || inst.LoaderVersion != spec.LoaderVersion {
		t.Fatalf("instance = %+v", inst)
	}
	if info, err := os.Stat(inst.Path); err != nil || !info.IsDir() {
		t.Fatalf("game dir: %v %v", info, err)
	}
	doc := readJSON(t, filepath.Join(wantDir, "mmc-pack.json"))
	if doc["formatVersion"] != float64(1) || componentVersion(doc, "net.minecraft") != spec.Minecraft ||
		componentVersion(doc, "net.neoforged") != spec.LoaderVersion {
		t.Fatalf("mmc-pack = %+v", doc)
	}
	cfg, err := os.ReadFile(filepath.Join(wantDir, "instance.cfg")) // #nosec G304 -- a test file
	if err != nil || !strings.Contains(string(cfg), "name=pack-one") {
		t.Fatalf("instance.cfg = %q, %v", cfg, err)
	}

	// Creating again never overwrites the existing instance.
	marker := `{"components":[{"uid":"net.minecraft","version":"old"}]}`
	write(t, filepath.Join(wantDir, "mmc-pack.json"), marker)
	if _, err := p.Create(context.Background(), spec); model.CodeOf(err) != model.CodeConflict {
		t.Fatalf("second create: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(wantDir, "mmc-pack.json")); err != nil || string(got) != marker { // #nosec G304 -- a test file
		t.Fatalf("existing instance was overwritten: %q %v", got, err)
	}
	write(t, filepath.Join(data, "instances", "a-file"), "x")
	if _, err := p.Create(context.Background(), launcher.Spec{Name: "a-file", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeConflict {
		t.Fatalf("existing file: %v", err)
	}

	for name, q := range map[string]launcher.Spec{
		"invalid name":   {Name: "a/b", Minecraft: "1.21.1", LoaderVersion: "1"},
		"other loader":   {Name: "x", Minecraft: "1.21.1", Loader: "rift", LoaderVersion: "1"},
		"missing mc":     {Name: "x", Minecraft: "", LoaderVersion: "1"},
		"missing loader": {Name: "x", Minecraft: "1.21.1", LoaderVersion: ""},
	} {
		if _, err := p.Create(context.Background(), q); model.CodeOf(err) != model.CodeUsage {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := newTestPrism(filepath.Join(t.TempDir(), "none"), nil).Create(context.Background(), spec); model.CodeOf(err) != model.CodeNotFound {
		t.Errorf("missing data dir: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Create(ctx, launcher.Spec{Name: "cancel", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}

	// A relative InstanceDir in the config is honoured.
	custom := t.TempDir()
	write(t, filepath.Join(custom, "prismlauncher.cfg"), "[General]\nInstanceDir=\"other\"\n")
	inst, err = newTestPrism(custom, nil).Create(context.Background(), spec)
	if err != nil || inst.Path != filepath.Join(custom, "other", "pack-one", "minecraft") {
		t.Fatalf("custom instance dir: %+v %v", inst, err)
	}
}

func TestSetVersions(t *testing.T) {
	data := t.TempDir()
	instDir := instanceDir(t, data, "inst", `{
  "formatVersion": 1,
  "custom": {"keep": true},
  "components": [
    {"uid": "net.minecraft", "version": "1.20.1", "important": true},
    {"uid": "net.neoforged", "version": "21.1.1", "important": true},
    {"uid": "net.fabricmc.fabric-loader", "version": "0.15"},
    {"uid": "net.fabricmc.intermediary", "version": "1.20.1", "dependencyOnly": true},
    {"uid": "org.lwjgl3", "version": "3.3.1", "custom": "x"}
  ]
}`, "minecraft")
	p := newTestPrism(data, nil)
	inst := launcher.Instance{Name: "inst", Path: filepath.Join(instDir, "minecraft"), Minecraft: "1.20.1", LoaderVersion: "21.1.1"}
	if err := p.SetVersions(context.Background(), inst, launcher.Spec{Name: "inst", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.200"}); err != nil {
		t.Fatal(err)
	}
	doc := readJSON(t, filepath.Join(instDir, "mmc-pack.json"))
	if componentVersion(doc, "net.minecraft") != "1.21.1" || componentVersion(doc, "net.neoforged") != "21.1.200" {
		t.Fatalf("versions = %+v", doc)
	}
	custom, _ := doc["custom"].(map[string]any)
	if custom["keep"] != true || doc["formatVersion"] != float64(1) {
		t.Fatalf("other fields lost: %+v", doc)
	}
	components, _ := doc["components"].([]any)
	// Prism refuses a second loader, and adds the mappings itself.
	if len(components) != 3 || componentVersion(doc, "net.fabricmc.fabric-loader") != "" {
		t.Fatalf("components = %+v", components)
	}
	// The kept component's own settings must survive the update.
	third, ok := components[2].(map[string]any)
	if !ok || third["custom"] != "x" {
		t.Fatalf("components lost: %+v", components)
	}
	entries, err := os.ReadDir(instDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".mmc-pack-") {
			t.Errorf("temporary file left behind: %s", entry.Name())
		}
	}

	// Missing components are added, and formatVersion defaults to 1.
	minimal := instanceDir(t, data, "minimal", `{"components":[]}`, "minecraft")
	if err := p.SetVersions(context.Background(), launcher.Instance{Name: "minimal", Path: filepath.Join(minimal, "minecraft")},
		launcher.Spec{Name: "minimal", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.200"}); err != nil {
		t.Fatal(err)
	}
	doc = readJSON(t, filepath.Join(minimal, "mmc-pack.json"))
	if doc["formatVersion"] != float64(1) || componentVersion(doc, "net.minecraft") != "1.21.1" ||
		componentVersion(doc, "net.neoforged") != "21.1.200" {
		t.Fatalf("minimal = %+v", doc)
	}

	// It refuses while the instance's Java or Prism is running.
	running := instanceDir(t, data, "running", `{"components":[]}`, "minecraft")
	game := filepath.Join(running, "minecraft")
	base := newTestPrism(data, nil)
	for name, procs := range map[string][]launcher.Process{
		"java":  {{Name: "java", Args: []string{"java", "--gameDir", game}}},
		"prism": {{Name: "prismlauncher", Args: []string{"prismlauncher"}}},
	} {
		p := newTestPrism(data, func() ([]launcher.Process, error) { return procs, nil })
		err := p.SetVersions(context.Background(), launcher.Instance{Name: "running", Path: game},
			launcher.Spec{Name: "running", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.200"})
		if model.CodeOf(err) != model.CodeConflict {
			t.Errorf("%s running: %v", name, err)
		}
		if name == "prism" && !strings.Contains(err.Error(), "Prism Launcher") {
			t.Errorf("prism running message: %v", err)
		}
	}
	doc = readJSON(t, filepath.Join(running, "mmc-pack.json"))
	components, _ = doc["components"].([]any)
	if len(components) != 0 {
		t.Error("refused update changed the file")
	}
	// If processes cannot be listed, the update still happens.
	p = newTestPrism(data, func() ([]launcher.Process, error) { return nil, errors.New("no /proc") })
	if err := p.SetVersions(context.Background(), launcher.Instance{Name: "running", Path: game},
		launcher.Spec{Name: "running", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.200"}); err != nil {
		t.Fatal(err)
	}

	// Failure paths.
	write(t, filepath.Join(data, "instances", "broken", "mmc-pack.json"), `{`)
	write(t, filepath.Join(data, "instances", "null", "mmc-pack.json"), `null`)
	write(t, filepath.Join(data, "instances", "array", "mmc-pack.json"), `[]`)
	for _, name := range []string{"broken", "null", "array"} {
		err := base.SetVersions(context.Background(), launcher.Instance{Name: name, Path: filepath.Join(data, "instances", name, "minecraft")},
			launcher.Spec{Name: name, Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.200"})
		if model.CodeOf(err) != model.CodeStateInvalid {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := base.SetVersions(context.Background(), launcher.Instance{Name: "missing", Path: filepath.Join(data, "instances", "missing", "minecraft")},
		launcher.Spec{Name: "missing", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.200"}); model.CodeOf(err) != model.CodeNotFound {
		t.Errorf("missing instance: %v", err)
	}
	noPack := filepath.Join(data, "instances", "nopack")
	if err := os.MkdirAll(noPack, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := base.SetVersions(context.Background(), launcher.Instance{Name: "nopack", Path: filepath.Join(noPack, "minecraft")},
		launcher.Spec{Name: "nopack", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.200"}); model.CodeOf(err) != model.CodeNotFound {
		t.Errorf("missing mmc-pack: %v", err)
	}
	notRegular := instanceDir(t, data, "dirpack", "", "")
	if err := os.MkdirAll(filepath.Join(notRegular, "mmc-pack.json"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := base.SetVersions(context.Background(), launcher.Instance{Name: "dirpack", Path: filepath.Join(notRegular, "minecraft")},
		launcher.Spec{Name: "dirpack", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.200"}); model.CodeOf(err) != model.CodeUnsafePath {
		t.Errorf("mmc-pack is a directory: %v", err)
	}
	if err := base.SetVersions(context.Background(), launcher.Instance{Name: "a/b"}, launcher.Spec{Name: "a/b", Minecraft: "1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeUsage {
		t.Errorf("bad name: %v", err)
	}
	if err := base.SetVersions(context.Background(), launcher.Instance{Name: "inst"}, launcher.Spec{Name: "inst"}); model.CodeOf(err) != model.CodeUsage {
		t.Errorf("missing versions: %v", err)
	}
	if err := newTestPrism(filepath.Join(t.TempDir(), "none"), nil).SetVersions(context.Background(), launcher.Instance{Name: "inst"},
		launcher.Spec{Name: "inst", Minecraft: "1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeNotFound {
		t.Errorf("missing data dir: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := base.SetVersions(ctx, launcher.Instance{Name: "inst"}, launcher.Spec{Name: "inst", Minecraft: "1", Loader: "neoforge", LoaderVersion: "1"}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
}

func TestRunning(t *testing.T) {
	data := t.TempDir()
	game := filepath.Join(data, "instances", "inst", "minecraft")
	if err := os.MkdirAll(game, 0o750); err != nil {
		t.Fatal(err)
	}
	inst := launcher.Instance{Name: "inst", Path: game}
	tests := map[string]struct {
		procs []launcher.Process
		err   error
		want  launcher.RunState
	}{
		"java game dir": {procs: []launcher.Process{{Name: "java", Args: []string{"java", "--gameDir", game}}}, want: launcher.RunningYes},
		"java equals":   {procs: []launcher.Process{{Name: "javaw", Args: []string{"javaw", "--gameDir=" + game}}}, want: launcher.RunningYes},
		"java user dir": {procs: []launcher.Process{{Name: "java", Args: []string{"java", "-Duser.dir=" + game}}}, want: launcher.RunningYes},
		"java cwd":      {procs: []launcher.Process{{Name: "java", Args: []string{"java"}, Cwd: game}}, want: launcher.RunningYes},
		"other process": {procs: []launcher.Process{{Name: "bash", Args: []string{"bash", "--gameDir", game}}}, want: launcher.RunningUnknown},
		"no process":    {procs: nil, want: launcher.RunningUnknown},
		"list error":    {err: errors.New("unsupported"), want: launcher.RunningUnknown},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			p := newTestPrism(data, func() ([]launcher.Process, error) { return tt.procs, tt.err })
			got, err := p.Running(context.Background(), inst)
			if err != nil || got != tt.want {
				t.Fatalf("got %v, %v; want %v", got, err, tt.want)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := newTestPrism(data, nil).Running(ctx, inst); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
}

func TestStart(t *testing.T) {
	fake := fakePrismProgram(t)
	var out bytes.Buffer
	rt := launcher.Runtime{
		Options: launcher.Options{Command: []string{fake, "run", "--prefix"}},
		Environ: []string{testenv.GORACE(), "GITHUB_TOKEN=secret", "KEEP=1"},
		Stdout:  &out, Stderr: &out,
	}
	p := newPrism(rt, nil)
	inst := launcher.Instance{Name: "pack one"}
	if err := p.Start(context.Background(), inst, launcher.Join{World: "my world", Server: ""}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"arg:run\n", "arg:--prefix\n", "arg:--launch\n", "arg:pack one\n", "arg:--world\n", "arg:my world\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q: %s", want, got)
		}
	}
	for _, forbidden := range []string{"--offline", "--username", "leak:secret"} {
		if strings.Contains(got, forbidden) || strings.Contains(got, "secret") {
			t.Errorf("output has %q: %s", forbidden, got)
		}
	}
	out.Reset()
	if err := p.Start(context.Background(), inst, launcher.Join{World: "", Server: "example.org:25565"}); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "arg:--server\n") || !strings.Contains(got, "arg:example.org:25565\n") {
		t.Errorf("server output = %s", got)
	}

	if err := p.Start(context.Background(), inst, launcher.Join{World: "w", Server: "s"}); model.CodeOf(err) != model.CodeUsage {
		t.Errorf("both join options: %v", err)
	}
	if err := p.Start(context.Background(), launcher.Instance{Name: "a/b"}, launcher.Join{}); model.CodeOf(err) != model.CodeUsage {
		t.Errorf("bad name: %v", err)
	}
	rt.Environ = append(os.Environ(), "FAKE_EXIT=2")
	p = newPrism(rt, nil)
	if err := p.Start(context.Background(), inst, launcher.Join{}); model.CodeOf(err) != model.CodeInternal {
		t.Errorf("failing program: %v", err)
	}
	rt.Options = launcher.Options{Command: []string{""}}
	p = newPrism(rt, nil)
	if err := p.Start(context.Background(), inst, launcher.Join{}); model.CodeOf(err) != model.CodeUsage {
		t.Errorf("empty command: %v", err)
	}
}

// TestLoaders: every supported loader has its own component, and an instance can
// move from one to another.
func TestLoaders(t *testing.T) {
	p := newTestPrism(t.TempDir(), nil)
	inst, err := p.Create(t.Context(), launcher.Spec{Name: "i", Minecraft: "1.21.1", Loader: "fabric", LoaderVersion: "0.20.1"})
	if err != nil || inst.Loader != "fabric" {
		t.Fatal(inst, err)
	}
	for name, version := range map[string]string{"quilt": "0.30.2", "neoforge": "21.1.200", "fabric": "0.19.5"} {
		if err := p.SetVersions(t.Context(), inst, launcher.Spec{Name: "i", Minecraft: "1.21.1", Loader: name, LoaderVersion: version}); err != nil {
			t.Fatal(err)
		}
		got, err := p.Instances(t.Context())
		if err != nil || len(got) != 1 || got[0].Loader != name || got[0].LoaderVersion != version {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	if err := p.SetVersions(t.Context(), inst, launcher.Spec{Name: "i", Minecraft: "1.21.1", Loader: "rift", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeUsage {
		t.Errorf("unknown loader: %v", err)
	}
}

func TestIsPrismProgram(t *testing.T) {
	if !isPrismProgram(launcher.Process{Name: "PrismLauncher.exe"}) || !isPrismProgram(launcher.Process{Args: []string{"/opt/prismlauncher/bin/prismlauncher"}}) {
		t.Error("Prism program not found")
	}
	if isPrismProgram(launcher.Process{Name: "java"}) {
		t.Error("Java was Prism")
	}
}

func TestReadInstanceDirReadError(t *testing.T) {
	dir := t.TempDir()
	// A directory where Prism's config file should be cannot be read as a file.
	if err := os.Mkdir(filepath.Join(dir, "prismlauncher.cfg"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := readInstanceDir(dir); model.CodeOf(err) != model.CodeInternal {
		t.Fatalf("read error: %v", err)
	}
}

func TestInstanceGameDir(t *testing.T) {
	dir := t.TempDir()
	if got := instanceGameDir(dir); got != filepath.Join(dir, "minecraft") {
		t.Errorf("empty instance: %s", got)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".minecraft"), 0o750); err != nil {
		t.Fatal(err)
	}
	if got := instanceGameDir(dir); got != filepath.Join(dir, ".minecraft") {
		t.Errorf("dot folder: %s", got)
	}
	if err := os.MkdirAll(filepath.Join(dir, "minecraft"), 0o750); err != nil {
		t.Fatal(err)
	}
	if got := instanceGameDir(dir); got != filepath.Join(dir, "minecraft") {
		t.Errorf("preferred folder: %s", got)
	}
}

func TestCreateCleanupOnWriteFailure(t *testing.T) {
	data := t.TempDir()
	instances := filepath.Join(data, "instances")
	if err := os.MkdirAll(instances, 0o750); err != nil {
		t.Fatal(err)
	}
	// A file where the instances folder's target should be is caught as an
	// existing instance and does not leave a partial folder.
	if err := os.WriteFile(filepath.Join(instances, "taken"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	p := newTestPrism(data, nil)
	if _, err := p.Create(context.Background(), launcher.Spec{Name: "taken", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeConflict {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(instances)
	if err != nil || len(entries) != 1 || entries[0].Name() != "taken" {
		t.Fatalf("partial folder left: %v %v", entries, err)
	}
}

func TestInstancesPathIsFile(t *testing.T) {
	data := t.TempDir()
	write(t, filepath.Join(data, "instances"), "x")
	if got, err := newTestPrism(data, nil).Instances(context.Background()); err == nil {
		t.Fatalf("expected an error, got %v", got)
	}
}
