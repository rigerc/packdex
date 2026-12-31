// Package curseforge implements platform.Platform with the CurseForge REST API
// (https://docs.curseforge.com/rest-api). Every call needs the user's API key.
//
// CurseForge reports no licenses, and no sides beyond the "Client" and "Server"
// tags some files carry. It has no version numbers, so a release's version is
// its display name without the file extension.
package curseforge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// DefaultBaseURL is the public API.
const DefaultBaseURL = "https://api.curseforge.com"

const (
	gameMinecraft = 432
	keyHeader     = "x-api-key"
	pageSize      = 50
	maxResults    = 10000 // the API refuses index+pageSize beyond this
	bulkSize      = 500
	defaultLimit  = 20
)

// Client talks to CurseForge.
type Client struct {
	http *httpx.Client
	base string
	key  string
	memo *memo
	// block is shared with other clients of the same key; nil is none.
	block *Block
}

var (
	_ platform.Platform = (*Client)(nil)
	_ platform.Warmer   = (*Client)(nil)
)

// New builds a Client. An empty baseURL means DefaultBaseURL. Without an apiKey
// every call fails with CodeKeyMissing before anything is sent.
func New(c *httpx.Client, baseURL, apiKey string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{http: c, base: strings.TrimRight(baseURL, "/"), key: apiKey, memo: newMemo(), block: nil}
}

// ShareBlock makes the client obey and report the refusals in b, which must
// belong to its API key. Set it before first use.
func (c *Client) ShareBlock(b *Block) { c.block = b }

// Name implements platform.Platform.
func (c *Client) Name() model.Source { return model.CurseForge }

// Project implements platform.Platform. A slug that exists as more than one
// kind of project is CodeAmbiguous.
func (c *Client) Project(ctx context.Context, ref string) (platform.Project, error) {
	if err := c.ready(); err != nil {
		return platform.Project{}, err
	}
	if id, ok := parseID(ref); ok {
		m, err := c.mod(ctx, id)
		if err != nil {
			return platform.Project{}, err
		}
		return m.project(), nil
	}
	if m, ok := c.memo.slug(ref); ok {
		return m.project(), nil
	}

	var hits []mod
	for _, class := range []int{classMods, classResourcePacks, classShaders} {
		query := url.Values{
			"gameId":   {strconv.Itoa(gameMinecraft)},
			"classId":  {strconv.Itoa(class)},
			"slug":     {ref},
			"pageSize": {strconv.Itoa(pageSize)},
		}
		found, err := call[[]mod](ctx, c, "/v1/mods/search?"+query.Encode(), nil, "project "+ref)
		if err != nil {
			return platform.Project{}, err
		}
		for _, m := range found.Data {
			if m.Slug == ref && m.supported() {
				hits = append(hits, m)
			}
		}
	}
	switch len(hits) {
	case 0:
		return platform.Project{}, notFound("project " + ref)
	case 1:
		c.memo.addSlug(ref, hits[0])
		return hits[0].project(), nil
	}
	return platform.Project{}, &model.Error{
		Code:    model.CodeAmbiguous,
		Message: fmt.Sprintf("%d CurseForge projects have the slug %s", len(hits), ref),
		Hint:    "use the numeric project ID instead",
		Entries: nil,
		Err:     nil,
	}
}

// Projects implements platform.Platform.
func (c *Client) Projects(ctx context.Context, ids []string) (map[string]platform.Project, error) {
	if err := c.ready(); err != nil {
		return nil, err
	}
	mods, err := c.mods(ctx, numericIDs(ids))
	if err != nil {
		return nil, err
	}
	out := make(map[string]platform.Project, len(mods))
	for _, ref := range ids {
		if id, ok := parseID(ref); ok {
			if m, found := mods[id]; found && m.supported() {
				out[ref] = m.project()
			}
		}
	}
	return out, nil
}

