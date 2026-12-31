package game

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"

	"github.com/gofrs/flock"

	"github.com/rigerc/packdex/internal/installer"
	"github.com/rigerc/packdex/internal/java"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

const (
	prepareDirMode     = 0o750
	prepareLockName    = "lock"
	prepareLockRetry   = 100 * time.Millisecond
	prepareConcurrency = 8
)

// PrepareQuery says what Prepare gets and where it puts it.
type PrepareQuery struct {
	Dir       string // the shared folder, absolute; created if missing
	CacheDir  string // for installer.Fetch
	Minecraft string
	Loader    string // as in the manifest, such as "neoforge"
	// LoaderVersion is as in the manifest: 47.1.106, not 1.20.1-47.1.106.
	LoaderVersion string
	Source        installer.Source // Get and Open over HTTPS, bodies not trusted
	// Java finds the Java with exactly this major version.
	Java   func(ctx context.Context, major int) (java.Java, error)
	Env    []string  // for the installer, without credentials
	Log    io.Writer // the installer's output; may be nil
	System System
	// Concurrency is the number of parallel downloads; 8 if it is not above 0.
	Concurrency int
	// Progress hears the stage and, for downloads, numbers. Calls come one at a
	// time. May be nil.
	Progress func(PrepareProgress)
	// Offline forbids the network: anything missing is an error.
	Offline bool
}

// Prepare gets Minecraft and the loader's client into q.Dir, which all packs
// share, and returns the version, ready to start, with its Java.
//
// A prepared version is noted in a mark. While every file of it is there with
// its size, Prepare makes no request and starts no program other than what
// q.Java does.
func Prepare(ctx context.Context, q PrepareQuery) (Version, java.Java, error) {
	version, found, err := prepare(ctx, &q)
	if err != nil && ctx.Err() != nil {
		err = &model.Error{
			Code: model.CodeCancelled, Message: "preparing the game was cancelled",
			Hint: "Prepare it again; what is there is kept", Entries: nil, Err: ctx.Err(),
		}
	}
	return version, found, err
}

// preparation is one call of Prepare that has a valid query.
type preparation struct {
	q        *PrepareQuery
	loader   loader.Loader
	client   loader.ClientInstaller
	spec     loader.ClientSpec
	progress *prepareReporter
}

func prepare(ctx context.Context, q *PrepareQuery) (Version, java.Java, error) {
	var none Version
	var noJava java.Java
	p, err := newPreparation(q)
	if err != nil {
		return none, noJava, err
	}
	if version, ok := p.readMark(); ok {
		return p.withJava(ctx, version)
	}
	if q.Offline {
		return none, noJava, &model.Error{
			Code: model.CodeNetwork,
			Message: fmt.Sprintf("Minecraft %s with %s %s is not prepared, and packdex is offline",
				q.Minecraft, p.loader.Display(), q.LoaderVersion),
			Hint: "Prepare the game once with a connection", Entries: nil, Err: nil,
		}
	}
	if err := os.MkdirAll(q.Dir, prepareDirMode); err != nil {
		return none, noJava, prepareIOError(err, "cannot create the game folder")
	}
	unlock, err := prepareLock(ctx, q.Dir, func() { p.progress.stage(PrepareWait) })
	if err != nil {
		return none, noJava, err
	}
	defer unlock()
	// Another Prepare may have done the work while this one waited.
	if version, ok := p.readMark(); ok {
		return p.withJava(ctx, version)
	}
	return p.run(ctx)
}

