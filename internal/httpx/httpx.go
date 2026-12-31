// Package httpx is the HTTP client shared by every API client: User-Agent,
// retries, Retry-After, rate limiting, ETag caching and credential safety.
package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rigerc/packdex/internal/model"
)

const (
	defaultTimeout       = 30 * time.Second
	defaultRetries       = 2
	defaultMaxRetryAfter = time.Minute
	defaultMaxBytes      = 64 << 20
	maxErrorBody         = 64 << 10
	maxRedirects         = 10
	baseBackoff          = 500 * time.Millisecond
)

var (
	errTimeout  = errors.New("timed out waiting for the server")
	errRedirect = errors.New("refused redirect")
)

// Options configures a Client. The zero value of each field has a default.
type Options struct {
	UserAgent string // "packdex/<version>"
	// Timeout covers connecting and response headers of one attempt, and the
	// whole attempt for Do. Default 30s.
	Timeout time.Duration
	// Retries after the first attempt on network errors, 429, 502, 503, 504.
	// Default 2; negative disables.
	Retries int
	// MaxRetryAfter is the longest Retry-After that is waited for. A longer one
	// returns the StatusError at once. Default 60s.
	MaxRetryAfter time.Duration
	// PerMinute limits the requests of Do client-side; 0 is unlimited. Downloads
	// do not count, since they come from another host than the API.
	PerMinute int
	// Limiter counts the requests of Do together with those of the other
	// clients that have it. It replaces PerMinute.
	Limiter *Limiter
	// ResetHeader names a response header that gives, in seconds, when a rate
	// limit ends. It stands in for a missing Retry-After. "" is none.
	ResetHeader string
	// CacheDir stores ETag responses; "" disables the cache. Responses to
	// requests with a credential are cached separately from those without.
	CacheDir  string
	Transport http.RoundTripper
	// Sleep and Now are injected by tests.
	Sleep func(ctx context.Context, d time.Duration) error
	Now   func() time.Time
}

// Credential is a header sent only to the host of the original request, never
// after a redirect to another host and never over plain HTTP.
type Credential struct {
	Header string
	Value  string
}

// Request is one API call.
type Request struct {
	Method     string // default GET
	URL        string
	Header     map[string]string
	Body       []byte
	Credential *Credential
	MaxBytes   int64 // response limit for Do, default 64 MiB
	Reuse      Reuse
}

// Reuse says how long Do may answer from the cache when the server does not say.
// The zero value is not at all.
type Reuse struct {
	For time.Duration
	// Tag is what the caller knows of the current state of the resource. An
	// answer cached under another tag is not reused.
	Tag string
}

// Response is a fully read 2xx response.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// StatusError is a non-2xx response after retries. Its text has no credentials
// and no URL query.
type StatusError struct {
	Status     int
	Host       string
	RetryAfter time.Duration
	Body       []byte // up to 64 KiB
}

// Error implements error.
func (e *StatusError) Error() string {
	return fmt.Sprintf("%s answered %d %s", e.Host, e.Status, http.StatusText(e.Status))
}

// Limiter limits the requests of every Client that shares it, taken together. It
// is safe for concurrent use.
type Limiter struct {
	perMinute int

	mu    sync.Mutex
	slots []time.Time // start times of the last perMinute requests
}

// NewLimiter allows perMinute requests in any minute; 0 is unlimited.
func NewLimiter(perMinute int) *Limiter {
	return &Limiter{perMinute: perMinute, mu: sync.Mutex{}, slots: nil}
}