// Search implements platform.Platform. It returns at most 50 projects, most
// popular first. The loader only restricts a search for mods.
func (c *Client) Search(ctx context.Context, q platform.Query) ([]platform.Project, error) {
	if err := c.ready(); err != nil {
		return nil, err
	}
	limit := q.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	query := url.Values{
		"gameId":    {strconv.Itoa(gameMinecraft)},
		"sortField": {"2"}, // popularity
		"sortOrder": {"desc"},
		"pageSize":  {strconv.Itoa(min(limit, pageSize))},
	}
	if q.Text != "" {
		query.Set("searchFilter", q.Text)
	}
	if q.Type != "" {
		query.Set("classId", strconv.Itoa(classOf(q.Type)))
	}
	if q.Minecraft != "" {
		query.Set("gameVersion", q.Minecraft)
	}
	if q.Loader != "" && q.Type == model.TypeMod {
		var kinds []string
		for _, name := range loader.FileTags(strings.ToLower(q.Loader), q.Minecraft) {
			if kind, ok := loaderType(name); ok {
				kinds = append(kinds, strconv.Itoa(kind))
			}
		}
		switch len(kinds) {
		case 0:
		case 1:
			query.Set("modLoaderType", kinds[0])
		default:
			query.Set("modLoaderTypes", "["+strings.Join(kinds, ",")+"]")
		}
	}
	found, err := call[[]mod](ctx, c, "/v1/mods/search?"+query.Encode(), nil, "search results")
	if err != nil {
		return nil, err
	}
	var out []platform.Project
	for _, m := range found.Data {
		if m.supported() {
			out = append(out, m.project())
		}
	}
	return out, nil
}

// Releases implements platform.Platform. Files CurseForge marks unavailable are
// left out.
func (c *Client) Releases(ctx context.Context, projectID string, f platform.Filter) ([]platform.Release, error) {
	if err := c.ready(); err != nil {
		return nil, err
	}
	id, ok := parseID(projectID)
	if !ok {
		return nil, notFound("project " + projectID)
	}
	project, err := c.mod(ctx, id)
	if err != nil {
		return nil, err
	}

	// The API filters one loader at a time, so ask once per loader and merge.
	loaders := f.Loaders
	if len(loaders) == 0 {
		loaders = []string{""}
	}
	var files []file
	seen := map[int64]int{}
	for _, loader := range loaders {
		query := url.Values{}
		if f.Minecraft != "" {
			query.Set("gameVersion", f.Minecraft)
		}
		loader = strings.ToLower(loader)
		if loader != "" {
			kind, known := loaderType(loader)
			if !known {
				return nil, &model.Error{Code: model.CodeUsage, Message: "unknown mod loader " + loader, Hint: "Use neoforge, forge, fabric or quilt", Entries: nil, Err: nil}
			}
			query.Set("modLoaderType", strconv.Itoa(kind))
		}
		page, err := c.allFiles(ctx, id, query)
		if err != nil {
			return nil, err
		}
		for _, file := range page {
			if !file.IsAvailable || !file.matches(f.Minecraft, loader) {
				continue
			}
			// A file without loader tags is only known through the API filter.
			if loader != "" && len(file.loaders()) == 0 {
				file.assumed = []string{loader}
			}
			if i, dup := seen[file.ID]; dup {
				files[i].assumed = append(files[i].assumed, file.assumed...)
				continue
			}
			seen[file.ID] = len(files)
			files = append(files, file)
		}
	}

	slices.SortFunc(files, newestFirst)
	out := make([]platform.Release, len(files))
	for i, file := range files {
		out[i] = file.release(project.AllowModDistribution)
	}
	return out, nil
}

// Release implements platform.Platform.
func (c *Client) Release(ctx context.Context, projectID, fileID string) (platform.Release, error) {
	if err := c.ready(); err != nil {
		return platform.Release{}, err
	}
	project, file, err := c.projectFile(ctx, projectID, fileID)
	if err != nil {
		return platform.Release{}, err
	}
	return file.release(project.AllowModDistribution), nil
}

// Files looks up many files by ID at once, as a CurseForge pack lists them.
// Unknown IDs are omitted.
func (c *Client) Files(ctx context.Context, fileIDs []string) (map[string]platform.Release, error) {
	if err := c.ready(); err != nil {
		return nil, err
	}
	ids := numericIDs(fileIDs)
	known := func(id int64) bool { _, ok := c.memo.file(id); return ok }
	for chunk := range slices.Chunk(missing(ids, known), bulkSize) {
		found, err := call[[]file](ctx, c, "/v1/mods/files", idBody("fileIds", chunk), "files")
		if err != nil {
			return nil, err
		}
		c.memo.addFiles(found.Data...)
	}
	var files []file
	for _, id := range ids {
		if f, ok := c.memo.file(id); ok {
			files = append(files, f)
		}
	}
	releases, err := c.releasesOf(ctx, files)
	if err != nil {
		return nil, err
	}
	out := make(map[string]platform.Release, len(releases))
	for _, ref := range fileIDs {
		if id, ok := parseID(ref); ok {
			if r, found := releases[id]; found {
				out[ref] = r
			}
		}
	}
	return out, nil
}

