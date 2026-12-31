package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
)

func sizes(memory, minMemory int, flags ...string) model.JavaSettings {
	return model.JavaSettings{Memory: memory, MinMemory: minMemory, Flags: flags}
}

// javaIn is how an instance with one switch for both sizes holds s.
func javaIn(s model.JavaSettings) launcher.JavaState {
	if s.Memory == 0 && s.MinMemory == 0 {
		return launcher.JavaState{Settings: s}
	}
	s = launcher.FillMemory(s)
	return launcher.JavaState{Settings: s, Default: launcher.MemoryDefaults(s), Shared: true}
}

// alone is the same without a shared switch, as in cmd-launcher.
func alone(s model.JavaSettings) launcher.JavaState {
	state := javaIn(s)
	state.Shared = false
	return state
}

func TestPlanJava(t *testing.T) {
	zgc := "-XX:+UseZGC"
	var none model.JavaSettings
	noFlags := model.JavaSettings{Flags: []string{}}
	for name, c := range map[string]struct {
		want, last     model.JavaSettings
		now            launcher.JavaState
		target, record model.JavaSettings
		changes        bool
		kept           []javaField
	}{
		"nothing set leaves the user's settings": {want: none, now: javaIn(sizes(2048, 1024, zgc)), target: sizes(2048, 1024, zgc)},
		"first write":                            {want: sizes(10240, 512, zgc), target: sizes(10240, 512, zgc), record: sizes(10240, 512, zgc), changes: true},
		"empty flags are written":                {want: noFlags, target: noFlags, record: noFlags, changes: true},
		"second time":                            {want: sizes(10240, 0, zgc), last: sizes(10240, 0, zgc), now: javaIn(sizes(10240, 0, zgc)), target: sizes(10240, 0, zgc), record: sizes(10240, 0, zgc)},
		"adopt equal":                            {want: sizes(10240, 1024), now: javaIn(sizes(10240, 1024)), target: sizes(10240, 1024), record: sizes(10240, 1024)},
		"pack changed":                           {want: sizes(8192, 0), last: sizes(10240, 0), now: javaIn(sizes(10240, 0)), target: sizes(8192, 0), record: sizes(8192, 0), changes: true},
		"user's without a record":                {want: sizes(10240, 0), now: javaIn(sizes(6144, 0)), target: sizes(6144, 512), kept: []javaField{javaMemory}},
		"the default maximum the user chose":     {want: sizes(10240, 0), now: javaIn(sizes(4096, 0)), target: sizes(4096, 512), kept: []javaField{javaMemory}},
		"one field is the user's": {want: sizes(10240, 0, zgc), last: sizes(8192, 0, zgc), now: javaIn(sizes(6144, 0, zgc)),
			target: sizes(6144, 0, zgc), record: sizes(8192, 0, zgc), kept: []javaField{javaMemory}},
		"flags are the user's, memory is not": {want: sizes(10240, 0, zgc), last: sizes(8192, 0, zgc), now: javaIn(sizes(8192, 0, "-Dx=y")),
			target: sizes(10240, 0, "-Dx=y"), record: sizes(10240, 0, zgc), changes: true, kept: []javaField{javaFlags}},
		"user has only flags":  {want: sizes(10240, 0), now: javaIn(sizes(0, 0, zgc)), target: sizes(10240, 0, zgc), record: sizes(10240, 0), changes: true},
		"user switched it off": {want: sizes(10240, 0), last: sizes(10240, 0), record: sizes(10240, 0), kept: []javaField{javaMemory}},
		"a new field does not switch it on again": {want: sizes(10240, 1024), last: sizes(10240, 0), record: sizes(10240, 0),
			kept: []javaField{javaMemory, javaMinMemory}},
		"user came back to the pack's value": {want: sizes(8192, 0), last: sizes(10240, 0), now: javaIn(sizes(8192, 0)), target: sizes(8192, 0), record: sizes(8192, 0)},
		"removed":                            {want: none, last: sizes(10240, 0, zgc), now: javaIn(sizes(10240, 0, zgc)), target: none, changes: true},
		"removed but edited":                 {want: none, last: sizes(10240, 0), now: javaIn(sizes(6144, 0)), target: sizes(6144, 0)},
		"removed, minimum edited":            {want: none, last: sizes(10240, 0), now: javaIn(sizes(10240, 2048)), target: sizes(0, 2048), changes: true},
		"memory removed":                     {want: sizes(0, 1024), last: sizes(10240, 1024), now: javaIn(sizes(10240, 1024)), target: sizes(0, 1024), record: sizes(0, 1024), changes: true},
		"minimum added later":                {want: sizes(10240, 1024), last: sizes(10240, 0), now: javaIn(sizes(10240, 0)), target: sizes(10240, 1024), record: sizes(10240, 1024), changes: true},
		"the user's pair with one equal size is not adopted": {want: sizes(10240, 1024), now: javaIn(sizes(10240, 512)),
			target: sizes(10240, 512), kept: []javaField{javaMinMemory}},
		"a size that does not fit the user's": {want: sizes(1024, 0), last: sizes(10240, 0), now: javaIn(sizes(10240, 2048)),
			target: sizes(10240, 2048), record: sizes(10240, 0), kept: []javaField{javaMemory}},
		"defaults without a switch are nobody's": {want: sizes(10240, 0), now: alone(sizes(4096, 512)), target: sizes(10240, 0), record: sizes(10240, 0), changes: true},
		"user went back to a default":            {want: sizes(10240, 0), last: sizes(10240, 0), now: alone(sizes(4096, 512)), target: sizes(4096, 0), record: sizes(10240, 0), kept: []javaField{javaMemory}},
	} {
		t.Run(name, func(t *testing.T) {
			got := planJava(c.want, c.last, c.now)
			// An unset size and the default that fills it are the same to a launcher.
			if !javaIn(got.target).Settings.Equal(javaIn(c.target).Settings) || !got.record.Equal(c.record) ||
				got.changes() != c.changes || !slices.Equal(got.kept, c.kept) {
				t.Fatalf("got %+v", got)
			}
			if c.now.Shared || !got.changes() {
				return
			}
			// Doing it again changes nothing.
			again := planJava(c.want, got.record, javaIn(got.target))
			if again.changes() || !again.record.Equal(got.record) || !slices.Equal(again.kept, got.kept) {
				t.Fatalf("again: %+v", again)
			}
		})
	}
}

