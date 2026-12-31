// Package modrinth implements platform.Platform on the Modrinth API v2.
package modrinth

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

const (
	defaultBaseURL = "https://api.modrinth.com/v2"
	// Bulk GETs carry the IDs in the query, so chunks keep the URL short.
	idChunk        = 100
	hashChunk      = 500
	maxSearchLimit = 100
)

// Client talks to Modrinth. A token is only needed to see projects that are not
// public; it does not raise the rate limit.
type Client struct {
	http  *httpx.Client
	base  string
	token string
	memo  *memo
}

var (
	_ platform.Platform = (*Client)(nil)
	_ platform.Warmer   = (*Client)(nil)
)

// New builds a Client. baseURL includes the /v2 prefix; "" is the real API. An
// empty token makes anonymous requests.
func New(c *httpx.Client, baseURL, token string) *Client {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return &Client{http: c, base: strings.TrimRight(baseURL, "/"), token: token, memo: newMemo()}
}

// Name implements platform.Platform.
func (c *Client) Name() model.Source { return model.Modrinth }

type apiProject struct {
	ID          string   `json:"id"`
	Slug        string   `json:"slug"`
	Type        string   `json:"project_type"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	ClientSide  string   `json:"client_side"`
	ServerSide  string   `json:"server_side"`
	Downloads   int64    `json:"downloads"`
	Status      string   `json:"status"`
	Updated     string   `json:"updated"`
	Versions    []string `json:"versions"`
	Loaders     []string `json:"loaders"`
	Categories  []string `json:"categories"`
	IconURL     string   `json:"icon_url"`
	License     struct {
		ID string `json:"id"`
	} `json:"license"`
}

// Search hits differ from projects: the ID field is renamed, the license is a
// string and loaders are mixed into the categories.
type apiHit struct {
	ProjectID   string   `json:"project_id"`
	Slug        string   `json:"slug"`
	Type        string   `json:"project_type"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	ClientSide  string   `json:"client_side"`
	ServerSide  string   `json:"server_side"`
	Downloads   int64    `json:"downloads"`
	Categories  []string `json:"categories"`
	License     string   `json:"license"`
	IconURL     string   `json:"icon_url"`
}

type apiFile struct {
	Hashes struct {
		SHA1   string `json:"sha1"`
		SHA512 string `json:"sha512"`
	} `json:"hashes"`
	URL      string `json:"url"`
	Filename string `json:"filename"`
	Primary  bool   `json:"primary"`
	Size     int64  `json:"size"`
}

type apiDependency struct {
	VersionID string `json:"version_id"`
	ProjectID string `json:"project_id"`
	Type      string `json:"dependency_type"`
}

type apiVersion struct {
	ID           string          `json:"id"`
	ProjectID    string          `json:"project_id"`
	Name         string          `json:"name"`
	Number       string          `json:"version_number"`
	Type         string          `json:"version_type"`
	Published    time.Time       `json:"date_published"`
	GameVersions []string        `json:"game_versions"`
	Loaders      []string        `json:"loaders"`
	Files        []apiFile       `json:"files"`
	Dependencies []apiDependency `json:"dependencies"`
}

// Project implements platform.Platform.
func (c *Client) Project(ctx context.Context, ref string) (platform.Project, error) {
	what := fmt.Sprintf("Modrinth project %q", ref)
	seg, err := segment(ref, what)
	if err != nil {
		return platform.Project{}, err
	}
	if p, ok := c.memo.project(ref); ok {
		return p, nil
	}
	p, err := get[apiProject](ctx, c, "/project/"+seg, nil, httpx.Reuse{For: 0, Tag: ""}, what)
	if err != nil {
		return platform.Project{}, err
	}
	typ, ok := entryType(p.Type, p.Loaders)
	if !ok {
		return platform.Project{}, &model.Error{
			Code:    model.CodeNoVersion,
			Message: what + " is not a mod, resource pack or shader",
			Hint:    "Modpacks, plugins and data packs cannot be added to a pack",
			Entries: nil,
			Err:     nil,
		}
	}
	project := p.convert(typ)
	c.memo.addProject(project, &p)
	return project, nil
}

