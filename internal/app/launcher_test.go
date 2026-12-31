package app

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/resolve"
	"github.com/rigerc/packdex/internal/userconfig"
)

type fakeLauncher struct {
	name         model.LauncherName
	instances    []launcher.Instance
	instancesErr error
	running      launcher.RunState
	runningErr   error
	createErr    error
	setErr       error
	startErr     error
	createPath   string
	startCheck   func(launcher.Instance)
	java         launcher.JavaState
	global       int // the launcher's own maximum heap, 0 when unknown
	javaErr      error
	setJavaErr   error
	onSetJava    func()
	calls        []string
	created      []launcher.Spec
	set          []launcher.Spec
	setInstances []launcher.Instance
	joins        []launcher.Join
}

func (f *fakeLauncher) Name() model.LauncherName { return f.name }

func (f *fakeLauncher) Instances(context.Context) ([]launcher.Instance, error) {
	f.calls = append(f.calls, "instances")
	if f.instancesErr != nil {
		return nil, f.instancesErr
	}
	return slices.Clone(f.instances), nil
}

func (f *fakeLauncher) Create(_ context.Context, s launcher.Spec) (launcher.Instance, error) {
	f.calls = append(f.calls, "create")
	f.created = append(f.created, s)
	if f.createErr != nil {
		return launcher.Instance{}, f.createErr
	}
	path := f.createPath
	if path == "" {
		path = filepath.Join(s.Name, "minecraft")
	}
	return launcher.Instance{Name: s.Name, Path: path, Minecraft: s.Minecraft, Loader: s.Loader, LoaderVersion: s.LoaderVersion}, nil
}

func (f *fakeLauncher) SetVersions(_ context.Context, i launcher.Instance, s launcher.Spec) error {
	f.calls = append(f.calls, "set")
	f.set = append(f.set, s)
	f.setInstances = append(f.setInstances, i)
	if f.setErr != nil {
		return f.setErr
	}
	for n := range f.instances {
		if f.instances[n].Name == i.Name {
			f.instances[n].Minecraft, f.instances[n].Loader, f.instances[n].LoaderVersion = s.Minecraft, s.Loader, s.LoaderVersion
		}
	}
	return nil
}

func (f *fakeLauncher) Java(context.Context, launcher.Instance) (launcher.JavaState, error) {
	f.calls = append(f.calls, "java")
	state := f.java
	state.Maximum = cmp.Or(state.Settings.Memory, f.global)
	return state, f.javaErr
}

// SetJava behaves like Pandora: both sizes share a switch.
func (f *fakeLauncher) SetJava(_ context.Context, _ launcher.Instance, s model.JavaSettings) error {
	f.calls = append(f.calls, "setjava")
	if f.onSetJava != nil {
		f.onSetJava()
	}
	if f.setJavaErr != nil {
		return f.setJavaErr
	}
	f.java = javaIn(s)
	return nil
}

func (f *fakeLauncher) Running(context.Context, launcher.Instance) (launcher.RunState, error) {
	f.calls = append(f.calls, "running")
	if f.runningErr != nil {
		return launcher.RunningUnknown, f.runningErr
	}
	return f.running, nil
}

func (f *fakeLauncher) Start(_ context.Context, i launcher.Instance, j launcher.Join) error {
	f.calls = append(f.calls, "start")
	f.joins = append(f.joins, j)
	if f.startCheck != nil {
		f.startCheck(i)
	}
	return f.startErr
}

type launcherSetup struct {
	d    *Deps
	pack string
	game string
	fake *fakeLauncher
}

