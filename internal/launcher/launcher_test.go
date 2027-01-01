package launcher

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/testenv"
)

func TestMain(m *testing.M) {
	testenv.FastChildren()
	base := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if strings.HasPrefix(base, "fake-launcher") {
		os.Exit(fakeMain(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeMain(args []string) int {
	if raw := os.Getenv("FAKE_EXIT"); raw != "" {
		code, err := strconv.Atoi(raw)
		if err != nil {
			return 2
		}
		return code
	}
	for _, arg := range args {
		fmt.Printf("arg:%s\n", arg)
	}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if name == "KEEP" || slices.ContainsFunc(secretVars, func(secret string) bool { return strings.EqualFold(secret, name) }) {
			fmt.Printf("env:%s\n", entry)
		}
	}
	return 0
}

func fakeProgram(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(self) // #nosec G304 -- this test binary
	if err != nil {
		t.Fatal(err)
	}
	name := "fake-launcher"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, binary, 0o700); err != nil { // #nosec G306 G703 -- a test program
		t.Fatal(err)
	}
	return path
}

func TestRunCommand(t *testing.T) {
	fake := fakeProgram(t)
	var out strings.Builder
	env := []string{testenv.GORACE(), "KEEP=1"}
	for _, name := range secretVars {
		env = append(env, name+"=sentinel")
	}
	rt := Runtime{
		Options: Options{}, Environ: env,
		Stdin: nil, Stdout: &out, Stderr: &out,
	}
	if err := RunCommand(context.Background(), rt, []string{fake, "hello world", "--flag", "a;b"}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"arg:hello world", "arg:--flag", "arg:a;b", "env:KEEP=1"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q: %s", want, got)
		}
	}
	for _, secret := range append([]string{"sentinel"}, secretVars...) {
		if strings.Contains(got, secret) {
			t.Errorf("output holds %q: %s", secret, got)
		}
	}
	rt.Environ = append(os.Environ(), "FAKE_EXIT=3")
	err := RunCommand(context.Background(), rt, []string{fake})
	if model.CodeOf(err) != model.CodeInternal || !strings.Contains(err.Error(), "cannot run") {
		t.Fatalf("failure: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := RunCommand(ctx, rt, []string{fake}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}

	if err := RunCommand(context.Background(), rt, nil); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("empty args: %v", err)
	}
	if err := RunCommand(context.Background(), rt, []string{""}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("empty program: %v", err)
	}
}

func TestCheckCommandAndOptions(t *testing.T) {
	for _, cmd := range [][]string{nil, {}, {""}, {"a", ""}, {"a\x00b"}, {"a\nb"}} {
		if err := CheckCommand(cmd); model.CodeOf(err) != model.CodeUsage {
			t.Errorf("CheckCommand(%q) = %v", cmd, err)
		}
	}
	if err := CheckCommand([]string{"flatpak", "run", "org.prismlauncher.PrismLauncher"}); err != nil {
		t.Fatal(err)
	}
	opts := Options{Command: []string{"my-launcher", "--x"}, Dir: ""}
	got, err := Command(opts, "prismlauncher")
	if err != nil || !slices.Equal(got, []string{"my-launcher", "--x"}) {
		t.Fatalf("Command = %v, %v", got, err)
	}
	got[0] = "changed"
	if opts.Command[0] != "my-launcher" {
		t.Error("Command returned the caller's slice")
	}
	got, err = Command(Options{}, "prismlauncher")
	if err != nil || !slices.Equal(got, []string{"prismlauncher"}) {
		t.Fatalf("default = %v, %v", got, err)
	}
}

func TestCleanEnv(t *testing.T) {
	base := []string{"PATH=/bin", "KEEP=1"}
	for _, name := range secretVars {
		base = append(base, name+"=sentinel")
	}
	base = append(base, "gItHuB_tOkEn=case-variant")
	got := CleanEnv(base)
	if !slices.Equal(got, []string{"PATH=/bin", "KEEP=1"}) {
		t.Fatalf("CleanEnv = %q", got)
	}
	if CleanEnv(nil) == nil {
		t.Error("CleanEnv(nil) is nil, which would inherit everything")
	}
}

func TestParseNameAndInstance(t *testing.T) {
	for _, name := range model.LauncherNames() {
		got, err := ParseName(string(name))
		if err != nil || got != name {
			t.Errorf("ParseName(%s) = %v, %v", name, got, err)
		}
	}
	if _, err := ParseName("other"); model.CodeOf(err) != model.CodeUsage {
		var got *model.Error
		if !errors.As(err, &got) || !strings.Contains(got.Hint, "prism") {
			t.Errorf("unknown: %v", err)
		}
	}
	for _, good := range []string{"pack", "my-pack_2", "a b"} {
		if err := CheckInstanceName(good); err != nil {
			t.Errorf("CheckInstanceName(%q) = %v", good, err)
		}
	}
	for _, bad := range []string{"", ".", "..", "a/b", `a\b`, "a\x00b", strings.Repeat("x", 300)} {
		if err := CheckInstanceName(bad); model.CodeOf(err) != model.CodeUsage {
			t.Errorf("CheckInstanceName(%q) = %v", bad, err)
		}
	}
}

func TestRegistry(t *testing.T) {
	reg := NewRegistry()
	if len(reg.Names()) != 0 {
		t.Fatal("empty registry has names")
	}
	factory := func(Runtime) Launcher { return nil }
	reg.Register(model.LauncherPandora, factory)
	reg.Register(model.LauncherPrism, factory)
	got, ok := reg.Lookup(model.LauncherPrism)
	if !ok || got == nil {
		t.Fatal("Lookup prism failed")
	}
	if _, ok := reg.Lookup(model.LauncherCmdLauncher); ok {
		t.Fatal("Lookup found an unregistered launcher")
	}
	if names := reg.Names(); !slices.Equal(names, []model.LauncherName{model.LauncherPrism, model.LauncherPandora}) {
		t.Fatalf("Names = %v", names)
	}
	var zero Registry
	zero.Register(model.LauncherCmdLauncher, factory)
	if _, ok := zero.Lookup(model.LauncherCmdLauncher); !ok {
		t.Fatal("zero Registry.Register failed")
	}
}

func TestDataDir(t *testing.T) {
	custom := t.TempDir()
	got, err := DataDir(model.LauncherPrism, Options{Dir: custom})
	if err != nil || got != custom {
		t.Fatalf("custom: %q %v", got, err)
	}
	if _, err := DataDir(model.LauncherPrism, Options{Dir: "relative"}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("relative: %v", err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", home)
	t.Setenv("APPDATA", home)
	got, err = DataDir(model.LauncherPrism, Options{})
	if err != nil {
		t.Fatal(err)
	}
	switch runtime.GOOS {
	case "windows":
		if got != filepath.Join(home, "PrismLauncher") {
			t.Errorf("prism = %s", got)
		}
	case "darwin":
		if got != filepath.Join(home, "Library", "Application Support", "PrismLauncher") {
			t.Errorf("prism = %s", got)
		}
	default:
		if got != filepath.Join(home, "PrismLauncher") {
			t.Errorf("prism = %s", got)
		}
	}
	for name, folder := range map[model.LauncherName]string{
		model.LauncherPrism: "PrismLauncher", model.LauncherPandora: "PandoraLauncher",
	} {
		got, err := DefaultDataDir(name)
		if err != nil || !strings.HasSuffix(filepath.ToSlash(got), "/"+folder) {
			t.Errorf("DefaultDataDir(%s) = %s, %v", name, got, err)
		}
	}
	if got, err := DefaultDataDir(model.LauncherCmdLauncher); err != nil || !strings.Contains(filepath.ToSlash(got), "minecraft") {
		t.Errorf("DefaultDataDir(cmd-launcher) = %s, %v", got, err)
	}
}