// ByHash implements platform.Platform. It matches fingerprints; a match whose
// sha1 contradicts a given sha1 is a different file and is left out.
func (c *Client) ByHash(ctx context.Context, hashes []model.Hashes) (map[model.Hashes]platform.Release, error) {
	if err := c.ready(); err != nil {
		return nil, err
	}
	var prints []int64
	for _, h := range hashes {
		if h.Fingerprint != 0 {
			prints = append(prints, int64(h.Fingerprint))
		}
	}
	slices.Sort(prints)
	prints = slices.Compact(prints)

	known := func(fingerprint int64) bool { _, ok := c.memo.matches(fingerprint); return ok }
	for chunk := range slices.Chunk(missing(prints, known), bulkSize) {
		found, err := call[matches](ctx, c, "/v1/fingerprints/"+strconv.Itoa(gameMinecraft), idBody("fingerprints", chunk), "fingerprints")
		if err != nil {
			return nil, err
		}
		matched := make([]file, len(found.Data.ExactMatches))
		for i, m := range found.Data.ExactMatches {
			matched[i] = m.File
		}
		c.memo.addPrints(chunk, matched)
	}
	byPrint := map[int64][]file{}
	var files []file
	for _, fingerprint := range prints {
		byPrint[fingerprint], _ = c.memo.matches(fingerprint)
		files = append(files, byPrint[fingerprint]...)
	}
	releases, err := c.releasesOf(ctx, files)
	if err != nil {
		return nil, err
	}

	out := map[model.Hashes]platform.Release{}
	for _, h := range hashes {
		candidates := byPrint[int64(h.Fingerprint)]
		// Re-uploads share a fingerprint; the oldest file ID is the original.
		slices.SortFunc(candidates, func(a, b file) int { return int(a.ID - b.ID) })
		for _, candidate := range candidates {
			r, ok := releases[candidate.ID]
			if !ok || (h.SHA1 != "" && r.File.Hashes.SHA1 != "" && !strings.EqualFold(h.SHA1, r.File.Hashes.SHA1)) {
				continue
			}
			out[h] = r
			break
		}
	}
	return out, nil
}

// Open implements platform.Platform. The download URL is asked for in this run
// and never stored, and the API key is not sent to the download host.
func (c *Client) Open(ctx context.Context, f model.FileRef) (io.ReadCloser, error) {
	if err := c.ready(); err != nil {
		return nil, err
	}
	id, _ := parseID(f.FileID)
	_, remembered := c.memo.file(id)
	project, file, err := c.projectFile(ctx, f.ProjectID, f.FileID)
	if err != nil {
		return nil, err
	}
	body, err := c.download(ctx, project, file)
	var status *httpx.StatusError
	if !remembered || !errors.As(err, &status) {
		return body, err
	}
	// The URL may have changed since the file was looked up.
	fresh, freshErr := c.fetchFile(ctx, file.ModID, file.ID)
	if freshErr != nil || fresh.DownloadURL == file.DownloadURL {
		return nil, err
	}
	return c.download(ctx, project, fresh)
}