// Projects implements platform.Platform. Projects of a type the tool does not
// handle are omitted like unknown ones; Project says why.
func (c *Client) Projects(ctx context.Context, ids []string) (map[string]platform.Project, error) {
	out := make(map[string]platform.Project, len(ids))
	for chunk := range slices.Chunk(ids, idChunk) {
		query, err := idQuery(chunk)
		if err != nil {
			return nil, err
		}
		found, err := get[[]apiProject](ctx, c, "/projects", query, httpx.Reuse{For: 0, Tag: ""}, "Modrinth projects")
		if err != nil {
			return nil, err
		}
		for i := range found {
			if typ, ok := entryType(found[i].Type, found[i].Loaders); ok {
				project := found[i].convert(typ)
				out[project.ID] = project
				c.memo.addProject(project, &found[i])
			}
		}
	}
	return out, nil
}

// Search implements platform.Platform.
func (c *Client) Search(ctx context.Context, q platform.Query) ([]platform.Project, error) {
	types := model.Types()
	if q.Type != "" {
		types = []model.Type{q.Type}
	}
	// Facets are a list of AND groups, each a list of OR terms.
	typeFacet := make([]string, len(types))
	for i, t := range types {
		typeFacet[i] = "project_type:" + string(t)
	}
	facets := [][]string{typeFacet}
	if q.Minecraft != "" {
		facets = append(facets, []string{"versions:" + q.Minecraft})
	}
	// Resource packs and shaders have no mod loader to filter on.
	if q.Loader != "" && q.Type == model.TypeMod {
		var tags []string
		for _, name := range loader.FileTags(q.Loader, q.Minecraft) {
			tags = append(tags, "categories:"+name)
		}
		facets = append(facets, tags)
	}
	encoded, err := json.Marshal(facets)
	if err != nil {
		return nil, fmt.Errorf("encode search facets: %w", err)
	}
	query := url.Values{"query": {q.Text}, "facets": {string(encoded)}}
	if q.Limit > 0 {
		query.Set("limit", strconv.Itoa(min(q.Limit, maxSearchLimit)))
	}
	res, err := get[struct {
		Hits []apiHit `json:"hits"`
	}](ctx, c, "/search", query, httpx.Reuse{For: 0, Tag: ""}, "Modrinth search")
	if err != nil {
		return nil, err
	}
	out := make([]platform.Project, 0, len(res.Hits))
	for i := range res.Hits {
		h := &res.Hits[i]
		typ, ok := entryType(h.Type, h.Categories)
		if !ok {
			continue
		}
		p := apiProject{
			ID: h.ProjectID, Slug: h.Slug, Type: h.Type, Title: h.Title, Description: h.Description,
			ClientSide: h.ClientSide, ServerSide: h.ServerSide, Downloads: h.Downloads, Status: "", Updated: "", Versions: nil,
			Loaders: nil, Categories: nil, IconURL: h.IconURL, License: struct {
				ID string `json:"id"`
			}{ID: h.License},
		}
		out = append(out, p.convert(typ))
	}
	return out, nil
}

// Releases implements platform.Platform.
func (c *Client) Releases(ctx context.Context, projectID string, f platform.Filter) ([]platform.Release, error) {
	what := fmt.Sprintf("Modrinth versions of %q", projectID)
	seg, err := segment(projectID, what)
	if err != nil {
		return nil, err
	}
	query := url.Values{"include_changelog": {"false"}}
	if f.Minecraft != "" {
		if err := setList(query, "game_versions", []string{f.Minecraft}); err != nil {
			return nil, err
		}
	}
	if len(f.Loaders) > 0 {
		if err := setList(query, "loaders", f.Loaders); err != nil {
			return nil, err
		}
	}
	// The unfiltered list of a big project is megabytes, and rarely asked for.
	reuse := httpx.Reuse{For: 0, Tag: c.memo.updated(projectID)}
	if reuse.Tag != "" && f.Minecraft != "" {
		reuse.For = releasesReuse
	}
	versions, err := get[[]apiVersion](ctx, c, "/project/"+seg+"/version", query, reuse, what)
	if err != nil {
		return nil, err
	}
	// A version without files cannot be installed.
	versions = slices.DeleteFunc(versions, func(v apiVersion) bool { return len(v.Files) == 0 })
	slices.SortFunc(versions, func(a, b apiVersion) int {
		return cmp.Or(b.Published.Compare(a.Published), strings.Compare(b.ID, a.ID))
	})
	if err := c.resolveDependencies(ctx, versions); err != nil {
		return nil, err
	}
	out := convertAll(versions)
	c.memo.addReleases(out)
	return out, nil
}