func newLauncherSetup(t *testing.T, local *install.Launcher) launcherSetup {
	t.Helper()
	pack := t.TempDir()
	if err := os.WriteFile(filepath.Join(pack, "packdex.toml"),
		[]byte("format = 1\nname = \"T\"\nversion = \"1\"\nminecraft = \"1.21.1\"\n[loader]\nname = \"neoforge\"\nversion = \"21.1.200\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pack, "files", "client"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pack, "files", "client", "hello.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if local != nil {
		if err := install.WriteLocal(pack, install.Local{Format: 1, Launcher: local}); err != nil {
			t.Fatal(err)
		}
	}
	game := filepath.Join(t.TempDir(), "game")
	if err := os.MkdirAll(game, 0o750); err != nil {
		t.Fatal(err)
	}
	fake := &fakeLauncher{
		name:      model.LauncherPrism,
		instances: []launcher.Instance{{Name: "inst", Path: game, Minecraft: "1.21.1", LoaderVersion: "21.1.200"}},
	}
	cfg := userconfig.Config{
		Format: 1, Catalog: "direct", CacheDir: t.TempDir(), Concurrency: 1,
		Credentials: userconfig.Credentials{}, JavaPaths: nil, AcceptEULA: false,
	}
	d, err := NewDeps("test", cfg, "", Endpoints{})
	if err != nil {
		t.Fatal(err)
	}
	reg := launcher.NewRegistry()
	reg.Register(model.LauncherPrism, func(launcher.Runtime) launcher.Launcher { return fake })
	d.launchers = reg
	return launcherSetup{d: d, pack: pack, game: game, fake: fake}
}

func linked() *install.Launcher {
	return &install.Launcher{Name: "prism", Instance: "inst"}
}

// wantHint checks the hint of the one *model.Error a command returns.
func wantHint(t *testing.T, err error, text string) {
	t.Helper()
	var got *model.Error
	if !errors.As(err, &got) {
		t.Fatalf("error is %T, not a *model.Error", err)
	}
	if !strings.Contains(got.Hint, text) {
		t.Errorf("hint = %q, want it to mention %q", got.Hint, text)
	}
}

func TestPlayNoLink(t *testing.T) {
	s := newLauncherSetup(t, nil)
	res, warnings, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
	if model.CodeOf(err) != model.CodeUsage {
		wantHint(t, err, "packdex launcher link")
		t.Fatalf("got %+v %+v %v", res, warnings, err)
	}
	if len(s.fake.calls) != 0 || res.Started {
		t.Fatalf("calls = %v", s.fake.calls)
	}
	if _, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack, World: "w", Server: "s"}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("world and server: %v", err)
	}
	outside := t.TempDir()
	if _, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: outside}); model.CodeOf(err) != model.CodePackNotFound {
		t.Fatalf("no pack: %v", err)
	}
}

func TestPlayRunning(t *testing.T) {
	t.Run("running is refused", func(t *testing.T) {
		s := newLauncherSetup(t, linked())
		s.fake.running = launcher.RunningYes
		res, warnings, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		wantCode(t, err, model.CodeConflict)
		if !strings.Contains(err.Error(), "running") || res.Started || len(warnings) != 0 {
			t.Fatalf("res=%+v warnings=%+v err=%v", res, warnings, err)
		}
		if slices.Contains(s.fake.calls, "start") {
			t.Fatal("started a running instance")
		}
		if _, statErr := os.Stat(filepath.Join(s.game, "hello.txt")); !os.IsNotExist(statErr) {
			t.Fatalf("installed into a running instance: %v", statErr)
		}
	})
	t.Run("unknown warns and continues", func(t *testing.T) {
		s := newLauncherSetup(t, linked())
		s.fake.running = launcher.RunningUnknown
		res, warnings, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		if err != nil {
			t.Fatal(err)
		}
		if len(warnings) != 1 || warnings[0].Code != WarnLauncherRunningUnknown {
			t.Fatalf("warnings = %+v", warnings)
		}
		if !res.Started || !res.Changed || res.Path != s.game || res.Instance != "inst" ||
			res.Launcher != "prism" || res.Minecraft != "1.21.1" || res.LoaderVersion != "21.1.200" || len(res.Actions) == 0 {
			t.Fatalf("res = %+v", res)
		}
		if data, err := os.ReadFile(filepath.Join(s.game, "hello.txt")); err != nil || string(data) != "hello" {
			t.Fatalf("game folder: %q %v", data, err)
		}
		if want := []string{"instances", "running", "java", "start"}; !slices.Equal(s.fake.calls, want) {
			t.Fatalf("calls = %v, want %v", s.fake.calls, want)
		}
		if !slices.ContainsFunc(s.fake.calls, func(c string) bool { return c == "start" }) {
			t.Fatal("not started")
		}
	})
	t.Run("error checking running warns", func(t *testing.T) {
		s := newLauncherSetup(t, linked())
		s.fake.runningErr = errors.New("unsupported")
		res, warnings, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		if err != nil || !res.Started || len(warnings) != 1 || warnings[0].Code != WarnLauncherRunningUnknown {
			t.Fatalf("res=%+v warnings=%+v err=%v", res, warnings, err)
		}
	})
	t.Run("not running has no warning", func(t *testing.T) {
		s := newLauncherSetup(t, linked())
		s.fake.running = launcher.RunningNo
		_, warnings, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		if err != nil || len(warnings) != 0 {
			t.Fatalf("warnings=%+v err=%v", warnings, err)
		}
	})
}

