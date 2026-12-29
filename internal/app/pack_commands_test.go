package app

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/pkgio"
	"github.com/rigerc/packdex/internal/platform"
	"github.com/rigerc/packdex/internal/userconfig"
)

// listingPlatform adds the bulk project lookup that import uses.
type listingPlatform struct{ *fakePlatform }

func (p listingPlatform) Projects(ctx context.Context, ids []string) (map[string]platform.Project, error) {
	out := map[string]platform.Project{}
	for _, id := range ids {
		project, err := p.Project(ctx, id)
		if err != nil {
			return nil, err
		}
		out[id] = project
	}
	return out, nil
}

func (w *world) install(q InstallRequest) InstallResult {
	w.t.Helper()
	res, _, err := w.d.Install(context.Background(), q)
	if err != nil {
		w.t.Fatal(err)
	}
	return res
}

func request(workDir string) InstallRequest {
	var q InstallRequest
	q.WorkDir = workDir
	return q
}

func gone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("%s should not exist: %v", path, err)
	}
}

func TestInit(t *testing.T) {
	t.Parallel()
	w := newWorld(t, header)
	dir := filepath.Join(t.TempDir(), "my-pack")
	var q InitRequest
	q.Dir, q.Minecraft, q.LoaderVersion = dir, "1.21.1", "21.1.200"
	res, err := w.d.Init(q)
	if err != nil || res != (InitResult{Dir: dir, Name: "my-pack", Version: DefaultPackVersion, Minecraft: "1.21.1", LoaderVersion: "21.1.200"}) {
		t.Fatalf("init = %+v, %v", res, err)
	}
	p, err := OpenPack(dir)
	if err != nil || p.CheckLock() != nil || !p.HasLock {
		t.Fatalf("a new pack must be valid: %v", err)
	}

	before := w.both()
	q.Dir = w.dir
	_, err = w.d.Init(q)
	wantCode(t, err, model.CodeUsage)
	if w.both() != before {
		t.Fatal("init overwrote a pack")
	}

	for name, bad := range map[string]InitRequest{
		"no versions":   {Dir: "", Name: "", Version: "", Minecraft: "", LoaderVersion: ""},
		"old minecraft": {Dir: "", Name: "", Version: "", Minecraft: "1.19.2", LoaderVersion: "43.0.0"},
		"snapshot":      {Dir: "", Name: "", Version: "", Minecraft: "24w10a", LoaderVersion: "21.1.200"},
	} {
		bad.Dir = filepath.Join(t.TempDir(), "p")
		if _, err := w.d.Init(bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
		gone(t, filepath.Join(bad.Dir, "packdex.toml"))
		gone(t, filepath.Join(bad.Dir, "packdex.lock"))
	}
}

func TestInstall(t *testing.T) {
	t.Parallel()
	w := standard(t)
	w.add("jei")
	w.write("files/common/config/a.toml", []byte("a = 1\n"))
	run := filepath.Join(w.dir, "run", "client")

	q := request(w.dir)
	q.DryRun = true
	if res := w.install(q); !res.Changed || res.Target != run {
		t.Fatalf("dry run = %+v", res)
	}
	gone(t, run)

	q.DryRun = false
	res := w.install(q)
	if res.Source != install.OriginFolder || len(res.Actions) != 2 || w.read("run/client/mods/jei-1.0.jar") == "" {
		t.Fatalf("install = %+v", res)
	}

	// A stale lock stops --frozen and a dry run does not save it.
	w.write("packdex.toml", []byte(header+"jei = {}\nwaystones = {}\n"))
	before := w.both()
	q.Frozen = true
	_, _, err := w.d.Install(context.Background(), q)
	wantCode(t, err, model.CodeLockStale)
	q.Frozen, q.DryRun = false, true
	w.install(q)
	if w.both() != before {
		t.Fatal("a frozen or dry install wrote the pack")
	}
	gone(t, filepath.Join(run, "mods", "waystones-1.0.jar"))
	q.DryRun = false
	w.install(q)
	w.pack()

	// The folder remembers its source and side.
	srv := t.TempDir()
	q = request(srv)
	q.Source, q.Side = w.dir, model.SideServer
	if res := w.install(q); res.Side != model.SideServer || res.Target != srv {
		t.Fatalf("server = %+v", res)
	}
	if res := w.install(request(srv)); res.Side != model.SideServer || res.Changed {
		t.Fatalf("recorded origin = %+v", res)
	}

	// --to is remembered for the pack's next install of that side.
	other := t.TempDir()
	q = request(w.dir)
	q.To = other
	w.install(q)
	if res := w.install(request(w.dir)); res.Target != other {
		t.Fatalf("remembered target = %+v", res)
	}
}

func TestInstallFailures(t *testing.T) {
	t.Parallel()
	w := standard(t)
	w.add("jei")
	before := w.both()

	for name, c := range map[string]struct {
		change func(q *InstallRequest)
		code   model.Code
	}{
		"bad side":            {func(q *InstallRequest) { q.Side = model.SideBoth }, model.CodeUsage},
		"ref without git":     {func(q *InstallRequest) { q.Ref = "main" }, model.CodeUsage},
		"folder without pack": {func(q *InstallRequest) { q.Source = t.TempDir() }, model.CodePackNotFound},
		"nothing to install":  {func(q *InstallRequest) { q.WorkDir = t.TempDir() }, model.CodePackNotFound},
		"target is pack":      {func(q *InstallRequest) { q.To = w.dir }, model.CodeUsage},
	} {
		q := request(w.dir)
		c.change(&q)
		_, _, err := w.d.Install(context.Background(), q)
		if model.CodeOf(err) != c.code {
			t.Errorf("%s: %v (%s)", name, err, model.CodeOf(err))
		}
	}

	// A download that does not match changes nothing in the game folder.
	for id := range w.mr.content {
		w.mr.content[id] = []byte("corrupt")
	}
	w.cf.content = map[string][]byte{}
	w.d.cacheDir = t.TempDir()
	_, _, err := w.d.Install(context.Background(), request(w.dir))
	wantCode(t, err, model.CodeIntegrity)
	gone(t, filepath.Join(w.dir, "run", "client", "mods"))
	if w.both() != before {
		t.Fatal("a failed install wrote the pack")
	}
}

func TestCapture(t *testing.T) {
	t.Parallel()
	w := standard(t)
	w.add("jei")
	w.write("files/client/options.txt", []byte("a\n"))
	var q CaptureRequest
	q.WorkDir = w.dir
	_, err := w.d.Capture(q)
	wantCode(t, err, model.CodeStateInvalid)
	q.Side = model.SideBoth
	_, err = w.d.Capture(q)
	wantCode(t, err, model.CodeUsage)
	q.Side, q.WorkDir = "", t.TempDir()
	_, err = w.d.Capture(q)
	wantCode(t, err, model.CodePackNotFound)
	q.WorkDir = w.dir

	w.install(request(w.dir))
	w.write("run/client/options.txt", []byte("b\n"))
	w.write("run/client/config/new.toml", []byte("new\n"))
	res, err := w.d.Capture(q)
	if err != nil || res.Copied || !slices.Equal(res.Files, []CapturedFile{
		{Path: "config/new.toml", Status: install.CaptureNew, Dest: "files/common/config/new.toml"},
		{Path: "options.txt", Status: install.CaptureChanged, Dest: "files/client/options.txt"},
	}) {
		t.Fatalf("list = %+v, %v", res, err)
	}
	if w.read("files/client/options.txt") != "a\n" || w.read("files/common/config/new.toml") != "" {
		t.Fatal("listing copied")
	}

	q.Paths = []string{"mods"}
	_, err = w.d.Capture(q)
	wantCode(t, err, model.CodeUsage)
	q.Paths = []string{"../escape"}
	_, err = w.d.Capture(q)
	wantCode(t, err, model.CodeUnsafePath)

	q.Paths = []string{"options.txt"}
	res, err = w.d.Capture(q)
	if err != nil || !res.Copied || w.read("files/client/options.txt") != "b\n" || w.read("files/common/config/new.toml") != "" {
		t.Fatalf("capture = %+v, %v", res, err)
	}
}

func TestExport(t *testing.T) {
	t.Parallel()
	w := standard(t)
	for _, id := range []string{mrJEI, mrBalm} {
		p := w.mr.projects[id]
		p.License = "LicenseRef-All-Rights-Reserved"
		w.mr.projects[id] = p
	}
	w.add("jei", "waystones")
	before := w.both()
	export := func(target pkgio.Target, check, strict bool) (pkgio.Report, error) {
		return w.d.Export(context.Background(), ExportRequest{WorkDir: w.dir, Target: target, Check: check, Strict: strict, Progress: nil})
	}
	dist := filepath.Join(w.dir, "dist")

	// Every blocked entry is listed at once and nothing is written.
	for _, check := range []bool{true, false} {
		report, err := export(pkgio.TargetServer, check, false)
		wantCode(t, err, model.CodeBundleBlocked)
		if len(report.Blocked) != 2 || report.Output != "" {
			t.Fatalf("report = %+v", report)
		}
		gone(t, dist)
	}

	report, err := export(pkgio.TargetModrinth, true, true)
	if err != nil || report.Output != "" {
		t.Fatalf("check = %+v, %v", report, err)
	}
	gone(t, dist)

	var read [][]byte
	for range 2 {
		report, err = export(pkgio.TargetModrinth, false, false)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(report.Output)
		if err != nil {
			t.Fatal(err)
		}
		read = append(read, data)
	}
	if filepath.Base(report.Output) != "test-0.1.0-modrinth.mrpack" || !bytes.Equal(read[0], read[1]) || bytes.Contains(read[0], []byte(w.dir)) {
		t.Fatalf("export is not reproducible: %s", report.Output)
	}
	if w.both() != before {
		t.Fatal("export changed the pack")
	}

	w.write("packdex.toml", []byte(header+"jei = {}\n"))
	_, err = export(pkgio.TargetModrinth, true, false)
	wantCode(t, err, model.CodeLockStale)
	w.dir = t.TempDir()
	_, err = export(pkgio.TargetModrinth, true, false)
	wantCode(t, err, model.CodePackNotFound)
}

func TestExportStrictBlocksUnverified(t *testing.T) {
	t.Parallel()
	w := standard(t)
	w.write("mine.jar", makeJar(t, "mine", "1"))
	w.add(filepath.Join(w.dir, "mine.jar"))
	q := ExportRequest{WorkDir: w.dir, Target: pkgio.TargetModrinth, Check: false, Strict: true, Progress: nil}
	report, err := w.d.Export(context.Background(), q)
	wantCode(t, err, model.CodeStrict)
	if report.Output != "" || len(report.Warnings) == 0 {
		t.Fatalf("report = %+v", report)
	}
	gone(t, filepath.Join(w.dir, "dist"))
}

func TestImport(t *testing.T) {
	t.Parallel()
	w := standard(t)
	w.add("jei", "waystones")
	w.write("files/common/config/a.toml", []byte("a = 1\n"))
	report, err := w.d.Export(context.Background(), ExportRequest{WorkDir: w.dir, Target: pkgio.TargetModrinth, Check: false, Strict: false, Progress: nil})
	if err != nil {
		t.Fatal(err)
	}
	w.d.Platforms[model.Modrinth] = listingPlatform{w.mr}

	work := t.TempDir()
	var said []string
	q := ImportRequest{WorkDir: work, Source: report.Output, To: "", Progress: func(m string) { said = append(said, m) }}
	res, _, err := w.d.Import(context.Background(), q)
	if err != nil || res.Dir != filepath.Join(work, "test") || res.Mods != 3 || res.Files != 1 || res.Minecraft != "1.21.1" || len(said) == 0 {
		t.Fatalf("import = %+v, %v", res, err)
	}
	p, err := OpenPack(res.Dir)
	if err != nil || p.CheckLock() != nil {
		t.Fatalf("the imported pack is not usable: %v", err)
	}
	for key, e := range p.Lock.Entries {
		// SPEC 6.5: exact versions stay in the lock, without pin, and every entry is requested.
		rule, _, _ := p.Manifest.Find(key)
		if e.Version != "1.0" || e.Request == nil || rule.Pin != "" {
			t.Errorf("%s = %+v, %+v", key, e, rule)
		}
	}
	if !strings.Contains(w.read("packdex.toml"), "# My pack") {
		t.Fatal("source pack changed")
	}

	// Importing over a pack changes nothing.
	q.To = w.dir
	before := w.both()
	_, _, err = w.d.Import(context.Background(), q)
	if err == nil || w.both() != before {
		t.Fatalf("import over a pack: %v", err)
	}

	// A broken archive writes nothing.
	bad := filepath.Join(work, "bad.mrpack")
	if err := os.WriteFile(bad, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	q.Source, q.To = bad, "from-bad"
	if _, _, err = w.d.Import(context.Background(), q); err == nil {
		t.Fatal("a broken archive was imported")
	}
	gone(t, filepath.Join(work, "from-bad"))
}

func TestList(t *testing.T) {
	t.Parallel()
	w := standard(t)
	w.add("jei", "waystones")
	if _, _, err := w.d.Add(context.Background(), w.dir, AddOptions{Refs: []string{"shade"}, Side: model.SideClient}); err != nil {
		t.Fatal(err)
	}
	list := func(side model.Side, typ model.Type) (ListResult, []model.Warning, error) {
		return w.d.List(ListRequest{WorkDir: w.dir, Side: side, Type: typ})
	}
	keys := func(res ListResult) []string {
		var out []string
		for _, e := range res.Entries {
			out = append(out, e.Key)
		}
		return out
	}
	res, warnings, err := list("", "")
	if err != nil || len(warnings) != 0 || !slices.Equal(keys(res), []string{"balm", "jei", "shade", "waystones"}) || !res.Entries[0].Dependency {
		t.Fatalf("ls = %+v, %v, %v", res, warnings, err)
	}
	res, _, err = list(model.SideServer, "")
	if err != nil || slices.Contains(keys(res), "shade") {
		t.Fatalf("server = %v, %v", keys(res), err)
	}
	res, _, err = list("", model.TypeShader)
	if err != nil || !slices.Equal(keys(res), []string{"shade"}) {
		t.Fatalf("shaders = %v, %v", keys(res), err)
	}
	_, _, err = list(model.SideBoth, "")
	wantCode(t, err, model.CodeUsage)
	_, _, err = list("", "world")
	wantCode(t, err, model.CodeUsage)

	w.write("packdex.toml", []byte(header+"jei = {}\nnew = {}\n"))
	before := w.both()
	res, warnings, err = list("", model.TypeMod)
	if err != nil || len(warnings) != 1 || warnings[0].Code != model.CodeLockStale || !slices.Contains(keys(res), "new") || w.both() != before {
		t.Fatalf("stale = %+v, %v, %v", res, warnings, err)
	}
}

func TestConfig(t *testing.T) {
	t.Parallel()
	w := standard(t)
	w.d.ConfigPath = filepath.Join(t.TempDir(), "config.toml")
	entry, err := w.d.ConfigSet("curseforge_api_key", "s3cret")
	if err != nil || entry != (ConfigEntry{Key: "credentials.curseforge_api_key", Value: secretSet, Secret: true, Environment: false}) {
		t.Fatalf("set = %+v, %v", entry, err)
	}
	w.d.Config, err = userconfig.Load(w.d.ConfigPath, func(name string) string {
		if name == "GITHUB_TOKEN" {
			return "env-s3cret"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	all, err := w.d.ConfigList()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range all {
		if strings.Contains(e.Value, "s3cret") {
			t.Fatalf("credential printed: %+v", e)
		}
	}
	got, err := w.d.ConfigGet("github_token")
	if err != nil || got != (ConfigEntry{Key: "credentials.github_token", Value: secretSet, Secret: true, Environment: true}) {
		t.Fatalf("get = %+v, %v", got, err)
	}
	_, err = w.d.ConfigGet("nope")
	wantCode(t, err, model.CodeUsage)
	before := w.read("packdex.toml")
	_, err = w.d.ConfigSet("concurrency", "0.5")
	wantCode(t, err, model.CodeUsage)
	_, err = w.d.ConfigSet("nope", "s3cret")
	wantCode(t, err, model.CodeUsage)
	if strings.Contains(err.Error(), "s3cret") || w.read("packdex.toml") != before {
		t.Fatalf("err = %v", err)
	}

	if err := os.WriteFile(w.d.ConfigPath, []byte("format = 1\nbogus = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = w.d.ConfigList()
	wantCode(t, err, model.CodeUsage)
}

func TestNewDeps(t *testing.T) {
	t.Parallel()
	var cfg userconfig.Config
	cfg.CacheDir, cfg.Catalog, cfg.Concurrency = t.TempDir(), "direct", 2
	var ep Endpoints
	d, err := NewDeps("test", cfg, "config.toml", ep)
	if err != nil {
		t.Fatal(err)
	}
	// SPEC 7: without a key, CurseForge is not a platform to resolve from.
	if _, ok := d.Platforms[model.CurseForge]; ok || d.CurseForge == nil || d.Catalog.Name() != "direct" {
		t.Fatalf("deps without a key = %+v", d.Platforms)
	}
	cfg.Credentials.CurseForgeAPIKey = "k"
	d, err = NewDeps("test", cfg, "config.toml", ep)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := d.Platforms[model.CurseForge]; !ok {
		t.Fatal("CurseForge is missing")
	}
}

// A pairing proven before must survive an outage (SPEC 3.4).
func TestPairingSurvivesOutage(t *testing.T) {
	t.Parallel()
	w := standard(t)
	w.add("jei", "waystones")
	before := w.both()
	w.md.down = true
	w.restart()
	ctx := context.Background()
	if _, _, err := w.d.Pair(ctx, w.dir, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.d.Update(ctx, w.dir, nil, false); err != nil {
		t.Fatal(err)
	}
	if w.both() != before {
		t.Fatalf("an outage changed the pack:\n%s", w.both())
	}
}

func TestUpdateCheckNeverWrites(t *testing.T) {
	t.Parallel()
	w := standard(t)
	w.add("jei")
	w.write("packdex.toml", []byte(header+"jei = {}\nwaystones = {}\n"))
	before := w.both()
	res, _, err := w.d.Update(context.Background(), w.dir, nil, true)
	// The unlocked entry is resolved for the report only.
	if err != nil && model.CodeOf(err) != model.CodeUpdatesFound {
		t.Fatal(err)
	}
	if !res.Check || w.both() != before {
		t.Fatalf("check = %+v, wrote = %v", res, w.both() != before)
	}
}

func TestAddRejectsContradictions(t *testing.T) {
	t.Parallel()
	w := standard(t)
	w.write("mine.jar", makeJar(t, "mine", "1"))
	mine := filepath.Join(w.dir, "mine.jar")
	before := w.both()
	for name, change := range map[string]func(o *AddOptions){
		"nothing":            func(o *AddOptions) { o.Refs = nil },
		"type":               func(o *AddOptions) { o.Type = "world" },
		"side":               func(o *AddOptions) { o.Side = "moon" },
		"channel":            func(o *AddOptions) { o.Channel = "nightly" },
		"source":             func(o *AddOptions) { o.Source = "ftp" },
		"source and ref":     func(o *AddOptions) { o.Refs, o.Source = []string{"mr:jei"}, model.CurseForge },
		"source for a file":  func(o *AddOptions) { o.Refs, o.Source = []string{mine}, model.Modrinth },
		"pinned file":        func(o *AddOptions) { o.Refs, o.Pin = []string{mine}, "1" },
		"tag without github": func(o *AddOptions) { o.Tag = "v1" },
		"two versions":       func(o *AddOptions) { o.Refs, o.Pin = []string{"https://modrinth.com/mod/jei/version/1.0"}, "2.0" },
		"wrong type":         func(o *AddOptions) { o.Type = model.TypeShader },
		"url without a name": func(o *AddOptions) { o.Refs = []string{"https://example.com/"} },
	} {
		var o AddOptions
		o.Refs = []string{"jei"}
		change(&o)
		_, _, err := w.d.Add(context.Background(), w.dir, o)
		want := model.CodeUsage
		if name == "wrong type" {
			want = model.CodeNotFound
		}
		if model.CodeOf(err) != want || w.both() != before {
			t.Errorf("%s: %v, wrote = %v", name, err, w.both() != before)
		}
	}
}

// A file that could not be added must not leave a copy in jars/.
func TestAddFailureRemovesCopiedJar(t *testing.T) {
	t.Parallel()
	w := standard(t)
	outside := filepath.Join(t.TempDir(), "mine.jar")
	if err := os.WriteFile(outside, makeJar(t, "mine", "1"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := w.both()
	_, _, err := w.d.Add(context.Background(), w.dir, AddOptions{Refs: []string{outside, "nope"}})
	wantCode(t, err, model.CodeNotFound)
	gone(t, filepath.Join(w.dir, "jars", "mine.jar"))
	if w.both() != before {
		t.Fatal("a failed add wrote")
	}
}

// URL queries often hold access tokens.
func TestAddURLErrorsHideTheQuery(t *testing.T) {
	t.Parallel()
	w := standard(t)
	for _, ref := range []string{
		"https://example.com/missing.jar?token=s3cret",
		"http://example.com/a.jar?token=s3cret",
		"https://example.com/?token=s3cret",
	} {
		_, warnings, err := w.d.Add(context.Background(), w.dir, AddOptions{Refs: []string{ref}})
		if err == nil || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%s: %v %v", ref, err, warnings)
		}
	}
}

func TestDiff(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	for name, value := range map[string]string{
		"HOME": t.TempDir(), "XDG_CONFIG_HOME": t.TempDir(), "GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.invalid",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.invalid",
	} {
		t.Setenv(name, value)
	}
	w := standard(t)
	ctx := context.Background()
	diff := func(ref string) (DiffResult, []model.Warning, error) {
		return w.d.Diff(ctx, DiffRequest{WorkDir: w.dir, Ref: ref})
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, git, args...) //nolint:gosec // fixed arguments
		cmd.Dir = w.dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	_, _, err = diff("")
	wantCode(t, err, model.CodePackNotFound)
	run("init", "-q", "-b", "main")
	for _, ref := range []string{"-x", "a:b", "HEAD\n"} {
		_, _, err = diff(ref)
		wantCode(t, err, model.CodeUsage)
	}
	run("add", "packdex.toml")
	run("commit", "-qm", "empty")
	_, _, err = diff("nosuch")
	wantCode(t, err, model.CodeNotFound)

	w.add("jei", "waystones")
	res, warnings, err := diff("")
	// A ref without a lock: everything is new.
	if err != nil || len(warnings) != 0 || len(res.Added) != 3 || !strings.Contains(res.Markdown, "### Added") {
		t.Fatalf("diff = %+v, %v, %v", res, warnings, err)
	}
	run("add", "packdex.toml", "packdex.lock")
	run("commit", "-qm", "one")
	res, _, err = diff("main")
	if err != nil || !strings.Contains(res.Markdown, "No changes.") {
		t.Fatalf("unchanged = %+v, %v", res, err)
	}

	w.release(model.Modrinth, mrJEI, "2_0", makeJar(t, "jei", "2"))
	if _, _, err := w.d.Update(ctx, w.dir, []string{"jei"}, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.d.Remove(ctx, w.dir, []string{"waystones"}); err != nil {
		t.Fatal(err)
	}
	before := w.both()
	res, _, err = diff("")
	if err != nil || len(res.Removed) != 2 || !slices.Equal(res.Updated, []DiffUpdate{{Key: "jei", Type: model.TypeMod, Name: "jei", From: "1.0", To: "2_0"}}) {
		t.Fatalf("diff = %+v, %v", res, err)
	}
	// Names from platforms stay text in the changelog.
	if !strings.Contains(res.Markdown, `- jei 1.0 -> 2\_0`) || !strings.Contains(res.Markdown, "### Removed") || w.both() != before {
		t.Fatal(res.Markdown)
	}

	w.write("packdex.toml", []byte(strings.Replace(w.read("packdex.toml"), `version = "21.1.200"`, `version = "21.1.201"`, 1)))
	res, warnings, err = diff("")
	if err != nil || len(warnings) != 1 || warnings[0].Code != model.CodeLockStale {
		t.Fatalf("stale = %+v, %v, %v", res, warnings, err)
	}
}
