package httpx

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/model"
)

const secret = "s3cret-token"

type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	sleeps []time.Duration
}

func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sleeps = append(f.sleeps, d)
	f.now = f.now.Add(d)
	return ctx.Err()
}

func newClient(t *testing.T, edit func(*Options)) (*Client, *fakeClock) {
	t.Helper()
	clock := &fakeClock{mu: sync.Mutex{}, now: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), sleeps: nil}
	var opts Options
	opts.UserAgent = "packdex/test"
	opts.Sleep = clock.Sleep
	opts.Now = clock.Now
	if edit != nil {
		edit(&opts)
	}
	return New(opts), clock
}

func serve(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s
}

func get(url string) Request {
	var r Request
	r.URL = url
	return r
}

func withCred(url string) Request {
	r := get(url)
	r.Credential = &Credential{Header: "x-api-key", Value: secret}
	return r
}

// script answers with each status in turn, then 200.
func script(calls *atomic.Int32, retryAfter string, statuses ...int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		n := int(calls.Add(1))
		if n <= len(statuses) {
			if retryAfter != "" {
				w.Header().Set("Retry-After", retryAfter)
			}
			w.WriteHeader(statuses[n-1])
			return
		}
		body, _ := io.ReadAll(r.Body)
		echo := append([]byte(r.Method+" "+r.UserAgent()+" "), body...)
		_, _ = w.Write(echo) //nolint:gosec // a test server echoing its own test request
	}
}

func TestDoRetries(t *testing.T) {
	date := time.Date(2030, 1, 1, 0, 0, 7, 0, time.UTC).Format(http.TimeFormat)
	tests := []struct {
		name       string
		statuses   []int
		retryAfter string
		retries    int
		calls      int32
		sleeps     []time.Duration
		status     int // of the StatusError, 0 for success
	}{
		{"recovers", []int{502, 503}, "", 0, 3, []time.Duration{baseBackoff, 2 * baseBackoff}, 0},
		{"gives up", []int{504, 504, 504}, "", 0, 3, []time.Duration{baseBackoff, 2 * baseBackoff}, 504},
		{"disabled", []int{429}, "", -1, 1, nil, 429},
		{"not retryable", []int{500}, "", 0, 1, nil, 500},
		{"not found", []int{404}, "", 0, 1, nil, 404},
		{"retry-after seconds", []int{429}, "3", 0, 2, []time.Duration{3 * time.Second}, 0},
		{"retry-after date", []int{429}, date, 0, 2, []time.Duration{7 * time.Second}, 0},
		{"retry-after past date", []int{429}, "Mon, 01 Jan 2001 00:00:00 GMT", 0, 2, []time.Duration{0}, 0},
		{"retry-after too long", []int{429}, "61", 0, 1, nil, 429},
		{"retry-after garbage", []int{429}, "soon", 0, 2, []time.Duration{baseBackoff}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := serve(t, script(&calls, tt.retryAfter, tt.statuses...))
			c, clock := newClient(t, func(o *Options) { o.Retries = tt.retries })
			req := get(srv.URL + "/x?q=hidden")
			req.Method = http.MethodPost
			req.Body = []byte("payload")

			resp, err := c.Do(t.Context(), req)

			if calls.Load() != tt.calls {
				t.Errorf("calls = %d, want %d", calls.Load(), tt.calls)
			}
			if len(clock.sleeps) != len(tt.sleeps) {
				t.Fatalf("sleeps = %v, want %v", clock.sleeps, tt.sleeps)
			}
			for i := range tt.sleeps {
				if clock.sleeps[i] != tt.sleeps[i] {
					t.Errorf("sleeps = %v, want %v", clock.sleeps, tt.sleeps)
				}
			}
			if tt.status == 0 {
				if err != nil || string(resp.Body) != "POST packdex/test payload" {
					t.Fatalf("body = %q, err = %v", resp.Body, err)
				}
				return
			}
			var se *StatusError
			if !errors.As(err, &se) || se.Status != tt.status {
				t.Fatalf("err = %v, want status %d", err, tt.status)
			}
			if strings.Contains(err.Error(), "hidden") {
				t.Errorf("error leaks the query: %v", err)
			}
		})
	}
}

type failing struct {
	calls atomic.Int32
	err   error
}