func (c *Client) download(ctx context.Context, project mod, file file) (io.ReadCloser, error) {
	if disallowed(project.AllowModDistribution) || file.DownloadURL == "" {
		page := project.Links.WebsiteURL
		if page == "" {
			page = "https://www.curseforge.com/projects/" + strconv.FormatInt(project.ID, 10)
		} else {
			page = strings.TrimRight(page, "/") + "/files/" + strconv.FormatInt(file.ID, 10)
		}
		return nil, &model.Error{
			Code:    model.CodeManualDownload,
			Message: fmt.Sprintf("the author of %s does not allow third-party downloads of %s", project.Name, file.FileName),
			Hint:    "download it by hand from " + page,
			Entries: nil,
			Err:     nil,
		}
	}
	body, err := c.http.Stream(ctx, httpx.Request{
		Method: http.MethodGet, URL: file.DownloadURL, Header: nil, Body: nil, Credential: nil, MaxBytes: 0,
	})
	if err != nil {
		var status *httpx.StatusError
		if errors.As(err, &status) {
			return nil, &model.Error{Code: model.CodePlatform, Message: "cannot download " + file.FileName, Hint: "try again later", Entries: nil, Err: err}
		}
		return nil, err
	}
	return body, nil
}

func (c *Client) ready() error {
	if c.key != "" {
		return nil
	}
	return &model.Error{
		Code:    model.CodeKeyMissing,
		Message: "CurseForge needs an API key",
		Hint:    "set CURSEFORGE_API_KEY or store a key with `packdex config set`",
		Entries: nil,
		Err:     nil,
	}
}

// call sends a GET, or a POST when body is set, and decodes the envelope. what
// names the thing asked for in errors. Once CurseForge refuses a request for
// asking too often, no more are sent: they could only prolong that. Clients that
// share its Block hold back for a while too.
func call[T any](ctx context.Context, c *Client, path string, body []byte, what string) (envelope[T], error) {
	if err := c.refusal(); err != nil {
		return envelope[T]{}, err
	}
	req := httpx.Request{
		Method:     http.MethodGet,
		URL:        c.base + path,
		Header:     map[string]string{"Accept": "application/json"},
		Body:       body,
		Credential: &httpx.Credential{Header: keyHeader, Value: c.key},
		MaxBytes:   0,
	}
	if body != nil {
		req.Method = http.MethodPost
		req.Header["Content-Type"] = "application/json"
	}
	out, err := httpx.DoJSON[envelope[T]](ctx, c.http, req)
	if err != nil {
		failed := apiError(err, what)
		if tooMany(err) {
			c.refuse(failed)
		}
		return out, failed
	}
	return out, nil
}

// refusal returns why no request may be sent, or nil. A client that met a
// shared block stays blocked, as one that was refused itself does.
func (c *Client) refusal() error {
	if err := c.memo.refusal(); err != nil || c.block == nil {
		return err
	}
	err := c.block.refusal()
	if err != nil {
		c.memo.refuse(err)
	}
	return err
}

func (c *Client) refuse(err error) {
	c.memo.refuse(err)
	if c.block != nil {
		c.block.refuse(err)
	}
}

func apiError(err error, what string) error {
	var status *httpx.StatusError
	if !errors.As(err, &status) {
		return err
	}
	if tooMany(err) {
		return &model.Error{Code: model.CodeRateLimited, Message: "CurseForge refuses more requests for now", Hint: "wait a while and run the command again; finished downloads are kept", Entries: nil, Err: err}
	}
	e := &model.Error{Code: model.CodePlatform, Message: "CurseForge failed while reading " + what, Hint: "try again later", Entries: nil, Err: err}
	switch status.Status {
	case http.StatusNotFound:
		e.Code, e.Message, e.Hint = model.CodeNotFound, "CurseForge has no "+what, "check the project and file IDs"
	case http.StatusUnauthorized, http.StatusForbidden:
		e.Code, e.Message, e.Hint = model.CodeUnauthorized, "CurseForge rejected the API key", "check CURSEFORGE_API_KEY or the stored key"
	}
	return e
}

func notFound(what string) error {
	return &model.Error{Code: model.CodeNotFound, Message: "CurseForge has no " + what, Hint: "check the slug or ID", Entries: nil, Err: nil}
}

func (c *Client) mod(ctx context.Context, id int64) (mod, error) {
	m, ok := c.memo.mod(id)
	if !ok {
		what := "project " + strconv.FormatInt(id, 10)
		found, err := call[mod](ctx, c, "/v1/mods/"+strconv.FormatInt(id, 10), nil, what)
		if err != nil {
			return mod{}, err
		}
		m = found.Data
		c.memo.addMods(m)
	}
	if !m.supported() {
		return mod{}, notFound("Minecraft mod, resource pack or shader with ID " + strconv.FormatInt(id, 10))
	}
	return m, nil
}

