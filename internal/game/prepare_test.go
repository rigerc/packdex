package game

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/rigerc/packdex/internal/java"
	"github.com/rigerc/packdex/internal/model"
)

func mustPrepare(t *testing.T, q PrepareQuery) Version {
	t.Helper()
	version, found, err := Prepare(t.Context(), q)
	if err != nil {
		var e *model.Error
		if errors.As(err, &e) {
			t.Fatalf("Prepare: %v\n%s", err, e.Hint)
		}
		t.Fatalf("Prepare: %v", err)
	}
	if found.Major != version.JavaMajor || found.Path == "" {
		t.Errorf("Java = %+v", found)
	}
	return version
}

// wantCode wants Prepare to fail with a code, and returns the hint.
func wantCode(t *testing.T, q PrepareQuery, code model.Code) string {
	t.Helper()
	_, _, err := Prepare(t.Context(), q)
	var e *model.Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("Prepare = %v (%s), want code %s", err, model.CodeOf(err), code)
	}
	return e.Hint
}

func values(args []Argument) []string {
	var out []string
	for _, a := range args {
		out = append(out, a.Values...)
	}
	return out
}

func TestPrepare(t *testing.T) {
	t.Parallel()
	w := newWorld(t, newSpec("1.21.1", "21.1.219"))
	var mu sync.Mutex
	var reports []PrepareProgress
	q := w.query("ok")
	q.Progress = func(p PrepareProgress) {
		mu.Lock()
		defer mu.Unlock()
		reports = append(reports, p)
	}
	v := mustPrepare(t, q)

	var urls struct {
		AssetIndex struct{ SHA1 string }
	}
	if err := json.Unmarshal(w.server.bodies[versionURL], &urls); err != nil {
		t.Fatal(err)
	}
	indexName := "17-" + urls.AssetIndex.SHA1[:12]
	if v.ID != "neoforge-21.1.219" || v.Minecraft != "1.21.1" || v.Type != "release" || v.MainClass != "cpw.mods.Launch" ||
		v.JavaMajor != 21 || v.AssetIndex != indexName || v.Libraries != w.path("libraries") || v.Assets != w.path("assets") {
		t.Errorf("version = %+v", v)
	}
	want := []string{
		w.path("libraries/b/shared/2/shared-2.jar"), w.path("libraries/b/loader/1/loader-1.jar"),
		w.path("libraries/b/unnamed/1/unnamed-1.jar"), w.path("libraries/a/plain/1/plain-1.jar"),
		w.path("versions/neoforge-21.1.219/neoforge-21.1.219.jar"),
	}
	if !slices.Equal(v.Classpath, want) {
		t.Errorf("classpath = %q, want %q", v.Classpath, want)
	}
	if got := values(v.JVM); !slices.Equal(got, []string{"-Dmojang", "-XstartOnFirstThread", "-Dloader"}) {
		t.Errorf("JVM = %q", got)
	}
	if got := values(v.Game); !slices.Equal(got, []string{"--username", "${auth_player_name}", "--demo", "--fml"}) {
		t.Errorf("game = %q", got)
	}
	selected, err := Select(v.JVM, q.System, nil, nil)
	if err != nil || !slices.Equal(selected, []string{"-Dmojang", "-Dloader"}) {
		t.Errorf("selected = %q, %v", selected, err)
	}
	for _, rel := range []string{
		"assets/indexes/" + indexName + ".json", "assets/objects/" + sum1("sound")[:2] + "/" + sum1("sound"),
		"libraries/net/minecraft/client/1/client-1-patched.jar",
		"ready/neoforge-21.1.219.json", "versions/1.21.1/1.21.1.json",
	} {
		if _, err := os.Stat(w.path(rel)); err != nil {
			t.Error(err)
		}
	}
	plain, err1 := os.Stat(w.path("versions/1.21.1/1.21.1.jar"))
	named, err2 := os.Stat(w.path("versions/neoforge-21.1.219/neoforge-21.1.219.jar"))
	if err1 != nil || err2 != nil || !os.SameFile(plain, named) {
		t.Error("the profile's jar is not a link to the client jar", err1, err2)
	}
	if w.server.count(macURL) != 0 || w.server.count(assetURL("sound")) != 1 {
		t.Errorf("requests = %q", w.server.requests)
	}
	if got := w.installs(); !slices.Equal(got, []string{"--install-client"}) {
		t.Errorf("installer runs = %q", got)
	}
	var stages []PrepareStage
	var libraries PrepareProgress
	for _, p := range reports {
		stages = append(stages, p.Stage)
		if p.Stage == PrepareLibraries {
			libraries = p
		}
	}
	wantStages := []PrepareStage{PrepareData, PrepareJava, PrepareLibraries, PrepareAssets, PrepareLoader}
	if got := slices.Compact(stages); !slices.Equal(got, wantStages) {
		t.Errorf("stages = %q", got)
	}
	index, err := os.Stat(w.path("assets/indexes/" + indexName + ".json"))
	if err != nil {
		t.Fatal(err)
	}
	size := int64(len("client jar")+len("plain")+len("old shared")) + index.Size()
	if libraries.Done != 4 || libraries.Total != 4 || libraries.Bytes != size || libraries.TotalBytes != size {
		t.Errorf("last report of libraries = %+v", libraries)
	}
}