// Release implements platform.Platform. projectID may be empty.
func (c *Client) Release(ctx context.Context, projectID, fileID string) (platform.Release, error) {
	what := fmt.Sprintf("Modrinth version %q", fileID)
	seg, err := segment(fileID, what)
	if err != nil {
		return platform.Release{}, err
	}
	path := "/version/" + seg
	if projectID != "" {
		project, err := segment(projectID, fmt.Sprintf("Modrinth project %q", projectID))
		if err != nil {
			return platform.Release{}, err
		}
		what += fmt.Sprintf(" of project %q", projectID)
		path = "/project/" + project + path
	}
	if r, ok := c.memo.release(projectID, fileID); ok {
		return r, nil
	}
	v, err := get[apiVersion](ctx, c, path, nil, httpx.Reuse{For: 0, Tag: ""}, what)
	if err != nil {
		return platform.Release{}, err
	}
	// The project route also accepts version numbers, which can be ambiguous.
	if v.ID != fileID {
		return platform.Release{}, notFound(what, nil)
	}
	if len(v.Files) == 0 {
		return platform.Release{}, &model.Error{
			Code: model.CodeNoVersion, Message: what + " has no file", Hint: "Choose another version",
			Entries: nil, Err: nil,
		}
	}
	one := []apiVersion{v}
	if err := c.resolveDependencies(ctx, one); err != nil {
		return platform.Release{}, err
	}
	out := convertAll(one)
	c.memo.addReleases(out)
	return out[0], nil
}

// ByHash implements platform.Platform. The release's file is the one that
// matched, which need not be the primary one.
func (c *Client) ByHash(ctx context.Context, h []model.Hashes) (map[model.Hashes]platform.Release, error) {
	out := make(map[model.Hashes]platform.Release, len(h))
	var unknown []model.Hashes
	for _, in := range h {
		if got, ok := c.memo.hash(in); !ok {
			unknown = append(unknown, in)
		} else if got.found {
			out[in] = got.release
		}
	}
	if len(unknown) == 0 {
		return out, nil
	}
	found, err := c.byHash(ctx, unknown)
	if err != nil {
		return nil, err
	}
	c.memo.addHashes(unknown, found)
	maps.Copy(out, found)
	return out, nil
}

func (c *Client) byHash(ctx context.Context, h []model.Hashes) (map[model.Hashes]platform.Release, error) {
	type match struct {
		version int
		file    apiFile
	}
	var versions []apiVersion
	matches := make(map[model.Hashes]match, len(h))
	for _, algorithm := range []string{"sha512", "sha1"} {
		wanted := make(map[string][]model.Hashes)
		var digests []string
		for _, in := range h {
			digest := digestOf(in.SHA1, in.SHA512, algorithm)
			if _, done := matches[in]; done || digest == "" {
				continue
			}
			if _, seen := wanted[digest]; !seen {
				digests = append(digests, digest)
			}
			wanted[digest] = append(wanted[digest], in)
		}
		for chunk := range slices.Chunk(digests, hashChunk) {
			found, err := c.versionFiles(ctx, chunk, algorithm)
			if err != nil {
				return nil, err
			}
			for _, digest := range chunk {
				v, ok := found[digest]
				if !ok {
					continue
				}
				i := slices.IndexFunc(v.Files, func(f apiFile) bool {
					return digestOf(f.Hashes.SHA1, f.Hashes.SHA512, algorithm) == digest
				})
				if i < 0 {
					continue
				}
				for _, in := range wanted[digest] {
					matches[in] = match{version: len(versions), file: v.Files[i]}
				}
				versions = append(versions, v)
			}
		}
	}
	if err := c.resolveDependencies(ctx, versions); err != nil {
		return nil, err
	}
	out := make(map[model.Hashes]platform.Release, len(matches))
	for in, m := range matches {
		out[in] = versions[m.version].convert(m.file)
	}
	return out, nil
}

