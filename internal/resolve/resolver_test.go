package resolve

import (
	"context"
	"errors"
	"hash/crc32"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

func keysOf(l *lock.Lock) []string { return slices.Sorted(maps.Keys(l.Entries)) }

func wantKeys(t *testing.T, l *lock.Lock, keys ...string) {
	t.Helper()
	if got := keysOf(l); !slices.Equal(got, keys) {
		t.Fatalf("keys = %v, want %v", got, keys)
	}
}

func TestResolveNewEntryAndSources(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(w *world)
		entry   manifest.Entry
		source  model.Source
		pairing model.Pairing
		code    model.Code
	}{
		{name: "prefers modrinth and pairs by sha1", setup: func(w *world) {
			w.release(mr, "a", "1", 1)
			c := w.release(cf, "a", "1", 1)
			c.File.Hashes.SHA1 = "sha1-a-1.jar"
			w.link("a")
		}, entry: from(""), source: mr, pairing: model.PairSHA1, code: ""},
		{name: "size pairing without hashes", setup: func(w *world) { w.both("a", "1", 1) }, entry: from(""), source: mr, pairing: model.PairSize, code: ""},
		{name: "fingerprint", setup: func(w *world) {
			w.release(mr, "a", "1", 1)
			c := w.release(cf, "a", "1", 1)
			c.File.Size, c.File.Hashes.Fingerprint = 1, crc32.ChecksumIEEE([]byte("a-1.jar"))
			w.link("a")
		}, entry: from(""), source: mr, pairing: model.PairFingerprint, code: ""},
		{name: "falls back to curseforge and sha1 pairs nothing", setup: func(w *world) { w.release(cf, "a", "1", 1) }, entry: from(""), source: cf, pairing: model.PairPending, code: ""},
		{name: "no counterpart is none", setup: func(w *world) {
			w.release(mr, "a", "1", 1)
			w.link("a")
		}, entry: from(""), source: mr, pairing: model.PairNone, code: ""},
		{name: "partial list is pending", setup: func(w *world) {
			w.both("a", "1", 1)
			w.partial = true
		}, entry: from(""), source: mr, pairing: model.PairPending, code: ""},
		{name: "catalog down is pending", setup: func(w *world) {
			w.both("a", "1", 1)
			w.catErr = codeErr(model.CodeNetwork)
		}, entry: from(""), source: mr, pairing: model.PairPending, code: ""},
		{name: "network failure never switches source", setup: func(w *world) {
			w.release(cf, "a", "1", 1)
			w.mr.err = codeErr(model.CodeNetwork)
		}, entry: from(""), source: "", pairing: "", code: model.CodeNetwork},
		{name: "explicit source does not fall back", setup: func(w *world) { w.release(cf, "a", "1", 1) }, entry: from(mr), source: "", pairing: "", code: model.CodeNotFound},
		{name: "not found anywhere", setup: func(*world) {}, entry: from(""), source: "", pairing: "", code: model.CodeNotFound},
		{name: "no version lists what exists", setup: func(w *world) {
			w.release(mr, "a", "1", 1).Minecraft = []string{"1.21.4"}
		}, entry: from(""), source: "", pairing: "", code: model.CodeNoVersion},
		{name: "broken jar download", setup: func(w *world) {
			w.release(mr, "a", "1", 1)
			w.fetchErr = codeErr(model.CodeIntegrity)
		}, entry: from(""), source: "", pairing: "", code: model.CodeIntegrity},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t)
			tt.setup(w)
			res, err := w.resolver().Resolve(context.Background(), testManifest(map[string]manifest.Entry{"a": tt.entry}), nil, []string{"a"})
			if tt.code != "" {
				if model.CodeOf(err) != tt.code || !strings.Contains(err.Error(), "a: ") {
					t.Fatalf("err = %v, want code %s naming a", err, tt.code)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			e := res.Lock.Entries["a"]
			if e.Source != tt.source || e.Pairing != tt.pairing || e.Request == nil {
				t.Fatalf("entry = %+v", e)
			}
			if want := 1; e.Pairing.Paired() {
				want = 2
				if len(e.Files) != want {
					t.Fatalf("files = %v", e.Files)
				}
			} else if len(e.Files) != want {
				t.Fatalf("unpaired entry has files %v", e.Files)
			}
			if e.Source == cf && e.File().Hashes.SHA512 == "" {
				t.Fatal("curseforge source without sha512")
			}
			if !maps.Equal(e.Mods, map[string]string{"a": "1"}) {
				t.Fatalf("mod IDs = %v", e.Mods)
			}
		})
	}
}

