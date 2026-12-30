package pkgio

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform/modrinth"
)

func realFile(t *testing.T, pack, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "packs", pack, name)) //nolint:gosec // a fixture of this package
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// realPack zips the recorded index with made-up content for its overrides.
func realPack(t *testing.T, pack string) string {
	t.Helper()
	files := []zipFile{file("modrinth.index.json", string(realFile(t, pack, "modrinth.index.json")))}
	for name := range strings.Lines(string(realFile(t, pack, "overrides.txt"))) {
		name = strings.TrimSpace(name)
		files = append(files, file(name, string(content(name))))
	}
	return makeZip(t, files...)
}

// recordedModrinth is the real client, answered from the recorded responses.
func recordedModrinth(t *testing.T, pack string) *modrinth.Client {
	t.Helper()
	records := func(name string) (all []json.RawMessage) {
		if err := json.Unmarshal(realFile(t, pack, name), &all); err != nil {
			t.Fatal(err)
		}
		return all
	}
	projects := map[string]json.RawMessage{}
	for _, raw := range records("projects.json") {
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		projects[p.ID] = raw
	}
	versions := map[string]json.RawMessage{} // by either hash
	for _, raw := range records("versions.json") {
		var v struct {
			Files []struct {
				Hashes mrHashes `json:"hashes"`
			} `json:"files"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		for _, f := range v.Files {
			versions[f.Hashes.SHA1], versions[f.Hashes.SHA512] = raw, raw
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var answer any
		switch r.URL.Path {
		case "/projects":
			var ids []string
			if err := json.Unmarshal([]byte(r.URL.Query().Get("ids")), &ids); err != nil {
				t.Error(err)
			}
			found := []json.RawMessage{}
			for _, id := range ids {
				if raw, ok := projects[id]; ok {
					found = append(found, raw)
				}
			}
			answer = found
		case "/version_files":
			var body struct {
				Hashes []string `json:"hashes"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			found := map[string]json.RawMessage{}
			for _, h := range body.Hashes {
				if raw, ok := versions[h]; ok {
					found[h] = raw
				}
			}
			answer = found
		default:
			t.Errorf("no recorded answer for %s", r.URL)
			http.NotFound(w, r)
			return
		}
		if err := json.NewEncoder(w).Encode(answer); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(srv.Close)
	return modrinth.New(httpx.New(httpx.Options{
		UserAgent: "test", Timeout: 0, Retries: -1, MaxRetryAfter: 0, PerMinute: 0, CacheDir: "",
		Transport: nil, Sleep: nil, Now: nil,
	}), srv.URL, "")
}

// Packs published on Modrinth; testdata/packs/README.md says what each covers.
func TestImportRealPacks(t *testing.T) {
	tests := []struct {
		pack     string
		sources  map[model.Source]int
		files    int      // carried by the new pack, jars included
		fetched  []string // listed files that cannot be entries
		key      string
		requires []string // what key depends on
	}{
		{
			pack: "forgepony", sources: map[model.Source]int{model.Modrinth: 28}, files: 4, fetched: nil,
			key: "connector", requires: []string{"forgified-fabric-api"},
		},
		{
			pack: "rapid_optimization", sources: map[model.Source]int{model.Modrinth: 25, model.Local: 3}, files: 46, fetched: nil,
			key: "particle-core", requires: []string{"fzzy-config", "kotlin-for-forge"},
		},
		{
			pack: "create-infinite-skyblock", sources: map[model.Source]int{model.Modrinth: 71, model.URL: 1, model.Local: 2}, files: 91,
			fetched: []string{
				"global_packs/required_data/create-skyblock-tweaks-(neo)forge-v1.1.0.zip",
				"global_packs/required_data/skyblock-infinite-1-0-3.zip",
			},
			key: "supplementaries-squared", requires: []string{"moonlight", "supplementaries"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.pack, func(t *testing.T) {
			f := newFixtures(t)
			o := f.options(t)
			o.Modrinth = recordedModrinth(t, tt.pack)
			im := imported(t, realPack(t, tt.pack), o)
			dir, _, l := written(t, im)

			data, err := os.ReadFile(filepath.Join(dir, manifest.Filename)) //nolint:gosec // written by the test
			if err != nil {
				t.Fatal(err)
			}
			golden(t, "packs/"+tt.pack+"/packdex.golden.toml", data)

			sources := map[model.Source]int{}
			locked := map[string]model.FileRef{}
			for _, e := range l.Entries {
				sources[e.Source]++
				locked[e.Path()] = e.File()
			}
			if !maps.Equal(sources, tt.sources) {
				t.Errorf("sources %v, want %v", sources, tt.sources)
			}
			if got := l.Entries[tt.key].Dependencies; !slices.Equal(got, tt.requires) {
				t.Errorf("%s depends on %v, want %v", tt.key, got, tt.requires)
			}
			if !slices.Equal(f.fetcher.asked, tt.fetched) || len(im.Warnings) != len(tt.fetched) {
				t.Errorf("downloaded %q with warnings %v", f.fetcher.asked, im.Warnings)
			}
			if len(im.Files) != tt.files {
				t.Errorf("%d files, want %d", len(im.Files), tt.files)
			}

			var index mrIndex
			if err := json.Unmarshal(realFile(t, tt.pack, "modrinth.index.json"), &index); err != nil {
				t.Fatal(err)
			}
			for _, want := range index.Files {
				if slices.Contains(tt.fetched, want.Path) {
					continue
				}
				if got := locked[want.Path]; got.Hashes.SHA512 != want.Hashes.SHA512 || got.Size != want.FileSize {
					t.Errorf("%s is locked as %+v", want.Path, got)
				}
			}
		})
	}
}

func TestImportRealFabricPack(t *testing.T) {
	source := makeZip(t, file("modrinth.index.json", string(realFile(t, "optimizationn", "modrinth.index.json"))))
	_, err := Import(context.Background(), source, newFixtures(t).options(t))
	if model.CodeOf(err) != model.CodeImportInvalid || !strings.Contains(err.Error(), "fabric-loader") {
		t.Errorf("got %v", err)
	}
}
