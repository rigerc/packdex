package java

import (
	"archive/tar"
	"archive/zip"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gofrs/flock"
	"github.com/mclucy/lucy/javaruntime"

	"github.com/rigerc/packdex/internal/model"
)

const (
	adoptiumLatestURL = "https://api.adoptium.net/v3/assets/latest/%d/hotspot?architecture=%s&image_type=jre&os=%s&vendor=eclipse"
	adoptiumMetaLimit = 1 << 20
	// javaArchiveLimit bounds the archive that Adoptium publishes for one JRE.
	javaArchiveLimit = 512 << 20
	// javaExtractLimit bounds what an archive may unpack to, and one file of it.
	javaExtractLimit = 1500 << 20
	javaFileLimit    = 400 << 20
	javaMaxFiles     = 50_000
	javaMarkerName   = ".packdex-java.json"
	javaMarkerFormat = 1
	javaLockRetry    = 100 * time.Millisecond
	javaReportEvery  = 100 * time.Millisecond
)

// EnsureStage says what Ensure is doing.
type EnsureStage string

// The stages of Ensure.
const (
	EnsureLookup   EnsureStage = "lookup"   // asking Adoptium which package to get
	EnsureDownload EnsureStage = "download" // getting the archive
	EnsureExtract  EnsureStage = "extract"  // unpacking the archive
)

// EnsureProgress says what Ensure does. A call with Message set says that a
// step began; one without updates the download of the archive. Done and Total
// count the archive as one file.
type EnsureProgress struct {
	Stage       EnsureStage
	Message     string
	Done, Total int
	Bytes       int64
	TotalBytes  int64
}

// Fetcher reads Adoptium's data and its archive over HTTPS. Bodies are not
// trusted.
type Fetcher interface {
	// Get reads a small file of at most limit bytes.
	Get(ctx context.Context, url string, limit int64) ([]byte, error)
	// Open starts downloading a file.
	Open(ctx context.Context, url string) (io.ReadCloser, error)
}

// EnsureQuery says which Java to get and where to put it.
type EnsureQuery struct {
	Major int
	// Dir is the managed Java root, absolute, such as <shared game folder>/java.
	Dir string
	// OS and Arch are Go's GOOS and GOARCH, such as "linux" and "amd64". Empty
	// means those of this program.
	OS, Arch string
	Fetcher  Fetcher
	// Progress hears the message and the numbers of the download. May be nil.
	Progress func(EnsureProgress)
}

// Ensure returns a Java of exactly q.Major, unpacked under q.Dir from Eclipse
// Adoptium's Temurin JRE when none with its ready marker is there yet. A ready
// JRE is returned without any request. Downloads are checked against the
// published size and SHA-256 before they are unpacked.
func Ensure(ctx context.Context, q EnsureQuery) (Java, error) {
	return ensure(ctx, q, ensureLookup{probe: probeConfiguredJava})
}

// ensureLookup is how ensure learns the version of an unpacked Java; tests
// replace it.
type ensureLookup struct {
	probe func(context.Context, string) (javaruntime.Runtime, error)
}