func TestResolveWithoutCurseForgeKey(t *testing.T) {
	w := newWorld(t)
	w.both("a", "1", 1)
	w.release(cf, "only", "1", 1)
	r := w.resolver()
	delete(r.Platforms, cf)
	res := resolveOK(t, r, testManifest(plain("a")), nil)
	// The catalog needs no key, so size pairing still works.
	if got := res.Lock.Entries["a"].Pairing; got != model.PairSize {
		t.Fatalf("pairing = %s", got)
	}
	_, err := r.Resolve(context.Background(), testManifest(map[string]manifest.Entry{"only": from(cf)}), nil, nil)
	if model.CodeOf(err) != model.CodeKeyMissing {
		t.Fatalf("err = %v", err)
	}
}

// The milestone case of task 4.2.
func TestCurseForgeOnlyModReusesModrinthLibrary(t *testing.T) {
	tests := []struct {
		name   string
		mapped bool // whether the catalog links the library's two projects
	}{{name: "by counterpart ID", mapped: true}, {name: "by mod ID", mapped: false}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t)
			w.release(mr, "lib", "1", 1)
			w.release(cf, "lib", "2", 2)
			if tt.mapped {
				w.link("lib")
			}
			w.release(cf, "extra", "1", 3, required("cf-lib"))
			before := resolveOK(t, w.resolver(), testManifest(plain("lib")), nil).Lock

			m := testManifest(plain("lib", "extra"))
			res := resolveOK(t, w.resolver(), m, before, "extra")
			wantKeys(t, res.Lock, "extra", "lib")
			if got := res.Lock.Entries["extra"].Dependencies; !slices.Equal(got, []string{"lib"}) {
				t.Fatalf("dependencies = %v", got)
			}
			if !reflect.DeepEqual(res.Lock.Entries["lib"], before.Entries["lib"]) {
				t.Fatalf("library changed: %+v", res.Lock.Entries["lib"])
			}
		})
	}
}

func TestDependencies(t *testing.T) {
	w := newWorld(t)
	w.release(mr, "a", "1", 1, required("mr-b"), required("mr-skip"), platform.Dependency{Kind: platform.DependencyOptional, ProjectID: "mr-opt", VersionID: ""})
	w.release(mr, "b", "1", 1, required("mr-c"))
	w.release(mr, "c", "1", 1, required("mr-b")) // cycle
	// A CurseForge parent naming the same library as b's child, in the same round.
	w.release(cf, "d", "1", 4, required("cf-c"))
	w.release(cf, "c", "1", 5)
	w.link("c")
	w.release(mr, "skip", "1", 1)
	m := testManifest(plain("a", "d"))
	ignoring := m.Mods["a"]
	ignoring.IgnoreDependencies = []string{"skip"}
	m.Mods["a"] = ignoring

	res := resolveOK(t, w.resolver(), m, nil)
	wantKeys(t, res.Lock, "a", "b", "c", "d")
	for key, want := range map[string][]string{"a": {"b"}, "b": {"c"}, "c": {"b"}, "d": {"c"}} {
		if got := res.Lock.Entries[key].Dependencies; !slices.Equal(got, want) {
			t.Errorf("%s depends on %v, want %v", key, got, want)
		}
	}
	if res.Lock.Entries["b"].Request != nil || res.Lock.Entries["c"].Source != mr {
		t.Fatalf("lock = %+v", res.Lock.Entries)
	}

	again := resolveOK(t, w.resolver(), m, res.Lock)
	if !reflect.DeepEqual(again.Lock, res.Lock) {
		t.Fatalf("resolving nothing changed the lock: %+v", again.Lock)
	}

	// Removing a prunes only a: c is still needed by d, and b by c.
	gone := resolveOK(t, w.resolver(), testManifest(plain("d")), res.Lock, "a")
	wantKeys(t, gone.Lock, "b", "c", "d")
	if !slices.Equal(gone.Removed, []string{"a"}) || res.Lock.Entries["a"].Request == nil {
		t.Fatalf("removed = %v", gone.Removed)
	}
}