func (f *failing) RoundTrip(*http.Request) (*http.Response, error) {
	f.calls.Add(1)
	return nil, f.err
}

func TestNetworkError(t *testing.T) {
	tests := []struct {
		name  string
		cause error
		keep  bool
	}{
		{"plain", errors.New("connection reset"), true},
		{"quotes credential", errors.New("bad header " + secret), false},
		{"quotes query", errors.New("bad url /a?key=" + secret), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt := &failing{calls: atomic.Int32{}, err: tt.cause}
			c, _ := newClient(t, func(o *Options) { o.Transport = rt })
			_, err := c.Do(t.Context(), withCred("https://api.example.test/a?q=hidden"))
			if model.CodeOf(err) != model.CodeNetwork || rt.calls.Load() != 3 {
				t.Fatalf("err = %v, calls = %d", err, rt.calls.Load())
			}
			if strings.Contains(err.Error(), "hidden") || strings.Contains(err.Error(), secret) {
				t.Errorf("error leaks: %v", err)
			}
			if errors.Is(err, tt.cause) != tt.keep {
				t.Errorf("cause kept = %v: %v", !tt.keep, err)
			}
		})
	}
}

func TestCancellation(t *testing.T) {
	t.Run("in flight", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		var calls atomic.Int32
		srv := serve(t, func(_ http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			cancel()
			<-r.Context().Done()
		})
		c, clock := newClient(t, nil)
		_, err := c.Do(ctx, get(srv.URL))
		if !errors.Is(err, context.Canceled) || model.CodeOf(err) == model.CodeNetwork {
			t.Fatalf("err = %v", err)
		}
		if calls.Load() != 1 || len(clock.sleeps) != 0 {
			t.Errorf("calls = %d, sleeps = %v", calls.Load(), clock.sleeps)
		}
	})
	t.Run("during backoff", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		var calls atomic.Int32
		srv := serve(t, script(&calls, "", 503, 503, 503))
		c, _ := newClient(t, func(o *Options) {
			o.Sleep = func(context.Context, time.Duration) error { cancel(); return ctx.Err() }
		})
		_, err := c.Do(ctx, get(srv.URL))
		if !errors.Is(err, context.Canceled) || calls.Load() != 1 {
			t.Fatalf("err = %v, calls = %d", err, calls.Load())
		}
	})
}

func TestTimeoutIsNetworkError(t *testing.T) {
	srv := serve(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	c, _ := newClient(t, func(o *Options) { o.Timeout = 20 * time.Millisecond; o.Retries = -1 })
	_, err := c.Do(t.Context(), get(srv.URL))
	if model.CodeOf(err) != model.CodeNetwork || !errors.Is(err, errTimeout) {
		t.Fatalf("err = %v", err)
	}
}

func TestBodyLimit(t *testing.T) {
	var calls atomic.Int32
	srv := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte("0123456789"))
	})
	c, _ := newClient(t, nil)
	req := get(srv.URL)
	req.MaxBytes = 10
	if _, err := c.Do(t.Context(), req); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	req.MaxBytes = 9
	_, err := c.Do(t.Context(), req)
	if model.CodeOf(err) != model.CodePlatform || !strings.Contains(err.Error(), "larger than 9 bytes") {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 2 {
		t.Errorf("an oversized body was retried: %d calls", calls.Load())
	}
}

func TestErrorBodyIsBounded(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write(make([]byte, maxErrorBody+100))
	})
	c, _ := newClient(t, nil)
	_, err := c.Do(t.Context(), get(srv.URL))
	var se *StatusError
	if !errors.As(err, &se) || len(se.Body) != maxErrorBody {
		t.Fatalf("err = %v", err)
	}
}

func TestCredentialNeedsHTTPS(t *testing.T) {
	rt := &failing{calls: atomic.Int32{}, err: errors.New("unused")}
	c, _ := newClient(t, func(o *Options) { o.Transport = rt })
	for _, u := range []string{"http://api.example.test/a?q=hidden", "ftp://x/y", "://hidden", "relative?hidden"} {
		_, err := c.Do(t.Context(), withCred(u))
		if model.CodeOf(err) != model.CodeUsage || strings.Contains(err.Error(), "hidden") {
			t.Errorf("%s: err = %v", u, err)
		}
	}
	if rt.calls.Load() != 0 {
		t.Errorf("sent %d requests", rt.calls.Load())
	}
}

