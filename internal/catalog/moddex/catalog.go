package moddex

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

const (
	batchSize      = 100
	filesPerPage   = 50
	depsPerPage    = 100
	searchPerPage  = 50
	defaultResults = 20
	minQuery       = 3
	maxQuery       = 200
	// maxPages bounds a broken or hostile meta.last_page.
	maxPages = 200
)

// Lookup implements catalog.Catalog. A bare value is tried as a slug on both
// platforms; if they name different projects the result is ambiguous.
func (c *Client) Lookup(ctx context.Context, ref catalog.Ref) (catalog.Identity, error) {
	p, err := c.lookup(ctx, ref)
	if err != nil {
		return catalog.Identity{}, err
	}
	return p.identity(ref.Source), nil
}

func (c *Client) lookup(ctx context.Context, ref catalog.Ref) (wireProject, error) {
	if !hasMods(ref.Type) || ref.Value == "" {
		return wireProject{}, notFound("ModDex lists mods only")
	}
	if p, ok := c.known(ref); ok {
		return p, nil
	}
	query := url.Values{"type": {string(model.TypeMod)}}
	var path string
	switch ref.Source {
	case model.Modrinth, model.CurseForge:
		path = "/lookup/" + string(ref.Source) + "/" + url.PathEscape(ref.Value)
	case "":
		path = "/lookup"
		if _, err := strconv.ParseUint(ref.Value, 10, 63); err == nil {
			query.Set("curseforge_id", ref.Value)
		} else {
			query.Set("modrinth_slug", ref.Value)
			query.Set("curseforge_slug", ref.Value)
		}
	default:
		return wireProject{}, notFound("ModDex does not know " + string(ref.Source) + " projects")
	}
	resp, err := get[struct {
		Data wireProject `json:"data"`
	}](ctx, c, path, query)
	var e *model.Error
	if ref.Source == "" && errors.As(err, &e) && e.Code == model.CodeConflict {
		return wireProject{}, &model.Error{
			Code:    model.CodeAmbiguous,
			Message: ref.Value + " names different projects on Modrinth and CurseForge",
			Hint:    "prefix it with mr: or cf:",
			Entries: []string{"mr:" + ref.Value, "cf:" + ref.Value},
			Err:     e.Err,
		}
	}
	if err != nil {
		return wireProject{}, err
	}
	return c.remember(resp.Data)
}