func TestPlayVersionMismatch(t *testing.T) {
	t.Run("unmanaged is refused with versions", func(t *testing.T) {
		s := newLauncherSetup(t, linked())
		s.fake.instances[0].Minecraft, s.fake.instances[0].LoaderVersion = "1.20.1", "21.1.1"
		res, warnings, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		wantCode(t, err, model.CodeConflict)
		for _, text := range []string{"1.20.1", "21.1.1", "1.21.1", "21.1.200", "Minecraft", "NeoForge"} {
			if !strings.Contains(err.Error(), text) {
				t.Errorf("error lacks %q: %v", text, err)
			}
		}
		wantHint(t, err, "launcher create")
		if res.Started || len(warnings) != 0 || slices.Contains(s.fake.calls, "start") || slices.Contains(s.fake.calls, "set") {
			t.Fatalf("res=%+v calls=%v", res, s.fake.calls)
		}
		if _, statErr := os.Stat(filepath.Join(s.game, "hello.txt")); !os.IsNotExist(statErr) {
			t.Fatal("installed after version refusal")
		}
	})
	t.Run("unmanaged with another loader", func(t *testing.T) {
		s := newLauncherSetup(t, linked())
		s.fake.instances[0].Loader = "fabric"
		_, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		wantCode(t, err, model.CodeConflict)
		if !strings.Contains(err.Error(), "Fabric 21.1.200") || !strings.Contains(err.Error(), "NeoForge 21.1.200") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("unmanaged unknown versions", func(t *testing.T) {
		s := newLauncherSetup(t, linked())
		s.fake.instances[0].Minecraft, s.fake.instances[0].LoaderVersion = "", ""
		_, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		wantCode(t, err, model.CodeConflict)
		if !strings.Contains(err.Error(), "(unknown)") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("managed is updated", func(t *testing.T) {
		s := newLauncherSetup(t, &install.Launcher{Name: "prism", Instance: "inst", Managed: true})
		s.fake.instances[0].Minecraft, s.fake.instances[0].LoaderVersion = "1.20.1", "21.1.1"
		res, warnings, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		if err != nil || len(warnings) != 0 {
			t.Fatalf("warnings=%+v err=%v", warnings, err)
		}
		if !res.Updated || !res.Managed || !res.Started || res.Minecraft != "1.21.1" || res.LoaderVersion != "21.1.200" {
			t.Fatalf("res = %+v", res)
		}
		if len(s.fake.set) != 1 || s.fake.set[0] != (launcher.Spec{Name: "inst", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.200"}) ||
			len(s.fake.setInstances) != 1 || s.fake.setInstances[0].Path != s.game {
			t.Fatalf("set = %+v %+v", s.fake.set, s.fake.setInstances)
		}
		pos := func(name string) int { return slices.Index(s.fake.calls, name) }
		if pos("running") >= pos("set") || pos("set") >= pos("start") {
			t.Fatalf("calls = %v", s.fake.calls)
		}
		if _, err := os.Stat(filepath.Join(s.game, "hello.txt")); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("managed with unknown versions updates", func(t *testing.T) {
		s := newLauncherSetup(t, &install.Launcher{Name: "prism", Instance: "inst", Managed: true})
		s.fake.instances[0].Minecraft, s.fake.instances[0].LoaderVersion = "", ""
		res, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		if err != nil || !res.Updated || len(s.fake.set) != 1 {
			t.Fatalf("res=%+v set=%+v err=%v", res, s.fake.set, err)
		}
	})
	t.Run("update failure stops", func(t *testing.T) {
		s := newLauncherSetup(t, &install.Launcher{Name: "prism", Instance: "inst", Managed: true})
		s.fake.instances[0].Minecraft = "1.20.1"
		s.fake.setErr = errors.New("cannot write")
		_, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		if !errors.Is(err, s.fake.setErr) {
			t.Fatalf("err = %v", err)
		}
		if slices.Contains(s.fake.calls, "start") {
			t.Fatal("started after failed update")
		}
	})
	t.Run("frozen stale lock stops before changing the instance", func(t *testing.T) {
		s := newLauncherSetup(t, &install.Launcher{Name: "prism", Instance: "inst", Managed: true})
		old := &lock.Lock{Minecraft: "1.20.1", Loader: model.Loader{Name: model.LoaderNeoForge, Version: "47.1.106"}, Entries: map[string]lock.Entry{}}
		data, err := lock.Encode(old)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.pack, lock.Filename), data, 0o600); err != nil {
			t.Fatal(err)
		}
		s.fake.instances[0].Minecraft, s.fake.instances[0].LoaderVersion = "1.20.1", "47.1.106"
		_, _, err = s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack, Frozen: true})
		wantCode(t, err, model.CodeLockStale)
		if slices.Contains(s.fake.calls, "set") || slices.Contains(s.fake.calls, "start") {
			t.Fatalf("calls = %v", s.fake.calls)
		}
	})
	t.Run("stale lock uses the manifest versions", func(t *testing.T) {
		s := newLauncherSetup(t, &install.Launcher{Name: "prism", Instance: "inst", Managed: true})
		old := &lock.Lock{Minecraft: "1.20.1", Loader: model.Loader{Name: model.LoaderNeoForge, Version: "47.1.106"}, Entries: map[string]lock.Entry{}}
		data, err := lock.Encode(old)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.pack, lock.Filename), data, 0o600); err != nil {
			t.Fatal(err)
		}
		s.fake.instances[0].Minecraft, s.fake.instances[0].LoaderVersion = "1.20.1", "47.1.106"
		res, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Updated || len(s.fake.set) != 1 || s.fake.set[0].Minecraft != "1.21.1" || s.fake.set[0].LoaderVersion != "21.1.200" {
			t.Fatalf("res=%+v set=%+v", res, s.fake.set)
		}
		p, err := OpenPack(s.pack)
		if err != nil {
			t.Fatal(err)
		}
		if p.Lock.Minecraft != "1.21.1" || p.Lock.Loader.Version != "21.1.200" {
			t.Fatalf("lock not updated: %+v", p.Lock)
		}
	})
}

func TestPlayMissingMods(t *testing.T) {
	setup := func(t *testing.T, side model.Side) launcherSetup {
		t.Helper()
		s := newLauncherSetup(t, linked())
		jarPath := filepath.Join(t.TempDir(), "addon.jar")
		if err := os.WriteFile(jarPath, needyJar(t, "addon", "gone", "[2,)"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.d.Add(context.Background(), s.pack, AddOptions{Refs: []string{jarPath}, Side: side}); err != nil {
			t.Fatal(err)
		}
		return s
	}
	t.Run("refused before the game starts", func(t *testing.T) {
		s := setup(t, "")
		res, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		wantCode(t, err, model.CodeConflict)
		wantHint(t, err, "--ignore-missing-mods")
		if !strings.Contains(err.Error(), `"gone"`) || res.Started || slices.Contains(s.fake.calls, "start") {
			t.Fatalf("res=%+v calls=%v err=%v", res, s.fake.calls, err)
		}
	})
	t.Run("ignored with a warning", func(t *testing.T) {
		s := setup(t, "")
		res, warnings, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack, IgnoreMissingMods: true})
		if err != nil || !res.Started || len(warnings) != 1 || warnings[0].Code != resolve.WarnModMissing {
			t.Fatalf("res=%+v warnings=%+v err=%v", res, warnings, err)
		}
	})
	t.Run("a problem of the server side does not matter", func(t *testing.T) {
		s := setup(t, model.SideServer)
		if res, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack}); err != nil || !res.Started {
			t.Fatalf("res=%+v err=%v", res, err)
		}
	})
}

