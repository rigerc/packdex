package server

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

const (
	loaderMarker         = ".packdex-installed"
	loaderUserArgs       = "user_jvm_args.txt"
	loaderInstallerLimit = 256 << 20
	loaderTailLines      = 15
)

// InstallLoader makes sure this loader version is installed in q.Dir.
func InstallLoader(ctx context.Context, q LoaderQuery) (Loader, error) {
	none := Loader{ArgsFile: "", Installed: false}
	if err := model.CheckMinecraft(q.Minecraft); err != nil {
		return none, err
	}
	l, ok := loader.ByName(q.Loader)
	if !ok {
		return none, &model.Error{
			Code: model.CodeManifestInvalid, Message: fmt.Sprintf("unsupported loader %q", q.Loader),
			Hint: "Use " + loader.Names(), Entries: nil, Err: nil,
		}
	}
	badVersion := func() error {
		return &model.Error{
			Code:    model.CodeManifestInvalid,
			Message: fmt.Sprintf("invalid %s version %q", l.Display(), q.Version),
			Hint:    "Use a version as " + l.Display() + " publishes it, such as " + l.VersionExample(),
			Entries: nil,
			Err:     nil,
		}
	}
	if !l.ValidVersion(q.Version) {
		return none, badVersion()
	}
	if err := loader.CheckLine(q.Loader, q.Minecraft, q.Version); err != nil {
		return none, err
	}
	serverInstall, ok := l.(loader.ServerInstaller)
	if !ok {
		return none, &model.Error{
			Code: model.CodeUsage, Message: l.Display() + " has no server installer",
			Hint: "Run the server yourself", Entries: nil, Err: nil,
		}
	}
	spec, ok := serverInstall.ServerInstall(q.Minecraft, q.Version, runtime.GOOS)
	if !ok {
		return none, badVersion()
	}
	dir, err := filepath.Abs(q.Dir)
	if err != nil || q.Dir == "" {
		return none, loaderIOError(err, "no server folder")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return none, loaderIOError(err, "cannot create the server folder")
	}
	versionDir := spec.VersionDir
	argsFile := path.Join(versionDir, spec.ArgsFile)
	if err := loaderCheckLinks(dir); err != nil {
		return none, err
	}
	args, err := model.SafeJoin(dir, argsFile)
	if err != nil {
		return none, err
	}
	marker, err := model.SafeJoin(dir, path.Join(versionDir, loaderMarker))
	if err != nil {
		return none, err
	}
	if loaderIsFile(args) && loaderIsFile(marker) {
		return Loader{ArgsFile: argsFile, Installed: false}, nil
	}

	installerURL := strings.Join([]string{spec.Repo, spec.Group, spec.Artifact, spec.Version, spec.InstallerName}, "/")
	installer, cleanup, err := loaderFetch(ctx, q, l, installerURL, spec.InstallerName)
	if err != nil {
		return none, err
	}
	defer cleanup()

	// From here on the old installation, if any, does not count.
	for _, stale := range []string{marker, args} {
		if err := os.Remove(stale); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return none, loaderIOError(err, "cannot replace the old "+l.Display()+" installation")
		}
	}
	if err := loaderRun(ctx, q, l, installer, dir); err != nil {
		return none, err
	}
	if args, err = model.SafeJoin(dir, argsFile); err != nil {
		return none, err
	}
	if !loaderIsFile(args) {
		return none, &model.Error{
			Code:    model.CodeServerFailed,
			Message: "the " + l.Display() + " installer finished but did not create " + argsFile,
			Hint:    "Delete the server folder's libraries folder and try again",
			Entries: nil,
			Err:     nil,
		}
	}
	if marker, err = model.SafeJoin(dir, path.Join(versionDir, loaderMarker)); err != nil {
		return none, err
	}
	if err := os.WriteFile(marker, []byte(spec.Version+"\n"), 0o600); err != nil {
		return none, loaderIOError(err, "cannot record the "+l.Display()+" installation")
	}
	return Loader{ArgsFile: argsFile, Installed: true}, nil
}

func loaderIOError(err error, message string) error {
	return &model.Error{Code: model.CodeInternal, Message: message, Hint: "", Entries: nil, Err: err}
}

func loaderIsFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

// loaderCheckLinks refuses links through which the installer, or the server
// later, would reach outside dir.
func loaderCheckLinks(dir string) error {
	for _, rel := range []string{"libraries", "run.sh", "run.bat", loaderUserArgs} {
		if _, err := model.SafeJoin(dir, rel); err != nil {
			return err
		}
	}
	libraries, err := filepath.EvalSymlinks(filepath.Join(dir, "libraries"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return loaderIOError(err, "cannot inspect the libraries folder")
	}
	return filepath.WalkDir(libraries, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return loaderIOError(err, "cannot inspect the libraries folder")
		}
		// Windows reports junctions as irregular files.
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
			return nil
		}
		rel, err := filepath.Rel(libraries, p)
		if err != nil {
			return loaderIOError(err, "cannot inspect the libraries folder")
		}
		_, err = model.SafeJoin(dir, path.Join("libraries", filepath.ToSlash(rel)))
		return err
	})
}

