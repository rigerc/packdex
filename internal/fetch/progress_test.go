package fetch

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/rigerc/packdex/internal/model"
)

// collect records every report. It has no lock: -race fails if two calls of one
// batch overlap or are not ordered with its return.
func collect(into *[]Progress) func(Progress) {
	return func(p Progress) { *into = append(*into, p) }
}

// bodies opens a body of its own for each file ID.
type bodies func(ctx context.Context, ref model.FileRef) (io.ReadCloser, error)

func (b bodies) Open(ctx context.Context, ref model.FileRef) (io.ReadCloser, error) {
	return b(ctx, ref)
}

// file is an unhashed CurseForge file of this content, told apart by its ID.
func file(id, body string) model.FileRef {
	r := ref(model.CurseForge)
	r.FileID, r.Size = id, int64(len(body))
	return r
}

// monotonic checks that the numbers only go forward and stay within the totals.
func monotonic(t *testing.T, reports []Progress) {
	t.Helper()
	for i, p := range reports {
		if p.TotalBytes > 0 && p.Bytes > p.TotalBytes || p.Done > p.Total {
			t.Errorf("report %d is beyond the totals: %+v", i, p)
		}
		if i > 0 && (p.Done < reports[i-1].Done || p.Bytes < reports[i-1].Bytes) {
			t.Errorf("report %d goes back: %+v after %+v", i, p, reports[i-1])
		}
	}
}

func TestProgressCachedAndDownloaded(t *testing.T) {
	served := map[string]string{"1": "one", "2": "twotwo", "3": "three three"}
	f := New(options(t, bodies(func(_ context.Context, r model.FileRef) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(served[r.FileID])), nil
	})))
	files := map[string]model.FileRef{}
	for id, body := range served {
		files[id] = file(id, body)
	}
	if _, err := f.Fetch(t.Context(), files["2"]); err != nil {
		t.Fatal(err)
	}
	f.now = func() time.Time { return time.Unix(0, 0) } // no reports while reading

	var got []Progress
	if _, err := f.FetchAllProgress(t.Context(), files, collect(&got)); err != nil {
		t.Fatal(err)
	}
	monotonic(t, got)
	if len(got) != 4 {
		t.Fatalf("reports = %+v", got)
	}
	if want := (Progress{Done: 0, Total: 3, Bytes: 0, TotalBytes: 20}); got[0] != want {
		t.Errorf("start = %+v", got[0])
	}
	if want := (Progress{Done: 3, Total: 3, Bytes: 20, TotalBytes: 20}); got[3] != want {
		t.Errorf("end = %+v", got[3])
	}
}

func TestProgressUnknownSize(t *testing.T) {
	f := New(options(t, serving(content)))
	unsized := file("2", content)
	unsized.Size = 0
	var got []Progress
	_, err := f.FetchAllProgress(t.Context(), map[string]model.FileRef{"a": file("1", content), "b": unsized}, collect(&got))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range got {
		if p.TotalBytes != 0 {
			t.Errorf("total bytes = %d", p.TotalBytes)
		}
	}
	if end := got[len(got)-1]; end.Done != 2 || end.Bytes != int64(2*len(content)) {
		t.Errorf("end = %+v", end)
	}
}

// chunks gives one byte per read and calls step before each.
type chunks struct {
	body string
	step func()
}

func (c *chunks) Read(p []byte) (int, error) {
	if c.body == "" {
		return 0, io.EOF
	}
	c.step()
	n := copy(p[:1], c.body)
	c.body = c.body[n:]
	return n, nil
}

func TestProgressWhileReadingIsThrottled(t *testing.T) {
	var clock time.Time
	body := "0123456789"
	f := New(options(t, bodies(func(context.Context, model.FileRef) (io.ReadCloser, error) {
		return io.NopCloser(&chunks{body: body, step: func() { clock = clock.Add(30 * time.Millisecond) }}), nil
	})))
	f.now = func() time.Time { return clock }
	var got []Progress
	if _, err := f.FetchAllProgress(t.Context(), map[string]model.FileRef{"a": file("1", body)}, collect(&got)); err != nil {
		t.Fatal(err)
	}
	var bytes []int64
	for _, p := range got {
		bytes = append(bytes, p.Bytes)
	}
	// Every fourth byte is 100 ms or more after the last report.
	if want := []int64{0, 4, 8, 10}; !slices.Equal(bytes, want) {
		t.Errorf("bytes = %v, want %v", bytes, want)
	}
}