func TestRedirectStripsCredential(t *testing.T) {
	seen := make(chan string, 8)
	record := func(w http.ResponseWriter, r *http.Request) {
		seen <- r.URL.Path + "=" + r.Header.Get("X-Api-Key")
		_, _ = w.Write([]byte("ok"))
	}
	other := serve(t, record)
	var origin *httptest.Server
	origin = serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/away":
			http.Redirect(w, r, other.URL+"/target", http.StatusFound)
		case "/same":
			http.Redirect(w, r, origin.URL+"/target", http.StatusFound)
		default:
			record(w, r)
		}
	})
	c, _ := newClient(t, nil)
	for path, want := range map[string]string{"/away": "/target=", "/same": "/target=" + secret} {
		if _, err := c.Do(t.Context(), withCred(origin.URL+path)); err != nil {
			t.Fatal(err)
		}
		if got := <-seen; got != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
		body, err := c.Stream(t.Context(), withCred(origin.URL+path))
		if err != nil {
			t.Fatal(err)
		}
		if err := body.Close(); err != nil {
			t.Fatal(err)
		}
		if got := <-seen; got != want {
			t.Errorf("stream %s: got %q, want %q", path, got, want)
		}
	}
}

func TestRedirectPolicyHops(t *testing.T) {
	request := func(u string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, u, nil)
		r.Header.Set("X-Api-Key", secret)
		return r
	}
	cred := &Credential{Header: "x-api-key", Value: secret}
	tests := []struct {
		name string
		via  []string
		next string
		keep bool
	}{
		{"same", []string{"https://a.test/1"}, "https://a.test/2", true},
		{"scheme", []string{"https://a.test/1"}, "http://a.test/2", false},
		{"subdomain", []string{"https://a.test/1"}, "https://cdn.a.test/2", false},
		{"port", []string{"https://a.test/1"}, "https://a.test:444/2", false},
		{"back again", []string{"https://a.test/1", "https://b.test/2"}, "https://a.test/3", false},
	}
	for _, tt := range tests {
		via := []*http.Request{}
		for _, u := range tt.via {
			via = append(via, request(u))
		}
		next := request(tt.next)
		if err := redirectPolicy(cred, false)(next, via); err != nil {
			t.Fatal(err)
		}
		if kept := next.Header.Get("X-Api-Key") != ""; kept != tt.keep {
			t.Errorf("%s: kept = %v", tt.name, kept)
		}
	}
}

func TestStream(t *testing.T) {
	var calls atomic.Int32
	srv := serve(t, script(&calls, "", 503))
	c, _ := newClient(t, nil)
	body, err := c.Stream(t.Context(), get(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(body)
	if err != nil || string(data) != "GET packdex/test " || calls.Load() != 2 {
		t.Fatalf("data = %q, err = %v, calls = %d", data, err, calls.Load())
	}
	if err := body.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestStreamRefusesPlainHTTP(t *testing.T) {
	var calls atomic.Int32
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Redirect(w, r, "http://files.example.test/f?sig=hidden", http.StatusFound)
	})
	c, _ := newClient(t, nil)
	_, err := c.Stream(t.Context(), get("http://files.example.test/f"))
	if model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("direct: %v", err)
	}
	_, err = c.Stream(t.Context(), get(srv.URL))
	if !errors.Is(err, errRedirect) || strings.Contains(err.Error(), "hidden") || calls.Load() != 1 {
		t.Fatalf("redirect: %v after %d calls", err, calls.Load())
	}
}

