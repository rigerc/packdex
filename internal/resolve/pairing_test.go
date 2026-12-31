package resolve

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

func candidateFile(id, name string, size int64, version string, published time.Time) catalog.Candidate {
	var f model.FileRef
	f.Source, f.FileID, f.Filename, f.Size = cf, id, name, size
	return catalog.Candidate{File: f, Version: version, Published: published}
}

func TestPairBySize(t *testing.T) {
	var file model.FileRef
	file.Filename, file.Size = "mezzconfig-1.21.1-neoforge-0.7.4.jar", 347845
	old := candidateFile("1", "mezzconfig-1.21.1-neoforge-0.7.3.jar", 347845, "mezzconfig-1.21.1-neoforge-0.7.3.jar", day(1))
	newer := candidateFile("2", "mezzconfig-1.21.1-neoforge-0.7.4.jar", 347845, "0.7.4", day(20))
	renamed := func(c catalog.Candidate, name string) catalog.Candidate { c.File.Filename = name; return c }
	tests := []struct {
		name     string
		items    []catalog.Candidate
		partial  bool
		version  string
		when     time.Time
		want     model.Pairing
		wantFile string
	}{
		{name: "MezzConfig by filename", items: []catalog.Candidate{old, newer}, partial: false, version: "0.7.4", when: day(20), want: model.PairSize, wantFile: "2"},
		{name: "MezzConfig by version", items: []catalog.Candidate{renamed(old, "x.jar"), renamed(newer, "y.jar")}, partial: false, version: "0.7.4+neoforge-1.21.1", when: day(20), want: model.PairSize, wantFile: "2"},
		{name: "several and nothing tells them apart", items: []catalog.Candidate{renamed(old, "x.jar"), renamed(newer, "y.jar")}, partial: false, version: "9", when: day(20), want: model.PairPending, wantFile: ""},
		{name: "same filename twice", items: []catalog.Candidate{newer, renamed(newer, "mezzconfig-1.21.1-neoforge-0.7.4.jar")}, partial: false, version: "0.7.4", when: day(20), want: model.PairPending, wantFile: ""},
		{name: "no size match", items: []catalog.Candidate{candidateFile("3", file.Filename, 1, "0.7.4", day(20))}, partial: false, version: "0.7.4", when: day(20), want: model.PairNone, wantFile: ""},
		{name: "incomplete and empty", items: nil, partial: true, version: "0.7.4", when: day(20), want: model.PairPending, wantFile: ""},
		{name: "incomplete with one match", items: []catalog.Candidate{old}, partial: true, version: "0.7.3", when: day(1), want: model.PairPending, wantFile: ""},
		{name: "one, other version but within 7 days", items: []catalog.Candidate{old}, partial: false, version: "0.7.4", when: day(8), want: model.PairSize, wantFile: "1"},
		{name: "one, other version and older", items: []catalog.Candidate{old}, partial: false, version: "0.7.4", when: day(9), want: model.PairPending, wantFile: ""},
		{name: "one, other version and unknown date", items: []catalog.Candidate{old}, partial: false, version: "0.7.4", when: time.Time{}, want: model.PairPending, wantFile: ""},
		{name: "one, same version long ago", items: []catalog.Candidate{old}, partial: false, version: "v0.7.3", when: day(30), want: model.PairSize, wantFile: "1"},
		{name: "dots are not separators", items: []catalog.Candidate{candidateFile("4", "z.jar", 347845, "0.73", day(1))}, partial: false, version: "0.7.3", when: day(30), want: model.PairPending, wantFile: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := file
			if strings.Contains(tt.name, "by version") || strings.Contains(tt.name, "tells them") {
				f.Filename = "other.jar"
			}
			got, c := PairBySize(f, tt.version, tt.when, catalog.Candidates{Items: tt.items, Complete: !tt.partial}, mc, "neoforge")
			id := ""
			if c != nil {
				id = c.File.FileID
			}
			if got != tt.want || id != tt.wantFile {
				t.Fatalf("got %s %q, want %s %q", got, id, tt.want, tt.wantFile)
			}
		})
	}
}