func TestResourcePackDependencyOfAMod(t *testing.T) {
	w := newWorld(t)
	w.release(mr, "a", "1", 1, required("mr-pack"))
	w.release(mr, "pack", "1", 1).Loaders = []string{"minecraft"}
	p := w.mr.projects["mr-pack"]
	p.Type, p.Side = model.TypeResourcePack, ""
	w.mr.projects["mr-pack"] = p
	got := resolveOK(t, w.resolver(), testManifest(plain("a")), nil).Lock.Entries["pack"]
	if got.Type != model.TypeResourcePack || got.Side != model.SideClient || len(got.Mods) != 0 {
		t.Fatalf("entry = %+v", got)
	}
}

func TestDependencyKeyTakenAndDeterminism(t *testing.T) {
	w := newWorld(t)
	var deps []platform.Dependency
	for _, slug := range []string{"l1", "l2", "l3", "l4", "l5", "l6"} {
		w.release(mr, slug, "1", 1)
		deps = append(deps, required("mr-"+slug))
	}
	w.release(mr, "a", "1", 1, deps...)
	w.release(mr, "other", "1", 1)
	// The key l1 already belongs to a different project.
	m := testManifest(map[string]manifest.Entry{"a": from(""), "l1": entry(manifest.Request{
		Source: "", Modrinth: "other", CurseForge: "", Repo: "", Tag: "", Asset: "", URL: "", SHA512: "", Path: "", Pin: "", Channel: "", IgnoreDependencies: nil,
	})})
	r := w.resolver()
	first := resolveOK(t, r, m, nil)
	wantKeys(t, first.Lock, "a", "l1", "l1-2", "l2", "l3", "l4", "l5", "l6")
	r.Concurrency = 8
	for range 5 {
		if got := resolveOK(t, r, m, nil); !reflect.DeepEqual(got, first) {
			t.Fatalf("result depends on completion order: %+v", got)
		}
	}
}

