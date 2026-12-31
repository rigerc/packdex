package app

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // the lock format holds sha1
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/pkgio"
	"github.com/rigerc/packdex/internal/platform"
	"github.com/rigerc/packdex/internal/secrets"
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
	res, err := w.d.Init(context.Background(), q)
	if err != nil || res != (InitResult{Dir: dir, Name: "my-pack", Version: DefaultPackVersion, Minecraft: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.200"}) {
		t.Fatalf("init = %+v, %v", res, err)
	}
	p, err := OpenPack(dir)
	if err != nil || p.CheckLock() != nil || !p.HasLock {
		t.Fatalf("a new pack must be valid: %v", err)
	}

	before := w.both()
	q.Dir = w.dir
	_, err = w.d.Init(context.Background(), q)
	wantCode(t, err, model.CodeUsage)
	if w.both() != before {
		t.Fatal("init overwrote a pack")
	}

	for name, bad := range map[string]InitRequest{
		"no versions":   {Dir: "", Name: "", Version: "", Minecraft: "", LoaderVersion: ""},
		"old minecraft": {Dir: "", Name: "", Version: "", Minecraft: "1.19.2", LoaderVersion: "43.0.0"},
		"snapshot":      {Dir: "", Name: "", Version: "", Minecraft: "24w10a", LoaderVersion: "21.1.200"},
		"other line":    {Dir: "", Name: "", Version: "", Minecraft: "1.21.1", LoaderVersion: "20.6.88"},
	} {
		bad.Dir = filepath.Join(t.TempDir(), "p")
		if _, err := w.d.Init(context.Background(), bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
		gone(t, filepath.Join(bad.Dir, "packdex.toml"))
		gone(t, filepath.Join(bad.Dir, "packdex.lock"))
	}
}

func TestInitLatestLoader(t *testing.T) {
	t.Parallel()
	w := newWorld(t, header)

	// Without the maven client the built-in table answers, with a notice.
	dir := filepath.Join(t.TempDir(), "auto")
	q := InitRequest{Dir: dir, Minecraft: "1.21.1"}
	res, err := w.d.Init(context.Background(), q)
	if err != nil || res.LoaderVersion != "21.1.269" || res.LoaderNotice == "" {
		t.Fatalf("init without a client = %+v, %v", res, err)
	}

	// An explicit version stands and is validated.
	dir = filepath.Join(t.TempDir(), "pinned")
	q = InitRequest{Dir: dir, Minecraft: "1.21.1", LoaderVersion: "21.1.1"}
	res, err = w.d.Init(context.Background(), q)
	if err != nil || res.LoaderVersion != "21.1.1" || res.LoaderNotice != "" {
		t.Fatalf("pinned init = %+v, %v", res, err)
	}

	// A line the table does not know is an error.
	q = InitRequest{Dir: filepath.Join(t.TempDir(), "none"), Minecraft: "1.21.9"}
	if _, err := w.d.Init(context.Background(), q); model.CodeOf(err) != model.CodeNoVersion {
		t.Fatalf("init for 1.21.9 = %v", err)
	}

	// An unsupported Minecraft version is not reported as a missing release.
	q = InitRequest{Dir: filepath.Join(t.TempDir(), "old"), Minecraft: "1.19.2"}
	_, err = w.d.Init(context.Background(), q)
	if model.CodeOf(err) != model.CodeUsage || !strings.Contains(err.Error(), "unsupported Minecraft") {
		t.Fatalf("init for 1.19.2 = %v", err)
	}
}

func TestInitLoaderLookup(t *testing.T) {
	t.Parallel()
	broken := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		http.Error(rw, "no", http.StatusInternalServerError)
	}))
	t.Cleanup(broken.Close)
	live := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/net/neoforged/neoforge" {
			http.NotFound(rw, r)
			return
		}
		_, _ = rw.Write([]byte(`{"versions":["21.1.268","21.1.269"]}`))
	}))
	t.Cleanup(live.Close)
	client := func(base string) *loader.Client {
		return loader.New(httpx.New(httpx.Options{UserAgent: "test"}), loader.Endpoints{NeoForge: base + "/net/neoforged/"})
	}

	w := newWorld(t, header)
	w.d.Loader = client(broken.URL)
	q := InitRequest{Dir: filepath.Join(t.TempDir(), "fallback"), Minecraft: "1.21.1"}
	res, err := w.d.Init(context.Background(), q)
	if err != nil || res.LoaderVersion != "21.1.269" || res.LoaderNotice == "" {
		t.Fatalf("broken maven = %+v, %v", res, err)
	}

	w.d.Loader = client(live.URL)
	q = InitRequest{Dir: filepath.Join(t.TempDir(), "live"), Minecraft: "1.21.1"}
	res, err = w.d.Init(context.Background(), q)
	if err != nil || res.LoaderVersion != "21.1.269" || res.LoaderNotice != "" {
		t.Fatalf("live maven = %+v, %v", res, err)
	}

	// A line the maven knows but that has no release fails outright.
	noRelease := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = rw.Write([]byte(`{"versions":["21.9.0-beta"]}`))
	}))
	t.Cleanup(noRelease.Close)
	w.d.Loader = client(noRelease.URL)
	q = InitRequest{Dir: filepath.Join(t.TempDir(), "beta"), Minecraft: "1.21.9"}
	if _, err := w.d.Init(context.Background(), q); model.CodeOf(err) != model.CodeNoVersion {
		t.Fatalf("beta-only line = %v", err)
	}
}