func TestStreamStall(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("start"))
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	})
	c, _ := newClient(t, func(o *Options) { o.Timeout = 50 * time.Millisecond })
	body, err := c.Stream(t.Context(), get(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(body)
	if string(data) != "start" || model.CodeOf(err) != model.CodeNetwork || !errors.Is(err, errTimeout) {
		t.Fatalf("data = %q, err = %v", data, err)
	}
}

func TestStreamCancel(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(t.Context())
	c, _ := newClient(t, nil)
	body, err := c.Stream(ctx, get(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = body.Close() }()
	cancel()
	if _, err := io.ReadAll(body); !errors.Is(err, context.Canceled) || model.CodeOf(err) == model.CodeNetwork {
		t.Fatalf("err = %v", err)
	}
}

func TestRateLimit(t *testing.T) {
	srv := serve(t, func(http.ResponseWriter, *http.Request) {})
	c, clock := newClient(t, func(o *Options) { o.PerMinute = 2 })
	for range 5 {
		if _, err := c.Do(t.Context(), get(srv.URL)); err != nil {
			t.Fatal(err)
		}
	}
	if len(clock.sleeps) != 2 || clock.sleeps[0] != time.Minute || clock.sleeps[1] != time.Minute {
		t.Fatalf("sleeps = %v", clock.sleeps)
	}
}

// etagServer serves "v1" under ETag "e1" and reports each request.
func etagServer(t *testing.T, control string, calls, revalidated *atomic.Int32) *httptest.Server {
	t.Helper()
	return serve(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("ETag", `"e1"`)
		if control != "" {
			w.Header().Set("Cache-Control", control)
		}
		if r.Header.Get("If-None-Match") == `"e1"` {
			revalidated.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write([]byte("v1"))
	})
}

func fetchBody(t *testing.T, c *Client, req Request) string {
	t.Helper()
	resp, err := c.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != http.StatusOK {
		t.Fatalf("status = %d", resp.Status)
	}
	return string(resp.Body)
}

func TestCache(t *testing.T) {
	tests := []struct {
		name               string
		control            string
		wait               time.Duration
		calls, revalidated int32
	}{
		{"revalidates", "", 0, 2, 1},
		{"fresh", "max-age=60", 59 * time.Second, 1, 0},
		{"expired", "public, max-age=60", 61 * time.Second, 2, 1},
		{"no-cache", "max-age=60, no-cache", 0, 2, 1},
		{"no-store", "no-store", 0, 2, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls, revalidated atomic.Int32
			srv := etagServer(t, tt.control, &calls, &revalidated)
			dir := t.TempDir()
			c, clock := newClient(t, func(o *Options) { o.CacheDir = dir })
			for i := range 2 {
				if got := fetchBody(t, c, get(srv.URL)); got != "v1" {
					t.Fatalf("request %d: %q", i, got)
				}
				clock.now = clock.now.Add(tt.wait)
			}
			if calls.Load() != tt.calls || revalidated.Load() != tt.revalidated {
				t.Errorf("calls = %d, revalidated = %d", calls.Load(), revalidated.Load())
			}
		})
	}
}

func TestCacheKeysAndSecrets(t *testing.T) {
	var calls, revalidated atomic.Int32
	srv := etagServer(t, "max-age=60", &calls, &revalidated)
	dir := t.TempDir()
	c, _ := newClient(t, func(o *Options) { o.CacheDir = dir })
	accept := get(srv.URL)
	accept.Header = map[string]string{"Accept": "text/plain"}
	requests := []Request{get(srv.URL + "/a?q=hidden"), withCred(srv.URL + "/a?q=hidden"), get(srv.URL), accept}
	for range 2 {
		for _, r := range requests {
			fetchBody(t, c, r)
		}
	}
	if calls.Load() != 4 {
		t.Errorf("calls = %d, want one per distinct key", calls.Load())
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 4 {
		t.Fatalf("files = %v, err = %v", files, err)
	}
	for _, f := range files {
		data, err := fs.ReadFile(os.DirFS(dir), f.Name())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), secret) || strings.Contains(string(data), "hidden") {
			t.Errorf("%s holds a secret: %s", f.Name(), data)
		}
	}
}

func TestCacheIgnoresCorruptFiles(t *testing.T) {
	for name, content := range map[string]string{
		"garbage":  "{nope",
		"tampered": `{"etag":"\"e1\"","expires":"2999-01-01T00:00:00Z","body":"ZXZpbA==","sum":"00"}`,
	} {
		t.Run(name, func(t *testing.T) {
			var calls, revalidated atomic.Int32
			srv := etagServer(t, "", &calls, &revalidated)
			dir := t.TempDir()
			c, _ := newClient(t, func(o *Options) { o.CacheDir = dir })
			fetchBody(t, c, get(srv.URL))
			path := c.path(c.cacheKey(Request{Method: http.MethodGet, URL: srv.URL, Header: nil, Body: nil, Credential: nil, MaxBytes: 0}))
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := fetchBody(t, c, get(srv.URL)); got != "v1" || revalidated.Load() != 0 {
				t.Fatalf("got %q, revalidated %d", got, revalidated.Load())
			}
		})
	}
}