func TestExactVersions(t *testing.T) {
	setup := func(t *testing.T) *world {
		t.Helper()
		w := newWorld(t)
		w.release(mr, "lib", "1", 1)
		w.release(mr, "lib", "2", 2)
		w.release(mr, "a", "1", 1, exactly("mr-lib", "mr-lib-1"))
		w.release(mr, "b", "1", 1, exactly("mr-lib", "mr-lib-2"))
		w.release(mr, "c", "1", 1, exactly("", "mr-lib-1"))
		return w
	}
	pinnedLib := func(pin string) manifest.Entry {
		var r manifest.Request
		r.Pin = pin
		return entry(r)
	}
	tests := []struct {
		name    string
		entries map[string]manifest.Entry
		version string
		parents []string // of a conflict
	}{
		{name: "pins a new dependency", entries: plain("a"), version: "1", parents: nil},
		{name: "repins an unpinned request", entries: plain("a", "lib"), version: "1", parents: nil},
		{name: "version without project", entries: plain("c"), version: "1", parents: nil},
		{name: "two parents agree", entries: plain("a", "c"), version: "1", parents: nil},
		{name: "two new parents disagree", entries: plain("a", "b"), version: "", parents: []string{"a", "b"}},
		{name: "disagree with requested lib", entries: plain("a", "b", "lib"), version: "", parents: []string{"a", "b"}},
		{name: "disagrees with the manifest pin", entries: map[string]manifest.Entry{"a": from(""), "lib": pinnedLib("2")}, version: "", parents: []string{"a", "lib"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := setup(t)
			res, err := w.resolver().Resolve(context.Background(), testManifest(tt.entries), nil, nil)
			if tt.parents != nil {
				var me *model.Error
				if !errors.As(err, &me) || me.Code != model.CodeConflict || !slices.Equal(me.Entries, tt.parents) {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := res.Lock.Entries["lib"].Version; got != tt.version {
				t.Fatalf("lib = %s", got)
			}
		})
	}
}

func TestExactVersionOfUntouchedParent(t *testing.T) {
	w := newWorld(t)
	w.release(mr, "lib", "1", 1)
	w.release(mr, "a", "1", 1, exactly("mr-lib", "mr-lib-1"))
	first := resolveOK(t, w.resolver(), testManifest(plain("a", "lib")), nil).Lock

	w.release(mr, "lib", "2", 2)
	res := resolveOK(t, w.resolver(), testManifest(plain("a", "lib")), first, "lib")
	if got := res.Lock.Entries["lib"].Version; got != "1" {
		t.Fatalf("update broke a's exact version: lib = %s", got)
	}

	w.release(mr, "b", "1", 1, exactly("mr-lib", "mr-lib-2"))
	_, err := w.resolver().Resolve(context.Background(), testManifest(plain("a", "b", "lib")), first, []string{"b"})
	if model.CodeOf(err) != model.CodeConflict {
		t.Fatalf("err = %v", err)
	}
}

// An ignored dependency makes no demands while its parent stays as it is, just
// as when the parent is resolved itself.
func TestIgnoredExactVersionOfUntouchedParent(t *testing.T) {
	for name, tt := range map[string]struct {
		key    string // of the library in the pack; its slug is "lib"
		ignore []string
		want   string
	}{
		"not ignored":     {"lib", nil, "1"},
		"another ignored": {"lib", []string{"other"}, "1"},
		"by key":          {"library", []string{"library"}, "2"},
		"by slug":         {"library", []string{"lib"}, "2"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.release(mr, "lib", "1", 1)
			w.release(mr, "a", "1", 1, exactly("mr-lib", "mr-lib-1"))
			m := testManifest(plain("a", tt.key))
			parent, library := m.Mods["a"], m.Mods[tt.key]
			parent.IgnoreDependencies, library.Modrinth = tt.ignore, "lib"
			m.Mods["a"], m.Mods[tt.key] = parent, library
			first := resolveOK(t, w.resolver(), m, nil).Lock

			w.release(mr, "lib", "2", 2)
			res := resolveOK(t, w.resolver(), m, first, tt.key)
			if got := res.Lock.Entries[tt.key].Version; got != tt.want {
				t.Errorf("%s = %s, want %s", tt.key, got, tt.want)
			}
			if !reflect.DeepEqual(res.Lock.Entries["a"], first.Entries["a"]) {
				t.Errorf("the parent changed: %+v", res.Lock.Entries["a"])
			}
		})
	}
}

func TestIncompatible(t *testing.T) {
	tests := []struct {
		name   string
		newOne string // the entry added to a lock holding the other
		force  bool
	}{
		{name: "new entry declares it", newOne: "a", force: false},
		{name: "existing entry declares it", newOne: "b", force: false},
		{name: "forced", newOne: "a", force: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t)
			w.release(mr, "a", "1", 1, incompatible("mr-b"))
			w.release(mr, "b", "1", 1)
			other := map[string]string{"a": "b", "b": "a"}[tt.newOne]
			first := resolveOK(t, w.resolver(), testManifest(plain(other)), nil).Lock
			r := w.resolver()
			r.Force = tt.force
			res, err := r.Resolve(context.Background(), testManifest(plain("a", "b")), first, nil)
			if !tt.force {
				if model.CodeOf(err) != model.CodeConflict {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil || len(res.Warnings) != 1 || res.Warnings[0].Code != model.CodeConflict {
				t.Fatalf("res = %+v, err = %v", res.Warnings, err)
			}
			// An accepted conflict does not block later, unrelated changes.
			w.release(mr, "c", "1", 1)
			r.Force = false
			resolveOK(t, r, testManifest(plain("a", "b", "c")), res.Lock)
		})
	}
}

func TestDuplicateModID(t *testing.T) {
	w := newWorld(t)
	w.release(mr, "a", "1", 1)
	w.release(mr, "fork", "1", 1)
	w.modIDs["mr-fork"] = []string{"a"}
	_, err := w.resolver().Resolve(context.Background(), testManifest(plain("a", "fork")), nil, nil)
	var me *model.Error
	if !errors.As(err, &me) || me.Code != model.CodeConflict || !slices.Equal(me.Entries, []string{"a", "fork"}) {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdate(t *testing.T) {
	tests := []struct {
		name    string
		publish func(w *world)
		version string
		pairing model.Pairing
		warned  bool
	}{
		{name: "pair moves together", publish: func(w *world) { w.both("a", "2", 2) }, version: "2", pairing: model.PairSize, warned: false},
		{name: "counterpart lags", publish: func(w *world) { w.release(mr, "a", "2", 20) }, version: "2", pairing: model.PairNone, warned: true},
		{name: "counterpart unknown", publish: func(w *world) {
			w.both("a", "2", 2)
			w.catErr = codeErr(model.CodeNetwork)
		}, version: "2", pairing: model.PairPending, warned: true},
		{name: "nothing new keeps the pairing during an outage", publish: func(w *world) { w.catErr = codeErr(model.CodeNetwork) }, version: "1", pairing: model.PairSize, warned: false},
		{name: "stays on its source", publish: func(w *world) { w.release(cf, "a", "3", 3) }, version: "1", pairing: model.PairSize, warned: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t)
			w.both("a", "1", 1)
			m := testManifest(plain("a"))
			first := resolveOK(t, w.resolver(), m, nil).Lock
			before := cloneEntry(first.Entries["a"])
			tt.publish(w)
			res := resolveOK(t, w.resolver(), m, first, "a")
			e := res.Lock.Entries["a"]
			if e.Source != mr || e.Version != tt.version || e.Pairing != tt.pairing || (len(res.Warnings) > 0) != tt.warned {
				t.Fatalf("entry = %+v, warnings = %v", e, res.Warnings)
			}
			if rec, ok := e.Files[cf]; ok != e.Pairing.Paired() || ok && !strings.Contains(rec.Filename, tt.version) {
				t.Fatalf("counterpart = %+v", rec)
			}
			if !reflect.DeepEqual(first.Entries["a"], before) {
				t.Fatal("input lock was modified")
			}
		})
	}
}

func TestMinecraftChangeRebuildsDependencies(t *testing.T) {
	w := newWorld(t)
	w.release(mr, "a", "1", 1, required("mr-lib"))
	w.release(mr, "lib", "1", 1)
	w.release(mr, "old", "1", 1)
	first := resolveOK(t, w.resolver(), testManifest(plain("a")), nil).Lock
	// old is a dependency the new version of a no longer has, and it has no
	// release for the new Minecraft version.
	stale := cloneEntry(first.Entries["lib"])
	stale.Mods = map[string]string{"old": "1"}
	first.Entries["old"] = stale
	a := first.Entries["a"]
	a.Dependencies = []string{"lib", "old"}
	first.Entries["a"] = a

	for _, id := range []string{"mr-a", "mr-lib"} {
		newer := w.mr.releases[id][0]
		newer.Minecraft, newer.Version, newer.File.FileID = []string{"1.21.4"}, "2", id+"-2"
		w.mr.releases[id] = append(w.mr.releases[id], newer)
	}
	m := testManifest(plain("a"))
	m.Minecraft = "1.21.4"
	res := resolveOK(t, w.resolver(), m, first)
	wantKeys(t, res.Lock, "a", "lib")
	if res.Lock.Entries["lib"].Version != "2" || res.Lock.Minecraft != "1.21.4" || !slices.Equal(res.Removed, []string{"old"}) {
		t.Fatalf("lock = %+v, removed %v", res.Lock, res.Removed)
	}
}

type picker struct{ release platform.Release }

func (p picker) Pick(context.Context, string, string, string, model.Channel) (platform.Release, error) {
	return p.release, nil
}

func TestGitHubURLAndLocal(t *testing.T) {
	w := newWorld(t)
	var rel platform.Release
	rel.Version, rel.Name = "v1", "Release 1"
	rel.File.Source, rel.File.Repo, rel.File.Tag, rel.File.Filename, rel.File.Size = model.GitHub, "o/r", "v1", "gh.jar", 5
	rel.File.URL = "https://example.com/gh.jar"
	r := w.resolver()
	r.GitHub = picker{release: rel}

	var gh, direct, local manifest.Request
	gh.Source, gh.Repo = model.GitHub, "o/r"
	direct.Source, direct.URL, direct.SHA512 = model.URL, "https://example.com/dl/web.jar?token=x", "sha512-web.jar"
	local.Source, local.Path = model.Local, "jars/mine.jar"
	m := testManifest(map[string]manifest.Entry{"gh": entry(gh), "web": entry(direct), "mine": entry(local)})
	res := resolveOK(t, r, m, nil)
	for key, file := range map[string]string{"gh": "gh.jar", "web": "web.jar", "mine": "mine.jar"} {
		e := res.Lock.Entries[key]
		if e.Pairing != model.PairNone || e.File().Filename != file || e.File().Hashes.SHA512 != "sha512-"+file || e.Side != model.SideBoth || e.Version == "" {
			t.Errorf("%s = %+v", key, e)
		}
	}
	again := resolveOK(t, r, m, res.Lock, "gh", "web", "mine")
	if !reflect.DeepEqual(again.Lock, res.Lock) {
		t.Fatalf("unchanged files rewrote the lock: %+v", again.Lock)
	}

	direct.URL = "https://example.com/?token=secret"
	_, err := r.Resolve(context.Background(), testManifest(map[string]manifest.Entry{"web": entry(direct)}), nil, nil)
	if model.CodeOf(err) != model.CodeUnsafePath || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err = %v", err)
	}
}