func TestPreparedNeedsNoNetwork(t *testing.T) {
	t.Parallel()
	w := newWorld(t, newSpec("1.21.1", "21.1.219"))
	first := mustPrepare(t, w.query("ok"))
	w.server.down = true
	before := w.server.count("")
	for _, offline := range []bool{false, true} {
		q := w.query("fail")
		q.Offline = offline
		q.Progress = func(p PrepareProgress) { t.Errorf("progress %+v", p) }
		second := mustPrepare(t, q)
		if !slices.Equal(second.Classpath, first.Classpath) || !slices.Equal(values(second.JVM), values(first.JVM)) ||
			second.MainClass != first.MainClass || second.ID != first.ID || second.AssetIndex != first.AssetIndex {
			t.Errorf("second = %+v, first %+v", second, first)
		}
		if _, err := Select(second.Game, q.System, nil, map[string]string{"auth_player_name": "a"}); err != nil {
			t.Error(err)
		}
	}
	if w.server.count("") != before || len(w.installs()) != 1 {
		t.Errorf("%d requests and %d installer runs", w.server.count("")-before, len(w.installs()))
	}
	// Java is still asked for, and its error is the answer.
	q := w.query("ok")
	missing := &model.Error{Code: model.CodeJavaMissing, Message: "no Java", Hint: "", Entries: nil, Err: nil}
	q.Java = func(context.Context, int) (java.Java, error) {
		return java.Java{Path: "", Major: 0, Version: ""}, missing
	}
	wantCode(t, q, model.CodeJavaMissing)
}

func TestPrepareOfflineWithoutMark(t *testing.T) {
	t.Parallel()
	w := newWorld(t, newSpec("1.21.1", "21.1.219"))
	q := w.query("ok")
	q.Offline = true
	if hint := wantCode(t, q, model.CodeNetwork); !strings.Contains(hint, "once with a connection") {
		t.Errorf("hint = %q", hint)
	}
	if _, err := os.Stat(w.dir); !errors.Is(err, os.ErrNotExist) {
		t.Error("offline Prepare changed something", err)
	}
	if w.server.count("") != 0 {
		t.Error("requests while offline")
	}
}

