package app

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/game"
	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/java"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/server"
)

func TestPlayOwnAndAgainWithoutNetwork(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	res, err := s.play(s.request(""))
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(s.folder(), ".packdex", "game.log")
	if res.Launcher != "packdex" || res.Instance != "" || res.Path != s.folder() || !res.Managed || !res.Started || !res.Changed ||
		res.Minecraft != "1.21.1" || res.Loader != "neoforge" || res.LoaderVersion != "21.1.200" ||
		res.Game == nil || res.Game.Player != "Steve" || res.Game.Log != log || res.Game.PID <= 1 ||
		res.Game.ExitCode == nil || *res.Game.ExitCode != 0 || res.Game.Stopped == nil || *res.Game.Stopped ||
		!res.Java.Estimated || res.Java.Memory == "" {
		t.Fatalf("result %+v %+v", res, res.Game)
	}
	args := s.seen()
	if !slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "-Xmx") }) ||
		!slices.Contains(args, "Steve") || slices.Contains(args, "--world") || slices.Contains(args, "--server") {
		t.Errorf("arguments %q", args)
	}
	for _, want := range []string{
		"reading Mojang's data for Minecraft 1.21.1", "getting Minecraft 1.21.1 (2 files, 0 MB)",
		"getting the sounds and textures of Minecraft 1.21.1 (1 files, 0 MB)", "installing NeoForge 21.1.200",
		"its output goes to " + log,
	} {
		if !s.said(want) {
			t.Errorf("no %q in %q", want, s.messages)
		}
	}
	if ok, err := server.EULAAccepted(s.gameDir); !ok || err != nil {
		t.Errorf("the yes was not remembered: %v %v", ok, err)
	}

	// Everything again, without any network and without the flag: also with a new
	// game folder of the pack, whose mod is in the cache.
	s.services.down = true
	before := s.services.requests()
	for _, wipe := range []bool{false, true} {
		if wipe {
			if err := os.RemoveAll(s.folder()); err != nil {
				t.Fatal(err)
			}
		}
		q := s.request("")
		q.AcceptEULA, q.World, q.Frozen = false, "my world", wipe
		res, err := s.play(q)
		if err != nil || !res.Started || res.Changed != wipe {
			t.Fatalf("wiped %v: %+v %v", wipe, res, err)
		}
		if args := s.seen(); !slices.Contains(args, "my world") {
			t.Errorf("arguments %q", args)
		}
		if s.said("getting") || s.said("installing") {
			t.Errorf("messages %q", s.messages)
		}
	}
	if s.services.requests() != before {
		t.Errorf("requests %q", s.services.asked[before:])
	}
}

func TestPlayOwnPrepare(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	s.config.PlayerName = "" // no player is needed to prepare
	q := s.request("")
	q.Prepare = true
	res, err := s.play(q)
	if err != nil || res.Started || res.Game != nil || res.Path != s.folder() {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(s.folder(), "game.seen")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the game was started", err)
	}
	s.services.down = true
	before := s.services.requests()
	q = s.request("")
	q.Player, q.Server = "Alex", "example.org:25565"
	if res, err = s.play(q); err != nil || res.Game.Player != "Alex" {
		t.Fatalf("%+v %v", res, err)
	}
	if args := s.seen(); !slices.Contains(args, "example.org:25565") || !slices.Contains(args, "Alex") {
		t.Errorf("arguments %q", args)
	}
	if s.services.requests() != before {
		t.Errorf("requests %q", s.services.asked[before:])
	}
}