// The other tests use readable fake IDs; this one uses values the lock accepts.
func TestResultIsAValidLock(t *testing.T) {
	w := newWorld(t)
	hex := func(n int) string { return strings.Repeat("a", n) }
	add := func(s model.Source, slug, project, file string, deps ...platform.Dependency) {
		var p platform.Project
		p.Source, p.ID, p.Slug, p.Name = s, project, slug, slug
		var r platform.Release
		r.Version, r.Minecraft, r.Loaders, r.Published, r.Dependencies = "1", []string{mc}, []string{"neoforge"}, day(1), deps
		r.File.Source, r.File.ProjectID, r.File.FileID, r.File.Filename, r.File.Size = s, project, file, slug+".jar", int64(len(slug))
		if s == mr {
			r.File.Hashes.SHA1, r.File.Hashes.SHA512 = hex(40), hex(128)
			r.File.URL = "https://cdn.modrinth.com/" + slug + ".jar"
		}
		w.on(s).projects[project], w.on(s).releases[project] = p, []platform.Release{r}
		w.modIDs[project] = []string{slug}
	}
	add(mr, "aa", "AAAAAAAA", "BBBBBBBB", required("CCCCCCCC"))
	add(mr, "lib", "CCCCCCCC", "DDDDDDDD")
	add(cf, "only", "77", "88")
	w.ids = []catalog.Identity{{ModDexID: 1, ModrinthID: "AAAAAAAA", CurseForgeID: "", Slug: "aa", Name: "aa", Type: model.TypeMod}}
	r := w.resolver()
	r.Fetch = func(_ context.Context, _ string, f model.FileRef) (Download, error) {
		return Download{Hashes: model.Hashes{SHA1: hex(40), SHA512: hex(128), Fingerprint: 3}, Size: 4, Metadata: w.metadata(f.ProjectID)}, nil
	}
	m := testManifest(plain("aa", "only"))
	m.Loader.Version = "21.1.1"
	res := resolveOK(t, r, m, nil)
	if err := lock.Validate(res.Lock, m); err != nil {
		t.Fatal(err)
	}
	data, err := lock.Encode(res.Lock)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := lock.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if stale := lock.Compare(parsed, m); stale.Stale() {
		t.Fatalf("stale: %+v", stale)
	}
	again, err := lock.Encode(resolveOK(t, r, m, parsed).Lock)
	if err != nil || string(again) != string(data) {
		t.Fatalf("resolving nothing changed the bytes: %v\n%s", err, again)
	}
}