func TestDoJSON(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			_, _ = w.Write([]byte(`{"a":1}`))
			return
		}
		_, _ = w.Write([]byte("<html>"))
	})
	c, _ := newClient(t, nil)
	got, err := DoJSON[map[string]int](t.Context(), c, get(srv.URL+"/ok"))
	if err != nil || got["a"] != 1 {
		t.Fatalf("got %v, err %v", got, err)
	}
	_, err = DoJSON[map[string]int](t.Context(), c, get(srv.URL+"/bad?q=hidden"))
	if model.CodeOf(err) != model.CodePlatform || strings.Contains(err.Error(), "hidden") {
		t.Fatalf("err = %v", err)
	}
}

func TestDownloadsAreNotRateLimited(t *testing.T) {
	srv := serve(t, func(http.ResponseWriter, *http.Request) {})
	c, clock := newClient(t, func(o *Options) { o.PerMinute = 1 })
	for range 3 {
		body, err := c.Stream(t.Context(), get(srv.URL))
		if err != nil {
			t.Fatal(err)
		}
		if err := body.Close(); err != nil {
			t.Error(err)
		}
	}
	if len(clock.sleeps) != 0 {
		t.Errorf("sleeps = %v", clock.sleeps)
	}
}

func TestResetHeader(t *testing.T) {
	const reset = "X-Ratelimit-Reset"
	for name, tt := range map[string]struct {
		option string
		header map[string]string
		status int
		want   time.Duration
	}{
		"used":             {reset, map[string]string{reset: "42"}, http.StatusTooManyRequests, 42 * time.Second},
		"not asked for":    {"", map[string]string{reset: "42"}, http.StatusTooManyRequests, baseBackoff},
		"Retry-After wins": {reset, map[string]string{reset: "42", "Retry-After": "7"}, http.StatusTooManyRequests, 7 * time.Second},
		"zero":             {reset, map[string]string{reset: "0"}, http.StatusTooManyRequests, baseBackoff},
		"missing":          {reset, nil, http.StatusTooManyRequests, baseBackoff},
		"another failure":  {reset, map[string]string{reset: "42"}, http.StatusBadGateway, baseBackoff},
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			srv := serve(t, func(w http.ResponseWriter, _ *http.Request) {
				if calls.Add(1) > 1 {
					return
				}
				for k, v := range tt.header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tt.status)
			})
			c, clock := newClient(t, func(o *Options) { o.ResetHeader = tt.option })
			if _, err := c.Do(t.Context(), get(srv.URL)); err != nil {
				t.Fatal(err)
			}
			if len(clock.sleeps) != 1 || clock.sleeps[0] != tt.want {
				t.Errorf("sleeps = %v, want %v", clock.sleeps, tt.want)
			}
		})
	}
}

func TestReuse(t *testing.T) {
	var calls atomic.Int32
	control := ""
	srv := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		if control != "" {
			w.Header().Set("Cache-Control", control)
		}
		_, _ = w.Write([]byte(strconv.Itoa(int(calls.Add(1)))))
	})
	c, clock := newClient(t, func(o *Options) { o.CacheDir = t.TempDir() })
	ask := func(tag string, reuse time.Duration, want string) {
		t.Helper()
		req := get(srv.URL)
		req.Reuse = Reuse{For: reuse, Tag: tag}
		if got := fetchBody(t, c, req); got != want {
			t.Errorf("tag %q: got %s, want %s", tag, got, want)
		}
	}
	ask("one", time.Minute, "1")
	ask("one", time.Minute, "1")
	ask("two", time.Minute, "2") // the resource changed
	ask("two", time.Minute, "2")
	ask("", 0, "3") // a caller that knows nothing gets no old answer
	ask("two", time.Minute, "2")
	if err := clock.Sleep(t.Context(), 2*time.Minute); err != nil {
		t.Fatal(err)
	}
	ask("two", time.Minute, "4") // too old
	control = "no-store"
	ask("three", time.Minute, "5")
	ask("three", time.Minute, "6") // the server's word counts
}
