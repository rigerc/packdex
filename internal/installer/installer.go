// Package installer gets the installer of a mod loader, checked against its
// published SHA-512, and runs it with a given Java. It never prints; the
// installer's output goes to the writer it is given.
package installer

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

const (
	sizeLimit = 256 << 20
	tailLines = 15
)

// Source fetches files over HTTPS. Bodies are not trusted.
type Source interface {
	// Get reads a small file of at most limit bytes.
	Get(ctx context.Context, url string, limit int64) ([]byte, error)
	// Open streams a large one.
	Open(ctx context.Context, url string) (io.ReadCloser, error)
}

// Download describes one installer jar.
type Download struct {
	Source   Source
	CacheDir string // keeps verified installers; "" for a temporary folder
	Loader   loader.Loader
	URL      string // of the jar; its checksum is at URL + ".sha512"
	Name     string // the jar's file name, built from a validated version
}

// Fetch returns a copy of the installer that matches the published SHA-512, from
// the cache or the network. The caller runs cleanup once it is done with the
// file; it is safe to call after an error too.
func Fetch(ctx context.Context, q Download) (file string, cleanup func(), err error) {
	keep := func() {}
	body, err := q.Source.Get(ctx, q.URL+".sha512", 1024)
	if err != nil {
		return "", keep, networkError(err, "cannot read the checksum of "+q.Name)
	}
	want := strings.ToLower(strings.TrimSpace(string(body)))
	if decoded, err := hex.DecodeString(want); err != nil || len(decoded) != sha512.Size {
		return "", keep, platformError("the published checksum of " + q.Name + " is not a SHA-512")
	}

	cache := q.CacheDir
	cleanup = keep
	if cache == "" {
		if cache, err = os.MkdirTemp("", "packdex-installer-*"); err != nil {
			return "", keep, ioError(err, "cannot create a temporary folder")
		}
		cleanup = func() { _ = os.RemoveAll(cache) }
	}
	fail := func(err error) (string, func(), error) {
		cleanup()
		return "", keep, err
	}
	folder, err := filepath.Abs(filepath.Join(cache, q.Loader.Name()+"-installers"))
	if err != nil {
		return fail(ioError(err, "cannot resolve the cache folder"))
	}
	if err := os.MkdirAll(folder, 0o750); err != nil {
		return fail(ioError(err, "cannot create the cache folder"))
	}
	target := filepath.Join(folder, q.Name)
	if matches(target, want) {
		return target, cleanup, nil
	}

	in, err := q.Source.Open(ctx, q.URL)
	if err != nil {
		return fail(networkError(err, "cannot download "+q.Name))
	}
	defer func() { _ = in.Close() }()
	out, err := os.CreateTemp(folder, q.Name+".part-*")
	if err != nil {
		return fail(ioError(err, "cannot write to the cache folder"))
	}
	defer func() { _ = os.Remove(out.Name()) }() // fails once renamed
	hash := sha512.New()
	reader := &errorReader{r: io.LimitReader(in, sizeLimit+1), err: nil}
	size, err := io.Copy(io.MultiWriter(out, hash), reader)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	switch {
	case reader.err != nil:
		return fail(networkError(reader.err, "cannot download "+q.Name))
	case err != nil:
		return fail(ioError(err, "cannot write to the cache folder"))
	case size > sizeLimit || hex.EncodeToString(hash.Sum(nil)) != want:
		return fail(&model.Error{
			Code: model.CodeIntegrity, Message: q.Name + " does not match its published SHA-512",
			Hint: "Try again later", Entries: nil, Err: nil,
		})
	}
	if err := os.Rename(out.Name(), target); err != nil {
		return fail(ioError(err, "cannot keep the installer in the cache"))
	}
	return target, cleanup, nil
}

// errorReader remembers a read error, to tell it from a write error.
type errorReader struct {
	r   io.Reader
	err error
}

func (e *errorReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		e.err = err
	}
	return n, err
}

func matches(file, want string) bool {
	f, err := os.Open(file) //nolint:gosec // a name in the cache built from a validated version
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	hash := sha512.New()
	if _, err := io.Copy(hash, io.LimitReader(f, sizeLimit+1)); err != nil {
		return false
	}
	return hex.EncodeToString(hash.Sum(nil)) == want
}

// Command is one run of an installer.
type Command struct {
	Loader loader.Loader
	Java   string    // the java program
	Jar    string    // the installer, as an absolute path
	Args   []string  // after -jar and the installer
	Env    []string  // the whole environment; nil is an empty one
	Log    io.Writer // the installer's output; may be nil
}

// Run runs the installer in a temporary folder, where it leaves its log. A
// cancelled ctx ends the installer and everything it started. The error of a
// failed installer has the last lines of its output as the hint.
func Run(ctx context.Context, c Command) error {
	work, err := os.MkdirTemp("", "packdex-"+c.Loader.Name()+"-*")
	if err != nil {
		return ioError(err, "cannot create a temporary folder")
	}
	defer func() { _ = os.RemoveAll(work) }()

	cmd := exec.CommandContext(ctx, c.Java, append([]string{"-jar", c.Jar}, c.Args...)...) //nolint:gosec // running Java is the purpose
	cmd.Dir = work
	cmd.Env = append([]string{}, c.Env...) // never nil: that would pass on packdex's own environment
	out := &output{log: c.Log, tail: tailBuffer{limit: 16 << 10, data: nil}}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = 5 * time.Second
	killWhole(cmd)
	err = cmd.Run()
	if ctx.Err() != nil {
		return fmt.Errorf("installing %s: %w", c.Loader.Display(), ctx.Err())
	}
	if err == nil || errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState.Success() {
		return nil
	}
	hint := "The installer printed nothing"
	if tail := out.lastLines(); tail != "" {
		hint = "Last lines of the installer:\n" + tail
	}
	return &model.Error{
		Code: model.CodeServerFailed, Message: "the " + c.Loader.Display() + " installer failed", Hint: hint, Entries: nil, Err: err,
	}
}

// output copies the installer's output to the log and keeps its end. A log that
// cannot be written must not fail the installation.
type output struct {
	log  io.Writer
	tail tailBuffer
}

func (o *output) Write(p []byte) (int, error) {
	if o.log != nil {
		_, _ = o.log.Write(p)
	}
	return o.tail.Write(p)
}

// lastLines returns the end of the output without control characters.
func (o *output) lastLines() string {
	var lines []string
	for line := range strings.SplitSeq(string(o.tail.data), "\n") {
		line = strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, line))
		if line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines[max(0, len(lines)-tailLines):], "\n")
}

// tailBuffer keeps the last limit bytes written to it.
type tailBuffer struct {
	limit int
	data  []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.data = append(t.data, p...)
	if over := len(t.data) - t.limit; over > 0 {
		t.data = t.data[:copy(t.data, t.data[over:])]
	}
	return len(p), nil
}

func ioError(err error, message string) error {
	return &model.Error{Code: model.CodeInternal, Message: message, Hint: "", Entries: nil, Err: err}
}

// networkError keeps the code of an error from a Source.
func networkError(err error, message string) error {
	var e *model.Error
	if errors.As(err, &e) || errors.Is(err, context.Canceled) {
		return err
	}
	return &model.Error{Code: model.CodeNetwork, Message: message, Hint: "", Entries: nil, Err: err}
}

func platformError(message string) error {
	return &model.Error{Code: model.CodePlatform, Message: message, Hint: "Try again later", Entries: nil, Err: nil}
}