func TestDuplicateModIDThatNeverLoadTogether(t *testing.T) {
	w := newWorld(t)
	w.release(mr, "a", "1", 1)
	w.release(mr, "fork", "1", 1)
	w.modIDs["mr-fork"] = []string{"a"}
	m := testManifest(plain("a", "fork"))
	off := m.Mods["fork"]
	off.Optional, off.Default = true, new(bool)
	m.Mods["fork"] = off
	resolveOK(t, w.resolver(), m, nil)
}

func TestResolveErrors(t *testing.T) {
	w := newWorld(t)
	w.release(mr, "a", "1", 1, required("mr-missing"))
	_, err := w.resolver().Resolve(context.Background(), testManifest(plain("a")), nil, []string{"nope"})
	if model.CodeOf(err) != model.CodeNotFound {
		t.Fatalf("unknown key: %v", err)
	}
	_, err = w.resolver().Resolve(context.Background(), testManifest(plain("a")), nil, nil)
	var me *model.Error
	if !errors.As(err, &me) || me.Code != model.CodeNotFound || !slices.Equal(me.Entries, []string{"a"}) {
		t.Fatalf("missing dependency: %v", err)
	}
}

// JEI needs MezzConfig, which has only ever published betas.
func TestDependencyFallsBackToLessStable(t *testing.T) {
	publish := func(w *world, v string, when int, c model.Channel) { w.release(mr, "b", v, when).Channel = c }
	tests := []struct {
		name    string
		publish func(w *world)
		version string
		warned  bool
	}{
		{name: "release wins over a newer beta", publish: func(w *world) {
			publish(w, "1", 1, model.ChannelRelease)
			publish(w, "2", 2, model.ChannelBeta)
		}, version: "1", warned: false},
		{name: "beta wins over a newer alpha", publish: func(w *world) {
			publish(w, "1", 1, model.ChannelBeta)
			publish(w, "2", 2, model.ChannelAlpha)
		}, version: "1", warned: true},
		{name: "alpha is last", publish: func(w *world) { publish(w, "1", 1, model.ChannelAlpha) }, version: "1", warned: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t)
			w.release(mr, "a", "1", 1, required("mr-b"))
			tt.publish(w)
			m := testManifest(plain("a"))
			res := resolveOK(t, w.resolver(), m, nil)
			warned := slices.ContainsFunc(res.Warnings, func(x model.Warning) bool { return x.Code == WarnUnstable })
			if got := res.Lock.Entries["b"].Version; got != tt.version || warned != tt.warned {
				t.Fatalf("version %s, warnings %v", got, res.Warnings)
			}
			// Updating the dependency by name works too, and does not nag.
			if again := resolveOK(t, w.resolver(), m, res.Lock, "b"); len(again.Warnings) != 0 || again.Lock.Entries["b"].Version != tt.version {
				t.Fatalf("update: %+v, %v", again.Lock.Entries["b"], again.Warnings)
			}
		})
	}
}

