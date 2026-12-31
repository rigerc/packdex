package pandora

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/testenv"
)

const (
	modernHelp = `Usage: pandora_launcher [OPTIONS]
       pandora_launcher <COMMAND>

Commands:
  list  List all instances
  kill  Stop a running instance

Options:
      --run-instance <NAME>  Instance to launch
      --world <FOLDER>       Join a singleplayer world after launching
      --server <ADDRESS>     Join a server after launching
`
	upstreamHelp = `Usage: pandora_launcher [OPTIONS]

Options:
      --run-instance <NAME>  Instance to launch
`
	listOutput = `[{"name":"alpha","minecraft_version":"1.21.1","loader":"neoforge","status":"stopped"},` +
		`{"name":"beta","minecraft_version":"","loader":"neoforge","status":"stopped"},` +
		`{"name":"__QUICKPLAY__","minecraft_version":"1.21.1","loader":"vanilla","status":"stopped"},` +
		`{"name":"../evil","minecraft_version":"1.21.1","loader":"vanilla","status":"stopped"}]`
)

func TestMain(m *testing.M) {
	testenv.FastChildren()
	if mode := os.Getenv("PACKDEX_FAKE_PANDORA"); mode != "" {
		os.Exit(fakePandora(mode, os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakePandora(mode string, args []string) int {
	if err := recordCall(args); err != nil {
		fmt.Fprintln(os.Stderr, "record:", err)
		return 70
	}
	help := modernHelp
	if mode == "upstream" {
		help = upstreamHelp
	}
	if len(args) == 1 && args[0] == "--help" {
		if mode == "helpbad" {
			fmt.Fprintln(os.Stderr, "cannot print help")
			return 2
		}
		fmt.Print(help)
		return 0
	}
	if len(args) == 2 && args[0] == "list" && args[1] == "--json" {
		switch mode {
		case "listfail":
			fmt.Fprintln(os.Stderr, "list failed")
			return 1
		case "badlist":
			fmt.Print("not json")
			return 0
		default:
			fmt.Print(listOutput)
			return 0
		}
	}
	if len(args) >= 2 && args[0] == "--run-instance" {
		if mode == "launchfail" {
			fmt.Fprintln(os.Stderr, "launch failed")
			return 3
		}
		fmt.Println("launching " + args[1])
		fmt.Fprintln(os.Stderr, "pandora stderr")
		return 0
	}
	fmt.Fprintln(os.Stderr, "unexpected arguments", args)
	return 64
}

func recordCall(args []string) error {
	path := os.Getenv("PACKDEX_FAKE_LOG")
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // a test child's log
	if err != nil {
		return err
	}
	data, err := json.Marshal(args)
	if err == nil {
		_, err = f.Write(append(data, '\n'))
	}
	return errors.Join(err, f.Close())
}

func fakeRuntime(t *testing.T, mode, dir string) (launcher.Runtime, string) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "calls.log")
	env := append(os.Environ(), "PACKDEX_FAKE_PANDORA="+mode, "PACKDEX_FAKE_LOG="+logPath)
	rt := launcher.Runtime{
		Options: launcher.Options{Command: []string{os.Args[0]}, Dir: dir},
		Environ: env, Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard,
	}
	return rt, logPath
}

func calls(t *testing.T, logPath string) [][]string {
	t.Helper()
	data, err := os.ReadFile(logPath) // #nosec G304 -- a test log
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var args []string
		if err := json.Unmarshal([]byte(line), &args); err != nil {
			t.Fatal(err)
		}
		out = append(out, args)
	}
	return out
}

func writeInstance(t *testing.T, dir, name, content string) string {
	t.Helper()
	instDir := filepath.Join(dir, "instances", name)
	if err := os.MkdirAll(filepath.Join(instDir, ".minecraft"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(instDir, "info_v1.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return instDir
}

func TestName(t *testing.T) {
	rt, _ := fakeRuntime(t, "upstream", t.TempDir())
	if got := New(rt).Name(); got != model.LauncherPandora {
		t.Fatalf("Name = %q", got)
	}
}

func TestInstancesWithoutList(t *testing.T) {
	dir := t.TempDir()
	writeInstance(t, dir, "beta", `{"minecraft_version":"1.20.1","loader":"neoforge","preferred_loader_version":"47.1.106"}`)
	writeInstance(t, dir, "alpha", `{"minecraft_version":"1.21.1","loader":"neoforge","preferred_loader_version":"21.1.269","disable_file_syncing":true}`)
	writeInstance(t, dir, ".hidden", `{"minecraft_version":"1.21.1","loader":"neoforge"}`)
	writeInstance(t, dir, "__QUICKPLAY__", `{"minecraft_version":"1.21.1","loader":"neoforge"}`)
	writeInstance(t, dir, "broken", `not json`)
	writeInstance(t, dir, "noinfo", `{}`)
	if err := os.Remove(filepath.Join(dir, "instances", "noinfo", "info_v1.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "instances", "plainfile"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rt, logPath := fakeRuntime(t, "upstream", dir)
	got, err := New(rt).Instances(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []launcher.Instance{
		{Name: "alpha", Path: filepath.Join(dir, "instances", "alpha", ".minecraft"), Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269"},
		{Name: "beta", Path: filepath.Join(dir, "instances", "beta", ".minecraft"), Minecraft: "1.20.1", Loader: "neoforge", LoaderVersion: "47.1.106"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Instances = %#v, want %#v", got, want)
	}
	recorded := calls(t, logPath)
	wantCalls := [][]string{{"--help"}}
	if !reflect.DeepEqual(recorded, wantCalls) {
		t.Fatalf("calls = %#v, want %#v", recorded, wantCalls)
	}
}

func TestInstancesDiskEmptyAndDefaultDir(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_DATA_HOME", base)
	rt, _ := fakeRuntime(t, "upstream", "")
	got, err := New(rt).Instances(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("Instances = %#v, want empty", got)
	}
}

func TestInstancesWithList(t *testing.T) {
	dir := t.TempDir()
	writeInstance(t, dir, "alpha", `{"minecraft_version":"1.21.1","loader":"neoforge","preferred_loader_version":"21.1.269"}`)
	writeInstance(t, dir, "beta", `{"minecraft_version":"1.20.1","loader":"neoforge","preferred_loader_version":"47.1.106"}`)
	rt, logPath := fakeRuntime(t, "modern", dir)
	got, err := New(rt).Instances(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []launcher.Instance{
		{Name: "alpha", Path: filepath.Join(dir, "instances", "alpha", ".minecraft"), Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269"},
		{Name: "beta", Path: filepath.Join(dir, "instances", "beta", ".minecraft"), Minecraft: "1.20.1", Loader: "neoforge", LoaderVersion: "47.1.106"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Instances = %#v, want %#v", got, want)
	}
	recorded := calls(t, logPath)
	wantCalls := [][]string{{"--help"}, {"list", "--json"}}
	if !reflect.DeepEqual(recorded, wantCalls) {
		t.Fatalf("calls = %#v, want %#v", recorded, wantCalls)
	}
}

func TestInstancesListFallbacksAndErrors(t *testing.T) {
	t.Run("list command fails", func(t *testing.T) {
		dir := t.TempDir()
		writeInstance(t, dir, "gamma", `{"minecraft_version":"1.21.1","loader":"neoforge","preferred_loader_version":"21.1.1"}`)
		rt, logPath := fakeRuntime(t, "listfail", dir)
		got, err := New(rt).Instances(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Name != "gamma" {
			t.Fatalf("Instances = %#v", got)
		}
		recorded := calls(t, logPath)
		if len(recorded) != 2 {
			t.Fatalf("calls = %#v", recorded)
		}
	})
	t.Run("list output malformed", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "badlist", t.TempDir())
		_, err := New(rt).Instances(context.Background())
		if model.CodeOf(err) != model.CodeStateInvalid {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("help fails", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "helpbad", t.TempDir())
		if _, err := New(rt).Instances(context.Background()); err == nil {
			t.Fatal("expected an error")
		}
	})
	t.Run("missing program", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "modern", t.TempDir())
		rt.Options.Command = []string{filepath.Join(t.TempDir(), "no-such-pandora")}
		if _, err := New(rt).Instances(context.Background()); err == nil {
			t.Fatal("expected an error")
		}
	})
	t.Run("empty configured program", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "modern", t.TempDir())
		rt.Options.Command = []string{""}
		if _, err := New(rt).Instances(context.Background()); model.CodeOf(err) != model.CodeUsage {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("instances non-directory", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "instances"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		rt, _ := fakeRuntime(t, "upstream", dir)
		if _, err := New(rt).Instances(context.Background()); err == nil {
			t.Fatal("expected an error")
		}
	})
	t.Run("relative data dir", func(t *testing.T) {
		dir := t.TempDir()
		rt, _ := fakeRuntime(t, "upstream", dir)
		rel, err := filepath.Rel(mustGetwd(t), dir)
		if err != nil {
			t.Skip(err)
		}
		rt.Options.Dir = rel
		got, err := New(rt).Instances(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Fatalf("Instances = %#v", got)
		}
	})
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return wd
}

func TestCreate(t *testing.T) {
	dir := t.TempDir()
	rt, _ := fakeRuntime(t, "modern", dir)
	l := New(rt)
	inst, err := l.Create(context.Background(), launcher.Spec{Name: "pack test", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269"})
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(dir, "instances", "pack test", ".minecraft")
	if inst.Name != "pack test" || inst.Path != wantPath || inst.Minecraft != "1.21.1" || inst.LoaderVersion != "21.1.269" {
		t.Fatalf("Create = %#v", inst)
	}
	if st, err := os.Stat(wantPath); err != nil || !st.IsDir() {
		t.Fatalf("game folder missing: %v", err)
	}
	info, err := readInfo(filepath.Join(dir, "instances", "pack test", "info_v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.MinecraftVersion != "1.21.1" || info.Loader != "neoforge" ||
		info.PreferredLoaderVersion != "21.1.269" || !info.DisableFileSyncing {
		t.Fatalf("info = %#v", info)
	}
	infoPath := filepath.Join(dir, "instances", "pack test", "info_v1.json")
	before, err := os.ReadFile(infoPath) //nolint:gosec // a test file in the test's temp folder
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Create(context.Background(), launcher.Spec{Name: "pack test", Minecraft: "1.20.1", Loader: "neoforge", LoaderVersion: "47.1.106"}); model.CodeOf(err) != model.CodeConflict {
		t.Fatalf("second Create err = %v", err)
	}
	after, err := os.ReadFile(infoPath) //nolint:gosec // a test file in the test's temp folder
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("existing instance was overwritten")
	}
	if _, err := l.Create(context.Background(), launcher.Spec{Name: "no version", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: ""}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "instances", "no version", "info_v1.json")) //nolint:gosec // a test file in the test's temp folder
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["preferred_loader_version"]; ok {
		t.Fatalf("empty loader version should be omitted: %v", raw)
	}
	if _, err := l.Create(context.Background(), launcher.Spec{Name: "a/b", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269"}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("bad name err = %v", err)
	}
	if _, err := l.Create(context.Background(), launcher.Spec{Name: "-x", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269"}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("dash name err = %v", err)
	}
	existing := filepath.Join(dir, "instances", "taken")
	if err := os.MkdirAll(existing, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Create(context.Background(), launcher.Spec{Name: "taken", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269"}); model.CodeOf(err) != model.CodeConflict {
		t.Fatalf("existing folder err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(existing, "info_v1.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("existing folder gained info_v1.json: %v", err)
	}
}

func TestCreateFailures(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "instances"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rt, _ := fakeRuntime(t, "modern", dir)
	if _, err := New(rt).Create(context.Background(), launcher.Spec{Name: "x", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestSetVersions(t *testing.T) {
	dir := t.TempDir()
	instDir := writeInstance(t, dir, "alpha",
		`{"minecraft_version":"1.21.1","loader":"neoforge","preferred_loader_version":"21.1.269",`+
			`"update_channel":"release","disable_file_syncing":false,"memory":{"enabled":true,"min":512}}`)
	rt, _ := fakeRuntime(t, "modern", dir)
	l := New(rt)
	inst := launcher.Instance{
		Name: "alpha", Path: filepath.Join(instDir, ".minecraft"), Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269",
	}
	if err := l.SetVersions(context.Background(), inst, launcher.Spec{Name: "alpha", Minecraft: "1.21.4", Loader: "neoforge", LoaderVersion: "21.4.50"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(instDir, "info_v1.json")) //nolint:gosec // a test file in the test's temp folder
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	var gotMC, gotLoader, gotLV, gotChannel string
	var gotSync bool
	if err := json.Unmarshal(raw["minecraft_version"], &gotMC); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw["loader"], &gotLoader); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw["preferred_loader_version"], &gotLV); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw["update_channel"], &gotChannel); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw["disable_file_syncing"], &gotSync); err != nil {
		t.Fatal(err)
	}
	if gotMC != "1.21.4" || gotLoader != "neoforge" || gotLV != "21.4.50" || gotChannel != "release" || gotSync {
		t.Fatalf("info = %s", data)
	}
	if _, ok := raw["memory"]; !ok {
		t.Fatalf("memory was dropped: %s", data)
	}
	if err := l.SetVersions(context.Background(), inst, launcher.Spec{Name: "alpha", Minecraft: "1.21.4", Loader: "neoforge", LoaderVersion: ""}); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(instDir, "info_v1.json")) //nolint:gosec // a test file in the test's temp folder
	if err != nil {
		t.Fatal(err)
	}
	raw = nil
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["preferred_loader_version"]; ok {
		t.Fatalf("expected preferred_loader_version to be removed: %s", data)
	}
	// Path fallback when Name is empty.
	betaDir := writeInstance(t, dir, "beta", `{"minecraft_version":"1.21.1","loader":"neoforge"}`)
	if err := l.SetVersions(context.Background(),
		launcher.Instance{Name: "", Path: filepath.Join(betaDir, ".minecraft"), Minecraft: "", LoaderVersion: ""},
		launcher.Spec{Name: "", Minecraft: "1.20.1", Loader: "neoforge", LoaderVersion: "47.1.106"}); err != nil {
		t.Fatal(err)
	}
	info, err := readInfo(filepath.Join(betaDir, "info_v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.MinecraftVersion != "1.20.1" || info.PreferredLoaderVersion != "47.1.106" {
		t.Fatalf("info = %#v", info)
	}
}

func TestSetVersionsErrors(t *testing.T) {
	dir := t.TempDir()
	rt, _ := fakeRuntime(t, "modern", dir)
	l := New(rt)
	if err := l.SetVersions(context.Background(), launcher.Instance{Name: "missing", Path: "", Minecraft: "", LoaderVersion: ""},
		launcher.Spec{Name: "missing", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269"}); model.CodeOf(err) != model.CodeNotFound {
		t.Fatalf("missing err = %v", err)
	}
	writeInstance(t, dir, "broken", `not json`)
	if err := l.SetVersions(context.Background(), launcher.Instance{Name: "broken", Path: "", Minecraft: "", LoaderVersion: ""},
		launcher.Spec{Name: "broken", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeStateInvalid {
		t.Fatalf("broken err = %v", err)
	}
	writeInstance(t, dir, "null", `null`)
	if err := l.SetVersions(context.Background(), launcher.Instance{Name: "null", Path: "", Minecraft: "", LoaderVersion: ""},
		launcher.Spec{Name: "null", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeStateInvalid {
		t.Fatalf("null err = %v", err)
	}
	if err := l.SetVersions(context.Background(), launcher.Instance{Name: "", Path: "", Minecraft: "", LoaderVersion: ""},
		launcher.Spec{Name: "", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("empty err = %v", err)
	}
	if err := l.SetVersions(context.Background(), launcher.Instance{Name: "a/b", Path: "", Minecraft: "", LoaderVersion: ""},
		launcher.Spec{Name: "a/b", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("bad name err = %v", err)
	}
	writeInstance(t, dir, "dirinfo", `{}`)
	if err := os.Remove(filepath.Join(dir, "instances", "dirinfo", "info_v1.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "instances", "dirinfo", "info_v1.json"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := l.SetVersions(context.Background(), launcher.Instance{Name: "dirinfo", Path: "", Minecraft: "", LoaderVersion: ""},
		launcher.Spec{Name: "dirinfo", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); err == nil {
		t.Fatal("expected read error")
	}
}

func TestRunning(t *testing.T) {
	dir := t.TempDir()
	instDir := writeInstance(t, dir, "alpha", `{"minecraft_version":"1.21.1","loader":"neoforge"}`)
	rt, _ := fakeRuntime(t, "modern", dir)
	l := newWith(rt, func() ([]launcher.Process, error) { return nil, errors.ErrUnsupported })
	inst := launcher.Instance{
		Name: "alpha", Path: filepath.Join(instDir, ".minecraft"), Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269",
	}
	got, err := l.Running(context.Background(), inst)
	if err != nil || got != launcher.RunningNo {
		t.Fatalf("Running = %v, %v", got, err)
	}
	if err := os.Mkdir(filepath.Join(instDir, "original_mods"), 0o750); err != nil {
		t.Fatal(err)
	}
	got, err = l.Running(context.Background(), inst)
	if err != nil || got != launcher.RunningYes {
		t.Fatalf("Running = %v, %v", got, err)
	}
	got, err = l.Running(context.Background(), launcher.Instance{
		Name: "", Path: filepath.Join(instDir, ".minecraft"), Minecraft: "", LoaderVersion: "",
	})
	if err != nil || got != launcher.RunningYes {
		t.Fatalf("Running by path = %v, %v", got, err)
	}
	if _, err := l.Running(context.Background(), launcher.Instance{Name: "a/b", Path: "", Minecraft: "", LoaderVersion: ""}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("bad name err = %v", err)
	}
	if _, err := l.Running(context.Background(), launcher.Instance{Name: "", Path: "", Minecraft: "", LoaderVersion: ""}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("empty err = %v", err)
	}
}

func TestStart(t *testing.T) {
	t.Run("plain", func(t *testing.T) {
		dir := t.TempDir()
		rt, logPath := fakeRuntime(t, "modern", dir)
		var stdout, stderr bytes.Buffer
		rt.Stdout, rt.Stderr = &stdout, &stderr
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		if err := New(rt).Start(context.Background(), inst, launcher.Join{World: "", Server: ""}); err != nil {
			t.Fatal(err)
		}
		recorded := calls(t, logPath)
		want := [][]string{{"--run-instance", "alpha"}}
		if !reflect.DeepEqual(recorded, want) {
			t.Fatalf("calls = %#v, want %#v", recorded, want)
		}
		if !strings.Contains(stdout.String(), "launching alpha") || !strings.Contains(stderr.String(), "pandora stderr") {
			t.Fatalf("stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
	})
	t.Run("world", func(t *testing.T) {
		rt, logPath := fakeRuntime(t, "modern", t.TempDir())
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		if err := New(rt).Start(context.Background(), inst, launcher.Join{World: "My World", Server: ""}); err != nil {
			t.Fatal(err)
		}
		recorded := calls(t, logPath)
		want := [][]string{{"--help"}, {"--run-instance", "alpha", "--world", "My World"}}
		if !reflect.DeepEqual(recorded, want) {
			t.Fatalf("calls = %#v, want %#v", recorded, want)
		}
	})
	t.Run("server", func(t *testing.T) {
		rt, logPath := fakeRuntime(t, "modern", t.TempDir())
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		if err := New(rt).Start(context.Background(), inst, launcher.Join{World: "", Server: "localhost:25565"}); err != nil {
			t.Fatal(err)
		}
		recorded := calls(t, logPath)
		want := [][]string{{"--help"}, {"--run-instance", "alpha", "--server", "localhost:25565"}}
		if !reflect.DeepEqual(recorded, want) {
			t.Fatalf("calls = %#v, want %#v", recorded, want)
		}
	})
	t.Run("both options", func(t *testing.T) {
		rt, logPath := fakeRuntime(t, "modern", t.TempDir())
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		err := New(rt).Start(context.Background(), inst, launcher.Join{World: "w", Server: "s"})
		if model.CodeOf(err) != model.CodeUsage {
			t.Fatalf("err = %v", err)
		}
		if len(calls(t, logPath)) != 0 {
			t.Fatal("no command should run")
		}
	})
	t.Run("missing world option", func(t *testing.T) {
		rt, logPath := fakeRuntime(t, "upstream", t.TempDir())
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		err := New(rt).Start(context.Background(), inst, launcher.Join{World: "w", Server: ""})
		if model.CodeOf(err) != model.CodeUsage || !strings.Contains(err.Error(), "--world") {
			t.Fatalf("err = %v", err)
		}
		recorded := calls(t, logPath)
		if !reflect.DeepEqual(recorded, [][]string{{"--help"}}) {
			t.Fatalf("calls = %#v", recorded)
		}
	})
	t.Run("missing server option", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "upstream", t.TempDir())
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		err := New(rt).Start(context.Background(), inst, launcher.Join{World: "", Server: "s"})
		if model.CodeOf(err) != model.CodeUsage || !strings.Contains(err.Error(), "--server") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("upstream plain launch", func(t *testing.T) {
		rt, logPath := fakeRuntime(t, "upstream", t.TempDir())
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		if err := New(rt).Start(context.Background(), inst, launcher.Join{World: "", Server: ""}); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(calls(t, logPath), [][]string{{"--run-instance", "alpha"}}) {
			t.Fatalf("calls = %#v", calls(t, logPath))
		}
	})
	t.Run("launch fails", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "launchfail", t.TempDir())
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		err := New(rt).Start(context.Background(), inst, launcher.Join{World: "", Server: ""})
		if err == nil || !strings.Contains(err.Error(), "exit status 3") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("help fails", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "helpbad", t.TempDir())
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		if err := New(rt).Start(context.Background(), inst, launcher.Join{World: "w", Server: ""}); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("invalid name and command", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "modern", t.TempDir())
		if err := New(rt).Start(context.Background(), launcher.Instance{Name: "a/b", Path: "", Minecraft: "", LoaderVersion: ""},
			launcher.Join{World: "", Server: ""}); model.CodeOf(err) != model.CodeUsage {
			t.Fatalf("bad name err = %v", err)
		}
		rt.Options.Command = []string{""}
		if err := New(rt).Start(context.Background(), launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""},
			launcher.Join{World: "", Server: ""}); model.CodeOf(err) != model.CodeUsage {
			t.Fatalf("empty command err = %v", err)
		}
	})
	t.Run("missing program", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "modern", t.TempDir())
		rt.Options.Command = []string{filepath.Join(t.TempDir(), "no-such-pandora")}
		if err := New(rt).Start(context.Background(), launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""},
			launcher.Join{World: "", Server: ""}); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestHelpParsing(t *testing.T) {
	if !hasCommand(modernHelp, "list") || hasCommand(upstreamHelp, "list") {
		t.Fatal("hasCommand failed")
	}
	if !hasFlag(modernHelp, "--world") || !hasFlag("Options:\n  --world=<FOLDER>", "--world") {
		t.Fatal("hasFlag failed")
	}
	if hasFlag(modernHelp, "--worldly") || hasFlag(upstreamHelp, "--world") {
		t.Fatal("hasFlag false positive")
	}
}

func TestRunningLooksAtProcesses(t *testing.T) {
	dir := t.TempDir()
	instDir := writeInstance(t, dir, "alpha", `{"minecraft_version":"1.21.1","loader":"neoforge"}`)
	rt, _ := fakeRuntime(t, "modern", dir)
	game := filepath.Join(instDir, ".minecraft")
	inst := launcher.Instance{Name: "alpha", Path: game, Minecraft: "", LoaderVersion: ""}
	marker := func() {
		t.Helper()
		if err := os.Mkdir(filepath.Join(instDir, "original_mods"), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	running := func(procs ...launcher.Process) launcher.RunState {
		t.Helper()
		l := newWith(rt, func() ([]launcher.Process, error) { return procs, nil })
		got, err := l.Running(context.Background(), inst)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	run := launcher.Process{Name: "pandora_launcher", Args: []string{"/usr/bin/pandora_launcher", "--run-instance", "alpha"}}
	other := launcher.Process{Name: "pandora_launcher", Args: []string{"pandora_launcher", "--run-instance", "beta"}}
	gui := launcher.Process{Name: "pandora_launcher", Args: []string{"pandora_launcher"}}
	java := launcher.Process{Name: "java", Args: []string{"java", "--gameDir", game}}

	// No marker: running only when the game is seen.
	if got := running(); got != launcher.RunningNo {
		t.Errorf("nothing = %v", got)
	}
	for name, p := range map[string]launcher.Process{
		"started for it": run, "equals form": {Name: "pandora_launcher", Args: []string{"pandora_launcher", "--run-instance=alpha"}}, "java in the folder": java,
	} {
		if got := running(p); got != launcher.RunningYes {
			t.Errorf("%s = %v", name, got)
		}
	}
	if got := running(other, gui); got != launcher.RunningNo {
		t.Errorf("another instance, no marker = %v", got)
	}

	marker()
	if got := running(run); got != launcher.RunningYes {
		t.Errorf("marker and the game = %v", got)
	}
	if got := running(gui); got != launcher.RunningYes {
		t.Errorf("marker and an open launcher = %v", got)
	}
	// Left behind by a launcher that was killed: nothing is running.
	if got := running(launcher.Process{Name: "bash", Args: []string{"bash", "--gameDir", game}}); got != launcher.RunningUnknown {
		t.Errorf("stale marker = %v", got)
	}
	if got := running(); got != launcher.RunningUnknown {
		t.Errorf("stale marker, no processes = %v", got)
	}
}

// TestQuilt: Pandora reads an unknown loader as none, so it must not get one.
func TestQuilt(t *testing.T) {
	data := t.TempDir()
	l := New(launcher.Runtime{Options: launcher.Options{Dir: data}})
	if _, err := l.Create(t.Context(), launcher.Spec{Name: "q", Minecraft: "1.21.1", Loader: "quilt", LoaderVersion: "0.30.2"}); model.CodeOf(err) != model.CodeUsage {
		t.Errorf("create: %v", err)
	}
	inst, err := l.Create(t.Context(), launcher.Spec{Name: "f", Minecraft: "1.21.1", Loader: "fabric", LoaderVersion: "0.20.1"})
	if err != nil || inst.Loader != "fabric" {
		t.Fatal(inst, err)
	}
	if err := l.SetVersions(t.Context(), inst, launcher.Spec{Name: "f", Minecraft: "1.21.1", Loader: "quilt", LoaderVersion: "0.30.2"}); model.CodeOf(err) != model.CodeUsage {
		t.Errorf("set: %v", err)
	}
}
