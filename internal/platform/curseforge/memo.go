package curseforge

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// memo holds the answers of one run, so that nothing is asked twice. CurseForge
// states no limit, and blocks a key that asks too often. It is never written to
// disk, since a file carries its download URL.
type memo struct {
	mu     sync.Mutex
	mods   map[int64]mod
	slugs  map[string]int64
	files  map[int64]file
	prints map[int64][]file // empty for an unknown fingerprint
	// refused is set once CurseForge refused a request for asking too often.
	refused error
}

func newMemo() *memo {
	return &memo{mu: sync.Mutex{}, mods: map[int64]mod{}, slugs: map[string]int64{}, files: map[int64]file{}, prints: map[int64][]file{}, refused: nil}
}

func (m *memo) addMods(mods ...mod) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, one := range mods {
		m.mods[one.ID] = one
	}
}

func (m *memo) mod(id int64) (mod, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	got, ok := m.mods[id]
	return got, ok
}

func (m *memo) addSlug(slug string, found mod) {
	m.addMods(found)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.slugs[slug] = found.ID
}

func (m *memo) slug(slug string) (mod, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.slugs[slug]
	return m.mods[id], ok
}

func (m *memo) addFiles(files ...file) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, f := range files {
		m.files[f.ID] = f
	}
}

func (m *memo) file(id int64) (file, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	got, ok := m.files[id]
	return got, ok
}

// addPrints remembers the answer for every fingerprint asked for, and the files.
func (m *memo) addPrints(asked []int64, found []file) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, fingerprint := range asked {
		m.prints[fingerprint] = nil
	}
	for _, f := range found {
		m.files[f.ID] = f
		m.prints[f.FileFingerprint] = append(m.prints[f.FileFingerprint], f)
	}
}

func (m *memo) matches(fingerprint int64) ([]file, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	got, ok := m.prints[fingerprint]
	return slices.Clone(got), ok
}

func (m *memo) refuse(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refused = err
}

func (m *memo) refusal() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.refused
}

// missing returns the values that are not known yet.
func missing(ids []int64, known func(int64) bool) []int64 {
	return slices.DeleteFunc(slices.Clone(ids), known)
}

// Warm implements platform.Warmer. A slug cannot be looked up in bulk. A failure
// is left for the single request that needs the answer to report.
func (c *Client) Warm(ctx context.Context, n platform.Needs) {
	if c.ready() != nil {
		return
	}
	// The files name their projects, so they come first.
	files := missing(numericIDs(n.Releases), func(id int64) bool { _, ok := c.memo.file(id); return ok })
	if len(files) > 1 {
		if _, err := c.Files(ctx, n.Releases); err != nil {
			return
		}
	}
	if len(n.Hashes) > 1 {
		if _, err := c.ByHash(ctx, n.Hashes); err != nil {
			return
		}
	}
	mods := missing(numericIDs(n.Projects), func(id int64) bool { _, ok := c.memo.mod(id); return ok })
	if len(mods) > 1 {
		// The last step, so there is nothing left to stop.
		_, _ = c.mods(ctx, mods)
	}
}

// Newest implements platform.Warmer. CurseForge cannot tell in bulk which file
// is the newest, so the list of files decides.
func (c *Client) Newest(string, platform.Filter, model.Channel) (platform.Release, bool) {
	return platform.Release{}, false
}

// Prepare implements fetch.Preparer: Open then needs no request of its own.
func (c *Client) Prepare(ctx context.Context, files []model.FileRef) {
	ids := make([]string, len(files))
	for i, f := range files {
		ids[i] = f.FileID
	}
	c.Warm(ctx, platform.Needs{Projects: nil, Releases: ids, Hashes: nil, Newest: nil})
}

// tooMany reports whether CurseForge refused a request for asking too often. It
// does so with 429, or with 403 and the page of the firewall in front of it,
// which has no header that says so. A 403 for a bad key does not have that page.
func tooMany(err error) bool {
	var status *httpx.StatusError
	if !errors.As(err, &status) {
		return false
	}
	return status.Status == http.StatusTooManyRequests ||
		status.Status == http.StatusForbidden && bytes.Contains(bytes.ToLower(status.Body), []byte("request blocked"))
}