func TestPrepareRepairs(t *testing.T) {
	t.Parallel()
	w := newWorld(t, newSpec("1.21.1", "21.1.219"))
	mustPrepare(t, w.query("ok"))
	asset := "assets/objects/" + sum1("sound")[:2] + "/" + sum1("sound")
	damaged := []string{"libraries/a/plain/1/plain-1.jar", asset}
	for _, rel := range damaged {
		if err := os.WriteFile(w.path(rel), []byte("damaged!"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	offline := w.query("ok")
	offline.Offline = true
	wantCode(t, offline, model.CodeNetwork)
	mustPrepare(t, w.query("ok"))
	for rel, content := range map[string]string{damaged[0]: "plain", asset: "sound"} {
		if got, err := os.ReadFile(w.path(rel)); err != nil || string(got) != content {
			t.Errorf("%s = %q, %v", rel, got, err)
		}
	}
	if w.server.count(plainURL) != 2 || w.server.count(assetURL("sound")) != 2 || w.server.count(oldURL) != 1 ||
		w.server.count(clientURL) != 1 || len(w.installs()) != 1 {
		t.Errorf("requests = %q, installs %q", w.server.requests, w.installs())
	}
}

func TestPrepareAfterALoaderFileIsGone(t *testing.T) {
	t.Parallel()
	w := newWorld(t, newSpec("1.21.1", "21.1.219"))
	mustPrepare(t, w.query("ok"))
	for _, rel := range []string{
		"libraries/net/minecraft/client/1/client-1-patched.jar", "versions/neoforge-21.1.219/neoforge-21.1.219.json",
	} {
		if err := os.Remove(w.path(rel)); err != nil {
			t.Fatal(err)
		}
		mustPrepare(t, w.query("ok"))
		if _, err := os.Stat(w.path(rel)); err != nil {
			t.Error(err)
		}
	}
	if got := w.installs(); len(got) != 3 {
		t.Errorf("installer runs = %q", got)
	}
	// Only the mark is gone: nothing has to be installed again.
	if err := os.Remove(w.path("ready/neoforge-21.1.219.json")); err != nil {
		t.Fatal(err)
	}
	mustPrepare(t, w.query("ok"))
	if got := w.installs(); len(got) != 3 || w.server.count(plainURL) != 1 {
		t.Errorf("installer runs = %q", got)
	}
}

func TestPrepare1201(t *testing.T) {
	t.Parallel()
	w := newWorld(t, newSpec("1.20.1", "47.1.106"))
	v := mustPrepare(t, w.query("ok"))
	if v.ID != "1.20.1-forge-47.1.106" ||
		v.Classpath[len(v.Classpath)-1] != w.path("versions/1.20.1-forge-47.1.106/1.20.1-forge-47.1.106.jar") {
		t.Errorf("version = %+v", v)
	}
	if got := w.installs(); !slices.Equal(got, []string{"--installClient"}) {
		t.Errorf("installer runs = %q", got)
	}
}

func TestPrepareDownloads(t *testing.T) {
	t.Parallel()
	t.Run("a broken download is tried again", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t, newSpec("1.21.1", "21.1.219"))
		w.server.broken[plainURL] = 1
		mustPrepare(t, w.query("ok"))
		if w.server.count(plainURL) != 2 {
			t.Error("requests", w.server.count(plainURL))
		}
	})
	t.Run("a wrong hash", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t, newSpec("1.21.1", "21.1.219"))
		w.server.broken[plainURL] = 2
		wantCode(t, w.query("ok"), model.CodeIntegrity)
		if _, err := os.Stat(w.path("libraries/a/plain/1/plain-1.jar")); !errors.Is(err, os.ErrNotExist) {
			t.Error("a broken file stayed", err)
		}
		if parts := w.partFiles(); len(parts) != 0 || w.server.count(plainURL) != 2 || len(w.installs()) != 0 {
			t.Error(parts, w.server.count(plainURL), w.installs())
		}
		mustPrepare(t, w.query("ok"))
	})
	t.Run("too long", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t, newSpec("1.21.1", "21.1.219"))
		w.server.bodies[plainURL] = []byte("plain and more")
		wantCode(t, w.query("ok"), model.CodeIntegrity)
	})
	t.Run("no file", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t, newSpec("1.21.1", "21.1.219"))
		delete(w.server.bodies, plainURL)
		wantCode(t, w.query("ok"), model.CodeNetwork)
	})
}