func TestPairerNeverWeakens(t *testing.T) {
	for _, value := range []model.Pairing{model.PairSHA1, model.PairFingerprint, model.PairManual, model.PairSize} {
		for _, failure := range []string{"nothing matches", "outage", "no key", "no catalog"} {
			t.Run(string(value)+"/"+failure, func(t *testing.T) {
				w := newWorld(t)
				w.release(mr, "a", "1", 1)
				other := w.release(cf, "a", "9", 30)
				w.link("a")
				p := Pairer{Platforms: w.resolver().Platforms, Catalog: w, Fingerprint: nil}
				switch failure {
				case "outage":
					w.catErr, w.cf.err = codeErr(model.CodeNetwork), codeErr(model.CodeNetwork)
				case "no key":
					delete(p.Platforms, cf)
				case "no catalog":
					p.Catalog = nil
				}
				e := newEntry(model.TypeMod, "A", "1", w.mr.releases["mr-a"][0].File)
				e.Files[cf], e.Pairing = other.File, value
				got, err := p.Pair(context.Background(), Subject{Entry: e, Minecraft: mc, Loader: "neoforge", Published: day(1), CounterpartID: ""})
				if err != nil || got.Pairing != value || got.Files[cf].FileID != other.File.FileID {
					t.Fatalf("got %s %+v, %v", got.Pairing, got.Files[cf], err)
				}
			})
		}
	}
}

func TestPairer(t *testing.T) {
	tests := []struct {
		name   string
		source model.Source
		typ    model.Type
		setup  func(w *world, p *Pairer, e *lock.Entry)
		want   model.Pairing
		fails  bool
	}{
		{name: "curseforge sha1 on modrinth", source: cf, typ: model.TypeShader, setup: func(_ *world, _ *Pairer, e *lock.Entry) {
			f := e.Files[cf]
			f.Hashes.SHA1 = "sha1-a-1.jar"
			e.Files[cf] = f
		}, want: model.PairSHA1, fails: false},
		{name: "curseforge without hash pairs by size", source: cf, typ: model.TypeResourcePack, setup: func(*world, *Pairer, *lock.Entry) {}, want: model.PairSize, fails: false},
		{name: "size upgrades to sha1", source: cf, typ: model.TypeMod, setup: func(w *world, _ *Pairer, e *lock.Entry) {
			e.Files[mr], e.Pairing = w.mr.releases["mr-a"][0].File, model.PairSize
			f := e.Files[cf]
			f.Hashes.SHA1 = "sha1-a-1.jar"
			e.Files[cf] = f
		}, want: model.PairSHA1, fails: false},
		{name: "fingerprint from the callback", source: mr, typ: model.TypeMod, setup: func(w *world, p *Pairer, _ *lock.Entry) {
			w.cf.releases["cf-a"][0].File.Hashes.Fingerprint = 7
			p.Fingerprint = func(context.Context, model.FileRef) (uint32, error) { return 7, nil }
		}, want: model.PairFingerprint, fails: false},
		{name: "download failure falls back to size", source: mr, typ: model.TypeMod, setup: func(_ *world, p *Pairer, _ *lock.Entry) {
			p.Fingerprint = func(context.Context, model.FileRef) (uint32, error) { return 0, codeErr(model.CodeNetwork) }
		}, want: model.PairSize, fails: false},
		{name: "no key never asks for a fingerprint", source: mr, typ: model.TypeMod, setup: func(w *world, p *Pairer, _ *lock.Entry) {
			delete(p.Platforms, cf)
			p.Fingerprint = func(context.Context, model.FileRef) (uint32, error) {
				w.t.Error("fingerprint computed without a key")
				return 0, nil
			}
		}, want: model.PairSize, fails: false},
		{name: "rejected key is pending", source: cf, typ: model.TypeMod, setup: func(w *world, _ *Pairer, _ *lock.Entry) {
			w.catErr = codeErr(model.CodeKeyMissing)
		}, want: model.PairPending, fails: false},
		{name: "unmapped project is pending", source: mr, typ: model.TypeMod, setup: func(w *world, _ *Pairer, _ *lock.Entry) { w.ids = nil }, want: model.PairPending, fails: false},
		{name: "integrity failure is an error", source: mr, typ: model.TypeMod, setup: func(_ *world, p *Pairer, _ *lock.Entry) {
			p.Fingerprint = func(context.Context, model.FileRef) (uint32, error) { return 0, codeErr(model.CodeIntegrity) }
		}, want: model.PairPending, fails: true},
		{name: "github is none", source: model.GitHub, typ: model.TypeMod, setup: func(*world, *Pairer, *lock.Entry) {}, want: model.PairNone, fails: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t)
			w.both("a", "1", 1)
			p := &Pairer{Platforms: w.resolver().Platforms, Catalog: w, Fingerprint: nil}
			var file model.FileRef
			file.Source = tt.source
			if tt.source.Counterpart() != "" {
				file = w.on(tt.source).releases[map[model.Source]string{mr: "mr-a", cf: "cf-a"}[tt.source]][0].File
			}
			e := newEntry(tt.typ, "A", "1", file)
			tt.setup(w, p, &e)
			got, err := p.Pair(context.Background(), Subject{Entry: e, Minecraft: mc, Loader: "neoforge", Published: time.Time{}, CounterpartID: ""})
			if (err != nil) != tt.fails {
				t.Fatalf("err = %v", err)
			}
			if got.Pairing != tt.want || got.Pairing.Paired() != (len(got.Files) == 2) {
				t.Fatalf("got %s with %v", got.Pairing, got.Files)
			}
		})
	}
}

