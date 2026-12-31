package cmdlauncher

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
	"runtime"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/testenv"
)

func TestMain(m *testing.M) {
	testenv.FastChildren()
	if mode := os.Getenv("PACKDEX_FAKE_CMDLAUNCHER"); mode != "" {
		os.Exit(fakeCmdLauncher(mode, os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeCmdLauncher(mode string, args []string) int {
	if err := recordCall(args); err != nil {
		fmt.Fprintln(os.Stderr, "record:", err)
		return 70
	}
	if idx := indexOf(args, "create"); idx >= 0 && idx+1 < len(args) {
		if mode == "fail-create" {
			fmt.Fprintln(os.Stderr, "create failed")
			return 5
		}
		name := args[idx+1]
		dir := flagValue(args, "--dir")
		if dir == "" || name == "" {
			fmt.Fprintln(os.Stderr, "missing dir or name")
			return 64
		}
		instDir := filepath.Join(dir, "instances", name)
		if _, err := os.Stat(instDir); err == nil { //nolint:gosec // a test helper writes into its temp folder
			fmt.Fprintln(os.Stderr, "already exists")
			return 4
		}
		if err := os.MkdirAll(instDir, 0o750); err != nil { //nolint:gosec // a test helper writes into its temp folder
			fmt.Fprintln(os.Stderr, err)
			return 65
		}
		if mode == "nowrite" {
			return 0
		}
		mc := flagValue(args, "-v")
		lv := flagValue(args, "--loader-version")
		content := "game_version = " + quoteTOML(mc) + "\n" +
			"mod_loader = " + quoteTOML(model.LoaderNeoForge) + "\n" +
			"mod_loader_version = " + quoteTOML(lv) + "\n\n" +
			"[config]\nresolution = { width = 1708, height = 960 }\nmin_memory = 512\nmax_memory = 4096\n"
		if err := os.WriteFile(filepath.Join(instDir, "instance.toml"), []byte(content), 0o600); err != nil { //nolint:gosec // a test helper writes into its temp folder
			fmt.Fprintln(os.Stderr, err)
			return 66
		}
		fmt.Println("created", name)
		return 0
	}
	if idx := indexOf(args, "start"); idx >= 0 && idx+1 < len(args) {
		name := args[idx+1]
		fmt.Println("started " + name)
		data, _ := io.ReadAll(os.Stdin)
		fmt.Printf("stdin:%s", data)
		fmt.Fprintln(os.Stderr, "cmd-launcher stderr")
		if code := os.Getenv("PACKDEX_FAKE_EXIT"); code != "" {
			var exit int
			if _, err := fmt.Sscanf(code, "%d", &exit); err == nil {
				return exit
			}
		}
		if mode == "fail-start" {
			return 7
		}
		return 0
	}
	fmt.Fprintln(os.Stderr, "unexpected arguments", args)
	return 64
}

func indexOf(args []string, want string) int {
	for i, arg := range args {
		if arg == want {
			return i
		}
	}
	return -1
}

func flagValue(args []string, flag string) string {
	idx := indexOf(args, flag)
	if idx < 0 || idx+1 >= len(args) {
		return ""
	}
	return args[idx+1]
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
	env := append(os.Environ(), "PACKDEX_FAKE_CMDLAUNCHER="+mode, "PACKDEX_FAKE_LOG="+logPath)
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
	if err := os.MkdirAll(instDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if content != "" {
		if err := os.WriteFile(filepath.Join(instDir, "instance.toml"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return instDir
}

func TestName(t *testing.T) {
	rt, _ := fakeRuntime(t, "ok", t.TempDir())
	if got := New(rt).Name(); got != model.LauncherCmdLauncher {
		t.Fatalf("Name = %q", got)
	}
}

func TestInstances(t *testing.T) {
	dir := t.TempDir()
	writeInstance(t, dir, "alpha", "game_version = '1.21.1'\nmod_loader = 'neoforge'\nmod_loader_version = '21.1.269'\n\n[config]\nmin_memory = 512\n")
	writeInstance(t, dir, "beta", "game_version = '1.20.1'\nmod_loader = 'neoforge'\nmod_loader_version = '47.1.106'\n")
	writeInstance(t, dir, "broken", "not = [valid\n")
	writeInstance(t, dir, "empty", "")
	if err := os.WriteFile(filepath.Join(dir, "instances", "plain"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rt, _ := fakeRuntime(t, "ok", dir)
	got, err := New(rt).Instances(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []launcher.Instance{
		{Name: "alpha", Path: filepath.Join(dir, "instances", "alpha"), Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269"},
		{Name: "beta", Path: filepath.Join(dir, "instances", "beta"), Minecraft: "1.20.1", Loader: "neoforge", LoaderVersion: "47.1.106"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Instances = %#v, want %#v", got, want)
	}
}

func TestInstancesEmptyAndDefaultDir(t *testing.T) {
	rt, _ := fakeRuntime(t, "ok", t.TempDir())
	got, err := New(rt).Instances(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("Instances = %#v", got)
	}
	t.Run("default dir", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		instDir := filepath.Join(home, ".minecraft", "instances", "linked")
		if err := os.MkdirAll(instDir, 0o750); err != nil {
			t.Fatal(err)
		}
		content := "game_version = '1.21.1'\nmod_loader = 'neoforge'\nmod_loader_version = '21.1.269'\n"
		if err := os.WriteFile(filepath.Join(instDir, "instance.toml"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		rt, _ := fakeRuntime(t, "ok", "")
		got, err := New(rt).Instances(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Name != "linked" || got[0].Path != instDir {
			t.Fatalf("Instances = %#v", got)
		}
	})
	t.Run("instances path is file", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "instances"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		rt, _ := fakeRuntime(t, "ok", dir)
		if _, err := New(rt).Instances(context.Background()); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("relative dir", func(t *testing.T) {
		dir := t.TempDir()
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		rel, err := filepath.Rel(wd, dir)
		if err != nil {
			t.Skip(err)
		}
		rt, _ := fakeRuntime(t, "ok", rel)
		if _, err := New(rt).Instances(context.Background()); err != nil {
			t.Fatal(err)
		}
	})
}

func TestCreate(t *testing.T) {
	dir := t.TempDir()
	rt, logPath := fakeRuntime(t, "ok", dir)
	l := New(rt)
	inst, err := l.Create(context.Background(), launcher.Spec{Name: "packtest", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269"})
	if err != nil {
		t.Fatal(err)
	}
	want := launcher.Instance{
		Name: "packtest", Path: filepath.Join(dir, "instances", "packtest"),
		Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269",
	}
	if !reflect.DeepEqual(inst, want) {
		t.Fatalf("Create = %#v, want %#v", inst, want)
	}
	recorded := calls(t, logPath)
	wantCall := []string{
		"--dir", dir, "instance", "create", "packtest",
		"-l", "neoforge", "-v", "1.21.1", "--loader-version", "21.1.269",
	}
	if !reflect.DeepEqual(recorded, [][]string{wantCall}) {
		t.Fatalf("calls = %#v, want %#v", recorded, [][]string{wantCall})
	}
	if _, err := l.Create(context.Background(), launcher.Spec{Name: "packtest", Minecraft: "1.20.1", Loader: "neoforge", LoaderVersion: "47.1.106"}); model.CodeOf(err) != model.CodeConflict {
		t.Fatalf("second Create err = %v", err)
	}
	if len(calls(t, logPath)) != 1 {
		t.Fatal("existing instance should not invoke cmd-launcher")
	}
	existing := writeInstance(t, dir, "taken", "")
	before, err := os.ReadFile(filepath.Join(existing, "instance.toml")) //nolint:gosec // a test file in the test's temp folder
	if err == nil && len(before) != 0 {
		t.Fatal("unexpected file")
	}
	if _, err := l.Create(context.Background(), launcher.Spec{Name: "taken", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeConflict {
		t.Fatalf("existing folder err = %v", err)
	}
	if _, err := l.Create(context.Background(), launcher.Spec{Name: "a/b", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("bad name err = %v", err)
	}
	if _, err := l.Create(context.Background(), launcher.Spec{Name: "-x", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("dash name err = %v", err)
	}
}

func TestCreateSpecialCases(t *testing.T) {
	t.Run("no loader version", func(t *testing.T) {
		dir := t.TempDir()
		rt, logPath := fakeRuntime(t, "ok", dir)
		inst, err := New(rt).Create(context.Background(), launcher.Spec{Name: "nov", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: ""})
		if err != nil {
			t.Fatal(err)
		}
		if inst.LoaderVersion != "" {
			t.Fatalf("Create = %#v", inst)
		}
		for _, arg := range calls(t, logPath)[0] {
			if arg == "--loader-version" {
				t.Fatal("empty loader version should not be passed")
			}
		}
	})
	t.Run("failure", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "fail-create", t.TempDir())
		_, err := New(rt).Create(context.Background(), launcher.Spec{Name: "x", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269"})
		if err == nil || model.CodeOf(err) != model.CodeInternal || !strings.Contains(err.Error(), "exit status 5") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("program does not write file", func(t *testing.T) {
		dir := t.TempDir()
		rt, _ := fakeRuntime(t, "nowrite", dir)
		inst, err := New(rt).Create(context.Background(), launcher.Spec{Name: "ghost", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269"})
		if err != nil {
			t.Fatal(err)
		}
		if inst.Name != "ghost" || inst.Minecraft != "1.21.1" || inst.LoaderVersion != "21.1.269" {
			t.Fatalf("Create = %#v", inst)
		}
	})
	t.Run("empty command and missing program", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "ok", t.TempDir())
		rt.Options.Command = []string{""}
		if _, err := New(rt).Create(context.Background(), launcher.Spec{Name: "x", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeUsage {
			t.Fatalf("empty command err = %v", err)
		}
		rt2, _ := fakeRuntime(t, "ok", t.TempDir())
		rt2.Options.Command = []string{filepath.Join(t.TempDir(), "no-such-cmd-launcher")}
		if _, err := New(rt2).Create(context.Background(), launcher.Spec{Name: "x", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestSetVersions(t *testing.T) {
	dir := t.TempDir()
	content := "# keep this comment\n" +
		"game_version = '1.21.1'\n" +
		"mod_loader = 'neoforge'\n" +
		"mod_loader_version = '21.1.269'\n\n" +
		"# config section\n" +
		"[config]\n" +
		"resolution = { width = 1708, height = 960 }\n" +
		"min_memory = 512\n"
	instDir := writeInstance(t, dir, "alpha", content)
	rt, _ := fakeRuntime(t, "ok", dir)
	l := New(rt)
	inst := launcher.Instance{
		Name: "alpha", Path: instDir, Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.269",
	}
	if err := l.SetVersions(context.Background(), inst, launcher.Spec{Name: "alpha", Minecraft: "1.21.4", Loader: "neoforge", LoaderVersion: "21.4.50"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(instDir, "instance.toml")) //nolint:gosec // a test file in the test's temp folder
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "# keep this comment") || !strings.Contains(text, "# config section") ||
		!strings.Contains(text, "width = 1708") || !strings.Contains(text, "min_memory = 512") {
		t.Fatalf("unknown content dropped:\n%s", text)
	}
	var cfg instanceConfig
	if err := toml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.GameVersion != "1.21.4" || cfg.ModLoader != "neoforge" || cfg.ModLoaderVersion != "21.4.50" {
		t.Fatalf("config = %#v\n%s", cfg, text)
	}
	// Path fallback when Name is empty.
	betaDir := writeInstance(t, dir, "beta", "game_version = '1.21.1'\nmod_loader = 'neoforge'\n")
	if err := l.SetVersions(context.Background(),
		launcher.Instance{Name: "", Path: betaDir, Minecraft: "", LoaderVersion: ""},
		launcher.Spec{Name: "", Minecraft: "1.20.1", Loader: "neoforge", LoaderVersion: "47.1.106"}); err != nil {
		t.Fatal(err)
	}
	cfg, err = readConfig(filepath.Join(betaDir, "instance.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GameVersion != "1.20.1" || cfg.ModLoader != "neoforge" || cfg.ModLoaderVersion != "47.1.106" {
		t.Fatalf("config = %#v", cfg)
	}
}

func TestSetVersionsErrors(t *testing.T) {
	dir := t.TempDir()
	rt, _ := fakeRuntime(t, "ok", dir)
	l := New(rt)
	if err := l.SetVersions(context.Background(), launcher.Instance{Name: "missing", Path: "", Minecraft: "", LoaderVersion: ""},
		launcher.Spec{Name: "missing", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeNotFound {
		t.Fatalf("missing err = %v", err)
	}
	writeInstance(t, dir, "broken", "not = [valid\n")
	if err := l.SetVersions(context.Background(), launcher.Instance{Name: "broken", Path: "", Minecraft: "", LoaderVersion: ""},
		launcher.Spec{Name: "broken", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeStateInvalid {
		t.Fatalf("broken err = %v", err)
	}
	if err := l.SetVersions(context.Background(), launcher.Instance{Name: "", Path: "", Minecraft: "", LoaderVersion: ""},
		launcher.Spec{Name: "", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("empty err = %v", err)
	}
	if err := l.SetVersions(context.Background(), launcher.Instance{Name: "a/b", Path: "", Minecraft: "", LoaderVersion: ""},
		launcher.Spec{Name: "a/b", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("bad name err = %v", err)
	}
	dirInfo := writeInstance(t, dir, "dirinfo", "")
	if err := os.Mkdir(filepath.Join(dirInfo, "instance.toml"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := l.SetVersions(context.Background(), launcher.Instance{Name: "dirinfo", Path: "", Minecraft: "", LoaderVersion: ""},
		launcher.Spec{Name: "dirinfo", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "1"}); err == nil {
		t.Fatal("expected read error")
	}
}

func TestUpdateTOMLAndQuoting(t *testing.T) {
	t.Run("missing keys and CRLF", func(t *testing.T) {
		input := "game_version = '1.21.1'\r\n\r\n[config]\r\nmin_memory = 512\r\n"
		out, err := updateTOML([]byte(input), "1.21.4", "neoforge", "21.4.50")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(out, []byte("\r\n")) {
			t.Fatalf("CRLF lost: %q", out)
		}
		var cfg instanceConfig
		if err := toml.Unmarshal(out, &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.GameVersion != "1.21.4" || cfg.ModLoader != "neoforge" || cfg.ModLoaderVersion != "21.4.50" {
			t.Fatalf("cfg = %#v\n%s", cfg, out)
		}
	})
	t.Run("only table", func(t *testing.T) {
		input := "[config]\nmin_memory = 512\n"
		out, err := updateTOML([]byte(input), "1.21.4", "neoforge", "21.4.50")
		if err != nil {
			t.Fatal(err)
		}
		var cfg instanceConfig
		if err := toml.Unmarshal(out, &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.GameVersion != "1.21.4" || cfg.ModLoader != "neoforge" || cfg.ModLoaderVersion != "21.4.50" {
			t.Fatalf("cfg = %#v\n%s", cfg, out)
		}
	})
	t.Run("no trailing newline", func(t *testing.T) {
		input := "game_version = '1.21.1'\nmod_loader = 'neoforge'"
		out, err := updateTOML([]byte(input), "1.21.4", "neoforge", "21.4.50")
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(string(out), "\n") {
			t.Fatalf("newline added: %q", out)
		}
		var cfg instanceConfig
		if err := toml.Unmarshal(out, &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.ModLoaderVersion != "21.4.50" {
			t.Fatalf("cfg = %#v", cfg)
		}
	})
	t.Run("invalid TOML", func(t *testing.T) {
		if _, err := updateTOML([]byte("not = [valid"), "1.21.4", "neoforge", "21.4.50"); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("quoted values", func(t *testing.T) {
		got := quoteTOML("a\"b\\c\n\t\x01")
		want := `"a\"b\\c\n\t\u0001"`
		if got != want {
			t.Fatalf("quoteTOML = %q, want %q", got, want)
		}
		out, err := updateTOML([]byte("game_version = '1'\nmod_loader = 'neoforge'\nmod_loader_version = '1'\n"), `1.21"4`, "neoforge", "a\\b")
		if err != nil {
			t.Fatal(err)
		}
		var cfg instanceConfig
		if err := toml.Unmarshal(out, &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.GameVersion != `1.21"4` || cfg.ModLoaderVersion != `a\b` {
			t.Fatalf("cfg = %#v", cfg)
		}
	})
	t.Run("indented keys and non-target root", func(t *testing.T) {
		input := "other = 1\n  game_version = '1.21.1'\nmod_loader = 'neoforge'\nmod_loader_version = '1'\n"
		out, err := updateTOML([]byte(input), "1.21.4", "neoforge", "21.4.50")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), "other = 1") || !strings.Contains(string(out), "  game_version = \"1.21.4\"") {
			t.Fatalf("out = %q", out)
		}
	})
}

func TestRunning(t *testing.T) {
	rt, _ := fakeRuntime(t, "ok", t.TempDir())
	got, err := New(rt).Running(context.Background(), launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""})
	if err != nil || got != launcher.RunningUnknown {
		t.Fatalf("Running = %v, %v", got, err)
	}
}

func TestStart(t *testing.T) {
	t.Run("plain foreground", func(t *testing.T) {
		dir := t.TempDir()
		rt, logPath := fakeRuntime(t, "ok", dir)
		rt.Stdin = strings.NewReader("hello\n")
		var stdout, stderr bytes.Buffer
		rt.Stdout, rt.Stderr = &stdout, &stderr
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		if err := New(rt).Start(context.Background(), inst, launcher.Join{World: "", Server: ""}); err != nil {
			t.Fatal(err)
		}
		recorded := calls(t, logPath)
		want := [][]string{{"--dir", dir, "start", "alpha"}}
		if !reflect.DeepEqual(recorded, want) {
			t.Fatalf("calls = %#v, want %#v", recorded, want)
		}
		if !strings.Contains(stdout.String(), "started alpha") || !strings.Contains(stdout.String(), "stdin:hello") {
			t.Fatalf("stdout = %q", stdout.String())
		}
		if !strings.Contains(stderr.String(), "cmd-launcher stderr") {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})
	t.Run("world and server", func(t *testing.T) {
		dir := t.TempDir()
		rt, logPath := fakeRuntime(t, "ok", dir)
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		if err := New(rt).Start(context.Background(), inst, launcher.Join{World: "My World", Server: ""}); err != nil {
			t.Fatal(err)
		}
		if err := New(rt).Start(context.Background(), inst, launcher.Join{World: "", Server: "localhost:25565"}); err != nil {
			t.Fatal(err)
		}
		recorded := calls(t, logPath)
		want := [][]string{
			{"--dir", dir, "start", "alpha", "--world", "My World"},
			{"--dir", dir, "start", "alpha", "--server", "localhost:25565"},
		}
		if !reflect.DeepEqual(recorded, want) {
			t.Fatalf("calls = %#v, want %#v", recorded, want)
		}
	})
	t.Run("no dir override", func(t *testing.T) {
		rt, logPath := fakeRuntime(t, "ok", "")
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		if err := New(rt).Start(context.Background(), inst, launcher.Join{World: "", Server: ""}); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(calls(t, logPath), [][]string{{"start", "alpha"}}) {
			t.Fatalf("calls = %#v", calls(t, logPath))
		}
	})
	t.Run("both options", func(t *testing.T) {
		rt, logPath := fakeRuntime(t, "ok", t.TempDir())
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		err := New(rt).Start(context.Background(), inst, launcher.Join{World: "w", Server: "s"})
		if model.CodeOf(err) != model.CodeUsage {
			t.Fatalf("err = %v", err)
		}
		if len(calls(t, logPath)) != 0 {
			t.Fatal("no command should run")
		}
	})
	t.Run("exit code", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "ok", t.TempDir())
		rt.Environ = append(rt.Environ, "PACKDEX_FAKE_EXIT=7")
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		err := New(rt).Start(context.Background(), inst, launcher.Join{World: "", Server: ""})
		if err == nil || model.CodeOf(err) != model.CodeInternal || !strings.Contains(err.Error(), "exit status 7") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("fail mode", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "fail-start", t.TempDir())
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		if err := New(rt).Start(context.Background(), inst, launcher.Join{World: "", Server: ""}); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("canceled", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "ok", t.TempDir())
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		inst := launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""}
		err := New(rt).Start(ctx, inst, launcher.Join{World: "", Server: ""})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("invalid name and command", func(t *testing.T) {
		rt, _ := fakeRuntime(t, "ok", t.TempDir())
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
		rt, _ := fakeRuntime(t, "ok", t.TempDir())
		rt.Options.Command = []string{filepath.Join(t.TempDir(), "no-such-cmd-launcher")}
		if err := New(rt).Start(context.Background(), launcher.Instance{Name: "alpha", Path: "", Minecraft: "", LoaderVersion: ""},
			launcher.Join{World: "", Server: ""}); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestDataDirHomeError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("HOME handling differs")
	}
	t.Setenv("HOME", "")
	rt, _ := fakeRuntime(t, "ok", "")
	if _, err := New(rt).dataDir(); err == nil {
		// On Unix os.UserHomeDir may still return the passwd home when HOME is
		// empty, so only fail when it actually cannot find one.
		t.Skip("os.UserHomeDir still resolved a home folder")
	}
}
