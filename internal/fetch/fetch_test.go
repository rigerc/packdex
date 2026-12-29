package fetch

import (
	"context"
	"crypto/sha1" //nolint:gosec // platforms identify files by SHA-1
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"github.com/rigerc/packdex/internal/model"
)

const content = "jar content"

// reply is one answer of a fake platform.
type reply struct {
	body    string
	openErr error
	readErr error
}

type fake struct {
	calls   atomic.Int32
	replies []reply // the last one repeats
	gate    chan struct{}
}

func (o *fake) Open(ctx context.Context, _ model.FileRef) (io.ReadCloser, error) {
	n := int(o.calls.Add(1))
	if o.gate != nil {
		select {
		case <-o.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	r := o.replies[min(n, len(o.replies))-1]
	if r.openErr != nil {
		return nil, r.openErr
	}
	var body io.Reader = strings.NewReader(r.body)
	if r.readErr != nil {
		body = io.MultiReader(body, iotest.ErrReader(r.readErr))
	}
	return io.NopCloser(body), nil
}

func serving(body string) *fake {
	return &fake{calls: atomic.Int32{}, replies: []reply{{body: body, openErr: nil, readErr: nil}}, gate: nil}
}

func replying(replies ...reply) *fake {
	return &fake{calls: atomic.Int32{}, replies: replies, gate: nil}
}

func sum512(s string) string {
	h := sha512.Sum512([]byte(s))
	return hex.EncodeToString(h[:])
}

func sum1(s string) string {
	h := sha1.Sum([]byte(s)) //nolint:gosec // matching hash
	return hex.EncodeToString(h[:])
}

func ref(src model.Source) model.FileRef {
	var r model.FileRef
	r.Source = src
	r.ProjectID = "11"
	r.FileID = "22"
	r.Filename = "mod.jar"
	r.Size = int64(len(content))
	return r
}

func hashed(src model.Source) model.FileRef {
	r := ref(src)
	r.Hashes.SHA1 = sum1(content)
	r.Hashes.SHA512 = sum512(content)
	return r
}

func options(t *testing.T, o Opener) Options {
	t.Helper()
	var opts Options
	opts.CacheDir = t.TempDir()
	opts.Openers = map[model.Source]Opener{model.Modrinth: o, model.CurseForge: o, model.URL: o}
	return opts
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func verify(t *testing.T, res Result, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	data, rerr := os.ReadFile(res.Path)
	if rerr != nil || string(data) != content {
		t.Fatalf("cached %q, %v", data, rerr)
	}
	if res.Size != int64(len(content)) || res.Hashes.SHA1 != sum1(content) ||
		res.Hashes.SHA512 != sum512(content) || res.Hashes.Fingerprint == 0 {
		t.Fatalf("result = %+v", res)
	}
}

// cacheFiles lists everything in the cache.
func cacheFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestFetchRejects(t *testing.T) {
	sha1Only := ref(model.Modrinth)
	sha1Only.Hashes.SHA1 = sum1("something el")
	printOnly := ref(model.CurseForge)
	printOnly.Hashes.Fingerprint = 1
	unsafe := ref(model.Modrinth)
	unsafe.Hashes.SHA512 = "../../x"
	tests := []struct {
		name  string
		ref   model.FileRef
		body  string
		calls int32
		want  string
	}{
		{"wrong sha512", hashed(model.Modrinth), "jar CONTENT", 2, "sha512 differs"},
		{"short", hashed(model.Modrinth), "jar", 2, "size is 3 bytes"},
		{"long", ref(model.CurseForge), content + content, 2, "longer than"},
		{"wrong sha1", sha1Only, content, 2, "sha1 differs"},
		{"wrong fingerprint", printOnly, content, 2, "fingerprint differs"},
		{"malformed hash", unsafe, content, 0, "malformed hash"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := serving(tt.body)
			opts := options(t, o)
			_, err := New(opts).Fetch(t.Context(), tt.ref)
			if model.CodeOf(err) != model.CodeIntegrity || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v", err)
			}
			if o.calls.Load() != tt.calls {
				t.Errorf("calls = %d, want %d", o.calls.Load(), tt.calls)
			}
			if left := cacheFiles(t, opts.CacheDir); len(left) != 0 {
				t.Errorf("cache holds %v", left)
			}
		})
	}
}

func TestSHA512Decides(t *testing.T) {
	r := hashed(model.Modrinth)
	r.Hashes.SHA512 = strings.ToUpper(r.Hashes.SHA512)
	r.Hashes.SHA1 = sum1("stale")
	r.Hashes.Fingerprint = 1
	res, err := New(options(t, serving(content))).Fetch(t.Context(), r)
	verify(t, res, err)
}

func TestBodyRetry(t *testing.T) {
	broken := &url.Error{Op: "Get", URL: "https://x.test/f?sig=hidden", Err: errors.New("reset")}
	o := replying(reply{body: "jar", openErr: nil, readErr: broken}, reply{body: content, openErr: nil, readErr: nil})
	res, err := New(options(t, o)).Fetch(t.Context(), hashed(model.Modrinth))
	verify(t, res, err)

	o = replying(reply{body: "jar", openErr: nil, readErr: broken})
	opts := options(t, o)
	_, err = New(opts).Fetch(t.Context(), hashed(model.Modrinth))
	if model.CodeOf(err) != model.CodeNetwork || o.calls.Load() != 2 || strings.Contains(err.Error(), "hidden") {
		t.Fatalf("err = %v, calls = %d", err, o.calls.Load())
	}
	if left := cacheFiles(t, opts.CacheDir); len(left) != 0 {
		t.Errorf("cache holds %v", left)
	}
}

func TestOpenErrors(t *testing.T) {
	manual := &model.Error{Code: model.CodeManualDownload, Message: "blocked", Hint: "get it at https://page.test", Entries: nil, Err: nil}
	o := replying(reply{body: "", openErr: manual, readErr: nil})
	_, err := New(options(t, o)).Fetch(t.Context(), ref(model.CurseForge))
	if !errors.Is(err, manual) || o.calls.Load() != 1 {
		t.Fatalf("err = %v", err)
	}

	o = replying(reply{body: "", openErr: &url.Error{Op: "Get", URL: "https://x.test/?k=hidden", Err: errors.New("boom")}, readErr: nil})
	_, err = New(options(t, o)).Fetch(t.Context(), ref(model.CurseForge))
	if model.CodeOf(err) != model.CodeNetwork || strings.Contains(err.Error(), "hidden") {
		t.Fatalf("err = %v", err)
	}

	_, err = New(options(t, o)).Fetch(t.Context(), ref(model.GitHub))
	if model.CodeOf(err) != model.CodeInternal || !strings.Contains(err.Error(), "no downloader") {
		t.Fatalf("err = %v", err)
	}

	var none Options
	if _, err := New(none).Fetch(t.Context(), ref(model.GitHub)); model.CodeOf(err) != model.CodeInternal {
		t.Fatalf("err = %v", err)
	}
}

func TestFoundAgain(t *testing.T) {
	sha1Only := ref(model.Modrinth)
	sha1Only.Hashes.SHA1 = sum1(content)
	wrongSize := sha1Only
	wrongSize.Size = 3
	otherID := ref(model.CurseForge)
	otherID.FileID = "23"
	tests := []struct {
		name          string
		first, second model.FileRef
		calls         int32
	}{
		{"sha512", hashed(model.Modrinth), hashed(model.URL), 1},
		{"sha1 only", hashed(model.Modrinth), sha1Only, 1},
		{"curseforge ids", ref(model.CurseForge), ref(model.CurseForge), 1},
		{"other curseforge file", ref(model.CurseForge), otherID, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := serving(content)
			opts := options(t, o)
			for _, r := range []model.FileRef{tt.first, tt.second} {
				res, err := New(opts).Fetch(t.Context(), r)
				verify(t, res, err)
			}
			if o.calls.Load() != tt.calls {
				t.Errorf("calls = %d, want %d", o.calls.Load(), tt.calls)
			}
		})
	}
	t.Run("size is checked on use", func(t *testing.T) {
		o := serving(content)
		f := New(options(t, o))
		res, err := f.Fetch(t.Context(), sha1Only)
		verify(t, res, err)
		if _, err := f.Fetch(t.Context(), wrongSize); model.CodeOf(err) != model.CodeIntegrity {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestCachedFileIsChecked(t *testing.T) {
	later := time.Now().Add(time.Hour)
	tests := []struct {
		name   string
		damage func(t *testing.T, path string)
		calls  int32
	}{
		{"truncated", func(t *testing.T, path string) { write(t, path, "jar") }, 2},
		{"same size", func(t *testing.T, path string) {
			write(t, path, "jar CONTENT")
			if err := os.Chtimes(path, later, later); err != nil {
				t.Fatal(err)
			}
		}, 2},
		{"touched", func(t *testing.T, path string) {
			if err := os.Chtimes(path, later, later); err != nil {
				t.Fatal(err)
			}
		}, 1},
		{"lost sidecar", func(t *testing.T, path string) { write(t, path+".json", "{") }, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := serving(content)
			f := New(options(t, o))
			res, err := f.Fetch(t.Context(), hashed(model.Modrinth))
			verify(t, res, err)
			tt.damage(t, res.Path)
			res, err = f.Fetch(t.Context(), hashed(model.Modrinth))
			verify(t, res, err)
			if o.calls.Load() != tt.calls {
				t.Errorf("calls = %d, want %d", o.calls.Load(), tt.calls)
			}
		})
	}
}

func TestManualDir(t *testing.T) {
	tests := []struct {
		name  string
		file  string
		data  string
		ref   model.FileRef
		calls int32
	}{
		{"renamed, by hash", "mod (1).jar", content, hashed(model.CurseForge), 0},
		{"name and size", "mod.jar", content, ref(model.CurseForge), 0},
		{"other name without hash", "other.jar", content, ref(model.CurseForge), 1},
		{"other size", "mod.jar", "x", ref(model.CurseForge), 1},
		{"other content", "mod.jar", "jar CONTENT", hashed(model.CurseForge), 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := serving(content)
			opts := options(t, o)
			opts.ManualDir = t.TempDir()
			write(t, filepath.Join(opts.ManualDir, tt.file), tt.data)
			res, err := New(opts).Fetch(t.Context(), tt.ref)
			verify(t, res, err)
			if o.calls.Load() != tt.calls {
				t.Errorf("calls = %d, want %d", o.calls.Load(), tt.calls)
			}
		})
	}
	t.Run("missing folder", func(t *testing.T) {
		opts := options(t, serving(content))
		opts.ManualDir = filepath.Join(t.TempDir(), "none")
		res, err := New(opts).Fetch(t.Context(), ref(model.CurseForge))
		verify(t, res, err)
	})
}

func TestLocal(t *testing.T) {
	opts := options(t, serving(content))
	opts.PackDir = t.TempDir()
	path := filepath.Join(opts.PackDir, "mods", "mod.jar")
	write(t, path, content)
	r := hashed(model.Local)
	r.Path = "mods/mod.jar"
	f := New(opts)
	res, err := f.Fetch(t.Context(), r)
	verify(t, res, err)

	write(t, path, "jar CONTENT")
	if _, err := f.Fetch(t.Context(), r); model.CodeOf(err) != model.CodeIntegrity {
		t.Errorf("changed file: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Fetch(t.Context(), r); model.CodeOf(err) != model.CodeNotFound {
		t.Errorf("missing file: %v", err)
	}
	r.Path = "../outside.jar"
	if _, err := f.Fetch(t.Context(), r); model.CodeOf(err) != model.CodeUnsafePath {
		t.Errorf("unsafe path: %v", err)
	}
	opts.PackDir = ""
	if _, err := New(opts).Fetch(t.Context(), r); model.CodeOf(err) != model.CodePackNotFound {
		t.Errorf("no pack: %v", err)
	}
}

// waitFor yields until the opener has been called n times.
func waitFor(o *fake, n int32) {
	for o.calls.Load() < n {
		time.Sleep(time.Millisecond)
	}
}

func TestSameFileDownloadsOnce(t *testing.T) {
	o := serving(content)
	o.gate = make(chan struct{})
	f := New(options(t, o))
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// No hash and no cache index: only sharing the flight helps.
			if _, err := f.Fetch(t.Context(), ref(model.URL)); err != nil {
				t.Error(err)
			}
		}()
	}
	waitFor(o, 1)
	close(o.gate)
	wg.Wait()
	// A goroutine scheduled after the first finished starts its own flight.
	if o.calls.Load() > 2 {
		t.Errorf("calls = %d", o.calls.Load())
	}
}

func TestWaiterOutlivesCancelledLeader(t *testing.T) {
	o := serving(content)
	o.gate = make(chan struct{})
	f := New(options(t, o))
	ctx, cancel := context.WithCancel(t.Context())
	first := make(chan error, 1)
	go func() {
		_, err := f.Fetch(ctx, ref(model.URL))
		first <- err
	}()
	waitFor(o, 1)
	second := make(chan error, 1)
	go func() {
		_, err := f.Fetch(t.Context(), ref(model.URL))
		second <- err
	}()
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Errorf("leader: %v", err)
	}
	close(o.gate)
	if err := <-second; err != nil {
		t.Errorf("waiter: %v", err)
	}
}

