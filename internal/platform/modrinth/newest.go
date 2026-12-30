package modrinth

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// newestKey is a NewestQuery without the file, which only finds the project.
type newestKey struct {
	projectID string
	newestGroup
}

// newestGroup is what queries must share to go in one request.
type newestGroup struct {
	minecraft string
	loaders   string // joined with commas, in order
	channel   model.Channel
}

func groupOf(f platform.Filter, channel model.Channel) newestGroup {
	if channel == "" {
		channel = model.ChannelRelease
	}
	return newestGroup{minecraft: f.Minecraft, loaders: strings.Join(f.Loaders, ","), channel: channel}
}

// Newest implements platform.Warmer.
func (c *Client) Newest(projectID string, f platform.Filter, channel model.Channel) (platform.Release, bool) {
	c.memo.mu.Lock()
	defer c.memo.mu.Unlock()
	r, ok := c.memo.newest[newestKey{projectID: projectID, newestGroup: groupOf(f, channel)}]
	return r, ok
}

// warmNewest answers queries in one request for each group and loader. What a
// failure leaves open is decided by the project's list of versions.
func (c *Client) warmNewest(ctx context.Context, queries []platform.NewestQuery) {
	queries, err := c.withFiles(ctx, queries)
	if err != nil || len(queries) < 2 {
		return // one list of versions is as cheap
	}
	groups := map[newestGroup][]platform.NewestQuery{}
	var order []newestGroup
	for _, q := range queries {
		g := groupOf(q.Filter, q.Channel)
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], q)
	}
	for _, g := range order {
		if err := c.newestOf(ctx, g, groups[g]); err != nil {
			return
		}
	}
}

// withFiles names projects by their ID, and gives the queries without a file one
// of any version of the project. What that does not find is left out.
func (c *Client) withFiles(ctx context.Context, queries []platform.NewestQuery) ([]platform.NewestQuery, error) {
	var out []platform.NewestQuery
	open := map[string][]platform.NewestQuery{} // by version ID
	for _, q := range queries {
		if p, ok := c.memo.project(q.Project); ok {
			q.Project = p.ID
		}
		if q.SHA512 != "" {
			out = append(out, q)
		} else if version := c.memo.versionOf(q.Project); version != "" {
			open[version] = append(open[version], q)
		}
	}
	// Finding the files and then the updates takes two requests or more.
	if len(open) < 3 {
		return out, nil
	}
	for ids := range slices.Chunk(slices.Sorted(maps.Keys(open)), idChunk) {
		versions, err := c.versions(ctx, ids, httpx.Reuse{For: 0, Tag: ""})
		if err != nil {
			return nil, err
		}
		for _, v := range versions {
			if len(v.Files) == 0 || v.Files[0].Hashes.SHA512 == "" {
				continue
			}
			for _, q := range open[v.ID] {
				q.SHA512 = v.Files[0].Hashes.SHA512
				out = append(out, q)
			}
		}
	}
	return out, nil
}

// newestOf asks for one loader at a time, since a file for a preferred loader
// wins over a newer one for another. Without loaders any will do.
func (c *Client) newestOf(ctx context.Context, g newestGroup, left []platform.NewestQuery) error {
	tiers := [][]string{{}}
	if g.loaders != "" {
		tiers = nil
		for _, l := range strings.Split(g.loaders, ",") {
			tiers = append(tiers, []string{l})
		}
	}
	for _, loaders := range tiers {
		var next []platform.NewestQuery
		for chunk := range slices.Chunk(left, hashChunk) {
			found, err := c.updates(ctx, g, loaders, chunk)
			if err != nil {
				return err
			}
			var versions []apiVersion
			for _, q := range chunk {
				// A file can belong to several projects.
				i := slices.IndexFunc(found[q.SHA512], func(v apiVersion) bool { return v.ProjectID == q.Project })
				if i < 0 {
					next = append(next, q)
				} else if v := found[q.SHA512][i]; len(v.Files) > 0 {
					versions = append(versions, v)
				} // Without a file the list tells which version is next.
			}
			if err := c.resolveDependencies(ctx, versions); err != nil {
				return err
			}
			releases := convertAll(versions)
			c.memo.addReleases(releases)
			c.memo.addNewest(g, releases)
		}
		left = next
	}
	return nil
}

func (m *memo) addNewest(g newestGroup, releases []platform.Release) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range releases {
		m.newest[newestKey{projectID: r.File.ProjectID, newestGroup: g}] = r
	}
}

// updates returns, for the hash of a file, the newest version that fits of each
// project the file belongs to.
func (c *Client) updates(ctx context.Context, g newestGroup, loaders []string, queries []platform.NewestQuery) (map[string][]apiVersion, error) {
	if len(queries) == 0 {
		return map[string][]apiVersion{}, nil
	}
	var types, minecraft []string
	for _, t := range []model.Channel{model.ChannelRelease, model.ChannelBeta, model.ChannelAlpha} {
		if g.channel.Allows(t) {
			types = append(types, string(t))
		}
	}
	if g.minecraft != "" {
		minecraft = []string{g.minecraft}
	}
	hashes := make([]string, len(queries))
	for i, q := range queries {
		hashes[i] = q.SHA512
	}
	body, err := json.Marshal(struct {
		Hashes    []string `json:"hashes"`
		Algorithm string   `json:"algorithm"`
		Loaders   []string `json:"loaders"`
		Minecraft []string `json:"game_versions"`
		Types     []string `json:"version_types"`
	}{Hashes: hashes, Algorithm: "sha512", Loaders: loaders, Minecraft: minecraft, Types: types})
	if err != nil {
		return nil, fmt.Errorf("encode update lookup: %w", err)
	}
	req := c.request(http.MethodPost, c.base+"/version_files/update_many", body)
	req.Header = map[string]string{"Content-Type": "application/json"}
	found, err := httpx.DoJSON[map[string][]apiVersion](ctx, c.http, req)
	if err != nil {
		return nil, apiError(err, "Modrinth update lookup")
	}
	return found, nil
}