func TestPlayOwnEarlyFailures(t *testing.T) {
	fabric := "format = 1\nname = \"T\"\nversion = \"1\"\nminecraft = \"1.21.1\"\n[loader]\nname = \"fabric\"\nversion = \"0.16.9\"\n"
	asked := errors.New("asked")
	for name, c := range map[string]struct {
		manifest string
		edit     func(*playSetup, *Deps, *PlayRequest)
		code     model.Code
		hint     string
	}{
		"world and server": {playManifest, func(_ *playSetup, _ *Deps, q *PlayRequest) { q.World, q.Server = "w", "s" }, model.CodeUsage, "one of them"},
		"loader":           {fabric, func(*playSetup, *Deps, *PlayRequest) {}, model.CodeUsage, "launcher link"},
		"system":           {playManifest, func(_ *playSetup, d *Deps, _ *PlayRequest) { d.gameOS = "windows" }, model.CodeUsage, "launcher link"},
		"no name": {playManifest, func(_ *playSetup, d *Deps, _ *PlayRequest) { d.Config.PlayerName = "" }, model.CodeUsage,
			"packdex config set player_name <name>, or give --player"},
		"bad name":  {playManifest, func(_ *playSetup, _ *Deps, q *PlayRequest) { q.Player = "no way" }, model.CodeUsage, "3 to 16"},
		"no folder": {playManifest, func(_ *playSetup, d *Deps, _ *PlayRequest) { d.GameDir = "" }, model.CodeInternal, "XDG_DATA_HOME"},
		"eula":      {playManifest, func(_ *playSetup, _ *Deps, q *PlayRequest) { q.AcceptEULA = false }, model.CodeEULA, "--accept-eula"},
		"eula refused": {playManifest, func(_ *playSetup, _ *Deps, q *PlayRequest) {
			q.AcceptEULA = false
			q.Confirm = func(context.Context, string) (bool, error) { return false, nil }
		}, model.CodeEULA, "--accept-eula"},
		"eula interrupted": {playManifest, func(_ *playSetup, _ *Deps, q *PlayRequest) {
			q.AcceptEULA = false
			q.Confirm = func(context.Context, string) (bool, error) { return false, asked }
		}, model.CodeInternal, ""},
		"frozen": {playManifest, func(_ *playSetup, _ *Deps, q *PlayRequest) { q.Frozen = true }, model.CodeLockStale, ""},
		"other launcher": {playManifest, func(_ *playSetup, _ *Deps, q *PlayRequest) { q.Launcher = "prism" }, model.CodeUsage,
			"packdex launcher link"},
		"settings": {playManifest + "[java.client]\nmin_memory = \"4G\"\n", func(s *playSetup, _ *Deps, _ *PlayRequest) {
			if err := install.WriteLocal(s.pack, install.Local{Format: 1}.SetJava(model.SideClient,
				model.JavaSettings{Memory: 1024, MinMemory: 0, Flags: nil})); err != nil {
				s.t.Fatal(err)
			}
		}, model.CodeManifestInvalid, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := newPlaySetup(t, c.manifest, "")
			d, q := s.deps(), s.request("")
			c.edit(s, d, &q)
			res, _, err := d.Play(context.Background(), q)
			if model.CodeOf(err) != c.code || res.Started {
				t.Fatalf("got %v (%s)", err, model.CodeOf(err))
			}
			if c.hint != "" {
				wantHint(t, err, c.hint)
			}
			if s.services.requests() != 0 {
				t.Errorf("requests %q", s.services.asked)
			}
			for _, path := range []string{s.gameDir, filepath.Join(s.pack, "run"), filepath.Join(s.pack, "packdex.lock")} {
				if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("%s exists: %v", path, err)
				}
			}
		})
	}
}

func TestPlayOwnEULA(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	// A pack cannot accept it: not with a file of its own in the game folder.
	writeTest(t, filepath.Join(s.pack, "files", "client", "eula.txt"), []byte("eula=true\n"), 0o600)
	writeTest(t, filepath.Join(s.folder(), "eula.txt"), []byte("eula=true\n"), 0o600)
	q := s.request("")
	q.AcceptEULA = false
	if _, err := s.play(q); model.CodeOf(err) != model.CodeEULA {
		t.Fatal(err)
	}
	// config.toml accepts it, and that is not noted elsewhere.
	s.config.AcceptEULA, q.Prepare = true, true
	if _, err := s.play(q); err != nil {
		t.Fatal(err)
	}
	if ok, _ := server.EULAAccepted(s.gameDir); ok {
		t.Error("the config's answer was copied")
	}
	// An answered question is remembered.
	s.config.AcceptEULA = false
	asked := 0
	q.Confirm = func(_ context.Context, url string) (bool, error) {
		asked++
		return url == server.EULAURL, nil
	}
	for range 2 {
		if _, err := s.play(q); err != nil {
			t.Fatal(err)
		}
	}
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
}