func TestPlayInstallAndStart(t *testing.T) {
	t.Run("world join and installed before start", func(t *testing.T) {
		s := newLauncherSetup(t, linked())
		s.fake.running = launcher.RunningNo
		seen := false
		s.fake.startCheck = func(i launcher.Instance) {
			if data, err := os.ReadFile(filepath.Join(i.Path, "hello.txt")); err == nil && string(data) == "hello" {
				seen = true
			}
		}
		res, warnings, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack, World: "my world"})
		if err != nil || len(warnings) != 0 || !seen {
			t.Fatalf("seen=%v warnings=%+v err=%v", seen, warnings, err)
		}
		if !res.Started || len(s.fake.joins) != 1 || s.fake.joins[0] != (launcher.Join{World: "my world", Server: ""}) {
			t.Fatalf("res=%+v joins=%+v", res, s.fake.joins)
		}
	})
	t.Run("server join", func(t *testing.T) {
		s := newLauncherSetup(t, linked())
		_, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack, Server: "example.org:25565"})
		if err != nil || len(s.fake.joins) != 1 || s.fake.joins[0].Server != "example.org:25565" {
			t.Fatalf("joins=%+v err=%v", s.fake.joins, err)
		}
	})
	t.Run("start failure", func(t *testing.T) {
		s := newLauncherSetup(t, linked())
		s.fake.startErr = errors.New("boom")
		res, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		if !errors.Is(err, s.fake.startErr) || res.Started {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		if _, statErr := os.Stat(filepath.Join(s.game, "hello.txt")); statErr != nil {
			t.Fatal("install did not finish before start failed")
		}
	})
	t.Run("missing instance", func(t *testing.T) {
		s := newLauncherSetup(t, linked())
		s.fake.instances = nil
		_, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		wantCode(t, err, model.CodeNotFound)
		wantHint(t, err, "launcher list prism")
		if slices.Contains(s.fake.calls, "running") {
			t.Fatalf("err=%v calls=%v", err, s.fake.calls)
		}
	})
	t.Run("unavailable launcher", func(t *testing.T) {
		s := newLauncherSetup(t, &install.Launcher{Name: "pandora", Instance: "inst"})
		_, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		wantCode(t, err, model.CodeUsage)
		if !strings.Contains(err.Error(), "not available") || len(s.fake.calls) != 0 {
			t.Fatalf("err=%v calls=%v", err, s.fake.calls)
		}
	})
	t.Run("install failure does not start", func(t *testing.T) {
		s := newLauncherSetup(t, linked())
		s.fake.instances[0].Path = s.pack
		_, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		if err == nil || slices.Contains(s.fake.calls, "start") {
			t.Fatalf("err=%v calls=%v", err, s.fake.calls)
		}
	})
}

