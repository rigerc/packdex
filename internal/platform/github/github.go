// Package github implements the parts of platform.Platform that GitHub releases
// can serve. A project is a repository, "owner/name", and a file ID is a tag.
//
// GitHub knows nothing about Minecraft versions or loaders, so releases carry
// none and Filter is ignored.
package github

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

const (
	defaultBaseURL = "https://api.github.com"
	// The lock schema only accepts download URLs on this host.
	downloadPrefix = "https://github.com/"
	perPage        = 100
	// GitHub stops listing releases at 10,000.
	maxPages = 100
)

var repoPattern = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// Client talks to GitHub.
type Client struct {
	http  *httpx.Client
	base  string
	token string
}

var _ platform.Platform = (*Client)(nil)

// New builds a Client. baseURL "" is the real API; token may be empty. The
// token is sent to the API host only, never with downloads.
func New(c *httpx.Client, baseURL, token string) *Client {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return &Client{http: c, base: strings.TrimRight(baseURL, "/"), token: token}
}

// Name implements platform.Platform.
func (c *Client) Name() model.Source { return model.GitHub }

type apiRepo struct {
	Name        string `json:"name"`
	FullName    string `json:"full_name"`
	HTMLURL     string `json:"html_url"`
	Description string `json:"description"`
	Archived    bool   `json:"archived"`
	License     struct {
		SPDXID string `json:"spdx_id"`
	} `json:"license"`
}

type apiAsset struct {
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	State string `json:"state"`
	URL   string `json:"browser_download_url"`
}

type apiRelease struct {
	ID         int64      `json:"id"`
	Tag        string     `json:"tag_name"`
	Name       string     `json:"name"`
	Draft      bool       `json:"draft"`
	Prerelease bool       `json:"prerelease"`
	Published  time.Time  `json:"published_at"`
	Assets     []apiAsset `json:"assets"`
}

// Project implements platform.Platform. GitHub does not say what a repository
// holds or on which side it runs, so it is taken to be a mod of unknown side.
func (c *Client) Project(ctx context.Context, ref string) (platform.Project, error) {
	what := fmt.Sprintf("GitHub repository %q", ref)
	repoPath, err := repoPath(ref)
	if err != nil {
		return platform.Project{}, err
	}
	r, err := get[apiRepo](ctx, c, repoPath, what)
	if err != nil {
		return platform.Project{}, err
	}
	license := r.License.SPDXID
	// GitHub's marker for a license file it cannot identify.
	if license == "NOASSERTION" {
		license = ""
	}
	return platform.Project{
		Source:       model.GitHub,
		ID:           r.FullName,
		Slug:         r.Name,
		Name:         r.Name,
		Summary:      r.Description,
		Type:         model.TypeMod,
		Side:         "",
		License:      license,
		PageURL:      r.HTMLURL,
		Downloads:    0,
		Archived:     r.Archived,
		Distribution: nil,
		IconURL:      "",
		Categories:   nil,
	}, nil
}

