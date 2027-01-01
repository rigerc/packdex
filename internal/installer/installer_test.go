package installer

import (
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

const (
	testURL  = "https://maven.neoforged.net/x/neoforge-21.1.269-installer.jar"
	testName = "neoforge-21.1.269-installer.jar"
	testJar  = "installer bytes"
)

// source serves one installer and its checksum.
type source struct {
	sum, jar        string
	sumErr, openErr error
	body            io.Reader // instead of jar
	gets, downloads int
}

func newSource() *source {
	sum := sha512.Sum512([]byte(testJar))
	return &source{
		sum: strings.ToUpper(hex.EncodeToString(sum[:])) + "\n", jar: testJar,
		sumErr: nil, openErr: nil, body: nil, gets: 0, downloads: 0,
	}
}

func (s *source) Get(context.Context, string, int64) ([]byte, error) {
	s.gets++
	return []byte(s.sum), s.sumErr
}

func (s *source) Open(context.Context, string) (io.ReadCloser, error) {
	s.downloads++
	if s.openErr != nil {
		return nil, s.openErr
	}
	if s.body != nil {
		return io.NopCloser(s.body), nil
	}
	return io.NopCloser(strings.NewReader(s.jar)), nil
}

func neoForge(t *testing.T) loader.Loader {
	t.Helper()
	l, err := loader.Get("neoforge")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func download(t *testing.T, src Source, cache string) Download {
	t.Helper()
	return Download{Source: src, CacheDir: cache, Loader: neoForge(t), URL: testURL, Name: testName}
}

func TestFetch(t *testing.T) {
	src, cache := newSource(), t.TempDir()
	file, cleanup, err := Fetch(t.Context(), download(t, src, cache))
	if err != nil || file != filepath.Join(cache, "neoforge-installers", testName) {
		t.Fatal(file, err)
	}
	cleanup()
	if data, err := os.ReadFile(file); err != nil || string(data) != testJar { //nolint:gosec // test file
		t.Fatalf("%q %v", data, err)
	}
	if _, _, err := Fetch(t.Context(), download(t, src, cache)); err != nil || src.downloads != 1 {
		t.Fatal("the cache was not used", src.downloads, err)
	}
	if err := os.WriteFile(file, []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Fetch(t.Context(), download(t, src, cache)); err != nil || src.downloads != 2 {
		t.Fatal("not downloaded again", src.downloads, err)
	}
}

func TestFetchWithoutCache(t *testing.T) {
	file, cleanup, err := Fetch(t.Context(), download(t, newSource(), ""))
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("left behind", err)
	}
}

func TestFetchFailures(t *testing.T) {
	limited := &model.Error{Code: model.CodeRateLimited, Message: "slow down", Hint: "", Entries: nil, Err: nil}
	for _, tt := range []struct {
		name   string
		change func(*testing.T, *source, *Download)
		code   model.Code
	}{
		{"no checksum", func(_ *testing.T, s *source, _ *Download) { s.sumErr = limited }, model.CodeRateLimited},
		{"not a hash", func(_ *testing.T, s *source, _ *Download) { s.sum = "<html>" }, model.CodePlatform},
		{"no download", func(_ *testing.T, s *source, _ *Download) { s.openErr = errors.New("reset") }, model.CodeNetwork},
		{"broken download", func(_ *testing.T, s *source, _ *Download) { s.body = iotest.ErrReader(errors.New("reset")) }, model.CodeNetwork},
		{"tampered", func(_ *testing.T, s *source, _ *Download) { s.jar = "tampered" }, model.CodeIntegrity},
		{"cache is a file", func(t *testing.T, _ *source, q *Download) {
			t.Helper()
			q.CacheDir = filepath.Join(q.CacheDir, "file")
			if err := os.WriteFile(q.CacheDir, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, model.CodeInternal},
		{"name is a folder", func(t *testing.T, _ *source, q *Download) {
			t.Helper()
			if err := os.MkdirAll(filepath.Join(q.CacheDir, "neoforge-installers", testName, "x"), 0o750); err != nil {
				t.Fatal(err)
			}
		}, model.CodeInternal},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := newSource()
			q := download(t, src, t.TempDir())
			tt.change(t, src, &q)
			file, cleanup, err := Fetch(t.Context(), q)
			cleanup()
			if file != "" || model.CodeOf(err) != tt.code {
				t.Fatal(file, err)
			}
			parts, err := filepath.Glob(filepath.Join(q.CacheDir, "*", "*.part-*"))
			if err != nil || len(parts) != 0 {
				t.Fatal("partial downloads left", parts, err)
			}
		})
	}
}

func command(t *testing.T, mode string, args ...string) (Command, *bytes.Buffer) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	log := &bytes.Buffer{}
	return Command{
		Loader: neoForge(t), Java: self, Jar: "installer.jar", Args: append([]string{helperArg + mode}, args...),
		Env: []string{"GORACE=atexit_sleep_ms=0", "GOCOVERDIR=" + t.TempDir()}, Log: log,
	}, log
}

func TestRun(t *testing.T) {
	t.Setenv("PACKDEX_PARENT_ONLY", "no")
	c, log := command(t, "ok", "--install-client", "some dir")
	if err := Run(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`args ["-jar" "installer.jar" "--install-client" "some dir"]`, "packdex-neoforge-", `secret=""`} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("no %q in %s", want, log)
		}
	}
	c.Log = nil
	if err := Run(t.Context(), c); err != nil {
		t.Fatal(err)
	}
}

func TestRunFailures(t *testing.T) {
	for _, tt := range []struct {
		mode  string
		hints []string
	}{
		{"fail", []string{"Last lines of the installer:\nline 26\n", "line 39\n[31mbroken[0m"}},
		{"silent", []string{"The installer printed nothing"}},
	} {
		c, _ := command(t, tt.mode)
		err := Run(t.Context(), c)
		var e *model.Error
		if !errors.As(err, &e) || e.Code != model.CodeServerFailed || e.Message != "the NeoForge installer failed" {
			t.Fatal(tt.mode, err)
		}
		for _, hint := range tt.hints {
			if !strings.Contains(e.Hint, hint) {
				t.Errorf("%s: hint %q lacks %q", tt.mode, e.Hint, hint)
			}
		}
		if strings.Contains(e.Hint, "line 25\n") {
			t.Error("too many lines", e.Hint)
		}
	}
}

// cancelOn cancels once the installer has said that its child runs.
type cancelOn struct{ cancel context.CancelFunc }

func (c cancelOn) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("started")) {
		c.cancel()
	}
	return len(p), nil
}

func TestRunCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c, _ := command(t, "child")
	c.Log = cancelOn{cancel}
	started := time.Now()
	err := Run(ctx, c)
	// A surviving child would hold the output open for the whole WaitDelay.
	if !errors.Is(err, context.Canceled) || time.Since(started) > 4*time.Second {
		t.Fatal(time.Since(started), err)
	}
}

func TestTailBuffer(t *testing.T) {
	b := tailBuffer{limit: 4, data: nil}
	for _, part := range []string{"abc", "defgh", "i"} {
		if n, err := b.Write([]byte(part)); n != len(part) || err != nil {
			t.Fatal(n, err)
		}
	}
	if !slices.Equal(b.data, []byte("fghi")) {
		t.Fatalf("%q", b.data)
	}
}