func ensure(ctx context.Context, q EnsureQuery, look ensureLookup) (Java, error) {
	none := Java{}
	if q.Major <= 0 {
		return none, &model.Error{Code: model.CodeInternal, Message: "no Java version was asked for", Hint: "", Entries: nil, Err: nil}
	}
	if q.Dir == "" || !filepath.IsAbs(q.Dir) {
		return none, &model.Error{
			Code: model.CodeInternal, Message: "the Java folder is not an absolute path", Hint: "", Entries: nil, Err: nil,
		}
	}
	if q.Fetcher == nil {
		return none, &model.Error{
			Code: model.CodeInternal, Message: "getting Java needs a way to reach Adoptium", Hint: "", Entries: nil, Err: nil,
		}
	}
	if q.OS == "" {
		q.OS = runtime.GOOS
	}
	if q.Arch == "" {
		q.Arch = runtime.GOARCH
	}
	osName, archName, err := platformFor(q.OS, q.Arch)
	if err != nil {
		return none, err
	}
	final := filepath.Join(q.Dir, fmt.Sprintf("temurin-%d", q.Major))
	if found, ok := readJavaMarker(final, q.Major); ok {
		return found, nil
	}
	if err := os.MkdirAll(q.Dir, 0o750); err != nil {
		return none, ensureIOError(err, "cannot create the Java folder")
	}
	unlock, err := javaLock(ctx, q.Dir, q.Major)
	if err != nil {
		return none, err
	}
	defer unlock()
	// Another process may have installed it while this one waited.
	if found, ok := readJavaMarker(final, q.Major); ok {
		return found, nil
	}
	// Temporary downloads and folders of a process that died are not reused.
	if leftovers, err := filepath.Glob(filepath.Join(q.Dir, fmt.Sprintf(".temurin-%d-*", q.Major))); err == nil {
		for _, old := range leftovers {
			_ = os.RemoveAll(old)
		}
	}
	progress := newEnsureReporter(q.Progress)
	progress.start(EnsureLookup, "", 0)
	asset, err := fetchAsset(ctx, q, osName, archName)
	if err != nil {
		return none, err
	}
	archive, err := downloadArchive(ctx, q, asset, progress)
	if err != nil {
		return none, err
	}
	defer func() { _ = os.Remove(archive) }()
	extractDir, err := os.MkdirTemp(q.Dir, fmt.Sprintf(".temurin-%d-*", q.Major))
	if err != nil {
		return none, ensureIOError(err, "cannot create a folder for Java")
	}
	defer func() { _ = os.RemoveAll(extractDir) }()
	progress.start(EnsureExtract, "", 0)
	if err := extractArchive(archive, asset.kind, extractDir, q.Major, defaultExtractLimits()); err != nil {
		return none, err
	}
	home := extractedHome(extractDir)
	found, err := look.probe(ctx, home)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return none, ctxErr
		}
		return none, &model.Error{
			Code:    model.CodeIntegrity,
			Message: fmt.Sprintf("the Java %d from Adoptium cannot run on this computer", q.Major),
			Hint:    fmt.Sprintf("Install Java %d, or add the path of its java program to java_paths in config.toml", q.Major),
			Entries: nil, Err: err,
		}
	}
	if found.Major != q.Major {
		return none, &model.Error{
			Code:    model.CodeIntegrity,
			Message: fmt.Sprintf("Adoptium gave Java %s instead of Java %d", found.Version, q.Major),
			Hint:    "Try again later", Entries: nil, Err: nil,
		}
	}
	executable, err := filepath.Rel(home, found.Executable)
	if err != nil || !filepath.IsLocal(executable) {
		return none, &model.Error{
			Code: model.CodeIntegrity, Message: fmt.Sprintf("the Java %d from Adoptium is not in its folder", q.Major),
			Hint: "Try again later", Entries: nil, Err: err,
		}
	}
	executable = filepath.ToSlash(executable)
	if err := os.RemoveAll(final); err != nil {
		return none, ensureIOError(err, "cannot replace the Java "+fmt.Sprint(q.Major)+" folder")
	}
	if err := os.Rename(home, final); err != nil {
		return none, ensureIOError(err, "cannot move the Java "+fmt.Sprint(q.Major)+" folder into place")
	}
	data, err := json.Marshal(javaMarker{
		Format: javaMarkerFormat, Major: q.Major, Version: found.Version, Executable: executable,
		Archive: asset.name, SHA256: asset.checksum, Release: asset.release, Source: "Adoptium Temurin",
	})
	if err != nil {
		_ = os.RemoveAll(final)
		return none, &model.Error{Code: model.CodeInternal, Message: "cannot write the Java marker", Hint: "", Entries: nil, Err: err}
	}
	if err := writeJavaMarker(final, data); err != nil {
		_ = os.RemoveAll(final)
		return none, err
	}
	return Java{Path: filepath.Join(final, filepath.FromSlash(executable)), Major: q.Major, Version: found.Version}, nil
}