func TestProgressRetryCountsOnce(t *testing.T) {
	broken := errors.New("reset")
	for _, first := range []reply{
		{body: "jar con", openErr: nil, readErr: broken},
		{body: content + " and far too much", openErr: nil, readErr: nil},
	} {
		var clock time.Time
		calls := 0
		f := New(options(t, bodies(func(context.Context, model.FileRef) (io.ReadCloser, error) {
			calls++
			r := reply{body: content, openErr: nil, readErr: nil}
			if calls == 1 {
				r = first
			}
			var body io.Reader = &chunks{body: r.body, step: func() { clock = clock.Add(reportEvery) }}
			if r.readErr != nil {
				body = io.MultiReader(body, iotest.ErrReader(r.readErr))
			}
			return io.NopCloser(body), nil
		})))
		f.now = func() time.Time { return clock }
		var got []Progress
		if _, err := f.FetchAllProgress(t.Context(), map[string]model.FileRef{"a": hashed(model.Modrinth)}, collect(&got)); err != nil {
			t.Fatal(err)
		}
		monotonic(t, got)
		end := got[len(got)-1]
		if calls != 2 || end.Done != 1 || end.Bytes != end.TotalBytes || end.Bytes != int64(len(content)) {
			t.Errorf("calls = %d, end = %+v", calls, end)
		}
	}
}

func TestProgressFailedFile(t *testing.T) {
	f := New(options(t, bodies(func(_ context.Context, r model.FileRef) (io.ReadCloser, error) {
		if r.FileID == "2" {
			return nil, errors.New("boom")
		}
		return io.NopCloser(strings.NewReader(content)), nil
	})))
	var got []Progress
	_, err := f.FetchAllProgress(t.Context(), map[string]model.FileRef{"a": file("1", content), "b": file("2", "other")}, collect(&got))
	if model.CodeOf(err) != model.CodeNetwork {
		t.Fatalf("err = %v", err)
	}
	monotonic(t, got)
	if end := got[len(got)-1]; end.Done != 1 || end.Total != 2 || end.Bytes != int64(len(content)) {
		t.Errorf("end = %+v", end)
	}
}

func TestProgressCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	f := New(options(t, bodies(func(ctx context.Context, _ model.FileRef) (io.ReadCloser, error) {
		cancel()
		return nil, ctx.Err()
	})))
	var got []Progress
	_, err := f.FetchAllProgress(ctx, map[string]model.FileRef{"a": file("1", content)}, collect(&got))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if len(got) != 1 || got[0].Done != 0 {
		t.Errorf("reports = %+v", got)
	}
}

// A receiver that hangs must not stop the downloads.
func TestProgressSlowReceiver(t *testing.T) {
	const n = 20
	var opened sync.WaitGroup
	opened.Add(n)
	f := New(options(t, bodies(func(context.Context, model.FileRef) (io.ReadCloser, error) {
		opened.Done()
		return io.NopCloser(strings.NewReader(content)), nil
	})))
	files := map[string]model.FileRef{}
	for i := range n {
		id := string(rune('a' + i))
		files[id] = file(id, content)
	}
	release := make(chan struct{})
	var got []Progress
	done := make(chan error, 1)
	go func() {
		_, err := f.FetchAllProgress(t.Context(), files, func(p Progress) {
			<-release
			got = append(got, p)
		})
		done <- err
	}()
	opened.Wait() // every file, although the first report has not returned
	select {
	case err := <-done:
		t.Fatalf("returned before the reports were delivered: %v", err)
	default:
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	monotonic(t, got)
	if end := got[len(got)-1]; end.Done != n {
		t.Errorf("end = %+v", end)
	}
}