func TestLauncherList(t *testing.T) {
	s := newLauncherSetup(t, linked())
	s.fake.instances = append(s.fake.instances, launcher.Instance{
		Name: "two", Path: "/games/two", Minecraft: "1.20.1", LoaderVersion: "21.1.1",
	})
	res, err := s.d.LauncherList(context.Background(), LauncherListRequest{WorkDir: s.pack})
	if err != nil {
		t.Fatal(err)
	}
	if res.Launcher != "prism" || len(res.Instances) != 2 || !res.Instances[0].Linked || res.Instances[1].Linked ||
		res.Instances[1].Minecraft != "1.20.1" || res.Instances[1].LoaderVersion != "21.1.1" {
		t.Fatalf("res = %+v", res)
	}

	// Outside a pack, prism is the default and nothing is linked.
	outside := t.TempDir()
	res, err = s.d.LauncherList(context.Background(), LauncherListRequest{WorkDir: outside})
	if err != nil || res.Launcher != "prism" || len(res.Instances) != 2 || res.Instances[0].Linked {
		t.Fatalf("outside pack: %+v %v", res, err)
	}
	// An explicit name wins over the link.
	res, err = s.d.LauncherList(context.Background(), LauncherListRequest{WorkDir: s.pack, Launcher: "prism"})
	if err != nil || res.Launcher != "prism" {
		t.Fatalf("explicit: %+v %v", res, err)
	}
	if _, err := s.d.LauncherList(context.Background(), LauncherListRequest{WorkDir: s.pack, Launcher: "other"}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("unknown launcher: %v", err)
	}
	if _, err := s.d.LauncherList(context.Background(), LauncherListRequest{WorkDir: s.pack, Launcher: "pandora"}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("unavailable launcher: %v", err)
	}
	s.fake.instancesErr = errors.New("cannot read")
	if _, err := s.d.LauncherList(context.Background(), LauncherListRequest{WorkDir: s.pack}); !errors.Is(err, s.fake.instancesErr) {
		t.Fatalf("adapter error: %v", err)
	}

	// A pack linked to another launcher defaults to that launcher.
	other := newLauncherSetup(t, &install.Launcher{Name: "pandora", Instance: "inst"})
	if _, err := other.d.LauncherList(context.Background(), LauncherListRequest{WorkDir: other.pack}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("linked unavailable launcher: %v", err)
	}
	// A pack with no local.toml still defaults to prism.
	plain := newLauncherSetup(t, nil)
	res, err = plain.d.LauncherList(context.Background(), LauncherListRequest{WorkDir: plain.pack})
	if err != nil || res.Launcher != "prism" {
		t.Fatalf("plain pack: %+v %v", res, err)
	}
}

