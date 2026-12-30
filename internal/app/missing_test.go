package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestAddMissing(t *testing.T) {
	ctx := context.Background()
	t.Run("a project that brings the mod is verified and added", func(t *testing.T) {
		w := standard(t)
		w.write("addon.jar", needyJar(t, "addon", "jei", ""))
		w.add("addon.jar")

		res, _, err := w.d.AddMissing(ctx, w.dir, AddOptions{DryRun: true})
		if err != nil || len(res.Entries) != 0 || len(res.Missing) != 1 || res.Missing[0].Mod != "jei" ||
			!slices.Equal(res.Missing[0].NeededBy, []string{"addon"}) || len(res.Missing[0].Candidates) != 1 {
			t.Fatalf("dry run = %+v, %v", res, err)
		}
		if _, ok := w.pack().Lock.Entries["jei"]; ok {
			t.Fatal("a dry run added the project")
		}

		res, _, err = w.d.AddMissing(ctx, w.dir, AddOptions{})
		if err != nil || len(res.Entries) != 1 || res.Entries[0].Key != "jei" || len(res.Missing) != 0 {
			t.Fatalf("add = %+v, %v", res, err)
		}
		if _, ok := w.pack().Lock.Entries["jei"]; !ok {
			t.Fatal("the provider is not in the pack")
		}
	})
	t.Run("a project that does not bring the mod is not added", func(t *testing.T) {
		w := standard(t)
		w.write("addon.jar", needyJar(t, "addon", "gone", ""))
		w.add("addon.jar")
		res, _, err := w.d.AddMissing(ctx, w.dir, AddOptions{})
		if err != nil || len(res.Entries) != 0 || len(res.Missing) != 1 || res.Missing[0].Mod != "gone" || len(res.Missing[0].Candidates) != 0 {
			t.Fatalf("add = %+v, %v", res, err)
		}
		if _, ok := w.pack().Lock.Entries["jei"]; ok {
			t.Fatal("added a project that does not have the mod")
		}
	})
	t.Run("nothing is missing", func(t *testing.T) {
		w := standard(t)
		w.add("jei")
		res, _, err := w.d.AddMissing(ctx, w.dir, AddOptions{})
		if err != nil || len(res.Entries) != 0 || len(res.Missing) != 0 {
			t.Fatalf("add = %+v, %v", res, err)
		}
	})
	t.Run("projects are not named with it", func(t *testing.T) {
		w := standard(t)
		_, _, err := w.d.AddMissing(ctx, w.dir, AddOptions{Refs: []string{"jei"}})
		wantCode(t, err, model.CodeUsage)
		_, _, err = w.d.AddMissing(ctx, w.dir, AddOptions{Pin: "1"})
		wantCode(t, err, model.CodeUsage)
	})
	t.Run("no pack", func(t *testing.T) {
		w := standard(t)
		_, _, err := w.d.AddMissing(ctx, t.TempDir(), AddOptions{})
		wantCode(t, err, model.CodePackNotFound)
		_ = w
	})
}

func TestPickProvider(t *testing.T) {
	one := []Provider{{Slug: "a"}}
	two := []Provider{{Slug: "a"}, {Slug: "b"}}
	choose := func(want string) func(string, []string) (string, error) {
		return func(mod string, choices []string) (string, error) {
			if mod != "m" || !slices.Equal(choices, []string{"a", "b"}) {
				t.Errorf("asked %q %v", mod, choices)
			}
			return want, nil
		}
	}
	tests := []struct {
		name       string
		candidates []Provider
		opts       AddOptions
		want       string
		err        bool
	}{
		{name: "none", candidates: nil, want: ""},
		{name: "one needs no question", candidates: one, want: "a"},
		{name: "several without a way to ask are only listed", candidates: two, want: ""},
		{name: "several in a dry run are only listed", candidates: two, opts: AddOptions{DryRun: true, Choose: choose("a")}, want: ""},
		{name: "several are chosen", candidates: two, opts: AddOptions{Choose: choose("b")}, want: "b"},
		{name: "an answer that is none of them", candidates: two, opts: AddOptions{Choose: choose("zz")}, want: ""},
		{name: "a failed question", candidates: two, opts: AddOptions{Choose: func(string, []string) (string, error) { return "", errors.New("no") }}, err: true},
	}
	for _, tt := range tests {
		got, err := pickProvider("m", tt.candidates, tt.opts)
		switch {
		case (err != nil) != tt.err:
			t.Errorf("%s: err = %v", tt.name, err)
		case tt.want == "" && got != nil, tt.want != "" && (got == nil || got.Slug != tt.want):
			t.Errorf("%s: got %+v, want %q", tt.name, got, tt.want)
		}
	}
}
