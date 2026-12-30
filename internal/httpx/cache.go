package httpx

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The cache is best effort: a file that cannot be read, parsed or written is
// treated as absent.

type entry struct {
	ETag    string      `json:"etag"`
	Expires time.Time   `json:"expires"`
	Tag     string      `json:"tag,omitempty"`
	Header  http.Header `json:"header"`
	Body    []byte      `json:"body"`
	Sum     string      `json:"sum"`
}

func (e entry) response() Response {
	return Response{Status: http.StatusOK, Header: e.Header.Clone(), Body: e.Body}
}

// cacheKey returns "" when the request is not cacheable.
func (c *Client) cacheKey(req Request) string {
	if c.opts.CacheDir == "" || req.Method != http.MethodGet || req.Body != nil {
		return ""
	}
	header := http.Header{}
	for name, value := range req.Header {
		header.Set(name, value)
	}
	if header.Get("If-None-Match") != "" {
		return ""
	}
	parts := []string{req.URL}
	for _, name := range slices.Sorted(maps.Keys(header)) {
		parts = append(parts, name, header.Get(name))
	}
	// Only the presence of a credential is part of the key, never its value.
	if req.Credential != nil {
		parts = append(parts, "credential", http.CanonicalHeaderKey(req.Credential.Header))
	}
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(strconv.Quote(p))
	}
	return digest([]byte(b.String()))
}

func (c *Client) path(key string) string { return filepath.Join(c.opts.CacheDir, key+".json") }

func (c *Client) load(key string, limit int64) (entry, bool) {
	var e entry
	if key == "" {
		return e, false
	}
	data, err := os.ReadFile(c.path(key))
	if err != nil || json.Unmarshal(data, &e) != nil || e.Sum != digest(e.Body) || int64(len(e.Body)) > limit {
		return entry{ETag: "", Expires: time.Time{}, Tag: "", Header: nil, Body: nil, Sum: ""}, false
	}
	return e, true
}

func (c *Client) store(key string, req Request, resp Response) {
	if key == "" || resp.Status != http.StatusOK {
		return
	}
	// A server that echoes the credential must not get it written to disk.
	if req.Credential != nil && bytes.Contains(resp.Body, []byte(req.Credential.Value)) {
		return
	}
	maxAge, noStore := cacheControl(resp.Header)
	if len(resp.Header.Values("Cache-Control")) == 0 {
		maxAge = req.Reuse.For
	}
	etag := resp.Header.Get("Etag")
	if noStore || (etag == "" && maxAge <= 0) {
		return
	}
	header := resp.Header.Clone()
	header.Del("Set-Cookie")
	if req.Credential != nil {
		header.Del(req.Credential.Header)
	}
	data, err := json.Marshal(entry{
		ETag:    etag,
		Expires: c.opts.Now().Add(maxAge),
		Tag:     req.Reuse.Tag,
		Header:  header,
		Body:    resp.Body,
		Sum:     digest(resp.Body),
	})
	if err != nil || os.MkdirAll(c.opts.CacheDir, 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(c.opts.CacheDir, "tmp-*")
	if err != nil {
		return
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), c.path(key)) != nil {
		_ = os.Remove(tmp.Name())
	}
}

// revalidated applies the headers of a 304 to the cached response.
func (c *Client) revalidated(key string, req Request, old entry, header http.Header) Response {
	resp := old.response()
	// A lifetime is only as new as the answer that states it, so keep the old
	// Cache-Control only when the 304 is silent, and never the old Age.
	resp.Header.Del("Age")
	maps.Copy(resp.Header, header)
	c.store(key, req, resp)
	return resp
}

func cacheControl(header http.Header) (maxAge time.Duration, noStore bool) {
	revalidate := false
	for _, directive := range strings.Split(strings.Join(header.Values("Cache-Control"), ","), ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(directive), "=")
		switch strings.ToLower(name) {
		case "no-store":
			noStore = true
		case "no-cache":
			revalidate = true
		case "max-age":
			if s, err := strconv.ParseInt(strings.Trim(value, `"`), 10, 64); err == nil && s > 0 {
				maxAge = time.Duration(min(s, 1<<31)) * time.Second
			}
		}
	}
	if age, err := strconv.ParseInt(header.Get("Age"), 10, 64); err == nil && age > 0 {
		maxAge -= time.Duration(min(age, 1<<31)) * time.Second
	}
	if revalidate || maxAge < 0 {
		maxAge = 0
	}
	return maxAge, noStore
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