// loaderFetch returns a copy of the installer that matches the published
// SHA-512, from the cache or the network.
func loaderFetch(ctx context.Context, q LoaderQuery, l loader.Loader, url, name string) (string, func(), error) {
	keep := func() {}
	body, err := q.Source.Get(ctx, url+".sha512", 1024)
	if err != nil {
		return "", keep, networkError(err, "cannot read the checksum of "+name)
	}
	want := strings.ToLower(strings.TrimSpace(string(body)))
	if decoded, err := hex.DecodeString(want); err != nil || len(decoded) != sha512.Size {
		return "", keep, platformError(nil, "the published checksum of "+name+" is not a SHA-512")
	}

	cache := q.CacheDir
	cleanup := keep
	if cache == "" {
		if cache, err = os.MkdirTemp("", "packdex-installer-*"); err != nil {
			return "", keep, loaderIOError(err, "cannot create a temporary folder")
		}
		cleanup = func() { _ = os.RemoveAll(cache) }
	}
	fail := func(err error) (string, func(), error) {
		cleanup()
		return "", keep, err
	}
	folder, err := filepath.Abs(filepath.Join(cache, l.Name()+"-installers"))
	if err != nil {
		return fail(loaderIOError(err, "cannot resolve the cache folder"))
	}
	if err := os.MkdirAll(folder, 0o750); err != nil {
		return fail(loaderIOError(err, "cannot create the cache folder"))
	}
	target := filepath.Join(folder, name)
	if loaderMatches(target, want) {
		return target, cleanup, nil
	}

	in, err := q.Source.Open(ctx, url)
	if err != nil {
		return fail(networkError(err, "cannot download "+name))
	}
	defer func() { _ = in.Close() }()
	out, err := os.CreateTemp(folder, name+".part-*")
	if err != nil {
		return fail(loaderIOError(err, "cannot write to the cache folder"))
	}
	defer func() { _ = os.Remove(out.Name()) }() // fails once renamed
	hash := sha512.New()
	reader := &loaderReader{r: io.LimitReader(in, loaderInstallerLimit+1), err: nil}
	size, err := io.Copy(io.MultiWriter(out, hash), reader)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	switch {
	case reader.err != nil:
		return fail(networkError(reader.err, "cannot download "+name))
	case err != nil:
		return fail(loaderIOError(err, "cannot write to the cache folder"))
	case size > loaderInstallerLimit || hex.EncodeToString(hash.Sum(nil)) != want:
		return fail(&model.Error{
			Code: model.CodeIntegrity, Message: name + " does not match its published SHA-512",
			Hint: "Try again later", Entries: nil, Err: nil,
		})
	}
	if err := os.Rename(out.Name(), target); err != nil {
		return fail(loaderIOError(err, "cannot keep the installer in the cache"))
	}
	return target, cleanup, nil
}

// loaderReader remembers a read error, to tell it from a write error.
type loaderReader struct {
	r   io.Reader
	err error
}

func (l *loaderReader) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		l.err = err
	}
	return n, err
}

func loaderMatches(file, want string) bool {
	f, err := os.Open(file) //nolint:gosec // a name in the cache built from a validated version
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	hash := sha512.New()
	if _, err := io.Copy(hash, io.LimitReader(f, loaderInstallerLimit+1)); err != nil {
		return false
	}
	return hex.EncodeToString(hash.Sum(nil)) == want
}

// loaderOutput copies the installer's output to the log and keeps its end. A log
// that cannot be written must not fail the installation.
type loaderOutput struct {
	log  io.Writer
	tail tailBuffer
}

func (o *loaderOutput) Write(p []byte) (int, error) {
	if o.log != nil {
		_, _ = o.log.Write(p)
	}
	return o.tail.Write(p)
}

// lastLines returns the end of the output without control characters.
func (o *loaderOutput) lastLines() string {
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
	return strings.Join(lines[max(0, len(lines)-loaderTailLines):], "\n")
}

// loaderRun runs the installer in a temporary folder, where it leaves its log,
// and keeps the user's user_jvm_args.txt.
func loaderRun(ctx context.Context, q LoaderQuery, l loader.Loader, installer, dir string) (result error) {
	work, err := os.MkdirTemp("", "packdex-"+l.Name()+"-*")
	if err != nil {
		return loaderIOError(err, "cannot create a temporary folder")
	}
	defer func() { _ = os.RemoveAll(work) }()

	userArgs := filepath.Join(dir, loaderUserArgs)
	before, err := os.ReadFile(userArgs) //nolint:gosec // checked by loaderCheckLinks
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return loaderIOError(err, "cannot read "+loaderUserArgs)
	default:
		defer func() {
			after, err := os.ReadFile(userArgs) //nolint:gosec // as above
			if err == nil && string(after) == string(before) {
				return
			}
			if err := os.WriteFile(userArgs, before, 0o600); err != nil && result == nil { //nolint:gosec // as above
				result = loaderIOError(err, "cannot restore "+loaderUserArgs)
			}
		}()
	}

	cmd := exec.CommandContext(ctx, q.Java.Path, "-jar", installer, "--install-server", dir) //nolint:gosec // running Java is the purpose
	cmd.Dir = work
	cmd.Env = append([]string{}, q.Env...) // never nil: that would pass on packdex's own environment
	output := &loaderOutput{log: q.Log, tail: tailBuffer{limit: 16 << 10, data: nil}}
	cmd.Stdout, cmd.Stderr = output, output
	cmd.WaitDelay = 5 * time.Second
	loaderKillWhole(cmd)
	err = cmd.Run()
	if ctx.Err() != nil {
		return fmt.Errorf("installing %s: %w", l.Display(), ctx.Err())
	}
	if err == nil || errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState.Success() {
		return nil
	}
	hint := "The installer printed nothing"
	if tail := output.lastLines(); tail != "" {
		hint = "Last lines of the installer:\n" + tail
	}
	return &model.Error{Code: model.CodeServerFailed, Message: "the " + l.Display() + " installer failed", Hint: hint, Entries: nil, Err: err}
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
