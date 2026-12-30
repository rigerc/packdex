package modrinth

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

func TestNewest(t *testing.T) {
	t.Parallel()
	version := func(id, project, files string) string {
		return `{"id":"` + id + `","project_id":"` + project + `","version_type":"release","files":[` + files + `]}`
	}
	const file = `{"filename":"x.jar"}`
	// By loader, then by the hash of the locked file.
	answers := map[string]map[string]string{
		"neoforge": {
			"shared": version("other1", "other", file) + "," + version("a2", "a", file),
			"empty":  version("e2", "e", ""),
		},
		"forge": {"forge": version("f2", "f", file), "shared": version("a9", "a", file), "empty": version("e1", "e", file)},
		"":      {"pack": version("p2", "p", file), "pack2": version("q2", "q", file)},
	}
	var asked []string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Hashes  []string `json:"hashes"`
			Loaders []string `json:"loaders"`
			Types   []string `json:"version_types"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.URL.Path != "/version_files/update_many" {
			t.Errorf("%s: %v", r.URL.Path, err)
		}
		asked = append(asked, strings.Join(body.Loaders, "+")+" "+strings.Join(body.Types, "+")+": "+strings.Join(body.Hashes, " "))
		var found []string
		for hash, versions := range answers[strings.Join(body.Loaders, "+")] {
			if slices.Contains(body.Hashes, hash) {
				found = append(found, `"`+hash+`":[`+versions+`]`)
			}
		}
		reply(t, w, []byte("{"+strings.Join(found, ",")+"}"))
	})
	mods := platform.Filter{Minecraft: "1.20.1", Loaders: []string{"neoforge", "forge"}}
	packs := platform.Filter{Minecraft: "1.20.1", Loaders: nil}
	query := func(project, hash string, f platform.Filter, channel model.Channel) platform.NewestQuery {
		return platform.NewestQuery{ProjectID: project, SHA512: hash, Filter: f, Channel: channel}
	}
	c.Warm(context.Background(), platform.Needs{Projects: nil, Releases: nil, Hashes: nil, Newest: []platform.NewestQuery{
		query("a", "shared", mods, ""), query("e", "empty", mods, model.ChannelRelease), query("f", "forge", mods, ""),
		query("gone", "unknown", mods, ""), query("p", "pack", packs, model.ChannelBeta), query("q", "pack2", packs, model.ChannelBeta),
	}})
	want := []string{
		"neoforge release: shared empty forge unknown", "forge release: forge unknown",
		" release+beta: pack pack2",
	}
	if !slices.Equal(asked, want) {
		t.Errorf("asked %q, want %q", asked, want)
	}
	for _, tt := range []struct {
		project string
		filter  platform.Filter
		channel model.Channel
		want    string // "" when the list of versions must decide
	}{
		{"a", mods, model.ChannelRelease, "a2"}, // not the other project's, nor the newer Forge file
		{"f", mods, "", "f2"},
		{"e", mods, "", ""}, // its newest version has no file
		{"gone", mods, "", ""},
		{"p", packs, model.ChannelBeta, "p2"},
		{"p", packs, model.ChannelRelease, ""}, // not what was asked
		{"a", packs, model.ChannelRelease, ""},
	} {
		got, ok := c.Newest(tt.project, tt.filter, tt.channel)
		if ok != (tt.want != "") || got.File.FileID != tt.want {
			t.Errorf("Newest(%s, %v, %q) = %q, %v, want %q", tt.project, tt.filter, tt.channel, got.File.FileID, ok, tt.want)
		}
	}
}

func TestNewestFailure(t *testing.T) {
	t.Parallel()
	calls := 0
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) { calls++; w.WriteHeader(http.StatusNotFound) })
	f := platform.Filter{Minecraft: "1.21.1", Loaders: []string{"neoforge"}}
	q := platform.NewestQuery{ProjectID: "a", SHA512: "x", Filter: f, Channel: ""}
	beta := q
	beta.Channel = model.ChannelBeta
	c.Warm(context.Background(), platform.Needs{Projects: nil, Releases: nil, Hashes: nil, Newest: []platform.NewestQuery{q, beta}})
	if _, ok := c.Newest("a", f, ""); ok || calls != 1 {
		t.Errorf("known %v after %d requests, want to stop after the first failure", ok, calls)
	}
}