// platformFor maps Go's GOOS and GOARCH to Adoptium's names.
func platformFor(goos, goarch string) (string, string, error) {
	osName := ""
	switch goos {
	case "linux":
		osName = "linux"
	case "darwin":
		osName = "mac"
	case "windows":
		osName = "windows"
	default:
		return "", "", platformError(nil, "Adoptium offers no Java for "+goos)
	}
	archName := ""
	switch goarch {
	case "amd64":
		archName = "x64"
	case "arm64":
		archName = "aarch64"
	case "386":
		archName = "x86"
	case "arm":
		archName = "arm"
	case "ppc64le":
		archName = "ppc64le"
	case "s390x":
		archName = "s390x"
	case "riscv64":
		archName = "riscv64"
	default:
		return "", "", platformError(nil, "Adoptium offers no Java for "+goos+"/"+goarch)
	}
	return osName, archName, nil
}

// expectedArchive says which archive Adoptium publishes for an OS.
func expectedArchive(osName string) string {
	if osName == "windows" {
		return ".zip"
	}
	return ".tar.gz"
}

type archiveKind int

const (
	archiveTarGz archiveKind = iota
	archiveZip
)

func archiveKindOf(name, osName string) (archiveKind, error) {
	want := expectedArchive(osName)
	switch {
	case strings.HasSuffix(name, want) && want == ".zip":
		return archiveZip, nil
	case strings.HasSuffix(name, want) && want == ".tar.gz":
		return archiveTarGz, nil
	default:
		return archiveTarGz, platformError(nil, "Adoptium's Java package "+name+" is not a "+want+" archive")
	}
}

type adoptiumAsset struct {
	Binary struct {
		OS        string `json:"os"`
		Arch      string `json:"architecture"`
		ImageType string `json:"image_type"`
		Package   struct {
			Checksum string `json:"checksum"`
			Link     string `json:"link"`
			Name     string `json:"name"`
			Size     int64  `json:"size"`
		} `json:"package"`
	} `json:"binary"`
	Release string `json:"release_name"`
	Version struct {
		Major int `json:"major"`
	} `json:"version"`
	Vendor string `json:"vendor"`
}

// adoptiumPackage is one validated package to download.
type adoptiumPackage struct {
	link, checksum, name, release string
	size                          int64
	kind                          archiveKind
}

func fetchAsset(ctx context.Context, q EnsureQuery, osName, archName string) (adoptiumPackage, error) {
	none := adoptiumPackage{}
	link := fmt.Sprintf(adoptiumLatestURL, q.Major, archName, osName)
	body, err := q.Fetcher.Get(ctx, link, adoptiumMetaLimit)
	if err != nil {
		return none, apiError(ctx, err, q.Major)
	}
	var list []adoptiumAsset
	if err := json.Unmarshal(body, &list); err != nil {
		return none, platformError(err, fmt.Sprintf("Adoptium's list of Java %d packages is not valid", q.Major))
	}
	if len(list) == 0 {
		return none, platformError(nil, fmt.Sprintf("Adoptium lists no Java %d package for %s/%s", q.Major, q.OS, q.Arch))
	}
	first := list[0]
	pkg := first.Binary.Package
	if first.Binary.OS != osName || first.Binary.Arch != archName || first.Binary.ImageType != "jre" {
		return none, platformError(nil, fmt.Sprintf("Adoptium's Java %d package is not the JRE for %s/%s", q.Major, q.OS, q.Arch))
	}
	if first.Version.Major != q.Major {
		return none, platformError(nil, fmt.Sprintf("Adoptium lists Java %d instead of Java %d", first.Version.Major, q.Major))
	}
	u, err := url.Parse(pkg.Link)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return none, platformError(err, fmt.Sprintf("Adoptium's Java %d package does not point to an HTTPS address", q.Major))
	}
	if len(pkg.Checksum) != sha256.Size*2 {
		return none, platformError(nil, fmt.Sprintf("Adoptium's Java %d package has no SHA-256", q.Major))
	}
	if _, err := hex.DecodeString(pkg.Checksum); err != nil {
		return none, platformError(err, fmt.Sprintf("Adoptium's Java %d package has an invalid SHA-256", q.Major))
	}
	if pkg.Size <= 0 || pkg.Size > javaArchiveLimit {
		return none, platformError(nil, fmt.Sprintf("Adoptium's Java %d package has an impossible size", q.Major))
	}
	if pkg.Name == "" {
		return none, platformError(nil, fmt.Sprintf("Adoptium's Java %d package has no file name", q.Major))
	}
	kind, err := archiveKindOf(pkg.Name, osName)
	if err != nil {
		return none, err
	}
	return adoptiumPackage{
		link: pkg.Link, checksum: strings.ToLower(pkg.Checksum), name: pkg.Name,
		release: first.Release, size: pkg.Size, kind: kind,
	}, nil
}

