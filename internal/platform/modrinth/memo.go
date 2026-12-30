package modrinth

import (
	"context"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

const (
	// releasesReuse bounds how long a list of versions is reused between runs.
	// It is only reused while the project says it was not updated.
	releasesReuse = 5 * time.Minute
	// ownersReuse is long because a version never moves to another project.
	ownersReuse = 24 * time.Hour
)

// known is a project, when Modrinth last updated it and one of its versions.
type known struct {
	project platform.Project
	updated string
	version string // "" when it has none
}

// memo holds the answers of one run, so that nothing is asked twice. Modrinth
// allows 300 requests a minute and sends no caching headers.
type memo struct {
	mu       sync.Mutex
	projects map[string]known  // by ID
	slugs    map[string]string // slug to ID
	releases map[string]platform.Release
	owners   map[string]string // version ID to project ID
	hashes   map[model.Hashes]hashed
	newest   map[newestKey]platform.Release
}

// hashed is the answer to a hash lookup; found is false for an unknown file.
type hashed struct {
	release platform.Release
	found   bool
}

func newMemo() *memo {
	return &memo{
		mu: sync.Mutex{}, projects: map[string]known{}, slugs: map[string]string{},
		releases: map[string]platform.Release{}, owners: map[string]string{}, hashes: map[model.Hashes]hashed{},
		newest: map[newestKey]platform.Release{},
	}
}

func (m *memo) addProject(p platform.Project, from *apiProject) {
	k := known{project: p, updated: from.Updated, version: ""}
	if n := len(from.Versions); n > 0 {
		k.version = from.Versions[n-1]
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.projects[p.ID] = k
	if p.Slug != "" {
		m.slugs[p.Slug] = p.ID
	}
}

// project finds a project by ID or slug. A name that is one project's ID and
// another's slug is left for Modrinth to decide.
func (m *memo) project(ref string) (platform.Project, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	byID, isID := m.projects[ref]
	id, isSlug := m.slugs[ref]
	switch {
	case isID && isSlug && id != ref:
		return platform.Project{}, false
	case isID:
		return byID.project, true
	case isSlug:
		return m.projects[id].project, true
	}
	return platform.Project{}, false
}

// versionOf returns some version of a project, or "".
func (m *memo) versionOf(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.projects[id].version
}

// updated returns "" for a project that was not asked for.
func (m *memo) updated(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.projects[id].updated
}

func (m *memo) addReleases(releases []platform.Release) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range releases {
		m.releases[r.File.FileID] = r
		m.owners[r.File.FileID] = r.File.ProjectID
	}
}

// release finds a version. An empty projectID is any project.
func (m *memo) release(projectID, id string) (platform.Release, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.releases[id]
	return r, ok && (projectID == "" || projectID == r.File.ProjectID)
}

func (m *memo) addOwners(versions []apiVersion) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range versions {
		m.owners[versions[i].ID] = versions[i].ProjectID
	}
}

func (m *memo) owner(version string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.owners[version]
}

func (m *memo) addHashes(asked []model.Hashes, found map[model.Hashes]platform.Release) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, h := range asked {
		r, ok := found[h]
		m.hashes[h] = hashed{release: r, found: ok}
	}
}

func (m *memo) hash(h model.Hashes) (hashed, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	got, ok := m.hashes[h]
	return got, ok
}

// Warm implements platform.Warmer. A failure is left for the single request
// that needs the answer to report.
func (c *Client) Warm(ctx context.Context, n platform.Needs) {
	projects := missing(n.Projects, func(ref string) bool { _, ok := c.memo.project(ref); return ok })
	if len(projects) > 1 {
		if _, err := c.Projects(ctx, projects); err != nil {
			return
		}
	}
	releases := missing(n.Releases, func(id string) bool { _, ok := c.memo.release("", id); return ok })
	if len(releases) > 1 {
		if err := c.warmReleases(ctx, releases); err != nil {
			return
		}
	}
	if len(n.Hashes) > 1 {
		// ByHash remembers the answers.
		if _, err := c.ByHash(ctx, n.Hashes); err != nil {
			return
		}
	}
	c.warmNewest(ctx, n.Newest)
}

// missing returns the distinct values that are not known yet.
func missing(values []string, known func(string) bool) []string {
	out := slices.DeleteFunc(slices.Clone(values), func(v string) bool { return v == "" || known(v) })
	slices.Sort(out)
	return slices.Compact(out)
}

func (c *Client) warmReleases(ctx context.Context, ids []string) error {
	for chunk := range slices.Chunk(ids, idChunk) {
		versions, err := c.versions(ctx, chunk, httpx.Reuse{For: 0, Tag: ""})
		if err != nil {
			return err
		}
		versions = slices.DeleteFunc(versions, func(v apiVersion) bool { return len(v.Files) == 0 })
		if err := c.resolveDependencies(ctx, versions); err != nil {
			return err
		}
		c.memo.addReleases(convertAll(versions))
	}
	return nil
}

// versions asks for up to idChunk versions by ID. Unknown ones are left out.
func (c *Client) versions(ctx context.Context, ids []string, reuse httpx.Reuse) ([]apiVersion, error) {
	query := url.Values{"include_changelog": {"false"}}
	if err := setList(query, "ids", ids); err != nil {
		return nil, err
	}
	return get[[]apiVersion](ctx, c, "/versions", query, reuse, "Modrinth versions")
}

func convertAll(versions []apiVersion) []platform.Release {
	out := make([]platform.Release, len(versions))
	for i := range versions {
		out[i] = versions[i].convert(primaryFile(versions[i].Files))
	}
	return out
}