func (c *Client) mods(ctx context.Context, ids []int64) (map[int64]mod, error) {
	known := func(id int64) bool { _, ok := c.memo.mod(id); return ok }
	for chunk := range slices.Chunk(missing(ids, known), bulkSize) {
		found, err := call[[]mod](ctx, c, "/v1/mods", idBody("modIds", chunk), "projects")
		if err != nil {
			return nil, err
		}
		c.memo.addMods(found.Data...)
	}
	out := make(map[int64]mod, len(ids))
	for _, id := range ids {
		if m, ok := c.memo.mod(id); ok {
			out[id] = m
		}
	}
	return out, nil
}

// releasesOf converts files of several projects, fetching the projects for
// their distribution flags. Files of other games are dropped.
func (c *Client) releasesOf(ctx context.Context, files []file) (map[int64]platform.Release, error) {
	var ids []int64
	for _, f := range files {
		ids = append(ids, f.ModID)
	}
	slices.Sort(ids)
	mods, err := c.mods(ctx, slices.Compact(ids))
	if err != nil {
		return nil, err
	}
	out := make(map[int64]platform.Release, len(files))
	for _, f := range files {
		if f.GameID == gameMinecraft {
			out[f.ID] = f.release(mods[f.ModID].AllowModDistribution)
		}
	}
	return out, nil
}

func (c *Client) projectFile(ctx context.Context, projectID, fileID string) (mod, file, error) {
	id, ok := parseID(projectID)
	if !ok {
		return mod{}, file{}, notFound("project " + projectID)
	}
	fid, ok := parseID(fileID)
	if !ok {
		return mod{}, file{}, notFound("file " + fileID)
	}
	project, err := c.mod(ctx, id)
	if err != nil {
		return mod{}, file{}, err
	}
	// For a file of another project, CurseForge says what is wrong.
	if known, ok := c.memo.file(fid); ok && known.ModID == id {
		return project, known, nil
	}
	found, err := c.fetchFile(ctx, id, fid)
	return project, found, err
}

func (c *Client) fetchFile(ctx context.Context, modID, id int64) (file, error) {
	what := fmt.Sprintf("file %d of project %d", id, modID)
	found, err := call[file](ctx, c, fmt.Sprintf("/v1/mods/%d/files/%d", modID, id), nil, what)
	if err != nil {
		return file{}, err
	}
	if found.Data.ID != id || found.Data.ModID != modID {
		return file{}, notFound(what)
	}
	c.memo.addFiles(found.Data)
	return found.Data, nil
}

// allFiles reads every page. A short list would silently pick an old file, so
// anything less than the announced total is an error.
func (c *Client) allFiles(ctx context.Context, modID int64, query url.Values) ([]file, error) {
	what := "files of project " + strconv.FormatInt(modID, 10)
	incomplete := func() error {
		return &model.Error{Code: model.CodePlatform, Message: "CurseForge returned an incomplete list of " + what, Hint: "try again later", Entries: nil, Err: nil}
	}
	query.Set("pageSize", strconv.Itoa(pageSize))
	var all []file
	for index := 0; index+pageSize <= maxResults; index += pageSize {
		query.Set("index", strconv.Itoa(index))
		page, err := call[[]file](ctx, c, fmt.Sprintf("/v1/mods/%d/files?%s", modID, query.Encode()), nil, what)
		if err != nil {
			return nil, err
		}
		if page.Pagination == nil {
			return nil, incomplete()
		}
		all = append(all, page.Data...)
		c.memo.addFiles(page.Data...)
		if len(all) >= page.Pagination.TotalCount {
			return all, nil
		}
		if len(page.Data) == 0 {
			break
		}
	}
	return nil, incomplete()
}

func parseID(s string) (int64, bool) {
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0
}

// numericIDs drops what cannot be a CurseForge ID and repeated values.
func numericIDs(refs []string) []int64 {
	var ids []int64
	for _, ref := range refs {
		if id, ok := parseID(ref); ok {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func idBody(name string, ids []int64) []byte {
	// A map of integers always marshals.
	body, _ := json.Marshal(map[string][]int64{name: ids})
	return body
}

func disallowed(distribution *bool) bool { return distribution != nil && !*distribution }