// reserve takes the next slot and returns how long to wait for it.
func (l *Limiter) reserve(clock func() time.Time) time.Duration {
	if l.perMinute <= 0 {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := clock()
	start := now
	if len(l.slots) >= l.perMinute {
		if free := l.slots[0].Add(time.Minute); free.After(start) {
			start = free
		}
		l.slots = l.slots[1:]
	}
	l.slots = append(l.slots, start)
	return start.Sub(now)
}

// Client is safe for concurrent use.
type Client struct {
	opts Options
}

// New builds a Client.
func New(opts Options) *Client {
	if opts.UserAgent == "" {
		opts.UserAgent = "packdex"
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	switch {
	case opts.Retries == 0:
		opts.Retries = defaultRetries
	case opts.Retries < 0:
		opts.Retries = 0
	}
	if opts.MaxRetryAfter <= 0 {
		opts.MaxRetryAfter = defaultMaxRetryAfter
	}
	if opts.Sleep == nil {
		opts.Sleep = sleep
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Limiter == nil {
		opts.Limiter = NewLimiter(opts.PerMinute)
	}
	return &Client{opts: opts}
}

// Do sends a request and reads the whole response. Network failures are
// *model.Error with CodeNetwork; other statuses are *StatusError.
func (c *Client) Do(ctx context.Context, req Request) (Response, error) {
	none := Response{Status: 0, Header: nil, Body: nil}
	target, err := checkRequest(&req)
	if err != nil {
		return none, err
	}
	limit := req.MaxBytes
	if limit <= 0 {
		limit = defaultMaxBytes
	}

	key := c.cacheKey(req)
	cached, hit := c.load(key, limit)
	if hit && cached.Tag == req.Reuse.Tag && c.opts.Now().Before(cached.Expires) {
		return cached.response(), nil
	}
	etag := ""
	if hit {
		etag = cached.ETag
	}

	var out Response
	err = c.retry(ctx, target.Host, c.throttle, func() (time.Duration, error) {
		ex, err := c.send(ctx, req, etag, false)
		if err != nil {
			return 0, err
		}
		defer ex.close()
		status := ex.resp.StatusCode
		if status == http.StatusNotModified && etag != "" {
			out = c.revalidated(key, req, cached, ex.resp.Header)
			return 0, nil
		}
		if status < 200 || status > 299 {
			return c.statusError(ex.resp)
		}
		body, err := io.ReadAll(io.LimitReader(ex.resp.Body, limit+1))
		if err != nil {
			return 0, ex.failure(ctx, err, req.Credential)
		}
		if int64(len(body)) > limit {
			return 0, &model.Error{
				Code:    model.CodePlatform,
				Message: fmt.Sprintf("response from %s is larger than %d bytes", ex.resp.Request.URL.Host, limit),
				Hint:    "the service sent more data than expected; try again later",
				Entries: nil,
				Err:     nil,
			}
		}
		out = Response{Status: status, Header: ex.resp.Header, Body: body}
		c.store(key, req, out)
		return 0, nil
	})
	if err != nil {
		return none, err
	}
	return out, nil
}

// Stream sends a GET and returns the body for downloading. Only https URLs are
// accepted, also after redirects, except for loopback hosts in tests. There is
// no overall timeout, but a read that gets no data for Options.Timeout fails.
func (c *Client) Stream(ctx context.Context, req Request) (io.ReadCloser, error) {
	req.Method = http.MethodGet
	req.Body = nil
	target, err := checkRequest(&req)
	if err != nil {
		return nil, err
	}
	if !secure(target) {
		return nil, insecureError(target.Host, "downloading over plain HTTP")
	}

	var out io.ReadCloser
	err = c.retry(ctx, target.Host, context.Context.Err, func() (time.Duration, error) {
		ex, err := c.send(ctx, req, "", true)
		if err != nil {
			return 0, err
		}
		if status := ex.resp.StatusCode; status < 200 || status > 299 {
			defer ex.close()
			return c.statusError(ex.resp)
		}
		ex.timer.Stop()
		out = &stream{ctx: ctx, ex: ex, idle: c.opts.Timeout, cred: req.Credential}
		return 0, nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// DoJSON is Do followed by decoding the body into T.
func DoJSON[T any](ctx context.Context, c *Client, req Request) (T, error) {
	var out T
	resp, err := c.Do(ctx, req)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		host := "the server"
		if u, perr := url.Parse(req.URL); perr == nil {
			host = u.Host
		}
		return out, &model.Error{
			Code:    model.CodePlatform,
			Message: "cannot decode the response from " + host,
			Hint:    "the service may have changed or be failing; try again later",
			Entries: nil,
			Err:     err,
		}
	}
	return out, nil
}

// retryable marks a failure of one attempt that is worth repeating.
type retryable struct{ err error }

func (r retryable) Error() string { return r.err.Error() }

// retry runs attempt, each time after wait, until it succeeds, fails for good or
// the retries are used up. The duration is the server's Retry-After, or -1.
func (c *Client) retry(ctx context.Context, host string, wait func(context.Context) error, attempt func() (time.Duration, error)) error {
	for n := 0; ; n++ {
		if err := wait(ctx); err != nil {
			return err
		}
		after, err := attempt()
		if ctxErr := ctx.Err(); ctxErr != nil && err != nil {
			return ctxErr
		}
		var again retryable
		if !errors.As(err, &again) {
			return err
		}
		if n >= c.opts.Retries || after > c.opts.MaxRetryAfter {
			return again.err
		}
		if after < 0 {
			after = baseBackoff << min(n, 6)
		}
		if err := c.opts.Sleep(ctx, after); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			return fmt.Errorf("wait before retrying %s: %w", host, err)
		}
	}
}

func (c *Client) throttle(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if wait := c.opts.Limiter.reserve(c.opts.Now); wait > 0 {
		return c.opts.Sleep(ctx, wait)
	}
	return nil
}

// exchange is one attempt. Its timer cancels the request when it fires.
type exchange struct {
	resp   *http.Response
	ctx    context.Context
	cancel context.CancelCauseFunc
	timer  *time.Timer
}

func (e *exchange) close() {
	e.timer.Stop()
	_ = e.resp.Body.Close()
	e.cancel(nil)
}

// failure turns a transport error into the caller's context error or a
// retryable network error that leaks neither URL query nor credential.
func (e *exchange) failure(ctx context.Context, err error, cred *Credential) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	host := e.resp.Request.URL.Host
	if errors.Is(context.Cause(e.ctx), errTimeout) {
		err = errTimeout
	}
	return retryable{err: networkError(host, err, cred)}
}

// send performs one attempt up to the response headers.
func (c *Client) send(ctx context.Context, req Request, etag string, download bool) (*exchange, error) {
	attemptCtx, cancel := context.WithCancelCause(ctx)
	var body io.Reader
	if req.Body != nil {
		body = bytes.NewReader(req.Body)
	}
	hr, err := http.NewRequestWithContext(attemptCtx, req.Method, req.URL, body)
	if err != nil {
		cancel(nil)
		return nil, &model.Error{Code: model.CodeInternal, Message: "cannot build the request", Hint: "report this as a bug", Entries: nil, Err: nil}
	}
	hr.Header.Set("User-Agent", c.opts.UserAgent)
	for name, value := range req.Header {
		hr.Header.Set(name, value)
	}
	if etag != "" {
		hr.Header.Set("If-None-Match", etag)
	}
	if req.Credential != nil {
		hr.Header.Set(req.Credential.Header, req.Credential.Value)
	}
	client := &http.Client{
		Transport:     c.opts.Transport,
		CheckRedirect: redirectPolicy(req.Credential, download),
		Jar:           nil,
		Timeout:       0,
	}
	timer := time.AfterFunc(c.opts.Timeout, func() { cancel(errTimeout) })
	resp, err := client.Do(hr)
	if err != nil {
		timer.Stop()
		defer cancel(nil)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		host := hr.URL.Host
		if errors.Is(context.Cause(attemptCtx), errTimeout) {
			return nil, retryable{err: networkError(host, errTimeout, req.Credential)}
		}
		failed := networkError(host, err, req.Credential)
		if errors.Is(err, errRedirect) {
			return nil, failed
		}
		return nil, retryable{err: failed}
	}
	return &exchange{resp: resp, ctx: attemptCtx, cancel: cancel, timer: timer}, nil
}

func (c *Client) statusError(resp *http.Response) (time.Duration, error) {
	// A partial error body is still useful, so a read failure is not reported.
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	after, ok := c.retryAfter(resp.Header.Get("Retry-After"))
	if !ok && resp.StatusCode == http.StatusTooManyRequests && c.opts.ResetHeader != "" {
		// 0 says nothing about how long to wait.
		if after, ok = c.retryAfter(resp.Header.Get(c.opts.ResetHeader)); after == 0 {
			ok = false
		}
	}
	failed := &StatusError{Status: resp.StatusCode, Host: resp.Request.URL.Host, RetryAfter: after, Body: body}
	if !ok {
		after = -1
	}
	switch resp.StatusCode {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return after, retryable{err: failed}
	}
	return after, failed
}

// retryAfter parses both forms of Retry-After.
func (c *Client) retryAfter(value string) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		if seconds < 0 {
			return 0, false
		}
		// Capped so the multiplication cannot overflow.
		return time.Duration(min(seconds, 1<<31)) * time.Second, true
	}
	when, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}
	return max(when.Sub(c.opts.Now()), 0), true
}