// TestPlanJavaSettles tries many combinations: whatever happens, a second run
// changes nothing, and a kept field keeps its value.
func TestPlanJavaSettles(t *testing.T) {
	var all []model.JavaSettings
	for _, memory := range []int{0, 256, 4096, 10240} {
		for _, minMemory := range []int{0, 256, 512, 2048} {
			if memory == 0 || minMemory <= memory {
				all = append(all, sizes(memory, minMemory))
			}
		}
	}
	for _, want := range all {
		for _, last := range all {
			for _, have := range all {
				for _, now := range []launcher.JavaState{javaIn(have), alone(have)} {
					plan := planJava(want, last, now)
					for _, f := range plan.kept {
						if !f.same(plan.target, now.Settings) {
							t.Fatalf("want %+v last %+v now %+v: %+v", want, last, now, plan)
						}
					}
					next := javaIn(plan.target)
					next.Shared = now.Shared && next.Shared
					if !plan.changes() {
						next = now
					}
					if again := planJava(want, plan.record, next); again.changes() || !again.record.Equal(plan.record) {
						t.Fatalf("want %+v last %+v now %+v:\n%+v\n%+v", want, last, now, plan, again)
					}
				}
			}
		}
	}
}

func setPackJava(t *testing.T, s launcherSetup, memory string, flags ...string) {
	t.Helper()
	if _, _, err := s.d.JavaSet(JavaSetRequest{Dir: s.pack, Side: model.SideClient, Memory: &memory, Flags: flags, SetFlags: true}); err != nil {
		t.Fatal(err)
	}
}