func TestPlayOwnBadEnd(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	for mode, code := range map[string]int{"crash": 3, "report": 0, "exit": 4} {
		res, err := s.play(s.request(mode))
		var e *model.Error
		if !errors.As(err, &e) || e.Code != model.CodeGameFailed || !res.Started || res.Game == nil || *res.Game.ExitCode != code {
			t.Fatalf("%s: %+v %v", mode, res, err)
		}
		if !strings.Contains(e.Message, res.Game.Log) || !strings.Contains(e.Message, "up") || strings.ContainsRune(e.Message, 0x1b) {
			t.Errorf("%s: message %q", mode, e.Message)
		}
		if mode == "exit" {
			if res.Game.CrashReport != "" || !strings.Contains(e.Message, "exit code 4") {
				t.Errorf("%+v %q", res.Game, e.Message)
			}
			continue
		}
		report := filepath.Join(s.folder(), "crash-reports", "crash-client.txt")
		if res.Game.CrashReport != report || !strings.Contains(e.Message, report) || len(res.Game.Reasons) == 0 ||
			!slices.Equal(e.Entries, res.Game.Reasons) {
			t.Errorf("%s: %+v %q %q", mode, res.Game, e.Message, e.Entries)
		}
		if err := os.RemoveAll(filepath.Join(s.folder(), "crash-reports")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPlayOwnInterrupted(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q := s.request("hang")
	q.Progress = func(e Event) {
		if e.Stage == StageLaunch {
			cancel()
		}
	}
	res, _, err := s.deps().Play(ctx, q)
	if err != nil || !res.Started || res.Game.Stopped == nil || !*res.Game.Stopped || res.Game.ExitCode == nil {
		t.Fatalf("%+v %v", res.Game, err)
	}
	if status, err := game.StatusOf(s.folder()); err != nil || status.Running {
		t.Errorf("status %+v %v", status, err)
	}
}

func TestPlayOwnDetachedKeepsOthersOut(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	q := s.request("hang")
	q.Detach = true
	res, err := s.play(q)
	if err != nil || !res.Started || res.Game.ExitCode != nil || res.Game.Stopped != nil {
		t.Fatalf("%+v %v", res, err)
	}
	status, err := game.StatusOf(s.folder())
	if err != nil || !status.Running || status.PID != res.Game.PID {
		t.Fatalf("status %+v %v", status, err)
	}
	before := s.services.requests()
	if _, err := s.play(s.request("")); model.CodeOf(err) != model.CodeConflict {
		t.Errorf("a second game: %v", err)
	}
	install := InstallRequest{
		WorkDir: s.pack, Source: "", To: "", Ref: "", Side: model.SideClient, Frozen: false, Overwrite: false, Force: false,
		DryRun: false, Progress: nil,
	}
	if _, _, err := s.deps().Install(context.Background(), install); model.CodeOf(err) != model.CodeConflict {
		t.Errorf("install: %v", err)
	}
	install.DryRun = true
	if _, _, err := s.deps().Install(context.Background(), install); err != nil {
		t.Errorf("dry run: %v", err)
	}
	if s.services.requests() != before {
		t.Errorf("requests %q", s.services.asked[before:])
	}
}

func TestPlayOwnJava(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	missing := &model.Error{Code: model.CodeJavaMissing, Message: "none", Hint: "", Entries: nil, Err: nil}
	other := errors.New("broken")
	for _, c := range []struct {
		found java.Java
		err   error
		want  string
	}{
		{java.Java{Path: "/java", Major: 25, Version: "25.0.1"}, nil, "needs Java 21, but only Java 25.0.1 was found"},
		{java.Java{Path: "", Major: 0, Version: ""}, missing, "needs Java 21, but no Java 21 was found"},
		{java.Java{Path: "", Major: 0, Version: ""}, other, "broken"},
	} {
		d := s.deps()
		d.findJava = func(context.Context, java.Query) (java.Java, []model.Warning, error) { return c.found, nil, c.err }
		res, _, err := d.Play(context.Background(), s.request(""))
		if err == nil || res.Started || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%v, want %q", err, c.want)
		}
		if c.err != other {
			if model.CodeOf(err) != model.CodeJavaMissing {
				t.Errorf("code %s", model.CodeOf(err))
			}
			wantHint(t, err, "java_paths")
		}
	}
}

func TestPlayOwnSettings(t *testing.T) {
	s := newPlaySetup(t, playManifest+"[java.client]\nmemory = \"3G\"\nmin_memory = \"1G\"\nflags = [\"-XX:+UseZGC\"]\n", "")
	res, err := s.play(s.request(""))
	if err != nil || res.Java.Estimated || res.Java.Memory != "3G" {
		t.Fatalf("%+v %v", res.Java, err)
	}
	if args := s.seen(); !slices.Equal(args[:3], []string{"-Xms1024M", "-Xmx3072M", "-XX:+UseZGC"}) {
		t.Errorf("arguments %q", args)
	}
}

func TestPlayOwnMissingMods(t *testing.T) {
	s := newPlaySetup(t, playManifest, "nothere")
	res, err := s.play(s.request(""))
	if model.CodeOf(err) != model.CodeConflict || res.Started {
		t.Fatalf("%v", err)
	}
	if _, err := os.Lstat(s.gameDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	} else if _, err := os.Stat(filepath.Join(s.gameDir, "ready")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the game was prepared", err)
	}
	q := s.request("")
	q.IgnoreMissingMods = true
	d := s.deps()
	res, warnings, err := d.Play(context.Background(), q)
	if err != nil || !res.Started || !slices.ContainsFunc(warnings, func(w model.Warning) bool { return w.Code == "mod_missing" }) {
		t.Fatalf("%+v %v %v", res, warnings, err)
	}
}

// A linked pack can still be played by packdex, and only then takes its flags.
func TestPlayOwnOfLinkedPack(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	if err := install.WriteLocal(s.pack, install.Local{Format: 1, Launcher: linked()}); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*PlayRequest){
		func(q *PlayRequest) { q.AcceptEULA = true },
		func(q *PlayRequest) { q.Prepare = true },
		func(q *PlayRequest) { q.Detach = true },
		func(q *PlayRequest) { q.Player = "Alex" },
		func(q *PlayRequest) { q.Launcher = "pandora" },
	} {
		q := s.request("")
		q.AcceptEULA = false
		edit(&q)
		if _, err := s.play(q); model.CodeOf(err) != model.CodeUsage {
			t.Errorf("%+v: %v", q, err)
		}
	}
	q := s.request("")
	q.Launcher = "packdex"
	if res, err := s.play(q); err != nil || res.Launcher != "packdex" || res.Game == nil {
		t.Fatalf("%+v %v", res, err)
	}
}