func TestPrepareBadData(t *testing.T) {
	t.Parallel()
	setLibrary := func(s *spec, entries ...string) { s.libraries = list(entries...) }
	for name, c := range map[string]struct {
		change func(*spec)
		code   model.Code
	}{
		"foreign host": {func(s *spec) {
			setLibrary(s, lib("a:b:1", "a/b.jar", "https://example.com/b.jar", "b"))
		}, model.CodePlatform},
		"no https": {func(s *spec) {
			setLibrary(s, lib("a:b:1", "a/b.jar", "http://libraries.minecraft.net/b.jar", "b"))
		}, model.CodePlatform},
		"no hash": {func(s *spec) { setLibrary(s, `{"name":"a:b:1"}`) }, model.CodePlatform},
		"path traversal": {func(s *spec) {
			setLibrary(s, lib("a:b:1", "../../outside.jar", plainURL, "plain"))
		}, model.CodeUnsafePath},
		"traversal in a name": {func(s *spec) { setLibrary(s, `{"name":"a:..:.."}`) }, model.CodeUnsafePath},
		"bad name":            {func(s *spec) { setLibrary(s, `{"name":"a"}`) }, model.CodePlatform},
		"unknown action": {func(s *spec) {
			setLibrary(s, `{"name":"a:b:1","rules":[{"action":"maybe"}]}`)
		}, model.CodePlatform},
		"a version of the system": {func(s *spec) {
			setLibrary(s, `{"name":"a:b:1","rules":[{"action":"allow","os":{"name":"linux","versionRange":{"min":"1"}}}]}`)
		}, model.CodePlatform},
		"bad argument":  {func(s *spec) { s.arguments = `{"jvm":[7]}` }, model.CodePlatform},
		"bad value":     {func(s *spec) { s.arguments = `{"game":[{"value":7}]}` }, model.CodePlatform},
		"no main class": {func(s *spec) { s.mainClass = "" }, model.CodePlatform},
		"index id": {func(s *spec) {
			s.assetIndex = `{"id":"../x",` + remote(indexURL, "x") + `}`
		}, model.CodePlatform},
		"asset hash": {func(s *spec) { s.objects = `{"a":{"hash":"../../x","size":1}}` }, model.CodePlatform},
		"one path, two files": {func(s *spec) {
			setLibrary(s, lib("a:b:1", "a/b.jar", plainURL, "plain"), lib("a:c:1", "a/b.jar", oldURL, "old shared"))
		}, model.CodePlatform},
		"profile of another version": {func(s *spec) { s.inheritsFrom = "1.21" }, model.CodePlatform},
		"no profile":                 {func(s *spec) { s.inheritsFrom = "" }, model.CodeServerFailed},
		"a library that the installer did not make": {func(s *spec) {
			delete(s.installed, "libraries/b/loader/1/loader-1.jar")
		}, model.CodeServerFailed},
		"a library with another hash": {func(s *spec) {
			s.installed["libraries/b/loader/1/loader-1.jar"] = "other!"
		}, model.CodeIntegrity},
		"traversal in the loader's profile": {func(s *spec) {
			s.profileLibraries = list(lib("a:b:1", "../../b.jar", "", "b"))
		}, model.CodeUnsafePath},
		"bad generated name": {func(s *spec) { s.data = `{"X":{"client":"[nothing]"}}` }, model.CodePlatform},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSpec("1.21.1", "21.1.219")
			c.change(&s)
			w := newWorld(t, s)
			wantCode(t, w.query("ok"), c.code)
			if _, err := os.Stat(w.path("ready/neoforge-21.1.219.json")); !errors.Is(err, os.ErrNotExist) {
				t.Error("a mark was written", err)
			}
		})
	}
}

func TestPrepareRefuses(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*PrepareQuery)
		code   model.Code
	}{
		"Fabric":             {func(q *PrepareQuery) { q.Loader, q.LoaderVersion = "fabric", "0.17.3" }, model.CodeUsage},
		"Quilt":              {func(q *PrepareQuery) { q.Loader, q.LoaderVersion = "quilt", "0.29.2" }, model.CodeUsage},
		"a relative folder":  {func(q *PrepareQuery) { q.Dir = "game" }, model.CodeInternal},
		"no source":          {func(q *PrepareQuery) { q.Source = nil }, model.CodeInternal},
		"no system":          {func(q *PrepareQuery) { q.System = System{OS: "", Arch: ""} }, model.CodePlatform},
		"Minecraft":          {func(q *PrepareQuery) { q.Minecraft = "../1" }, model.CodeManifestInvalid},
		"another line":       {func(q *PrepareQuery) { q.LoaderVersion = "20.4.1" }, model.CodeManifestInvalid},
		"an unknown version": {func(q *PrepareQuery) { q.Minecraft, q.LoaderVersion = "1.21.2", "21.2.1" }, model.CodeNoVersion},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, newSpec("1.21.1", "21.1.219"))
			q := w.query("ok")
			c.change(&q)
			hint := wantCode(t, q, c.code)
			if name == "Fabric" && !strings.Contains(hint, "packdex launcher link") {
				t.Errorf("hint = %q", hint)
			}
		})
	}
}

func TestPrepareInstallerFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t, newSpec("1.21.1", "21.1.219"))
	q := w.query("fail")
	var log strings.Builder
	q.Log = &log
	hint := wantCode(t, q, model.CodeServerFailed)
	if !strings.Contains(hint, "the installer is broken") || !strings.Contains(log.String(), "broken") {
		t.Errorf("hint = %q, log = %q", hint, log.String())
	}
	mustPrepare(t, w.query("ok"))
}

func TestPrepareCancelled(t *testing.T) {
	t.Parallel()
	t.Run("while downloading", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t, newSpec("1.21.1", "21.1.219"))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		w.server.opening = func(url string) {
			if url == plainURL {
				cancel()
			}
		}
		_, _, err := Prepare(ctx, w.query("ok"))
		if model.CodeOf(err) != model.CodeCancelled || !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if parts := w.partFiles(); len(parts) != 0 {
			t.Error(parts)
		}
		w.server.opening = nil
		mustPrepare(t, w.query("ok"))
	})
	t.Run("while installing", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t, newSpec("1.21.1", "21.1.219"))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		q := w.query("sleep")
		q.Log = cancelWriter(cancel)
		_, _, err := Prepare(ctx, q)
		if model.CodeOf(err) != model.CodeCancelled || !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		mustPrepare(t, w.query("ok"))
	})
	t.Run("while waiting for another", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t, newSpec("1.21.1", "21.1.219"))
		if err := os.MkdirAll(w.dir, 0o750); err != nil {
			t.Fatal(err)
		}
		unlock, err := prepareLock(t.Context(), w.dir, func() { t.Error("waited for a free lock") })
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		ctx, cancel := context.WithTimeout(t.Context(), 3*prepareLockRetry)
		defer cancel()
		_, _, err = Prepare(ctx, w.query("ok"))
		if model.CodeOf(err) != model.CodeCancelled || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		if w.server.count("") != 0 {
			t.Error("requests while waiting")
		}
	})
}

type cancelWriter context.CancelFunc

func (c cancelWriter) Write(p []byte) (int, error) {
	c()
	return len(p), nil
}

var _ io.Writer = cancelWriter(nil)

func TestPrepareTwiceAtOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t, newSpec("1.21.1", "21.1.219"))
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() {
			if _, _, err := Prepare(t.Context(), w.query("ok")); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if len(w.installs()) != 1 || w.server.count(plainURL) != 1 || w.server.count(versionURL) != 1 {
		t.Errorf("requests = %q, installs %q", w.server.requests, w.installs())
	}
}