// Open implements platform.Platform. The token is not sent to the download host.
func (c *Client) Open(ctx context.Context, f model.FileRef) (io.ReadCloser, error) {
	what := fmt.Sprintf("Modrinth file %q", f.Filename)
	body, err := c.http.Stream(ctx, httpx.Request{
		Method: http.MethodGet, URL: f.URL, Header: nil, Body: nil, Credential: nil, MaxBytes: 0,
	})
	if err != nil {
		return nil, apiError(err, what)
	}
	return body, nil
}

func (c *Client) versionFiles(ctx context.Context, digests []string, algorithm string) (map[string]apiVersion, error) {
	body, err := json.Marshal(struct {
		Hashes    []string `json:"hashes"`
		Algorithm string   `json:"algorithm"`
	}{Hashes: digests, Algorithm: algorithm})
	if err != nil {
		return nil, fmt.Errorf("encode hash lookup: %w", err)
	}
	req := c.request(http.MethodPost, c.base+"/version_files", body)
	req.Header = map[string]string{"Content-Type": "application/json"}
	found, err := httpx.DoJSON[map[string]apiVersion](ctx, c.http, req)
	if err != nil {
		return nil, apiError(err, "Modrinth hash lookup")
	}
	return found, nil
}

// resolveDependencies fills in the project of dependencies that only name a
// version. One whose version is gone keeps just the version ID.
func (c *Client) resolveDependencies(ctx context.Context, versions []apiVersion) error {
	c.memo.addOwners(versions)
	var unknown []string
	for i := range versions {
		for _, d := range versions[i].Dependencies {
			if d.ProjectID == "" && d.VersionID != "" && d.Type != "embedded" && c.memo.owner(d.VersionID) == "" {
				unknown = append(unknown, d.VersionID)
			}
		}
	}
	slices.Sort(unknown)
	for chunk := range slices.Chunk(slices.Compact(unknown), idChunk) {
		found, err := c.versions(ctx, chunk, httpx.Reuse{For: ownersReuse, Tag: ""})
		if err != nil {
			return err
		}
		c.memo.addOwners(found)
	}
	for i := range versions {
		deps := versions[i].Dependencies
		for j := range deps {
			if deps[j].ProjectID == "" {
				deps[j].ProjectID = c.memo.owner(deps[j].VersionID)
			}
		}
	}
	return nil
}

func (p *apiProject) convert(typ model.Type) platform.Project {
	side := model.SideClient
	if typ == model.TypeMod {
		side = detectSide(p.ClientSide, p.ServerSide)
	}
	return platform.Project{
		Source:       model.Modrinth,
		ID:           p.ID,
		Slug:         p.Slug,
		Name:         p.Title,
		Summary:      p.Description,
		Type:         typ,
		Side:         side,
		License:      p.License.ID,
		PageURL:      "https://modrinth.com/" + string(typ) + "/" + url.PathEscape(p.Slug),
		Downloads:    p.Downloads,
		Archived:     p.Status == "archived",
		Distribution: nil,
		IconURL:      p.IconURL,
		Categories:   p.Categories,
	}
}

func (v *apiVersion) convert(f apiFile) platform.Release {
	channel := model.ChannelRelease
	switch v.Type {
	case "beta":
		channel = model.ChannelBeta
	case "alpha":
		channel = model.ChannelAlpha
	}
	loaders := make([]string, len(v.Loaders))
	for i, l := range v.Loaders {
		loaders[i] = strings.ToLower(l)
	}
	var deps []platform.Dependency
	for _, d := range v.Dependencies {
		kind := platform.DependencyKind(d.Type)
		switch kind {
		case platform.DependencyRequired, platform.DependencyOptional, platform.DependencyIncompatible:
		default:
			continue
		}
		// Entries naming only an external file cannot be resolved.
		if d.ProjectID == "" && d.VersionID == "" {
			continue
		}
		deps = append(deps, platform.Dependency{Kind: kind, ProjectID: d.ProjectID, VersionID: d.VersionID})
	}
	return platform.Release{
		File: model.FileRef{
			Source:       model.Modrinth,
			ProjectID:    v.ProjectID,
			FileID:       v.ID,
			Repo:         "",
			Tag:          "",
			Path:         "",
			Filename:     f.Filename,
			Size:         f.Size,
			Hashes:       model.Hashes{SHA1: f.Hashes.SHA1, SHA512: f.Hashes.SHA512, Fingerprint: 0},
			URL:          f.URL,
			Distribution: nil,
		},
		Name:         v.Name,
		Version:      v.Number,
		Channel:      channel,
		Published:    v.Published,
		Minecraft:    v.GameVersions,
		Loaders:      loaders,
		Dependencies: deps,
	}
}