func TestLauncherLink(t *testing.T) {
	s := newLauncherSetup(t, nil)
	client, server := t.TempDir(), t.TempDir()
	if err := install.WriteLocal(s.pack, install.Local{Format: 1, Client: client, Server: server}); err != nil {
		t.Fatal(err)
	}
	s.fake.instances = append(s.fake.instances, launcher.Instance{
		Name: "two", Path: "/games/two", Minecraft: "1.20.1", LoaderVersion: "21.1.1",
	})
	res, _, err := s.d.LauncherLink(context.Background(), LauncherLinkRequest{WorkDir: s.pack, Launcher: "prism", Instance: "inst"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Launcher != "prism" || res.Instance != "inst" || res.Path != s.game || res.Managed ||
		res.Minecraft != "1.21.1" || res.LoaderVersion != "21.1.200" {
		t.Fatalf("res = %+v", res)
	}
	local, err := install.ReadLocal(s.pack)
	if err != nil || local.Launcher == nil || local.Launcher.Name != "prism" || local.Launcher.Instance != "inst" ||
		local.Launcher.Managed || local.Client != client || local.Server != server {
		t.Fatalf("local = %+v %v", local, err)
	}

	// Relinking the same managed instance keeps the managed flag; another
	// instance is unmanaged.
	local.Launcher.Managed = true
	if err := install.WriteLocal(s.pack, local); err != nil {
		t.Fatal(err)
	}
	res, _, err = s.d.LauncherLink(context.Background(), LauncherLinkRequest{WorkDir: s.pack, Launcher: "prism", Instance: "inst"})
	if err != nil || !res.Managed {
		t.Fatalf("relink same: %+v %v", res, err)
	}
	res, _, err = s.d.LauncherLink(context.Background(), LauncherLinkRequest{WorkDir: s.pack, Launcher: "prism", Instance: "two"})
	if err != nil || res.Managed || res.Instance != "two" {
		t.Fatalf("relink other: %+v %v", res, err)
	}

	// Refusals.
	_, _, err = s.d.LauncherLink(context.Background(), LauncherLinkRequest{WorkDir: s.pack, Launcher: "prism", Instance: "missing"})
	wantCode(t, err, model.CodeNotFound)
	wantHint(t, err, "launcher list prism")
	for name, q := range map[string]LauncherLinkRequest{
		"bad instance": {WorkDir: s.pack, Launcher: "prism", Instance: "a/b"},
		"unknown":      {WorkDir: s.pack, Launcher: "other", Instance: "inst"},
		"empty":        {WorkDir: s.pack, Launcher: "", Instance: "inst"},
		"pandora":      {WorkDir: s.pack, Launcher: "pandora", Instance: "inst"},
	} {
		if _, _, err := s.d.LauncherLink(context.Background(), q); model.CodeOf(err) != model.CodeUsage {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := s.d.LauncherLink(context.Background(), LauncherLinkRequest{WorkDir: t.TempDir(), Launcher: "prism", Instance: "inst"}); model.CodeOf(err) != model.CodePackNotFound {
		t.Errorf("no pack: %v", err)
	}
	s.fake.instancesErr = errors.New("cannot list")
	if _, _, err := s.d.LauncherLink(context.Background(), LauncherLinkRequest{WorkDir: s.pack, Launcher: "prism", Instance: "inst"}); !errors.Is(err, s.fake.instancesErr) {
		t.Errorf("adapter error: %v", err)
	}
}

func TestLauncherCreate(t *testing.T) {
	s := newLauncherSetup(t, nil)
	client, server := t.TempDir(), t.TempDir()
	if err := install.WriteLocal(s.pack, install.Local{Format: 1, Client: client, Server: server}); err != nil {
		t.Fatal(err)
	}
	s.fake.createPath = s.game
	res, _, err := s.d.LauncherCreate(context.Background(), LauncherCreateRequest{WorkDir: s.pack, Launcher: "prism", Instance: "new-pack"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Launcher != "prism" || res.Instance != "new-pack" || res.Path != s.game || !res.Managed ||
		res.Minecraft != "1.21.1" || res.LoaderVersion != "21.1.200" {
		t.Fatalf("res = %+v", res)
	}
	if len(s.fake.created) != 1 || s.fake.created[0] != (launcher.Spec{Name: "new-pack", Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.200"}) {
		t.Fatalf("created = %+v", s.fake.created)
	}
	local, err := install.ReadLocal(s.pack)
	if err != nil || local.Launcher == nil || local.Launcher.Name != "prism" || local.Launcher.Instance != "new-pack" ||
		!local.Launcher.Managed || local.Client != client || local.Server != server {
		t.Fatalf("local = %+v %v", local, err)
	}

	// A refused creation leaves the link alone.
	conflict := &model.Error{Code: model.CodeConflict, Message: "exists", Hint: "", Entries: nil, Err: nil}
	s.fake.createErr = conflict
	_, _, err = s.d.LauncherCreate(context.Background(), LauncherCreateRequest{WorkDir: s.pack, Launcher: "prism", Instance: "taken"})
	if err != conflict {
		t.Fatalf("err = %v", err)
	}
	local, err = install.ReadLocal(s.pack)
	if err != nil || local.Launcher.Instance != "new-pack" {
		t.Fatalf("local changed on failure: %+v %v", local, err)
	}

	for name, q := range map[string]LauncherCreateRequest{
		"bad instance": {WorkDir: s.pack, Launcher: "prism", Instance: "a/b"},
		"empty":        {WorkDir: s.pack, Launcher: "", Instance: "x"},
		"unknown":      {WorkDir: s.pack, Launcher: "other", Instance: "x"},
		"pandora":      {WorkDir: s.pack, Launcher: "pandora", Instance: "x"},
	} {
		if _, _, err := s.d.LauncherCreate(context.Background(), q); model.CodeOf(err) != model.CodeUsage {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := s.d.LauncherCreate(context.Background(), LauncherCreateRequest{WorkDir: t.TempDir(), Launcher: "prism", Instance: "x"}); model.CodeOf(err) != model.CodePackNotFound {
		t.Errorf("no pack: %v", err)
	}
}

func TestLauncherRuntimeOptions(t *testing.T) {
	s := newLauncherSetup(t, linked())
	s.d.Config.Launchers = map[string]userconfig.LauncherConfig{
		"prism": {Command: []string{"flatpak", "run", "org.prismlauncher.PrismLauncher"}, Dir: "/data/prism"},
	}
	var gotRuntime launcher.Runtime
	reg := launcher.NewRegistry()
	reg.Register(model.LauncherPrism, func(rt launcher.Runtime) launcher.Launcher {
		gotRuntime = rt
		return s.fake
	})
	s.d.launchers = reg
	var out, errOut bytes.Buffer
	in := strings.NewReader("input\n")
	_, _, err := s.d.Play(context.Background(), PlayRequest{
		WorkDir: s.pack, Environ: []string{"KEEP=1"},
		Streams: LauncherStreams{Stdin: in, Stdout: &out, Stderr: &errOut},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gotRuntime.Options.Command, []string{"flatpak", "run", "org.prismlauncher.PrismLauncher"}) ||
		gotRuntime.Options.Dir != "/data/prism" || !slices.Equal(gotRuntime.Environ, []string{"KEEP=1"}) ||
		gotRuntime.Stdin != in || gotRuntime.Stdout != &out || gotRuntime.Stderr != &errOut {
		t.Fatalf("runtime = %+v", gotRuntime)
	}
}

func TestDefaultLauncherRegistry(t *testing.T) {
	s := newLauncherSetup(t, linked())
	s.d.launchers = nil
	data := t.TempDir()
	instDir := filepath.Join(data, "instances", "inst")
	if err := os.MkdirAll(filepath.Join(instDir, "minecraft"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(instDir, "mmc-pack.json"),
		[]byte(`{"components":[{"uid":"net.minecraft","version":"1.21.1"},{"uid":"net.neoforged","version":"21.1.200"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s.d.Config.Launchers = map[string]userconfig.LauncherConfig{"prism": {Dir: data}}
	res, err := s.d.LauncherList(context.Background(), LauncherListRequest{WorkDir: s.pack})
	if err != nil || len(res.Instances) != 1 || res.Instances[0].Path != filepath.Join(instDir, "minecraft") ||
		res.Instances[0].Minecraft != "1.21.1" || !res.Instances[0].Linked {
		t.Fatalf("res = %+v %v", res, err)
	}
}