// stream is a download body that fails when the connection stalls.
type stream struct {
	ctx  context.Context
	ex   *exchange
	idle time.Duration
	cred *Credential
}

func (s *stream) Read(p []byte) (int, error) {
	// The timer runs only while waiting, so a slow consumer is not a stall.
	s.ex.timer.Reset(s.idle)
	n, err := s.ex.resp.Body.Read(p)
	s.ex.timer.Stop()
	if err == nil || errors.Is(err, io.EOF) {
		return n, err
	}
	failed := s.ex.failure(s.ctx, err, s.cred)
	var again retryable
	if errors.As(failed, &again) {
		return n, again.err
	}
	return n, failed
}

func (s *stream) Close() error {
	s.ex.close()
	return nil
}

func checkRequest(req *Request) (*url.URL, error) {
	if req.Method == "" {
		req.Method = http.MethodGet
	}
	if req.Credential != nil && (req.Credential.Value == "" || req.Credential.Header == "") {
		req.Credential = nil
	}
	u, err := url.Parse(req.URL)
	// The parse error is dropped because it repeats the URL with its query.
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, &model.Error{
			Code:    model.CodeUsage,
			Message: "invalid URL: an absolute http or https URL is required",
			Hint:    "check the URL",
			Entries: nil,
			Err:     nil,
		}
	}
	if req.Credential != nil && !secure(u) {
		return nil, insecureError(u.Host, "sending a credential over plain HTTP")
	}
	return u, nil
}