// apiError turns a failure to read Adoptium's list into an error for people.
func apiError(ctx context.Context, err error, major int) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	var e *model.Error
	if errors.As(err, &e) {
		switch e.Code {
		case model.CodeNetwork:
			return downloadNeedsConnection(major, err)
		case model.CodePlatform:
			return &model.Error{
				Code: model.CodePlatform, Message: fmt.Sprintf("Adoptium did not answer for Java %d", major),
				Hint: "Try again later", Entries: nil, Err: err,
			}
		default:
			return e
		}
	}
	return downloadNeedsConnection(major, err)
}

// downloadNeedsConnection is the error when Adoptium cannot be reached or a
// download breaks on the way.
func downloadNeedsConnection(major int, cause error) error {
	return &model.Error{
		Code:    model.CodeNetwork,
		Message: fmt.Sprintf("cannot download Java %d from Adoptium: downloading it needs a connection", major),
		Hint:    fmt.Sprintf("Check the connection and try again, or install Java %d and add the path of its java program to java_paths in config.toml", major),
		Entries: nil, Err: cause,
	}
}

func downloadPlatformError(major int, cause error) error {
	return &model.Error{
		Code: model.CodePlatform, Message: fmt.Sprintf("Adoptium did not give the Java %d archive", major),
		Hint: "Try again later", Entries: nil, Err: cause,
	}
}

func ensureIOError(err error, message string) error {
	return &model.Error{
		Code: model.CodeInternal, Message: message, Hint: "Check the disk space and the permissions of the Java folder",
		Entries: nil, Err: err,
	}
}

// javaLock waits for the exclusive hold on one Java version in the managed
// folder. The system drops the lock when a process dies.
func javaLock(ctx context.Context, dir string, major int) (func(), error) {
	file := flock.New(filepath.Join(dir, fmt.Sprintf(".temurin-%d.lock", major)))
	locked, err := file.TryLockContext(ctx, javaLockRetry)
	if err != nil || !locked {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, ensureIOError(err, "cannot lock the Java folder")
	}
	return func() { _ = file.Close() }, nil
}

