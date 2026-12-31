package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/fetch"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
)

type openerFunc func(f model.FileRef) (io.ReadCloser, error)

func (o openerFunc) Open(_ context.Context, f model.FileRef) (io.ReadCloser, error) { return o(f) }

func TestFallbackOpener(t *testing.T) {
	down := &model.Error{Code: model.CodePlatform, Message: "down", Hint: "", Entries: nil, Err: nil}
	gone := &model.Error{Code: model.CodeNotFound, Message: "gone", Hint: "", Entries: nil, Err: nil}
	tests := []struct {
		name    string
		pairing model.Pairing
		primary error
		other   error
		want    bool
	}{
		{"sha1 pairing", model.PairSHA1, down, nil, true},
		{"fingerprint pairing", model.PairFingerprint, down, nil, true},
		{"size is not proof", model.PairSize, down, nil, false},
		{"manual is not proof", model.PairManual, down, nil, false},
		{"missing file is not an outage", model.PairSHA1, gone, nil, false},
		{"other fails too", model.PairSHA1, down, gone, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ref := model.FileRef{Source: model.Modrinth, Hashes: model.Hashes{SHA1: "", SHA512: "abc", Fingerprint: 0}}
			l := &lock.Lock{Minecraft: "1.21.1", Loader: model.Loader{Name: model.LoaderNeoForge, Version: "1"}, Entries: map[string]lock.Entry{
				"mod": {Source: model.Modrinth, Pairing: tt.pairing, Files: map[model.Source]model.FileRef{
					model.Modrinth: ref, model.CurseForge: {Source: model.CurseForge, FileID: "7"},
				}},
			}}
			f := newFallback(l)
			openers := map[model.Source]fetch.Opener{}
			openers[model.Modrinth] = fallbackOpener{primary: openerFunc(func(model.FileRef) (io.ReadCloser, error) {
				return nil, tt.primary
			}), others: openers, fallback: f}
			openers[model.CurseForge] = fallbackOpener{primary: openerFunc(func(got model.FileRef) (io.ReadCloser, error) {
				if got.FileID != "7" {
					t.Errorf("asked for %+v", got)
				}
				if tt.other != nil {
					return nil, tt.other
				}
				return io.NopCloser(strings.NewReader("x")), nil
			}), others: openers, fallback: f}

			body, err := openers[model.Modrinth].Open(context.Background(), ref)
			if got := err == nil; got != tt.want {
				t.Fatalf("err = %v", err)
			}
			if err != nil && !errors.Is(err, tt.primary) {
				t.Errorf("error %v is not the primary one", err)
			}
			if body != nil {
				_ = body.Close()
			}
			warnings := f.warnings()
			if tt.want != (len(warnings) == 1 && slices.Equal(warnings[0].Entries, []string{"mod"})) {
				t.Errorf("warnings = %+v", warnings)
			}
		})
	}
}

type preparer struct {
	openerFunc
	got []model.FileRef
}

func (p *preparer) Prepare(_ context.Context, files []model.FileRef) { p.got = files }

func TestFallbackOpenerPrepares(t *testing.T) {
	files := []model.FileRef{{Source: model.CurseForge, FileID: "7"}}
	p := &preparer{openerFunc: nil, got: nil}
	fallbackOpener{primary: p, others: nil, fallback: nil}.Prepare(context.Background(), files)
	if len(p.got) != 1 || p.got[0].FileID != "7" {
		t.Errorf("got %+v", p.got)
	}
	fallbackOpener{primary: openerFunc(nil), others: nil, fallback: nil}.Prepare(context.Background(), files) // cannot
}

func TestLoaderWarning(t *testing.T) {
	tests := []struct {
		name, dir, minecraft, version string
		warn                          bool
	}{
		{"nothing to see", "", "1.21.1", "21.1.200", false},
		{"same", "neoforge/21.1.200", "1.21.1", "21.1.200", false},
		{"other", "neoforge/21.1.1", "1.21.1", "21.1.200", true},
		{"1.20.1 same", "forge/1.20.1-47.1.106", "1.20.1", "47.1.106", false},
		{"1.20.1 other", "forge/1.20.1-47.1.1", "1.20.1", "47.1.106", true},
		{"1.20.1 other minecraft", "forge/1.19.2-43.0.0", "1.20.1", "47.1.106", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			game := t.TempDir()
			if tt.dir != "" {
				if err := os.MkdirAll(filepath.Join(game, "libraries/net/neoforged", tt.dir), 0o750); err != nil {
					t.Fatal(err)
				}
			}
			got := loaderWarning(game, tt.minecraft, model.Loader{Name: model.LoaderNeoForge, Version: tt.version})
			if (len(got) == 1) != tt.warn {
				t.Errorf("warnings = %+v", got)
			}
		})
	}
}
