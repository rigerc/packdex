// Package moddex is a client for the read-only ModDex v2 API. It implements
// catalog.Catalog. ModDex lists mods only, so resource packs and shaders are
// answered with CodeNotFound without a request.
package moddex

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
)

// DefaultBaseURL is used when New gets an empty base URL.
const DefaultBaseURL = "https://moddex.gg"

const name = "moddex"

// Client calls ModDex. It is safe for concurrent use.
type Client struct {
	// Version is sent as X-Client: packdex/<Version>. Set it before first use.
	Version string

	http  *httpx.Client
	base  string
	token string

	mu       sync.Mutex
	rejected bool
	sources  map[int64][]wireSource      // merged listings of projects seen
	listed   map[catalog.Ref]wireProject // projects seen, by platform and ID
}

var _ catalog.Catalog = (*Client)(nil)

// New builds a Client. baseURL is the site root; an empty token is anonymous.
// Retrying 429 and outages is left to catalog.Auto, so c should not retry.
func New(c *httpx.Client, baseURL, token string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{
		Version:  "dev",
		http:     c,
		base:     strings.TrimRight(baseURL, "/"),
		token:    token,
		mu:       sync.Mutex{},
		rejected: false,
		sources:  map[int64][]wireSource{},
		listed:   map[catalog.Ref]wireProject{},
	}
}

// Name implements catalog.Catalog.
func (c *Client) Name() string { return name }

// Warnings reports a bad or expired token.
func (c *Client) Warnings() []model.Warning {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.rejected {
		return nil
	}
	return []model.Warning{{
		Code:    model.CodeUnauthorized,
		Message: "ModDex rejected the API token (bad or expired); continuing without it",
		Entries: nil,
	}}
}

// get fetches path under /api/v2 and decodes the JSON body. A rejected token is
// remembered and the request is sent again without it.
func get[T any](ctx context.Context, c *Client, path string, query url.Values) (T, error) {
	var out T
	target := c.base + "/api/v2" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	resp, sentToken, err := c.send(ctx, target)
	var status *httpx.StatusError
	if sentToken && errors.As(err, &status) && status.Status == http.StatusUnauthorized {
		c.mu.Lock()
		c.rejected = true
		c.mu.Unlock()
		resp, _, err = c.send(ctx, target)
	}
	if errors.As(err, &status) {
		return out, apiError(status)
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return out, &model.Error{Code: model.CodePlatform, Message: "ModDex sent an unreadable response", Hint: "retry, or use --catalog direct", Entries: nil, Err: err}
	}
	return out, nil
}

func (c *Client) send(ctx context.Context, target string) (httpx.Response, bool, error) {
	c.mu.Lock()
	useToken := c.token != "" && !c.rejected
	c.mu.Unlock()
	var credential *httpx.Credential
	if useToken {
		credential = &httpx.Credential{Header: "Authorization", Value: "Bearer " + c.token}
	}
	resp, err := c.http.Do(ctx, httpx.Request{
		Method:     http.MethodGet,
		URL:        target,
		Header:     map[string]string{"Accept": "application/json", "X-Client": "packdex/" + c.Version},
		Body:       nil,
		Credential: credential,
		MaxBytes:   0,
	})
	return resp, useToken, err
}

// apiError turns a non-2xx response into a *model.Error wrapping a
// *catalog.ServiceError. Bodies that are not ModDex JSON keep only the status.
func apiError(status *httpx.StatusError) error {
	var body struct {
		Message    string        `json:"message"`
		Code       string        `json:"code"`
		Hint       string        `json:"hint"`
		Candidates []wireProject `json:"candidates"`
	}
	if json.Unmarshal(status.Body, &body) != nil {
		body.Message, body.Code, body.Hint, body.Candidates = "", "", "", nil
	}
	service := &catalog.ServiceError{
		Status:     status.Status,
		APICode:    body.Code,
		Message:    body.Message,
		RetryAfter: status.RetryAfter,
		Candidates: nil,
	}
	var entries []string
	for _, p := range body.Candidates {
		service.Candidates = append(service.Candidates, p.identity(""))
		entries = append(entries, p.Type+" "+p.Slug)
	}
	return &model.Error{
		Code:    errorCode(status.Status, body.Code),
		Message: "ModDex request failed",
		Hint:    body.Hint,
		Entries: entries,
		Err:     service,
	}
}

func errorCode(status int, apiCode string) model.Code {
	switch apiCode {
	case "ambiguous":
		return model.CodeAmbiguous
	case "conflict":
		return model.CodeConflict
	case "validation_failed", "bad_request":
		return model.CodeUsage
	case "not_found":
		return model.CodeNotFound
	case "rate_limited":
		return model.CodeRateLimited
	case "unauthenticated", "token_expired", "forbidden":
		return model.CodeUnauthorized
	}
	switch status {
	case http.StatusNotFound:
		return model.CodeNotFound
	case http.StatusTooManyRequests:
		return model.CodeRateLimited
	case http.StatusUnauthorized, http.StatusForbidden:
		return model.CodeUnauthorized
	default:
		return model.CodePlatform
	}
}

func notFound(message string) error {
	return &model.Error{Code: model.CodeNotFound, Message: message, Hint: "", Entries: nil, Err: nil}
}