func javaRecord(t *testing.T, s launcherSetup) model.JavaSettings {
	t.Helper()
	local, err := install.ReadLocal(s.pack)
	if err != nil {
		t.Fatal(err)
	}
	return local.Launcher.GetJava()
}

func play(t *testing.T, s launcherSetup) (PlayResult, []model.Warning) {
	t.Helper()
	s.fake.calls = nil
	res, warnings, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
	if err != nil || !res.Started {
		t.Fatalf("%+v %v", res, err)
	}
	return res, warnings
}

func managedSetup(t *testing.T) launcherSetup {
	t.Helper()
	s := newLauncherSetup(t, &install.Launcher{Name: "prism", Instance: "inst", Managed: true})
	setPackJava(t, s, "10G", "-XX:+UseZGC")
	return s
}

func TestPlayAppliesJava(t *testing.T) {
	s := managedSetup(t)
	res, warnings := play(t, s)
	want := sizes(10240, 0, "-XX:+UseZGC")
	if len(warnings) != 0 || !res.Java.Updated || res.Java.Memory != "10G" || res.Java.Flags == nil ||
		!s.fake.java.Settings.Equal(launcher.FillMemory(want)) || !javaRecord(t, s).Equal(want) {
		t.Fatalf("%+v %+v %+v", res.Java, warnings, s.fake.java)
	}
	if order := s.fake.calls; !slices.Equal(order, []string{"instances", "running", "java", "setjava", "start"}) {
		t.Fatalf("calls = %v", order)
	}

	// Playing again writes nothing.
	path := filepath.Join(s.pack, ".packdex", "local.toml")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	res, warnings = play(t, s)
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatalf("local.toml was written again: %v", err)
	}
	if len(warnings) != 0 || res.Java.Updated || res.Java.Memory != "10G" || slices.Contains(s.fake.calls, "setjava") {
		t.Fatalf("%+v %+v %v", res.Java, warnings, s.fake.calls)
	}

	// The user changes the memory in the launcher, the pack changes its flags.
	s.fake.java = javaIn(sizes(6144, 0, "-XX:+UseZGC"))
	setPackJava(t, s, "10G", "-XX:+UseG1GC")
	res, warnings = play(t, s)
	if len(warnings) != 1 || warnings[0].Code != WarnJavaKept || !slices.Equal(warnings[0].Entries, []string{"memory"}) ||
		!strings.Contains(warnings[0].Message, "memory is 6G, not 10G") || !strings.Contains(warnings[0].Message, "packdex java set --local") {
		t.Fatalf("%+v", warnings)
	}
	if res.Java.Memory != "" || !res.Java.Updated || s.fake.java.Settings.Memory != 6144 || s.fake.java.Settings.Flags[0] != "-XX:+UseG1GC" {
		t.Fatalf("%+v %+v", res.Java, s.fake.java)
	}
	// Storing the value locally ends the warning.
	memory := "6G"
	if _, _, err := s.d.JavaSet(JavaSetRequest{Dir: s.pack, Side: model.SideClient, Local: true, Memory: &memory}); err != nil {
		t.Fatal(err)
	}
	if _, warnings = play(t, s); len(warnings) != 0 || !javaRecord(t, s).Equal(sizes(6144, 0, "-XX:+UseG1GC")) {
		t.Fatalf("%+v", warnings)
	}

	// Removing the settings switches them off and drops the record.
	for _, local := range []bool{true, false} {
		if _, _, err := s.d.JavaUnset(s.pack, model.SideClient, local); err != nil {
			t.Fatal(err)
		}
	}
	res, warnings = play(t, s)
	if len(warnings) != 0 || !slices.Equal(res.Java.Removed, []string{"memory", "flags"}) || !s.fake.java.Settings.IsZero() || !javaRecord(t, s).IsZero() {
		t.Fatalf("%+v %+v %+v", res.Java, warnings, s.fake.java)
	}
	if play(t, s); slices.Contains(s.fake.calls, "setjava") {
		t.Fatal("changed an instance that has nothing to do with the pack")
	}
}

