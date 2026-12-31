package pkgio

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/gameopts"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

func codes(r Report) []model.Code {
	var out []model.Code
	for _, w := range r.Warnings {
		if w.Code == WarnOptions || w.Code == gameopts.WarnNoVersion {
			out = append(out, w.Code)
		}
	}
	return out
}

func TestExportOptions(t *testing.T) {
	const options = "version:1\ngui:3\nkey_a:x:CONTROL\n"
	tests := []struct {
		name    string
		mods    []string // mod IDs in the pack
		project string   // Modrinth project instead of a mod ID
		rule    manifest.Entry
		files   map[string]string
		want    map[string]string // paths with options in the name
		codes   []model.Code
	}{
		{name: "no mod", files: map[string]string{"client": options}, want: map[string]string{"options.txt": options}, codes: []model.Code{WarnOptions}},
		{name: "yosbr", mods: []string{"yosbr"}, files: map[string]string{"client": options}, want: map[string]string{yosbrOptions: options}},
		{name: "yosbr by project", project: "WwbubTsV", files: map[string]string{"client": options}, want: map[string]string{yosbrOptions: options}},
		{
			name: "default options wins, and the client file", mods: []string{"yosbr", "defaultoptions"},
			files: map[string]string{"client": options, "common": "version:1\ngui:9\n"},
			want:  map[string]string{defaultOptions: "version:1\ngui:3\n", defaultBindings: "key_a:x:CONTROL\n"},
		},
		{name: "only bindings", mods: []string{"defaultoptions"}, files: map[string]string{"common": "key_a:x\n"}, want: map[string]string{defaultBindings: "key_a:x\n"}},
		{
			name: "optional mod", mods: []string{"yosbr"}, rule: manifest.Entry{Optional: true},
			files: map[string]string{"client": options}, want: map[string]string{"options.txt": options}, codes: []model.Code{WarnOptions},
		},
		{
			name: "server mod", mods: []string{"yosbr"}, rule: manifest.Entry{Side: model.SideServer},
			files: map[string]string{"client": options}, want: map[string]string{"options.txt": options}, codes: []model.Code{WarnOptions},
		},
		{
			name: "no version", mods: []string{"yosbr"}, files: map[string]string{"client": "key_a:x\n"},
			want: map[string]string{yosbrOptions: "key_a:x\n"}, codes: []model.Code{gameopts.WarnNoVersion},
		},
		{
			name: "own template", mods: []string{"yosbr"}, files: map[string]string{"client": options, "common/config/yosbr": "gui:1\n"},
			want: map[string]string{"options.txt": options, yosbrOptions: "gui:1\n"}, codes: []model.Code{WarnOptions},
		},
		{name: "no options", mods: []string{"yosbr"}},
	}
	for _, tc := range tests {
		for _, target := range []Target{TargetModrinth, TargetCurseForge} {
			t.Run(tc.name+" "+string(target), func(t *testing.T) {
				o := tablePack(t)
				o.Target = target
				o.PackDir = t.TempDir()
				for dir, content := range tc.files {
					writeFiles(t, filepath.Join(o.PackDir, "files"), map[string]string{dir + "/options.txt": content})
				}
				e := o.Lock.Entries["paired"]
				e.Mods = map[string]string{}
				for _, id := range tc.mods {
					e.Mods[id] = "1"
				}
				if tc.project != "" {
					ref := e.Files[model.Modrinth]
					ref.ProjectID = tc.project
					e.Files[model.Modrinth] = ref
				}
				o.Lock.Entries["paired"], o.Manifest.Mods["paired"] = e, tc.rule
				report, files, _ := export(t, o)
				if got := codes(report); !slices.Equal(got, tc.codes) {
					t.Errorf("warnings %v, want %v", got, tc.codes)
				}
				got := map[string]string{}
				for name, content := range files {
					_, rel, _ := strings.Cut(name, "/")
					if strings.Contains(name, "overrides/") && !strings.Contains(rel, "mods/") {
						got[rel] = content
					}
				}
				if len(got) != len(tc.want) {
					t.Errorf("files %v", got)
				}
				for rel, content := range tc.want {
					if got[rel] != content {
						t.Errorf("%s = %q, want %q", rel, got[rel], content)
					}
				}
			})
		}
	}
}

func TestStrictStopsOnReplacedOptions(t *testing.T) {
	o := tablePack(t)
	for key := range o.Lock.Entries {
		if key != "mr" {
			delete(o.Lock.Entries, key)
			delete(o.Manifest.Mods, key)
		}
	}
	o.Strict, o.Check = true, true
	if _, err := Export(context.Background(), o); model.CodeOf(err) != model.CodeStrict || !strings.Contains(err.Error(), "options.txt") {
		t.Fatalf("error = %v", err)
	}
	o.Target = TargetServer
	if _, err := Export(context.Background(), o); err != nil {
		t.Fatalf("server: %v", err)
	}
}