// primaryFile expects at least one file.
func primaryFile(files []apiFile) apiFile {
	if i := slices.IndexFunc(files, func(f apiFile) bool { return f.Primary }); i >= 0 {
		return files[i]
	}
	return files[0]
}

func digestOf(sha1, sha512, algorithm string) string {
	if algorithm == "sha1" {
		return sha1
	}
	return sha512
}

// entryType maps a Modrinth project type. Modrinth files data packs and plugins
// under "mod", so those are told apart by their loaders.
func entryType(projectType string, loaders []string) (model.Type, bool) {
	switch projectType {
	case "resourcepack":
		return model.TypeResourcePack, true
	case "shader":
		return model.TypeShader, true
	case "mod":
		var mod, other bool
		for _, l := range loaders {
			switch l {
			case "fabric", "forge", "neoforge", "quilt", "liteloader", "modloader", "rift":
				mod = true
			case "datapack", "bukkit", "spigot", "paper", "purpur", "folia", "sponge",
				"bungeecord", "velocity", "waterfall", "geyser":
				other = true
			}
		}
		return model.TypeMod, mod || !other
	default:
		return "", false
	}
}

func detectSide(client, server string) model.Side {
	uses := func(s string) bool { return s == "required" || s == "optional" }
	switch {
	case uses(client) && uses(server):
		return model.SideBoth
	case uses(client) && server == "unsupported":
		return model.SideClient
	case uses(server) && client == "unsupported":
		return model.SideServer
	default:
		return ""
	}
}

// segment escapes a value used as one path segment. Dot segments would change
// which endpoint is called.
func segment(value, what string) (string, error) {
	if value == "" || value == "." || value == ".." {
		return "", notFound(what, nil)
	}
	return url.PathEscape(value), nil
}

func setList(query url.Values, key string, values []string) error {
	encoded, err := json.Marshal(values)
	if err != nil {
		return fmt.Errorf("encode %s: %w", key, err)
	}
	query.Set(key, string(encoded))
	return nil
}

func idQuery(ids []string) (url.Values, error) {
	query := url.Values{}
	err := setList(query, "ids", ids)
	return query, err
}

func (c *Client) request(method, target string, body []byte) httpx.Request {
	var credential *httpx.Credential
	if c.token != "" {
		// Modrinth takes the bare token, without "Bearer".
		credential = &httpx.Credential{Header: "Authorization", Value: c.token}
	}
	return httpx.Request{Method: method, URL: target, Header: nil, Body: body, Credential: credential, MaxBytes: 0, Reuse: httpx.Reuse{For: 0, Tag: ""}}
}

func get[T any](ctx context.Context, c *Client, path string, query url.Values, reuse httpx.Reuse, what string) (T, error) {
	target := c.base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req := c.request(http.MethodGet, target, nil)
	req.Reuse = reuse
	out, err := httpx.DoJSON[T](ctx, c.http, req)
	if err != nil {
		return out, apiError(err, what)
	}
	return out, nil
}

func notFound(what string, cause error) *model.Error {
	return &model.Error{
		Code: model.CodeNotFound, Message: what + " was not found", Hint: "Check the ID or slug",
		Entries: nil, Err: cause,
	}
}

func apiError(err error, what string) error {
	var coded *model.Error
	if errors.As(err, &coded) {
		return err
	}
	out := &model.Error{
		Code: model.CodePlatform, Message: what + " failed", Hint: "Try again later",
		Entries: nil, Err: err,
	}
	var status *httpx.StatusError
	if !errors.As(err, &status) {
		return out
	}
	switch status.Status {
	case http.StatusNotFound:
		return notFound(what, err)
	case http.StatusUnauthorized:
		out.Code, out.Hint = model.CodeUnauthorized, "Check MODRINTH_TOKEN or the stored token, and that it may read projects and versions"
	case http.StatusTooManyRequests:
		out.Code, out.Hint = model.CodeRateLimited, "Wait a minute and run the command again"
	}
	return out
}