func TestPairerCancelled(t *testing.T) {
	w := newWorld(t)
	w.both("a", "1", 1)
	w.catErr = context.Canceled
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := Pairer{Platforms: map[model.Source]platform.Platform{}, Catalog: w, Fingerprint: nil}
	e := newEntry(model.TypeMod, "A", "1", w.mr.releases["mr-a"][0].File)
	if _, err := p.Pair(ctx, Subject{Entry: e, Minecraft: mc, Loader: "neoforge", Published: day(1), CounterpartID: ""}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

// warmed records what it is asked to fetch in bulk.
type warmed struct {
	platform.Platform
	needs platform.Needs
}

func (w *warmed) Warm(_ context.Context, n platform.Needs) { w.needs = n }

func (w *warmed) Newest(string, platform.Filter, model.Channel) (platform.Release, bool) {
	return platform.Release{}, false
}

func TestWarmPairing(t *testing.T) {
	entry := func(source model.Source, project string, h model.Hashes, pairing model.Pairing) lock.Entry {
		var file model.FileRef
		file.Source, file.ProjectID, file.Hashes = source, project, h
		e := newEntry(model.TypeMod, project, "1", file)
		e.Pairing = pairing
		return e
	}
	none := model.Hashes{SHA1: "", SHA512: "", Fingerprint: 0}
	sized := entry(mr, "m2", none, model.PairSize)
	var guess model.FileRef
	guess.ProjectID = "20"
	sized.Files[cf] = guess
	modrinth, curse := &warmed{Platform: nil, needs: platform.Needs{}}, &warmed{Platform: nil, needs: platform.Needs{}}
	WarmPairing(context.Background(), map[model.Source]platform.Platform{mr: modrinth, cf: curse}, []lock.Entry{
		entry(mr, "m1", model.Hashes{SHA1: "s1", SHA512: "", Fingerprint: 7}, model.PairPending),
		sized,
		entry(mr, "m3", model.Hashes{SHA1: "s3", SHA512: "", Fingerprint: 9}, model.PairSHA1),
		entry(cf, "30", model.Hashes{SHA1: "s4", SHA512: "", Fingerprint: 8}, model.PairPending),
		entry(model.GitHub, "", none, model.PairNone),
	})
	want := map[*warmed]platform.Needs{
		modrinth: {Projects: []string{"m1", "m2"}, Releases: nil, Hashes: []model.Hashes{{SHA1: "s4", SHA512: "", Fingerprint: 0}}, Newest: nil},
		curse:    {Projects: []string{"20", "30"}, Releases: nil, Hashes: []model.Hashes{{SHA1: "", SHA512: "", Fingerprint: 7}}, Newest: nil},
	}
	for got, needs := range want {
		if !reflect.DeepEqual(got.needs, needs) {
			t.Errorf("asked for %+v, want %+v", got.needs, needs)
		}
	}
}
