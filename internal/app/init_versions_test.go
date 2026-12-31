package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/userconfig"
)

// TestMinecraftVersions walks Mojang's manifest the way the init pick shows
// it: releases from 1.20.1 on, newest first, nothing else.
func TestMinecraftVersions(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "version_manifest_v2.json") && r.URL.Path != "/" {
			http.NotFound(rw, r)
			return
		}
		_, _ = rw.Write([]byte(`{"versions":[
			{"id":"26.1.2","type":"release"},
			{"id":"1.21.4","type":"release"},
			{"id":"1.21.1","type":"release"},
			{"id":"25w14craftmine","type":"snapshot"},
			{"id":"1.20.1","type":"release"},
			{"id":"1.20","type":"release"},
			{"id":"1.19.4","type":"release"},
			{"id":"1.21.1-rc1","type":"old_beta"}
		]}`))
	}))
	t.Cleanup(server.Close)
	d := testDeps(t, server.URL)
	got, err := d.MinecraftVersions(context.Background())
	if err != nil {
		t.Fatalf("MinecraftVersions: %v", err)
	}
	want := []string{"26.1.2", "1.21.4", "1.21.1", "1.20.1"}
	if !slices.Equal(got, want) {
		t.Fatalf("MinecraftVersions = %v, want %v", got, want)
	}
}

// TestMinecraftVersionsUnavailable: an unreachable list is no error of the
// command; the ask falls back to text.
func TestMinecraftVersionsUnavailable(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	d := testDeps(t, server.URL)
	if got, err := d.MinecraftVersions(context.Background()); err == nil || len(got) != 0 {
		t.Fatalf("MinecraftVersions = %v, %v", got, err)
	}
}

// TestDefaultMinecraft: init preselects a version that a pack can be made for.
func TestDefaultMinecraft(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = rw.Write([]byte(`{"versions":["21.4.0-beta","21.1.200","21.0.167"]}`))
	}))
	t.Cleanup(server.Close)
	d, down := testDeps(t, ""), testDeps(t, "")
	d.Loader = loader.New(d.files, loader.Endpoints{NeoForge: server.URL + "/"})
	down.Loader = nil
	versions := []string{"1.21.4", "1.21.1", "1.21"}
	for _, c := range []struct {
		name         string
		d            *Deps
		versions     []string
		loader, want string
	}{
		{"newest with a release", d, versions, "", "1.21.1"},
		{"fits --loader-version", d, versions, "21.0.167", "1.21"},
		{"fits nothing", d, versions, "20.4.80", "1.21.4"},
		{"no maven", down, versions, "", "1.21.4"},
		{"no versions", d, nil, "", ""},
	} {
		if got := c.d.DefaultMinecraft(t.Context(), c.versions, "", c.loader); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// testDeps builds Deps in front of a fake Mojang.
func testDeps(t *testing.T, mojang string) *Deps {
	t.Helper()
	path := ""
	cfg, err := userconfig.Load(path, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDeps("test", cfg, "", Endpoints{Mojang: mojang})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// TestInitLoaders: every loader gets a version, from its list or the built-in one.
func TestInitLoaders(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/game":
			_, _ = rw.Write([]byte(`[{"version":"1.21.1","stable":true}]`))
		case "/loader":
			_, _ = rw.Write([]byte(`[{"version":"0.19.4","stable":true}]`))
		default:
			http.NotFound(rw, r)
		}
	}))
	t.Cleanup(server.Close)
	d := testDeps(t, "")
	d.Loader = loader.New(d.files, loader.Endpoints{Fabric: server.URL + "/", Quilt: server.URL + "/none/"})
	for name, want := range map[string]string{"fabric": "0.19.4", "quilt": "0.30.2"} {
		dir := filepath.Join(t.TempDir(), name)
		res, err := d.Init(t.Context(), InitRequest{Dir: dir, Minecraft: "1.21.1", Loader: name})
		if err != nil || res.Loader != name || res.LoaderVersion != want || (res.LoaderNotice != "") != (name == "quilt") {
			t.Fatalf("%s: %+v, %v", name, res, err)
		}
		p, err := OpenPack(dir)
		if err != nil || p.Manifest.Loader != p.Lock.Loader || p.Lock.Loader.Name != name {
			t.Fatalf("%s: %+v, %v", name, p, err)
		}
	}
	for what, q := range map[string]InitRequest{
		"loader":         {Loader: "forge", Minecraft: "1.21.1"},
		"loader version": {Loader: "fabric", Minecraft: "1.21.1", LoaderVersion: "21.1.200x"},
	} {
		q.Dir = filepath.Join(t.TempDir(), "bad")
		if _, err := d.Init(t.Context(), q); model.CodeOf(err) != model.CodeUsage {
			t.Errorf("bad %s: %v", what, err)
		}
	}
	if _, err := d.Init(t.Context(), InitRequest{Dir: t.TempDir(), Loader: "fabric", Minecraft: "1.21.4"}); model.CodeOf(err) != model.CodeNoVersion {
		t.Errorf("unsupported Minecraft: %v", err)
	}
	if got := d.DefaultMinecraft(t.Context(), []string{"1.21.4", "1.21.1"}, "fabric", "0.20.1"); got != "1.21.1" {
		t.Errorf("DefaultMinecraft = %q", got)
	}
	if got, err := d.LoaderVersions(t.Context(), "fabric", "1.21.1"); err != nil || !slices.Equal(got, []string{"0.19.4"}) {
		t.Errorf("LoaderVersions = %v, %v", got, err)
	}
}

func TestDiffNamesTheLoader(t *testing.T) {
	t.Parallel()
	at := func(name, version string) *lock.Lock {
		return &lock.Lock{Minecraft: "1.21.1", Loader: model.Loader{Name: name, Version: version}, Entries: nil}
	}
	for want, pair := range map[string][2]*lock.Lock{
		"- Fabric 0.19.5 -> 0.20.1":            {at("fabric", "0.19.5"), at("fabric", "0.20.1")},
		"- NeoForge 21.1.200 -> Fabric 0.20.1": {at("neoforge", "21.1.200"), at("fabric", "0.20.1")},
	} {
		res := DiffResult{Ref: "x"}
		compareLocks(&res, pair[0], pair[1])
		if got := changelog(res); !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
}