// Projects implements platform.Platform, one request per repository.
func (c *Client) Projects(ctx context.Context, ids []string) (map[string]platform.Project, error) {
	out := make(map[string]platform.Project, len(ids))
	for _, id := range ids {
		p, err := c.Project(ctx, id)
		if model.CodeOf(err) == model.CodeNotFound {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, nil
}

// Search implements platform.Platform; it is not supported.
func (c *Client) Search(context.Context, platform.Query) ([]platform.Project, error) {
	return nil, platform.ErrUnsupported
}

// ByHash implements platform.Platform; it is not supported.
func (c *Client) ByHash(context.Context, []model.Hashes) (map[model.Hashes]platform.Release, error) {
	return nil, platform.ErrUnsupported
}

// Releases implements platform.Platform. The filter is ignored. Releases
// without exactly one jar are left out; Pick reaches them with a glob.
func (c *Client) Releases(ctx context.Context, repo string, _ platform.Filter) ([]platform.Release, error) {
	all, err := c.list(ctx, repo)
	if err != nil {
		return nil, err
	}
	var out []platform.Release
	for i := range all {
		if jars := mainJars(all[i].Assets); len(jars) == 1 {
			release, err := convert(repo, &all[i], jars[0])
			if err != nil {
				return nil, err
			}
			out = append(out, release)
		}
	}
	return out, nil
}

// Release implements platform.Platform. fileID is the tag.
func (c *Client) Release(ctx context.Context, repo, fileID string) (platform.Release, error) {
	r, err := c.byTag(ctx, repo, fileID)
	if err != nil {
		return platform.Release{}, err
	}
	return choose(repo, &r, "")
}

// Pick returns the file of one release (SPEC section 2.2). A tag is taken as
// is; without one the newest release the channel allows is used, where a
// prerelease counts as beta. asset is a glob; "" requires a single jar.
func (c *Client) Pick(ctx context.Context, repo, tag, asset string, channel model.Channel) (platform.Release, error) {
	if tag != "" {
		r, err := c.byTag(ctx, repo, tag)
		if err != nil {
			return platform.Release{}, err
		}
		return choose(repo, &r, asset)
	}
	all, err := c.list(ctx, repo)
	if err != nil {
		return platform.Release{}, err
	}
	for i := range all {
		// Falling back to an older release when the asset rule fails would
		// hide the problem, so only the channel decides.
		if channel.Allows(channelOf(&all[i])) {
			return choose(repo, &all[i], asset)
		}
	}
	return platform.Release{}, &model.Error{
		Code:    model.CodeNoVersion,
		Message: fmt.Sprintf("GitHub repository %q has no release on the %q channel", repo, cmp.Or(channel, model.ChannelRelease)),
		Hint:    `Set tag, or channel = "beta" to accept prereleases`,
		Entries: nil,
		Err:     nil,
	}
}

// Open implements platform.Platform. Downloads are anonymous.
func (c *Client) Open(ctx context.Context, f model.FileRef) (io.ReadCloser, error) {
	body, err := c.http.Stream(ctx, httpx.Request{
		Method: http.MethodGet, URL: f.URL, Header: nil, Body: nil, Credential: nil, MaxBytes: 0,
	})
	if err != nil {
		return nil, c.apiError(err, fmt.Sprintf("GitHub asset %q", f.Filename))
	}
	return body, nil
}

func (c *Client) byTag(ctx context.Context, repo, tag string) (apiRelease, error) {
	what := fmt.Sprintf("GitHub release %q of %q", tag, repo)
	base, err := repoPath(repo)
	if err != nil {
		return apiRelease{}, err
	}
	if tag == "" || tag == "." || tag == ".." {
		return apiRelease{}, c.notFound(what, nil)
	}
	return get[apiRelease](ctx, c, base+"/releases/tags/"+url.PathEscape(tag), what)
}

// list returns every published release, newest first.
func (c *Client) list(ctx context.Context, repo string) ([]apiRelease, error) {
	what := fmt.Sprintf("GitHub releases of %q", repo)
	base, err := repoPath(repo)
	if err != nil {
		return nil, err
	}
	var all []apiRelease
	for page := 1; page <= maxPages; page++ {
		query := url.Values{"per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)}}
		found, err := get[[]apiRelease](ctx, c, base+"/releases?"+query.Encode(), what)
		if err != nil {
			return nil, err
		}
		all = append(all, found...)
		if len(found) < perPage {
			break
		}
	}
	all = slices.DeleteFunc(all, func(r apiRelease) bool { return r.Draft })
	slices.SortFunc(all, func(a, b apiRelease) int {
		return cmp.Or(b.Published.Compare(a.Published), cmp.Compare(b.ID, a.ID))
	})
	return all, nil
}

// choose applies the asset rule to one release.
func choose(repo string, r *apiRelease, glob string) (platform.Release, error) {
	var found []apiAsset
	if glob == "" {
		found = mainJars(r.Assets)
	} else {
		for _, a := range uploaded(r.Assets) {
			ok, err := path.Match(glob, a.Name)
			if err != nil {
				return platform.Release{}, &model.Error{
					Code:    model.CodeManifestInvalid,
					Message: fmt.Sprintf("asset pattern %q is not a valid glob", glob),
					Hint:    "Use *, ? and [...]",
					Entries: nil,
					Err:     err,
				}
			}
			if ok {
				found = append(found, a)
			}
		}
	}
	if len(found) == 1 {
		return convert(repo, r, found[0])
	}
	failure := &model.Error{
		Code:    model.CodeNoVersion,
		Message: fmt.Sprintf("GitHub release %q of %q has no matching jar", r.Tag, repo),
		Hint:    "Set asset to a glob matching one of: " + names(uploaded(r.Assets)),
		Entries: nil,
		Err:     nil,
	}
	if len(found) > 1 {
		failure.Code = model.CodeAmbiguous
		failure.Message = fmt.Sprintf("GitHub release %q of %q has several matching assets: %s", r.Tag, repo, names(found))
	}
	return platform.Release{}, failure
}

func convert(repo string, r *apiRelease, a apiAsset) (platform.Release, error) {
	if !strings.HasPrefix(a.URL, downloadPrefix) {
		return platform.Release{}, &model.Error{
			Code:    model.CodePlatform,
			Message: fmt.Sprintf("asset %q of %q has a download URL outside github.com", a.Name, repo),
			Hint:    "Use a url source for this file",
			Entries: nil,
			Err:     nil,
		}
	}
	// SHA512 stays empty for the fetcher to fill: GitHub only offers SHA-256.
	return platform.Release{
		File: model.FileRef{
			Source:       model.GitHub,
			ProjectID:    repo,
			FileID:       r.Tag,
			Repo:         repo,
			Tag:          r.Tag,
			Path:         "",
			Filename:     a.Name,
			Size:         a.Size,
			Hashes:       model.Hashes{SHA1: "", SHA512: "", Fingerprint: 0},
			URL:          a.URL,
			Distribution: nil,
		},
		Name:         cmp.Or(r.Name, r.Tag),
		Version:      r.Tag,
		Channel:      channelOf(r),
		Published:    r.Published,
		Minecraft:    nil,
		Loaders:      nil,
		Dependencies: nil,
	}, nil
}

func channelOf(r *apiRelease) model.Channel {
	if r.Prerelease {
		return model.ChannelBeta
	}
	return model.ChannelRelease
}

// uploaded drops assets whose upload never finished.
func uploaded(assets []apiAsset) []apiAsset {
	var out []apiAsset
	for _, a := range assets {
		if a.State == "" || a.State == "uploaded" {
			out = append(out, a)
		}
	}
	return out
}

func mainJars(assets []apiAsset) []apiAsset {
	return slices.DeleteFunc(uploaded(assets), func(a apiAsset) bool {
		stem, isJar := strings.CutSuffix(strings.ToLower(a.Name), ".jar")
		return !isJar || strings.HasSuffix(stem, "-sources") ||
			strings.HasSuffix(stem, "-dev") || strings.HasSuffix(stem, "-javadoc")
	})
}

func names(assets []apiAsset) string {
	if len(assets) == 0 {
		return "(no assets)"
	}
	out := make([]string, len(assets))
	for i, a := range assets {
		// Quoted so that a hostile name cannot inject terminal sequences.
		out[i] = strconv.Quote(a.Name)
	}
	return strings.Join(out, ", ")
}

func repoPath(repo string) (string, error) {
	_, name, _ := strings.Cut(repo, "/")
	if !repoPattern.MatchString(repo) || name == "." || name == ".." {
		return "", &model.Error{
			Code:    model.CodeNotFound,
			Message: fmt.Sprintf("%q is not a GitHub repository", repo),
			Hint:    `Use the form "owner/name"`,
			Entries: nil,
			Err:     nil,
		}
	}
	return "/repos/" + repo, nil
}

func get[T any](ctx context.Context, c *Client, target, what string) (T, error) {
	var credential *httpx.Credential
	if c.token != "" {
		credential = &httpx.Credential{Header: "Authorization", Value: "Bearer " + c.token}
	}
	out, err := httpx.DoJSON[T](ctx, c.http, httpx.Request{
		Method:     http.MethodGet,
		URL:        c.base + target,
		Header:     map[string]string{"Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28"},
		Body:       nil,
		Credential: credential,
		MaxBytes:   0,
	})
	if err != nil {
		return out, c.apiError(err, what)
	}
	return out, nil
}

func (c *Client) notFound(what string, cause error) *model.Error {
	hint := "Check the repository and tag"
	if c.token == "" {
		hint += "; private repositories need GITHUB_TOKEN"
	}
	return &model.Error{
		Code: model.CodeNotFound, Message: what + " was not found", Hint: hint, Entries: nil, Err: cause,
	}
}

func (c *Client) apiError(err error, what string) error {
	var coded *model.Error
	if errors.As(err, &coded) {
		return err
	}
	out := &model.Error{
		Code: model.CodePlatform, Message: what + " failed", Hint: "Try again later", Entries: nil, Err: err,
	}
	var status *httpx.StatusError
	if !errors.As(err, &status) {
		return out
	}
	switch {
	case status.Status == http.StatusNotFound:
		return c.notFound(what, err)
	case rateLimited(status):
		out.Code = model.CodeRateLimited
		out.Hint = "Wait and run the command again"
		if c.token == "" {
			out.Hint = "Set GITHUB_TOKEN for a higher rate limit, or wait an hour"
		}
	case status.Status == http.StatusUnauthorized || status.Status == http.StatusForbidden:
		out.Code, out.Hint = model.CodeUnauthorized, "Check GITHUB_TOKEN and its access to the repository"
	}
	return out
}

// GitHub reports both its primary and secondary limits as 403 or 429.
func rateLimited(e *httpx.StatusError) bool {
	if e.Status == http.StatusTooManyRequests {
		return true
	}
	return e.Status == http.StatusForbidden &&
		(e.RetryAfter > 0 || strings.Contains(strings.ToLower(string(e.Body)), "rate limit"))
}