// downloadArchive streams the archive to a temporary file inside q.Dir, hashes
// it while writing, and checks its size and SHA-256.
func downloadArchive(ctx context.Context, q EnsureQuery, pkg adoptiumPackage, progress *ensureReporter) (string, error) {
	in, err := q.Fetcher.Open(ctx, pkg.link)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		var e *model.Error
		if errors.As(err, &e) && e.Code == model.CodePlatform {
			return "", downloadPlatformError(q.Major, err)
		}
		return "", downloadNeedsConnection(q.Major, err)
	}
	defer func() { _ = in.Close() }()
	temp, err := os.CreateTemp(q.Dir, fmt.Sprintf(".temurin-%d-*.part", q.Major))
	if err != nil {
		return "", ensureIOError(err, "cannot write to the Java folder")
	}
	name := temp.Name()
	cleanup := func() { _ = os.Remove(name) }
	progress.start(EnsureDownload, fmt.Sprintf("getting Java %d from Adoptium (%d MB)", q.Major,
		max(1, (pkg.size+500_000)/1_000_000)), pkg.size)
	hash := sha256.New()
	body := &ensureBody{r: io.LimitReader(in, pkg.size+1), ctx: ctx, count: progress.read}
	written, copyErr := io.Copy(io.MultiWriter(temp, hash), body)
	closeErr := temp.Close()
	if body.err != nil {
		cleanup()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", downloadNeedsConnection(q.Major, body.err)
	}
	if copyErr != nil {
		cleanup()
		return "", ensureIOError(copyErr, "cannot write the Java archive")
	}
	if closeErr != nil {
		cleanup()
		return "", ensureIOError(closeErr, "cannot write the Java archive")
	}
	if written > pkg.size {
		cleanup()
		return "", &model.Error{
			Code: model.CodeIntegrity, Message: fmt.Sprintf("the Java %d archive from Adoptium is larger than its published size", q.Major),
			Hint: "Try again later", Entries: nil, Err: nil,
		}
	}
	if written != pkg.size {
		cleanup()
		return "", &model.Error{
			Code: model.CodeIntegrity, Message: fmt.Sprintf("the Java %d archive from Adoptium is shorter than its published size", q.Major),
			Hint: "Try again later", Entries: nil, Err: nil,
		}
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != pkg.checksum {
		cleanup()
		return "", &model.Error{
			Code: model.CodeIntegrity, Message: fmt.Sprintf("the Java %d archive from Adoptium does not match its published SHA-256", q.Major),
			Hint: "Try again later", Entries: nil, Err: nil,
		}
	}
	progress.done(pkg.size)
	return name, nil
}

// ensureBody counts the bytes read and remembers a read failure, to tell it
// from a write failure.
type ensureBody struct {
	r     io.Reader
	ctx   context.Context
	count func(int64)
	err   error
}

func (b *ensureBody) Read(data []byte) (int, error) {
	if err := b.ctx.Err(); err != nil {
		b.err = err
		return 0, err
	}
	n, err := b.r.Read(data)
	if n > 0 {
		b.count(int64(n))
	}
	if err != nil && !errors.Is(err, io.EOF) {
		b.err = err
	}
	return n, err
}

// extractedHome strips a single common top-level directory when the archive has
// one, as Adoptium's archives do.
func extractedHome(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		return dir
	}
	return filepath.Join(dir, entries[0].Name())
}

// extractLimits bounds what extractArchive unpacks.
type extractLimits struct {
	Files int
	Total int64
	File  int64
}

func defaultExtractLimits() extractLimits {
	return extractLimits{Files: javaMaxFiles, Total: javaExtractLimit, File: javaFileLimit}
}

// extractArchive unpacks one verified Adoptium archive into dir. Names are
// checked; links that stay inside dir are kept (Temurin's legal/ files are
// links), and links that leave it, devices and other special files are
// refused, so nothing can land outside dir.
func extractArchive(archive string, kind archiveKind, dir string, major int, limits extractLimits) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ensureIOError(err, "cannot open the folder for Java")
	}
	defer func() { _ = root.Close() }()
	switch kind {
	case archiveZip:
		return extractZip(archive, root, major, limits)
	case archiveTarGz:
		return extractTarGz(archive, root, major, limits)
	default:
		return &model.Error{Code: model.CodeInternal, Message: "unknown Java archive type", Hint: "", Entries: nil, Err: nil}
	}
}