// remember rejects an empty body such as {"data": null} and keeps the merged
// listings, which Counterparts needs.
func (c *Client) remember(p wireProject) (wireProject, error) {
	if p.ID == 0 {
		return wireProject{}, &model.Error{Code: model.CodePlatform, Message: "ModDex sent a response without a project", Hint: "retry, or use --catalog direct", Entries: nil, Err: nil}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sources[p.ID] = p.Sources
	// Pairing looks a project up by ID after add did so by name, and ModDex
	// allows few requests.
	id := p.identity("")
	for _, source := range []model.Source{model.Modrinth, model.CurseForge} {
		if value := id.ID(source); value != "" {
			c.listed[catalog.Ref{Source: source, Value: value, Type: ""}] = p
		}
	}
	return p, nil
}

// known returns a project already seen under its ID on ref's platform.
func (c *Client) known(ref catalog.Ref) (wireProject, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.listed[catalog.Ref{Source: ref.Source, Value: ref.Value, Type: ""}]
	return p, ok
}

// BatchResult is what one value of a batch lookup matched: a project, or
// several candidates when a slug is ambiguous. ModDex returns no platform IDs
// here, so Identity has the ModDex ID, slug and name only.
type BatchResult struct {
	Identity   catalog.Identity
	Rating     *catalog.Rating
	Candidates []catalog.Identity
}

// LookupBatch looks up IDs or slugs of one platform, or of ModDex when source
// is "", 100 per request. Values ModDex does not have are left out.
func (c *Client) LookupBatch(ctx context.Context, source model.Source, values []string) (map[string]BatchResult, error) {
	param := string(source)
	switch source {
	case model.Modrinth, model.CurseForge:
	case "":
		param = name
	default:
		return nil, notFound("ModDex does not know " + string(source) + " projects")
	}
	var usable []string
	for _, v := range values {
		// A comma would split one value into two.
		if v = strings.TrimSpace(v); v != "" && !strings.Contains(v, ",") {
			usable = append(usable, v)
		}
	}
	out := map[string]BatchResult{}
	for len(usable) > 0 {
		n := min(batchSize, len(usable))
		query := url.Values{param: {strings.Join(usable[:n], ",")}, "type": {string(model.TypeMod)}}
		usable = usable[n:]
		resp, err := get[struct {
			Data map[string]map[string]*struct {
				wireProject
				Ambiguous  bool          `json:"ambiguous"`
				Candidates []wireProject `json:"candidates"`
			} `json:"data"`
		}](ctx, c, "/lookup/batch", query)
		if err != nil {
			return nil, err
		}
		for value, match := range resp.Data[param] {
			switch {
			case match == nil:
			case match.Ambiguous:
				var result BatchResult
				for _, p := range match.Candidates {
					result.Candidates = append(result.Candidates, p.identity(source))
				}
				out[value] = result
			default:
				out[value] = BatchResult{Identity: match.identity(source), Rating: match.rating(), Candidates: nil}
			}
		}
	}
	return out, nil
}

// Search implements catalog.Catalog. ModDex needs at least three characters, so
// a shorter query is CodeNotFound and the fallback answers it.
func (c *Client) Search(ctx context.Context, q platform.Query) ([]catalog.Hit, error) {
	if !hasMods(q.Type) {
		return nil, notFound("ModDex lists mods only")
	}
	if q.Source == model.GitHub {
		return nil, notFound("ModDex lists Modrinth and CurseForge projects only")
	}
	text := strings.TrimSpace(q.Text)
	length := utf8.RuneCountInString(text)
	if length > 0 && length < minQuery {
		return nil, notFound("ModDex search needs at least three characters")
	}
	if length > maxQuery {
		text = string([]rune(text)[:maxQuery])
	}
	limit := q.Limit
	if limit <= 0 {
		limit = defaultResults
	}
	query := url.Values{"type": {string(model.TypeMod)}, "per_page": {strconv.Itoa(min(limit, searchPerPage))}}
	if text != "" {
		query.Set("q", text)
	}
	if q.Minecraft != "" {
		query.Set("minecraft_versions", q.Minecraft)
	}
	if q.Loader != "" {
		loaders := q.Loader
		// The pack's loader's tags, so that NeoForge finds forge-tagged 1.20.1 files.
		if l, ok := loader.ByName(q.Loader); ok {
			loaders = strings.Join(l.FileLoaders(q.Minecraft), ",")
		}
		query.Set("loaders", loaders)
	}
	resp, err := get[struct {
		Data []wireProject `json:"data"`
	}](ctx, c, "/projects", query)
	if err != nil {
		return nil, err
	}
	hits := make([]catalog.Hit, 0, len(resp.Data))
	for _, p := range resp.Data {
		id := p.identity("")
		if q.Source != "" && id.ID(q.Source) == "" {
			continue
		}
		hits = append(hits, catalog.Hit{
			Identity: id,
			Summary:  p.Summary,
			From:     []string{name},
			PageURL:  p.Links.Web,
			Rating:   p.rating(), IconURL: p.LogoURL, Downloads: 0,
		})
	}
	return hits, nil
}

// Project describes the project with a ModDex ID.
func (c *Client) Project(ctx context.Context, id int64) (catalog.Info, error) {
	p, err := c.project(ctx, id)
	if err != nil {
		return catalog.Info{}, err
	}
	return p.info(""), nil
}

func (c *Client) project(ctx context.Context, id int64) (wireProject, error) {
	resp, err := get[struct {
		Data wireProject `json:"data"`
	}](ctx, c, "/projects/"+strconv.FormatInt(id, 10), nil)
	if err != nil {
		return wireProject{}, err
	}
	return c.remember(resp.Data)
}

// find resolves an identity from another catalog or the lock to a project.
func (c *Client) find(ctx context.Context, id catalog.Identity) (wireProject, error) {
	switch {
	case !hasMods(id.Type):
		return wireProject{}, notFound("ModDex lists mods only")
	case id.ModDexID != 0:
		return c.project(ctx, id.ModDexID)
	case id.ModrinthID != "":
		return c.lookup(ctx, catalog.Ref{Source: model.Modrinth, Value: id.ModrinthID, Type: model.TypeMod})
	case id.CurseForgeID != "":
		return c.lookup(ctx, catalog.Ref{Source: model.CurseForge, Value: id.CurseForgeID, Type: model.TypeMod})
	default:
		return wireProject{}, notFound("no ID to look up " + id.Name + " on ModDex")
	}
}

// Info implements catalog.Catalog.
func (c *Client) Info(ctx context.Context, id catalog.Identity) (catalog.Info, error) {
	p, err := c.find(ctx, id)
	if err != nil {
		return catalog.Info{}, err
	}
	return p.info(""), nil
}

// Counterparts implements catalog.Catalog. A project without a listing on the
// platform has a complete, empty list. A failure after the first page gives the
// files read so far with Complete false.
func (c *Client) Counterparts(ctx context.Context, id catalog.Identity, on model.Source, f platform.Filter) (catalog.Candidates, error) {
	var none catalog.Candidates
	if !hasMods(id.Type) || (on != model.Modrinth && on != model.CurseForge) {
		return none, notFound("ModDex has no " + string(on) + " files for " + id.Name)
	}
	if id.ModDexID == 0 || id.ID(on) == "" {
		p, err := c.find(ctx, id)
		if err != nil {
			return none, err
		}
		found := p.identity(on)
		id.ModDexID = found.ModDexID
		if id.ID(on) == "" {
			id.ModrinthID, id.CurseForgeID = found.ModrinthID, found.CurseForgeID
		}
		if id.ID(on) == "" {
			return catalog.Candidates{Items: nil, Complete: true}, nil
		}
	}
	projectID, sure := c.listingID(id, on, f.Loaders)
	loaders := f.Loaders
	if len(loaders) == 0 {
		loaders = []string{""}
	}
	out := catalog.Candidates{Items: nil, Complete: sure}
	seen := map[string]bool{}
	for i, loader := range loaders {
		files, complete, err := c.files(ctx, id.ModDexID, on, f.Minecraft, loader)
		// A cancelled call has no result; any other late failure leaves a
		// partial one.
		if errors.Is(ctx.Err(), context.Canceled) {
			return none, ctx.Err()
		}
		if err != nil && i == 0 && len(files) == 0 {
			return none, err
		}
		out.Complete = out.Complete && complete && err == nil
		for _, file := range files {
			candidate, ok := file.candidate(projectID)
			if !ok {
				out.Complete = false
				continue
			}
			if !file.matches(f) || seen[candidate.File.FileID] {
				continue
			}
			seen[candidate.File.FileID] = true
			out.Items = append(out.Items, candidate)
		}
	}
	return out, nil
}

// files reads every page of one platform's files. On an error it returns what
// earlier pages held. A platform the project is not on has no files.
func (c *Client) files(ctx context.Context, id int64, on model.Source, minecraft, loader string) ([]wireFile, bool, error) {
	query := url.Values{"platform": {string(on)}, "per_page": {strconv.Itoa(filesPerPage)}}
	if minecraft != "" {
		query.Set("minecraft_version", minecraft)
	}
	if loader != "" {
		query.Set("loader", loader)
	}
	var out []wireFile
	for page := 1; page <= maxPages; page++ {
		query.Set("page", strconv.Itoa(page))
		resp, err := get[struct {
			Data []wireFile `json:"data"`
			Meta *wireMeta  `json:"meta"`
		}](ctx, c, "/projects/"+strconv.FormatInt(id, 10)+"/files", query)
		if err != nil {
			return out, false, err
		}
		if resp.Meta == nil {
			return out, false, &model.Error{Code: model.CodePlatform, Message: "ModDex sent a file list without paging data", Hint: "retry, or use --catalog direct", Entries: nil, Err: nil}
		}
		for _, file := range resp.Data {
			// ModDex may answer with its default platform instead.
			if file.Platform == string(on) {
				out = append(out, file)
			}
		}
		if page >= resp.Meta.LastPage {
			return out, true, nil
		}
	}
	return out, false, nil
}

// listingID picks the platform project the files belong to. ModDex merges
// loader-specific listings and file rows do not name theirs, so when several
// fit the loaders the result is not sure.
func (c *Client) listingID(id catalog.Identity, on model.Source, loaders []string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var fitting []string
	for _, s := range c.sources[id.ModDexID] {
		if s.Platform != string(on) {
			continue
		}
		fits := len(loaders) == 0 || len(s.Loaders) == 0
		for _, l := range s.Loaders {
			for _, want := range loaders {
				fits = fits || l.Slug == want
			}
		}
		if fits {
			fitting = append(fitting, s.PlatformID)
		}
	}
	switch len(fitting) {
	case 0:
		return id.ID(on), true
	case 1:
		return fitting[0], true
	default:
		return id.ID(on), false
	}
}

// matches checks the exact Minecraft version and loader again, so a filter the
// server ignores cannot put a wrong file into pairing.
func (f wireFile) matches(filter platform.Filter) bool {
	if filter.Minecraft != "" && !containsFold(f.Minecraft, filter.Minecraft) {
		return false
	}
	if len(filter.Loaders) == 0 {
		return true
	}
	for _, want := range filter.Loaders {
		if containsFold(f.Loaders, want) {
			return true
		}
	}
	return false
}

func containsFold(list []string, want string) bool {
	for _, v := range list {
		if strings.EqualFold(v, want) {
			return true
		}
	}
	return false
}

func (f wireFile) candidate(projectID string) (catalog.Candidate, bool) {
	ref := model.FileRef{Source: model.Source(f.Platform), ProjectID: projectID}
	ref.FileID = f.CurseForgeFileID
	if ref.Source == model.Modrinth {
		ref.FileID = f.ModrinthVersionID
	}
	ref.Filename, ref.Size = f.FileName, f.FileSize
	ref.Hashes.SHA1 = strings.ToLower(f.SHA1)
	version := f.VersionNumber
	if version == "" {
		version = f.DisplayName
	}
	return catalog.Candidate{File: ref, Version: version, Published: f.Released}, ref.FileID != ""
}

// Dependency is a relation ModDex lists for a whole project, not for one
// version. A project ModDex lacks has only a name and one platform ID.
type Dependency struct {
	Relation string // required, optional, embedded, tool, include, unknown, incompatible
	Identity catalog.Identity
}

// Dependencies lists a project's relations as declared on one platform, or on
// ModDex's default when on is "". Incompatible projects are included.
func (c *Client) Dependencies(ctx context.Context, id int64, on model.Source) ([]Dependency, error) {
	query := url.Values{"per_page": {strconv.Itoa(depsPerPage)}}
	if on != "" {
		query.Set("platform", string(on))
	}
	var out []Dependency
	for page := 1; page <= maxPages; page++ {
		query.Set("page", strconv.Itoa(page))
		resp, err := get[struct {
			Data         []wireDependency `json:"data"`
			Incompatible []wireDependency `json:"incompatible"`
			Meta         *wireMeta        `json:"meta"`
		}](ctx, c, "/projects/"+strconv.FormatInt(id, 10)+"/dependencies", query)
		if err != nil {
			return nil, err
		}
		if resp.Meta == nil {
			return nil, &model.Error{Code: model.CodePlatform, Message: "ModDex sent a dependency list without paging data", Hint: "retry, or use --catalog direct", Entries: nil, Err: nil}
		}
		list := resp.Data
		if page == 1 {
			list = append(list, resp.Incompatible...)
		}
		for _, d := range list {
			out = append(out, d.dependency())
		}
		if page >= resp.Meta.LastPage {
			break
		}
	}
	return out, nil
}

func (d wireDependency) dependency() Dependency {
	id := catalog.Identity{Name: d.Name}
	if d.Project != nil {
		id = d.Project.identity("")
	}
	if id.ModrinthID == "" {
		id.ModrinthID = d.ModrinthID
	}
	if id.CurseForgeID == "" && d.CurseForgeID > 0 {
		id.CurseForgeID = strconv.FormatInt(d.CurseForgeID, 10)
	}
	return Dependency{Relation: d.RelationType, Identity: id}
}

func hasMods(t model.Type) bool { return t == "" || t == model.TypeMod }
