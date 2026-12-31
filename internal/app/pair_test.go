package app

import (
	"context"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestPair(t *testing.T) {
	w := standard(t)
	ctx := context.Background()
	// Without a CurseForge file yet, jei has no counterpart to pair with.
	files := w.cf.releases[cfJEI]
	w.cf.releases[cfJEI] = nil
	w.md.down = true
	w.add("jei")
	w.md.down = false
	w.restart() // an outage is remembered for the whole run
	if got := w.pack().Lock.Entries["jei"].Pairing; got != model.PairPending {
		t.Fatalf("pairing = %s", got)
	}
	w.cf.releases[cfJEI] = files
	res, _, err := w.d.Pair(ctx, w.dir, "", "")
	if err != nil || len(res.Entries) != 1 || res.Entries[0].To != model.PairSHA1 {
		t.Fatalf("pair = %+v, %v", res, err)
	}
	w.pack()
	before := w.both()
	for _, c := range []struct {
		key, file string
		code      model.Code
	}{{"", "1", model.CodeUsage}, {"nope", "", model.CodeNotFound}, {"jei", "999", model.CodeConflict}} {
		_, _, err := w.d.Pair(ctx, w.dir, c.key, c.file)
		wantCode(t, err, c.code)
	}
	if w.both() != before {
		t.Fatal("a failed pair wrote")
	}
}

func TestPairByHand(t *testing.T) {
	w := standard(t)
	ctx := context.Background()
	other := w.release(model.CurseForge, cfJEI, "1.0-forge", makeJar(t, "jei", "different bytes"))
	w.cf.releases[cfJEI] = w.cf.releases[cfJEI][:1]
	w.add("jei")
	if w.pack().Lock.Entries["jei"].Pairing.Paired() {
		t.Fatal("paired without evidence")
	}
	before := w.both()
	_, _, err := w.d.Pair(ctx, w.dir, "jei", "4242")
	wantCode(t, err, model.CodeNotFound)
	if w.both() != before {
		t.Fatal("a failed pair wrote")
	}
	res, _, err := w.d.Pair(ctx, w.dir, "jei", other)
	if err != nil || res.Entries[0].To != model.PairManual {
		t.Fatalf("pair = %+v, %v", res, err)
	}
	if got := w.pack().Lock.Entries["jei"].Files[model.CurseForge].FileID; got != other {
		t.Fatalf("file = %s", got)
	}
}

func TestWithFingerprint(t *testing.T) {
	w := standard(t)
	ctx := context.Background()
	w.add("jei")
	e := w.pack().Lock.Entries["jei"]
	file := e.File()
	if e.Source != model.Modrinth || file.Hashes.Fingerprint != 0 {
		t.Fatalf("the lock stores a fingerprint for %+v", file)
	}
	if got := withFingerprint(ctx, w.d.Fetcher(w.dir), e); got.File().Hashes.Fingerprint == 0 {
		t.Error("a cached file has no fingerprint")
	}
	if e.File().Hashes.Fingerprint != 0 {
		t.Error("the entry of the lock was changed")
	}
	w.d.cacheDir = t.TempDir()
	if got := withFingerprint(ctx, w.d.Fetcher(w.dir), e); got.File().Hashes.Fingerprint != 0 {
		t.Error("a file that is not cached has a fingerprint")
	}
}