func extractZip(archive string, root *os.Root, major int, limits extractLimits) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return &model.Error{
			Code: model.CodeIntegrity, Message: fmt.Sprintf("the Java %d archive from Adoptium is not a readable zip", major),
			Hint: "Try again later", Entries: nil, Err: err,
		}
	}
	defer func() { _ = zr.Close() }()
	if len(zr.File) > limits.Files {
		return archiveTooBig(major, limits)
	}
	total := int64(0)
	for _, f := range zr.File {
		name := strings.TrimSuffix(f.Name, "/")
		if name == "" {
			continue
		}
		if err := model.CheckRelPath(name); err != nil {
			return archiveUnsafe(major, name, err)
		}
		mode := f.Mode()
		if mode.IsDir() || strings.HasSuffix(f.Name, "/") {
			continue
		}
		if mode&fs.ModeSymlink != 0 {
			rc, err := f.Open()
			if err != nil {
				return archiveBroken(major, err)
			}
			target, readErr := io.ReadAll(io.LimitReader(rc, 4097))
			closeErr := rc.Close()
			if readErr != nil {
				return archiveBroken(major, readErr)
			}
			if closeErr != nil {
				return archiveBroken(major, closeErr)
			}
			if len(target) > 4096 || !safeLinkTarget(name, string(target)) {
				return archiveUnsafe(major, name, platformError(nil, "its link points outside the archive"))
			}
			if err := unpackSymlink(root, name, string(target), major); err != nil {
				return err
			}
			continue
		}
		if mode&fs.ModeType != 0 {
			return archiveUnsafe(major, name, platformError(nil, "it is a special file"))
		}
		//nolint:gosec // limits are non-negative byte bounds.
		if f.UncompressedSize64 > uint64(limits.File) || f.UncompressedSize64 > uint64(max(0, limits.Total-total)) {
			return archiveTooBig(major, limits)
		}
		rc, err := f.Open()
		if err != nil {
			return archiveBroken(major, err)
		}
		n, err := unpackFile(root, name, rc, mode.Perm()&0o111 != 0, limits.File, major)
		closeErr := rc.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return archiveBroken(major, closeErr)
		}
		total += n
		if total > limits.Total {
			return archiveTooBig(major, limits)
		}
	}
	return nil
}

func extractTarGz(archive string, root *os.Root, major int, limits extractLimits) error {
	file, err := os.Open(archive) // #nosec G304 -- the verified download in the Java folder
	if err != nil {
		return ensureIOError(err, "cannot read the Java archive")
	}
	defer func() { _ = file.Close() }()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return &model.Error{
			Code: model.CodeIntegrity, Message: fmt.Sprintf("the Java %d archive from Adoptium is not a readable .tar.gz", major),
			Hint: "Try again later", Entries: nil, Err: err,
		}
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	count := 0
	total := int64(0)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return archiveBroken(major, err)
		}
		switch header.Typeflag {
		case tar.TypeXHeader, tar.TypeXGlobalHeader:
			continue
		case tar.TypeDir, tar.TypeReg, tar.TypeSymlink:
		default:
			name := strings.TrimSuffix(header.Name, "/")
			return archiveUnsafe(major, name, platformError(nil, "it is a link or a special file"))
		}
		name := strings.TrimSuffix(header.Name, "/")
		if name == "" {
			continue
		}
		if err := model.CheckRelPath(name); err != nil {
			return archiveUnsafe(major, name, err)
		}
		count++
		if count > limits.Files {
			return archiveTooBig(major, limits)
		}
		if header.Typeflag == tar.TypeDir {
			continue
		}
		if header.Typeflag == tar.TypeSymlink {
			if !safeLinkTarget(name, header.Linkname) {
				return archiveUnsafe(major, name, platformError(nil, "its link points outside the archive"))
			}
			if err := unpackSymlink(root, name, header.Linkname, major); err != nil {
				return err
			}
			continue
		}
		if header.Size < 0 || header.Size > limits.File || total+header.Size > limits.Total {
			return archiveTooBig(major, limits)
		}
		exec := header.FileInfo().Mode().Perm()&0o111 != 0
		n, err := unpackFile(root, name, io.LimitReader(tr, limits.File+1), exec, limits.File, major)
		if err != nil {
			return err
		}
		if n != header.Size {
			return &model.Error{
				Code: model.CodeIntegrity, Message: fmt.Sprintf("the Java %d archive from Adoptium holds a file of the wrong size", major),
				Hint: "Try again later", Entries: nil, Err: nil,
			}
		}
		total += n
		if total > limits.Total {
			return archiveTooBig(major, limits)
		}
	}
}