func TestLinkOrCopy(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	source, target := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	for file, content := range map[string]string{source: "jar", target: "old"} {
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	refuse := func(string, string) error { return errors.New("no links here") }
	if err := linkOrCopy(refuse, source, target); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(target) //nolint:gosec // the test's own file
	if err != nil || string(got) != "jar" {
		t.Errorf("%q, %v", got, err)
	}
	if model.CodeOf(linkOrCopy(refuse, filepath.Join(dir, "none"), target)) != model.CodeInternal {
		t.Error("a missing source was copied")
	}
}

// Preparing another build must not touch the files of one that is ready, also
// when it is cancelled half way.
func TestPrepareLeavesOtherVersionsAlone(t *testing.T) {
	t.Parallel()
	first := newWorld(t, newSpec("1.21.1", "21.1.219"))
	mustPrepare(t, first.query("ok"))
	const shared = "libraries/net/minecraft/client/1/client-1-patched.jar"

	// The other build makes the same file with other bytes.
	other := newSpec("1.21.1", "21.1.120")
	other.installed[shared] = "patched by another build"
	second := newWorld(t, other)
	second.dir, second.cache = first.dir, first.cache

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	q := second.query("half")
	q.Log = cancelWriter(cancel)
	if _, _, err := Prepare(ctx, q); model.CodeOf(err) != model.CodeCancelled {
		t.Fatal(err)
	}
	offline := first.query("fail")
	offline.Offline = true
	mustPrepare(t, offline)

	mustPrepare(t, second.query("ok"))
	mustPrepare(t, offline)
	if got, err := os.ReadFile(first.path(shared)); err != nil || string(got) != "patched" {
		t.Errorf("%s = %q, %v", shared, got, err)
	}
	// Both are complete, so without a mark neither needs its installer.
	for _, w := range []*world{first, second} {
		if err := os.Remove(w.path("ready/" + w.spec.profile + ".json")); err != nil {
			t.Fatal(err)
		}
		mustPrepare(t, w.query("fail"))
	}
	entries, err := os.ReadDir(first.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), stagePrefix) {
			t.Error("the installer's folder stayed", entry.Name())
		}
	}
}

// A damaged shared file is replaced, although another version made it.
func TestPrepareReplacesDamagedSharedFile(t *testing.T) {
	t.Parallel()
	first := newWorld(t, newSpec("1.21.1", "21.1.219"))
	mustPrepare(t, first.query("ok"))
	const shared = "libraries/net/minecraft/client/1/client-1-patched.jar"
	if err := os.WriteFile(first.path(shared), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	second := newWorld(t, newSpec("1.21.1", "21.1.120"))
	second.dir, second.cache = first.dir, first.cache
	mustPrepare(t, second.query("ok"))
	if got, err := os.ReadFile(first.path(shared)); err != nil || string(got) != "patched" {
		t.Errorf("%s = %q, %v", shared, got, err)
	}
}

// Mojang publishes the data and the asset index of a version again.
func TestPreparedSurvivesRepublishedData(t *testing.T) {
	t.Parallel()
	first := newWorld(t, newSpec("1.21.1", "21.1.219"))
	mustPrepare(t, first.query("ok"))
	changed := newSpec("1.21.1", "21.1.269")
	changed.arguments = `{"note":"published again",` + strings.TrimSpace(changed.arguments)[1:]
	changed.objects = `{"zero":{"hash":"` + sum1("empty") + `","size":5}}`
	second := newWorld(t, changed)
	second.dir, second.cache = first.dir, first.cache
	mustPrepare(t, second.query("ok"))
	offline := first.query("fail")
	offline.Offline = true
	mustPrepare(t, offline)
}

// A mark of an older packdex lists Mojang's data; a change of it is no reason to
// prepare again.
func TestOldMarkWithVersionData(t *testing.T) {
	t.Parallel()
	w := newWorld(t, newSpec("1.21.1", "21.1.219"))
	mustPrepare(t, w.query("ok"))
	mark := w.path("ready/neoforge-21.1.219.json")
	body, err := os.ReadFile(mark) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(body), `"files":[`, `"files":[{"path":"versions/1.21.1/1.21.1.json","size":1},`, 1)
	if err := os.WriteFile(mark, []byte(old), 0o600); err != nil { // #nosec G703 -- the test's own file
		t.Fatal(err)
	}
	offline := w.query("fail")
	offline.Offline = true
	mustPrepare(t, offline)
}

func TestPrepareSaysThatItWaits(t *testing.T) {
	t.Parallel()
	w := newWorld(t, newSpec("1.21.1", "21.1.219"))
	if err := os.MkdirAll(w.dir, 0o750); err != nil {
		t.Fatal(err)
	}
	unlock, err := prepareLock(t.Context(), w.dir, func() { t.Error("waited for a free lock") })
	if err != nil {
		t.Fatal(err)
	}
	q := w.query("ok")
	waited := false
	q.Progress = func(p PrepareProgress) {
		if p.Stage == PrepareWait {
			waited = true
			unlock()
		}
	}
	mustPrepare(t, q)
	if !waited {
		t.Error("nothing said that it waits")
	}
}