func TestConcurrencyLimitAndCancel(t *testing.T) {
	o := serving(content)
	o.gate = make(chan struct{})
	opts := options(t, o)
	opts.Concurrency = 2
	ctx, cancel := context.WithCancel(t.Context())
	files := map[string]model.FileRef{}
	for _, id := range []string{"1", "2", "3", "4", "5"} {
		r := ref(model.CurseForge)
		r.FileID = id
		files[id] = r
	}
	done := make(chan error, 1)
	go func() {
		_, err := New(opts).FetchAll(ctx, files)
		done <- err
	}()
	waitFor(o, 2)
	if o.calls.Load() != 2 {
		t.Errorf("calls = %d", o.calls.Load())
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestSharedCache(t *testing.T) {
	opts := options(t, serving(content))
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Separate fetchers stand in for separate processes.
			if _, err := New(opts).Fetch(t.Context(), hashed(model.Modrinth)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	res, err := New(opts).Fetch(t.Context(), hashed(model.Modrinth))
	verify(t, res, err)
}

func TestFetchAll(t *testing.T) {
	manual := func(page string) error {
		return &model.Error{Code: model.CodeManualDownload, Message: "blocked", Hint: "download from " + page, Entries: nil, Err: nil}
	}
	blocked := replying(reply{body: "", openErr: manual("https://page.test/a"), readErr: nil})
	opts := options(t, serving(content))
	opts.Openers[model.CurseForge] = blocked
	opts.Openers[model.GitHub] = replying(reply{body: "", openErr: errors.New("boom"), readErr: nil})
	one, two := ref(model.CurseForge), ref(model.CurseForge)
	two.FileID = "23"
	f := New(opts)

	got, err := f.FetchAll(t.Context(), map[string]model.FileRef{"ok": hashed(model.Modrinth)})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
	res := got["ok"]
	verify(t, res, nil)

	bad := hashed(model.GitHub)
	bad.Hashes.SHA512 = sum512("other")
	tests := []struct {
		name    string
		files   map[string]model.FileRef
		code    model.Code
		entries string
	}{
		{"common code", map[string]model.FileRef{"b": two, "a": one}, model.CodeManualDownload, "a,b"},
		{"mixed", map[string]model.FileRef{"b": bad, "a": one, "ok": hashed(model.Modrinth)}, model.CodeNetwork, "a,b"},
	}
	for _, tt := range tests {
		got, err := f.FetchAll(t.Context(), tt.files)
		var me *model.Error
		if got != nil || !errors.As(err, &me) {
			t.Fatalf("%s: %v, %v", tt.name, got, err)
		}
		if me.Code != tt.code || strings.Join(me.Entries, ",") != tt.entries {
			t.Errorf("%s: %s %v", tt.name, me.Code, me.Entries)
		}
		if !strings.Contains(me.Hint, "https://page.test/a") {
			t.Errorf("%s: hint = %q", tt.name, me.Hint)
		}
	}
}