// A mod the user asked for never leaves its channel on its own.
func TestRequestedEntryKeepsItsChannel(t *testing.T) {
	w := newWorld(t)
	w.release(mr, "a", "1", 1).Channel = model.ChannelBeta
	_, err := w.resolver().Resolve(context.Background(), testManifest(plain("a")), nil, nil)
	if model.CodeOf(err) != model.CodeNoVersion {
		t.Fatalf("error = %v", err)
	}
}

func TestResolveNamesEveryEntryWithoutAFile(t *testing.T) {
	w := newWorld(t)
	w.release(mr, "good", "1", 1)
	w.release(mr, "old", "1", 1).Minecraft = []string{"1.12.2"}
	_, err := w.resolver().Resolve(context.Background(), testManifest(plain("good", "old", "typo")), nil, nil)
	var me *model.Error
	if !errors.As(err, &me) || me.Code != model.CodeNoVersion || len(me.Entries) != 2 ||
		!strings.HasPrefix(me.Entries[0], "old: ") || !strings.HasPrefix(me.Entries[1], "typo: ") {
		t.Fatalf("err = %+v", err)
	}
}

// TestQuiltStandIn: QSL contains Fabric API, so a Quilt pack with it does not get
// the other as well.
func TestQuiltStandIn(t *testing.T) {
	deps := []platform.Dependency{exactly("P7dR8mSH", "v1")}
	for name, tt := range map[string]struct {
		loader, library string
		want            string
	}{
		"quilt with QSL":  {model.LoaderQuilt, "qvIfYCYJ", "qsl"},
		"quilt without":   {model.LoaderQuilt, "other", ""},
		"fabric with QSL": {model.LoaderFabric, "qvIfYCYJ", ""},
	} {
		m := testManifest(plain("a", "qsl"))
		m.Loader.Name = tt.loader
		library := lock.Entry{Type: model.TypeMod, Source: mr, Files: map[model.Source]model.FileRef{mr: {ProjectID: tt.library}}}
		s := newSession(newWorld(t).resolver(), m, &lock.Lock{Minecraft: m.Minecraft, Loader: m.Loader, Entries: map[string]lock.Entry{"qsl": library}})
		w := wanted{parent: "a", source: mr, project: deps[0].ProjectID, version: deps[0].VersionID, id: catalog.Identity{}, slug: ""}
		if got := s.standIn(w); got != tt.want {
			t.Errorf("%s: %q", name, got)
		}
		if tt.want == "" {
			continue
		}
		s.edges["a"] = map[string]bool{}
		added, err := s.add(t.Context(), []wanted{w})
		if err != nil || len(added) != 0 || !s.edges["a"]["qsl"] || len(s.pins["qsl"]) != 0 {
			t.Errorf("%s: added %v, edges %v, pins %v, %v", name, added, s.edges, s.pins, err)
		}
	}
}

// TestOtherLoaderReadsAgain: a jar for several loaders says something else to
// each, so an unchanged file is read again.
func TestOtherLoaderReadsAgain(t *testing.T) {
	w := newWorld(t)
	r := w.release(mr, "a", "1", 1)
	r.Loaders = []string{"neoforge", "fabric"}
	m := testManifest(plain("a"))
	before := resolveOK(t, w.resolver(), m, nil).Lock
	w.fetched = nil
	m.Loader.Version = "21.1.201"
	resolveOK(t, w.resolver(), m, before)
	if len(w.fetched) != 0 {
		t.Fatalf("another version fetched %v", w.fetched)
	}
	m.Loader = model.Loader{Name: model.LoaderFabric, Version: "0.20.1"}
	resolveOK(t, w.resolver(), m, before)
	if len(w.fetched) != 1 {
		t.Fatalf("another loader fetched %v", w.fetched)
	}
}