func TestPlayJavaFlagsStayPrivate(t *testing.T) {
	s := managedSetup(t)
	s.fake.java = javaIn(sizes(0, 0, "-Dtoken=s3cret"))
	_, warnings := play(t, s)
	data, err := json.Marshal(warnings)
	if err != nil || len(warnings) != 1 || strings.Contains(string(data), "s3cret") {
		t.Fatalf("%s %v", data, err)
	}
}

func TestPlayJavaUnmanaged(t *testing.T) {
	s := newLauncherSetup(t, linked())
	setPackJava(t, s, "10G", "-XX:+UseZGC")
	res, warnings := play(t, s)
	if len(warnings) != 1 || warnings[0].Code != WarnJavaKept || !strings.Contains(warnings[0].Message, "did not create") ||
		res.Java.Updated || slices.Contains(s.fake.calls, "setjava") || !javaRecord(t, s).IsZero() {
		t.Fatalf("%+v %+v %v", res.Java, warnings, s.fake.calls)
	}
	s.fake.java = javaIn(sizes(10240, 0, "-XX:+UseZGC"))
	if res, warnings = play(t, s); len(warnings) != 0 || res.Java.Memory != "10G" || !javaRecord(t, s).IsZero() {
		t.Fatalf("%+v %+v", res.Java, warnings)
	}
}

func TestPlayJavaFailures(t *testing.T) {
	t.Run("launcher open", func(t *testing.T) {
		s := managedSetup(t)
		s.fake.setJavaErr = &model.Error{Code: model.CodeConflict, Message: "Prism is open", Hint: "Quit Prism"}
		res, warnings := play(t, s)
		if len(warnings) != 1 || warnings[0].Code != WarnJavaNotApplied || !strings.Contains(warnings[0].Message, "Quit Prism") ||
			res.Java.Updated || res.Java.Memory != "" || !javaRecord(t, s).IsZero() {
			t.Fatalf("%+v %+v", res.Java, warnings)
		}
		s.fake.setJavaErr = nil
		if res, warnings = play(t, s); len(warnings) != 0 || !res.Java.Updated {
			t.Fatalf("%+v %+v", res.Java, warnings)
		}
	})
	t.Run("unreadable instance", func(t *testing.T) {
		s := managedSetup(t)
		s.fake.javaErr = errors.New("broken")
		if _, warnings := play(t, s); len(warnings) != 1 || warnings[0].Code != WarnJavaNotApplied {
			t.Fatalf("%+v", warnings)
		}
	})
	t.Run("a later step fails", func(t *testing.T) {
		s := managedSetup(t)
		s.fake.startErr = errors.New("boom")
		if _, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack}); !errors.Is(err, s.fake.startErr) {
			t.Fatal(err)
		}
		if !javaRecord(t, s).Equal(sizes(10240, 0, "-XX:+UseZGC")) {
			t.Fatal("the record does not hold what was written")
		}
	})
	t.Run("cancelled right after writing", func(t *testing.T) {
		s := managedSetup(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		s.fake.onSetJava = cancel
		if _, _, err := s.d.Play(ctx, PlayRequest{WorkDir: s.pack}); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if javaRecord(t, s).IsZero() || slices.Contains(s.fake.calls, "start") {
			t.Fatalf("%v", s.fake.calls)
		}
	})
	t.Run("cancelled while writing", func(t *testing.T) {
		s := managedSetup(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		s.fake.onSetJava, s.fake.setJavaErr = cancel, context.Canceled
		if _, _, err := s.d.Play(ctx, PlayRequest{WorkDir: s.pack}); !errors.Is(err, context.Canceled) || !javaRecord(t, s).IsZero() {
			t.Fatal(err)
		}
	})
	t.Run("pack and local settings that do not fit", func(t *testing.T) {
		s := managedSetup(t)
		local, err := install.ReadLocal(s.pack)
		if err != nil {
			t.Fatal(err)
		}
		if err := install.WriteLocal(s.pack, local.SetJava(model.SideClient, sizes(0, 20480))); err != nil {
			t.Fatal(err)
		}
		_, _, err = s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack})
		wantCode(t, err, model.CodeManifestInvalid)
		_, _, err = s.d.LauncherCreate(context.Background(), LauncherCreateRequest{WorkDir: s.pack, Launcher: "prism", Instance: "new"})
		wantCode(t, err, model.CodeManifestInvalid)
		if slices.Contains(s.fake.calls, "create") || slices.Contains(s.fake.calls, "start") {
			t.Fatalf("%v", s.fake.calls)
		}
		_, warnings, err := s.d.LauncherLink(context.Background(), LauncherLinkRequest{WorkDir: s.pack, Launcher: "prism", Instance: "inst"})
		if err != nil || len(warnings) != 1 || warnings[0].Code != WarnJavaNotApplied {
			t.Fatalf("%+v %v", warnings, err)
		}
	})
}

