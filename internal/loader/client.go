package loader

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
)

// mavenURL is the NeoForge maven's JSON list of released versions. 1.20.1 is
// under the forge artifact; every later line is under neoforge.
const mavenURL = "https://maven.neoforged.net/api/maven/versions/releases/net/neoforged/"

// Client reads version lists from the NeoForge maven.
type Client struct {
	http *httpx.Client
	base string // "" is mavenURL
}

// New builds a Client. base overrides the maven URL in tests.
func New(h *httpx.Client, base string) *Client {
	return &Client{http: h, base: base}
}

func (c *Client) url(artifact string) string {
	base := c.base
	if base == "" {
		base = mavenURL
	}
	return base + artifact
}

// Latest returns the newest release of the Minecraft version's NeoForge
// line. When the line has releases only as betas, the error names them.
func (c *Client) Latest(ctx context.Context, minecraft string) (string, error) {
	releases, betas, err := c.list(ctx, minecraft)
	if err != nil {
		return "", err
	}
	if len(releases) == 0 {
		e := &model.Error{
			Code:    model.CodeNoVersion,
			Message: fmt.Sprintf("the NeoForge %s line has no release for Minecraft %s", lineOf(minecraft), minecraft),
			Hint:    "Pin a version with --loader-version",
			Entries: nil, Err: nil,
		}
		if len(betas) > 0 {
			slices.SortFunc(betas, compareVersion)
			names := make([]string, 0, len(betas))
			for i := len(betas) - 1; i >= 0 && len(names) < 5; i-- {
				names = append(names, betas[i].text)
			}
			e.Message += "; the newest betas are " + strings.Join(names, ", ")
		}
		return "", e
	}
	return releases[len(releases)-1].text, nil
}

// List returns the releases of the Minecraft version's NeoForge line, newest
// first. Betas are not in the list; `init` offers the releases to pick from.
func (c *Client) List(ctx context.Context, minecraft string) ([]string, error) {
	releases, _, err := c.list(ctx, minecraft)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(releases))
	for i, v := range releases {
		out[len(releases)-1-i] = v.text
	}
	return out, nil
}

func lineOf(minecraft string) string {
	line, err := model.LoaderLine(minecraft)
	if err != nil {
		return minecraft
	}
	return line
}

// list fetches the maven's version list and splits it into the releases and
// betas of the Minecraft version's NeoForge line, each sorted oldest first.
func (c *Client) list(ctx context.Context, minecraft string) ([]version, []version, error) {
	line, err := model.LoaderLine(minecraft)
	if err != nil {
		return nil, nil, err
	}
	artifact, prefix := listingFor(minecraft)
	entries, err := c.fetch(ctx, artifact)
	if err != nil {
		return nil, nil, err
	}
	releases, betas := split(entries, prefix, line)
	return releases, betas, nil
}

// NewestWithRelease returns the first of the Minecraft versions that NeoForge
// has a release for, or "" when none has one. A new Minecraft version often has
// only betas for a while.
func (c *Client) NewestWithRelease(ctx context.Context, minecrafts []string) (string, error) {
	fetched := map[string][]string{}
	for _, minecraft := range minecrafts {
		line, err := model.LoaderLine(minecraft)
		if err != nil {
			return "", err
		}
		artifact, prefix := listingFor(minecraft)
		if _, ok := fetched[artifact]; !ok {
			if fetched[artifact], err = c.fetch(ctx, artifact); err != nil {
				return "", err
			}
		}
		if releases, _ := split(fetched[artifact], prefix, line); len(releases) > 0 {
			return minecraft, nil
		}
	}
	return "", nil
}

// fetch reads the versions of one artifact of the maven.
func (c *Client) fetch(ctx context.Context, artifact string) ([]string, error) {
	parsed, err := httpx.DoJSON[struct {
		Versions []string `json:"versions"`
	}](ctx, c.http, httpx.Request{Method: http.MethodGet, URL: c.url(artifact)})
	if err != nil {
		return nil, lookupError(err, "cannot read the NeoForge version list")
	}
	return parsed.Versions, nil
}

// split gives the releases, sorted oldest first, and the betas of one line.
func split(entries []string, prefix, line string) (releases, betas []version) {
	for _, entry := range entries {
		v, ok := parseVersion(strings.TrimPrefix(entry, prefix))
		if !ok || !sameLine(v, line) {
			continue
		}
		if v.prerelease {
			betas = append(betas, v)
		} else {
			releases = append(releases, v)
		}
	}
	slices.SortFunc(releases, compareVersion)
	return releases, betas
}

func lookupError(err error, what string) error {
	var coded *model.Error
	if errors.As(err, &coded) {
		return &model.Error{Code: coded.Code, Message: what, Hint: "Try again later", Entries: nil, Err: err}
	}
	return &model.Error{Code: model.CodePlatform, Message: what + " failed", Hint: "Try again later", Entries: nil, Err: err}
}

// version is a NeoForge version split into its numeric components, with any
// "-beta" or "+..." suffix kept as text.
type version struct {
	components []int
	prerelease bool
	text       string
}

// parseVersion accepts what NeoForge publishes, such as 21.1.269,
// 20.4.80-beta or 26.1.0.0-alpha.2+snapshot-3, and rejects anything else.
func parseVersion(text string) (version, bool) {
	v := version{text: text}
	base := text
	if cut := strings.IndexAny(base, "-+"); cut >= 0 {
		base, v.prerelease = base[:cut], true
	}
	components, ok := parseComponents(base)
	if !ok {
		return version{}, false
	}
	v.components = components
	return v, true
}

// parseComponents reads a version's numeric components, one to four of them,
// before any suffix.
func parseComponents(base string) ([]int, bool) {
	parts := strings.Split(base, ".")
	if len(parts) < 1 || len(parts) > 4 {
		return nil, false
	}
	out := make([]int, len(parts))
	for i, part := range parts {
		n, err := parseUint(part)
		if err != nil {
			return nil, false
		}
		out[i] = n
	}
	return out, true
}

func parseUint(s string) (int, error) {
	if s == "" {
		return 0, errors.New("empty")
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, errors.New("not a number")
		}
		n = n*10 + int(s[i]-'0')
		if n > (1 << 30) {
			return 0, errors.New("too large")
		}
	}
	return n, nil
}

// sameLine reports whether the version's first components are line.
func sameLine(v version, line string) bool {
	parts := strings.Split(line, ".")
	if len(v.components) < len(parts) {
		return false
	}
	for i, part := range parts {
		n, err := parseUint(part)
		if err != nil || v.components[i] != n {
			return false
		}
	}
	return true
}

// compareVersion orders versions by their numeric components, smaller first.
func compareVersion(a, b version) int {
	for i := range max(len(a.components), len(b.components)) {
		x, y := 0, 0
		if i < len(a.components) {
			x = a.components[i]
		}
		if i < len(b.components) {
			y = b.components[i]
		}
		if x != y {
			return x - y
		}
	}
	return 0
}