// lockedPack writes a second pack whose lock holds one Modrinth entry with a
// requirement the pack does not satisfy, and returns its content hashes.
func lockedPack(t *testing.T, w *world, dir string) {
	t.Helper()
	data := makeJar(t, "jeix", "1")
	sum1, sum512 := sha1.Sum(data), sha512.Sum512(data) //nolint:gosec // the lock format holds sha1
	var ref model.FileRef
	ref.Source, ref.ProjectID, ref.FileID = model.Modrinth, "AAAAAAAA", "BBBBBBBB"
	ref.Filename, ref.Size = "jeix-1.0.jar", int64(len(data))
	ref.Hashes = model.Hashes{SHA1: hex.EncodeToString(sum1[:]), SHA512: hex.EncodeToString(sum512[:])}
	ref.URL = "https://cdn.modrinth.com/BBBBBBBB"
	e := lock.Entry{
		Type: model.TypeMod, Name: "Jeix", Version: "1.0", Side: model.SideBoth, Source: model.Modrinth,
		Request: &manifest.Request{}, Dependencies: []string{}, ModDexID: 0, Mods: map[string]string{"jeix": "1.0"},
		License: "MIT", Pairing: model.PairNone,
		Files:        map[model.Source]model.FileRef{model.Modrinth: ref},
		Requirements: map[string][]model.Requirement{"neoforge": {{Range: "[99,)", Side: model.SideBoth}}},
	}
	l := &lock.Lock{Minecraft: "1.21.1", Loader: model.Loader{Name: model.LoaderNeoForge, Version: "21.1.200"}, Entries: map[string]lock.Entry{"jeix": e}}
	src, err := manifest.Render(&manifest.Manifest{
		Format: manifest.Format, Name: "source", Version: "1", Summary: "", Authors: nil, License: "",
		Minecraft: "1.21.1", Loader: l.Loader, Targets: nil, Prefer: nil,
		Mods: map[string]manifest.Entry{"jeix": {}}, ResourcePacks: nil, Shaders: nil,
	})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := lock.Encode(l)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "files", "client"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{manifest.Filename: []byte(src), lock.Filename: encoded} {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w.mr.content["BBBBBBBB"] = data
}

func TestInstallLockedPackWarns(t *testing.T) {
	t.Parallel()
	w := newWorld(t, header)
	source := filepath.Join(t.TempDir(), "source")
	lockedPack(t, w, source)
	target := filepath.Join(t.TempDir(), "target")

	q := request(w.dir)
	q.Source, q.To = source, target
	var res InstallResult
	var warnings []model.Warning
	res, warnings, err := w.d.Install(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(target, "mods", "jeix-1.0.jar")) //nolint:gosec // the test chose the target
	if !res.Changed || err != nil || len(got) == 0 {
		t.Fatalf("install = %+v", res)
	}
	if !slices.ContainsFunc(warnings, func(x model.Warning) bool {
		return x.Code == model.CodeLoaderUnsatisfied && slices.Contains(x.Entries, "jeix")
	}) {
		t.Fatalf("warnings = %+v", warnings)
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
	w.write("files/client/options.txt", []byte("gui:1\n"))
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
	w.write("run/client/options.txt", []byte("gui:2\nfov:1\nlastServer:x\n"))
	w.write("run/client/config/new.toml", []byte("new\n"))
	res, err := w.d.Capture(q)
	if err != nil || res.Copied || !slices.Equal(res.Files, []CapturedFile{
		{Path: "config/new.toml", Status: install.CaptureNew, Dest: "files/common/config/new.toml"},
		{Path: "options.txt", Status: install.CaptureChanged, Dest: "files/client/options.txt"},
	}) {
		t.Fatalf("list = %+v, %v", res, err)
	}
	if w.read("files/client/options.txt") != "gui:1\n" || w.read("files/common/config/new.toml") != "" {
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
	if err != nil || !res.Copied || w.read("files/client/options.txt") != "gui:2\n" || w.read("files/common/config/new.toml") != "" {
		t.Fatalf("capture = %+v, %v", res, err)
	}

	// --option implies the file and adds to it.
	q.Paths, q.Options = nil, []string{"fo*"}
	res, err = w.d.Capture(q)
	if err != nil || !res.Copied || w.read("files/client/options.txt") != "gui:2\nfov:1\n" {
		t.Fatalf("capture --option = %+v, %v", res, err)
	}
	q.Options = []string{"lastServer"}
	_, err = w.d.Capture(q)
	wantCode(t, err, model.CodeNotFound)
	q.Options = []string{"["}
	_, err = w.d.Capture(q)
	wantCode(t, err, model.CodeUsage)
	q.Options, q.Side = []string{"gui"}, model.SideServer
	_, err = w.d.Capture(q)
	wantCode(t, err, model.CodeUsage)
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
	q := ImportRequest{WorkDir: work, Source: report.Output, To: "", Progress: func(e Event) { said = append(said, e.Message) }}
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
	ctx := context.Background()
	w.d.Secrets = &secrets.Memory{}
	entry, err := w.d.ConfigSet(ctx, "curseforge_api_key", "s3cret")
	if err != nil || entry != (ConfigEntry{Key: "credentials.curseforge_api_key", Value: secretSet, Secret: true, Environment: false, Keyring: true}) {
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
	if _, err := os.Stat(w.d.ConfigPath); !os.IsNotExist(err) {
		t.Fatalf("saving a credential touched config.toml: %v", err)
	}
	if warnings := LoadCredentials(ctx, &w.d.Config, w.d.Secrets); len(warnings) != 0 {
		t.Fatal(warnings)
	}
	got, err := w.d.ConfigGet("curseforge_api_key")
	if err != nil || got != entry {
		t.Fatalf("get = %+v, %v", got, err)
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
	got, err = w.d.ConfigGet("github_token")
	if err != nil || got != (ConfigEntry{Key: "credentials.github_token", Value: secretSet, Secret: true, Environment: true, Keyring: false}) {
		t.Fatalf("get = %+v, %v", got, err)
	}
	_, err = w.d.ConfigGet("nope")
	wantCode(t, err, model.CodeUsage)
	before := w.read("packdex.toml")
	_, err = w.d.ConfigSet(ctx, "concurrency", "0.5")
	wantCode(t, err, model.CodeUsage)
	_, err = w.d.ConfigSet(ctx, "nope", "s3cret")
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
	if _, _, err := w.d.Update(ctx, w.dir, nil, false, false); err != nil {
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
	res, _, err := w.d.Update(context.Background(), w.dir, nil, true, false)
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
	if _, _, err := w.d.Update(ctx, w.dir, []string{"jei"}, false, false); err != nil {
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

func TestInitCancelled(t *testing.T) {
	t.Parallel()
	w := newWorld(t, header)
	w.d.Loader = loader.New(httpx.New(httpx.Options{UserAgent: "test"}), loader.Endpoints{NeoForge: "http://127.0.0.1:1/"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dir := filepath.Join(t.TempDir(), "p")
	if _, err := w.d.Init(ctx, InitRequest{Dir: dir, Minecraft: "1.21.1"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	gone(t, dir)
}