// safeLinkTarget reports whether a link at name may point to target without
// leaving the archive's root. Both use forward slashes, as archives do.
func safeLinkTarget(name, target string) bool {
	if target == "" || strings.Contains(target, "\\") || strings.ContainsRune(target, 0) {
		return false
	}
	if path.IsAbs(target) || filepath.IsAbs(target) {
		return false
	}
	resolved := path.Clean(path.Join(path.Dir(name), target))
	return resolved != "." && resolved != ".." && !strings.HasPrefix(resolved, "../")
}

// unpackSymlink creates a link inside the extraction folder. The caller has
// checked its target by name; root refuses to write through an earlier link of
// the archive that leaves the folder.
func unpackSymlink(root *os.Root, name, target string, major int) error {
	link := filepath.FromSlash(name)
	if err := unpackParent(root, name, major); err != nil {
		return err
	}
	if info, err := root.Lstat(link); err == nil {
		if info.IsDir() {
			return archiveUnsafe(major, name, platformError(nil, "it replaces a folder"))
		}
		if err := root.Remove(link); err != nil {
			return ensureIOError(err, "cannot write "+name)
		}
	}
	if err := root.Symlink(filepath.FromSlash(target), link); err != nil {
		return ensureIOError(err, "cannot write "+name)
	}
	return nil
}

// unpackParent makes the folder of name, and checks that the links on the way
// stay inside root.
func unpackParent(root *os.Root, name string, major int) error {
	parent := filepath.Dir(filepath.FromSlash(name))
	if err := root.MkdirAll(parent, 0o750); err != nil {
		// An error of the system, such as a full disk, is not about the path.
		if _, ok := errors.AsType[syscall.Errno](err); ok {
			return ensureIOError(err, "cannot create a folder for "+name)
		}
		return archiveUnsafe(major, name, err)
	}
	if info, err := root.Stat(parent); err != nil || !info.IsDir() {
		return archiveUnsafe(major, name, cmp.Or(err, platformError(nil, "its folder is not one")))
	}
	return nil
}

func unpackFile(root *os.Root, name string, r io.Reader, exec bool, limit int64, major int) (int64, error) {
	target := filepath.FromSlash(name)
	if err := unpackParent(root, name, major); err != nil {
		return 0, err
	}
	// A file replaces an earlier link of the archive instead of writing through it.
	if info, err := root.Lstat(target); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		if err := root.Remove(target); err != nil {
			return 0, ensureIOError(err, "cannot write "+name)
		}
	}
	mode := os.FileMode(0o644)
	if exec {
		mode = 0o755
	}
	out, err := root.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return 0, ensureIOError(err, "cannot write "+name)
	}
	n, err := io.Copy(out, io.LimitReader(r, limit+1))
	if err == nil && n > limit {
		err = &model.Error{
			Code: model.CodeIntegrity, Message: fmt.Sprintf("the Java %d archive from Adoptium holds a file larger than %d bytes", major, limit),
			Hint: "Try again later", Entries: nil, Err: nil,
		}
	}
	if err == nil {
		err = out.Chmod(mode)
	}
	if closeErr := out.Close(); err == nil && closeErr != nil {
		err = ensureIOError(closeErr, "cannot write "+name)
	}
	if err != nil {
		return 0, err
	}
	return n, nil
}

func archiveTooBig(major int, limits extractLimits) error {
	return &model.Error{
		Code: model.CodeIntegrity, Message: fmt.Sprintf("the Java %d archive from Adoptium is larger than %d bytes", major, limits.Total),
		Hint: "Try again later", Entries: nil, Err: nil,
	}
}

func archiveUnsafe(major int, name string, cause error) error {
	return &model.Error{
		Code: model.CodeUnsafePath, Message: fmt.Sprintf("the Java %d archive from Adoptium has an unsafe path %q", major, name),
		Hint: "Try again later", Entries: nil, Err: cause,
	}
}

func archiveBroken(major int, cause error) error {
	return &model.Error{
		Code: model.CodeIntegrity, Message: fmt.Sprintf("the Java %d archive from Adoptium cannot be unpacked", major),
		Hint: "Try again later", Entries: nil, Err: cause,
	}
}