func newPreparation(q *PrepareQuery) (*preparation, error) {
	usage := func(message string) error {
		return &model.Error{Code: model.CodeInternal, Message: message, Hint: "", Entries: nil, Err: nil}
	}
	switch {
	case !filepath.IsAbs(q.Dir):
		return nil, usage("the game folder is not an absolute path")
	case q.Source == nil || q.Java == nil:
		return nil, usage("preparing the game needs a source and a way to find Java")
	case q.System.OS == "" || q.System.Arch == "":
		return nil, &model.Error{
			Code: model.CodePlatform, Message: "packdex's own launcher cannot start the game on this system",
			Hint: "Link the pack to a launcher with `packdex launcher link`", Entries: nil, Err: nil,
		}
	}
	if err := model.CheckMinecraft(q.Minecraft); err != nil {
		return nil, err
	}
	client, err := loader.ClientSide(q.Loader)
	if err != nil {
		return nil, err
	}
	l, err := loader.Get(q.Loader)
	if err != nil {
		return nil, err
	}
	if err := loader.CheckLine(q.Loader, q.Minecraft, q.LoaderVersion); err != nil {
		return nil, err
	}
	spec, ok := client.ClientInstall(q.Minecraft, q.LoaderVersion)
	if !ok {
		return nil, &model.Error{
			Code: model.CodeManifestInvalid, Message: fmt.Sprintf("%q is not a %s version", q.LoaderVersion, l.Display()),
			Hint: "Use a version as " + l.Display() + " publishes it, such as " + l.VersionExample(), Entries: nil, Err: nil,
		}
	}
	return &preparation{
		q: q, loader: l, client: client, spec: spec, progress: newPrepareReporter(q.Progress),
	}, nil
}

func (p *preparation) withJava(ctx context.Context, version Version) (Version, java.Java, error) {
	found, err := p.q.Java(ctx, version.JavaMajor)
	if err != nil {
		var none Version
		return none, found, err
	}
	return version, found, nil
}

// run prepares the version; the caller holds the lock.
func (p *preparation) run(ctx context.Context) (Version, java.Java, error) {
	var none Version
	var noJava java.Java
	// The old mark no longer counts once files change.
	mark, err := p.join(p.markPath())
	if err != nil {
		return none, noJava, err
	}
	if err := os.Remove(mark); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return none, noJava, prepareIOError(err, "cannot remove the old mark of the game")
	}

	p.progress.stage(PrepareData)
	mojang, err := p.mojangData(ctx)
	if err != nil {
		return none, noJava, err
	}
	// A missing Java should not show up only after a large download.
	p.progress.stage(PrepareJava)
	found, err := p.q.Java(ctx, mojang.JavaMajor)
	if err != nil {
		return none, noJava, err
	}

	minecraft, err := p.minecraftFiles(ctx, mojang)
	if err != nil {
		return none, noJava, err
	}
	p.progress.stage(PrepareLoader)
	profile, loaderFiles, err := p.loaderFiles(ctx, found)
	if err != nil {
		return none, noJava, err
	}
	clientJar, err := p.profileJar(ctx, mojang.Client)
	if err != nil {
		return none, noJava, err
	}

	version := p.merge(mojang, profile, clientJar.path)
	files := slices.Concat(minecraft, loaderFiles, []preparedFile{clientJar})
	if err := p.writeMark(version, files); err != nil {
		return none, noJava, err
	}
	ready, ok := p.readMark()
	if !ok {
		return none, noJava, &model.Error{
			Code: model.CodeIntegrity, Message: "the game's files changed while they were prepared",
			Hint: "Prepare it again", Entries: nil, Err: nil,
		}
	}
	return ready, found, nil
}

// join is model.SafeJoin in the game folder: every name comes from data that is
// not trusted.
func (p *preparation) join(rel string) (string, error) { return model.SafeJoin(p.q.Dir, rel) }

func (p *preparation) versionPath(id, extension string) string {
	return path.Join("versions", id, id+extension)
}

// prepareLock waits for the exclusive hold on the game folder. The system drops
// the lock when a process dies, so a file left behind never blocks. waiting is
// called when another process or task has it.
func prepareLock(ctx context.Context, dir string, waiting func()) (func(), error) {
	file := flock.New(filepath.Join(dir, prepareLockName))
	locked, err := file.TryLock()
	if err == nil && !locked {
		waiting()
		locked, err = file.TryLockContext(ctx, prepareLockRetry)
	}
	if err != nil || !locked {
		return nil, prepareIOError(err, "cannot lock the game folder")
	}
	return func() { _ = file.Close() }, nil
}

func prepareIOError(err error, message string) error {
	return &model.Error{
		Code: model.CodeInternal, Message: message, Hint: "Check the disk space and the permissions of the game folder",
		Entries: nil, Err: err,
	}
}

func prepareDataError(err error, message string) error {
	return &model.Error{Code: model.CodePlatform, Message: message, Hint: "Try again later", Entries: nil, Err: err}
}