func secure(u *url.URL) bool {
	if u.Scheme == "https" {
		return true
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func insecureError(host, what string) error {
	return &model.Error{
		Code:    model.CodeUsage,
		Message: fmt.Sprintf("refusing %s to %s", what, host),
		Hint:    "use an https URL",
		Entries: nil,
		Err:     nil,
	}
}

func redirectPolicy(cred *Credential, download bool) func(*http.Request, []*http.Request) error {
	return func(next *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return fmt.Errorf("%w: more than %d redirects", errRedirect, maxRedirects)
		}
		if download && !secure(next.URL) {
			return fmt.Errorf("%w to plain HTTP on %s", errRedirect, next.URL.Host)
		}
		if cred == nil {
			return nil
		}
		// Every hop is checked: once another host was involved, a redirect back
		// is under its control.
		first := via[0].URL
		for _, hop := range append(via[1:len(via):len(via)], next) {
			if hop.URL.Scheme != first.Scheme || !strings.EqualFold(hop.URL.Host, first.Host) {
				next.Header.Del(cred.Header)
			}
		}
		return nil
	}
}

func networkError(host string, err error, cred *Credential) error {
	var wrapped *url.Error
	if errors.As(err, &wrapped) {
		err = wrapped.Err
	}
	// Some net/http messages quote a redirect target or a header.
	text := err.Error()
	if strings.Contains(text, "?") || strings.Contains(text, "Location header") ||
		(cred != nil && strings.Contains(text, cred.Value)) {
		err = errors.New("the request failed")
	}
	return &model.Error{
		Code:    model.CodeNetwork,
		Message: "request to " + host + " failed",
		Hint:    "check your network connection and try again",
		Entries: nil,
		Err:     err,
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