// javaMarker records a JRE that was unpacked and checked.
type javaMarker struct {
	Format     int    `json:"format"`
	Major      int    `json:"major"`
	Version    string `json:"version"`
	Executable string `json:"executable"` // relative to the folder of the marker, forward slashes
	Archive    string `json:"archive"`
	SHA256     string `json:"sha256"`
	Release    string `json:"release"`
	Source     string `json:"source"`
}

// readJavaMarker returns the Java that the marker of a ready folder names, if
// its program is there and executable.
func readJavaMarker(dir string, major int) (Java, bool) {
	none := Java{}
	data, err := os.ReadFile(filepath.Join(dir, javaMarkerName)) // #nosec G304 -- the managed Java folder
	if err != nil {
		return none, false
	}
	var m javaMarker
	if json.Unmarshal(data, &m) != nil || m.Format != javaMarkerFormat || m.Major != major || m.Version == "" || m.Executable == "" {
		return none, false
	}
	rel := filepath.FromSlash(m.Executable)
	if filepath.IsAbs(rel) || !filepath.IsLocal(rel) {
		return none, false
	}
	program := filepath.Join(dir, rel)
	info, err := os.Stat(program)
	if err != nil || !info.Mode().IsRegular() || !isJavaProgram(program, info) {
		return none, false
	}
	return Java{Path: program, Major: major, Version: m.Version}, true
}

// isJavaProgram reports whether info of program has the execute permission
// that this system needs.
func isJavaProgram(program string, info os.FileInfo) bool {
	if runtime.GOOS == "windows" {
		switch strings.ToLower(filepath.Ext(program)) {
		case ".exe", ".bat", ".cmd":
			return true
		default:
			return false
		}
	}
	return info.Mode().Perm()&0o111 != 0
}

// writeJavaMarker writes the marker as the last step of an install, replacing
// an old one in one go.
func writeJavaMarker(dir string, data []byte) error {
	temp, err := os.CreateTemp(dir, ".marker-*")
	if err != nil {
		return ensureIOError(err, "cannot write the Java marker")
	}
	name := temp.Name()
	defer func() { _ = os.Remove(name) }() // fails once renamed
	_, err = temp.Write(data)
	if err == nil {
		err = temp.Chmod(0o600)
	}
	if closeErr := temp.Close(); err == nil && closeErr != nil {
		err = closeErr
	}
	if err != nil {
		return ensureIOError(err, "cannot write the Java marker")
	}
	if err := os.Rename(name, filepath.Join(dir, javaMarkerName)); err != nil {
		return ensureIOError(err, "cannot write the Java marker")
	}
	return nil
}

// ensureReporter calls the receiver, one call at a time, and throttles numeric
// updates.
type ensureReporter struct {
	report func(EnsureProgress)

	mu       sync.Mutex
	last     time.Time
	stage    EnsureStage
	total    int64
	bytes    int64
	finished int
}

func newEnsureReporter(report func(EnsureProgress)) *ensureReporter {
	return &ensureReporter{report: report, mu: sync.Mutex{},
		last: time.Time{}, stage: "", total: 0, bytes: 0, finished: 0}
}

func (r *ensureReporter) start(stage EnsureStage, message string, total int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stage, r.total, r.bytes, r.finished = stage, total, 0, 0
	r.last = time.Now()
	if r.report != nil {
		r.report(EnsureProgress{
			Stage: stage, Message: message, Done: 0, Total: 1, Bytes: 0, TotalBytes: total,
		})
	}
}

func (r *ensureReporter) read(n int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bytes += n
	if time.Since(r.last) >= javaReportEvery {
		r.send()
	}
}

func (r *ensureReporter) done(total int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bytes, r.finished = total, 1
	r.send()
}

// send calls the receiver. The caller holds mu.
func (r *ensureReporter) send() {
	r.last = time.Now()
	if r.report != nil {
		r.report(EnsureProgress{
			Stage: r.stage, Message: "", Done: r.finished, Total: 1, Bytes: r.bytes, TotalBytes: r.total,
		})
	}
}