func TestPlayFrozenAppliesJava(t *testing.T) {
	s := managedSetup(t)
	play(t, s)
	setPackJava(t, s, "8G")
	res, _, err := s.d.Play(context.Background(), PlayRequest{WorkDir: s.pack, Frozen: true})
	if err != nil || !res.Java.Updated || s.fake.java.Settings.Memory != 8192 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestLauncherLinkJava(t *testing.T) {
	s := managedSetup(t)
	play(t, s)
	link := func(instance string) []model.Warning {
		t.Helper()
		s.fake.calls = nil
		_, warnings, err := s.d.LauncherLink(context.Background(), LauncherLinkRequest{WorkDir: s.pack, Launcher: "prism", Instance: instance})
		if err != nil || slices.Contains(s.fake.calls, "setjava") {
			t.Fatalf("%v %v", s.fake.calls, err)
		}
		return warnings
	}
	if warnings := link("inst"); len(warnings) != 0 || javaRecord(t, s).IsZero() {
		t.Fatalf("the same instance lost its record: %+v", warnings)
	}
	s.fake.java = javaIn(sizes(2048, 0))
	if warnings := link("inst"); len(warnings) != 1 || !slices.Equal(warnings[0].Entries, []string{"memory", "flags"}) {
		t.Fatalf("%+v", warnings)
	}
	s.fake.instances = append(s.fake.instances, launcher.Instance{Name: "two", Path: s.game, Minecraft: "1.21.1", LoaderVersion: "21.1.200"})
	if warnings := link("two"); len(warnings) != 1 || warnings[0].Code != WarnJavaKept || !javaRecord(t, s).IsZero() {
		t.Fatalf("another instance got the record: %+v", warnings)
	}
	s.fake.javaErr = errors.New("broken")
	if warnings := link("two"); len(warnings) != 1 || warnings[0].Code != WarnJavaNotApplied {
		t.Fatalf("%+v", warnings)
	}
	if _, _, err := s.d.JavaUnset(s.pack, model.SideClient, false); err != nil {
		t.Fatal(err)
	}
	if warnings := link("two"); len(warnings) != 0 {
		t.Fatalf("%+v", warnings)
	}
}

func TestLauncherCreateJava(t *testing.T) {
	s := managedSetup(t)
	s.fake.createPath = s.game
	create := func(name string) (LauncherLinkResult, []model.Warning) {
		t.Helper()
		s.fake.java = launcher.JavaState{}
		res, warnings, err := s.d.LauncherCreate(context.Background(), LauncherCreateRequest{WorkDir: s.pack, Launcher: "prism", Instance: name})
		if err != nil || res.Java == nil {
			t.Fatalf("%+v %v", res, err)
		}
		return res, warnings
	}
	if res, warnings := create("a"); len(warnings) != 0 || !res.Java.Updated || javaRecord(t, s).Memory != 10240 {
		t.Fatalf("%+v %+v", res.Java, warnings)
	}
	s.fake.setJavaErr = errors.New("busy")
	if res, warnings := create("b"); len(warnings) != 1 || res.Java.Updated || !javaRecord(t, s).IsZero() {
		t.Fatalf("%+v %+v", res.Java, warnings)
	}
}
