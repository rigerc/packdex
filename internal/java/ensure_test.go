package java

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mclucy/lucy/javaruntime"

	"github.com/rigerc/packdex/internal/model"
)

const testAdoptiumLink = "https://github.com/adoptium/temurin21-binaries/releases/download/jdk/tiny.tar.gz"

// ensureFetcher answers Adoptium's API and archive from memory.
type ensureFetcher struct {
	api           []byte
	archive       []byte
	archiveReader io.Reader
	asked         []string
	getErr        error
	openErr       error
	limit         int64
}

func (f *ensureFetcher) Get(_ context.Context, u string, limit int64) ([]byte, error) {
	f.asked = append(f.asked, u)
	f.limit = limit
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.api == nil {
		return nil, &model.Error{Code: model.CodePlatform, Message: "not found", Hint: "", Entries: nil, Err: nil}
	}
	return f.api, nil
}

func (f *ensureFetcher) Open(_ context.Context, u string) (io.ReadCloser, error) {
	f.asked = append(f.asked, u)
	if f.openErr != nil {
		return nil, f.openErr
	}
	if f.archiveReader != nil {
		return io.NopCloser(f.archiveReader), nil
	}
	return io.NopCloser(bytes.NewReader(f.archive)), nil
}

// probeStub stands for the version probe of an unpacked Java.
type probeStub struct {
	calls   int
	runtime javaruntime.Runtime
	err     error
	check   func(home string) error
}

func (p *probeStub) probe(_ context.Context, home string) (javaruntime.Runtime, error) {
	p.calls++
	if p.err != nil {
		return javaruntime.Runtime{}, p.err
	}
	if p.check != nil {
		if err := p.check(home); err != nil {
			return javaruntime.Runtime{}, err
		}
	}
	if p.runtime.Executable != "" {
		return p.runtime, nil
	}
	program := filepath.Join(home, "bin", "java")
	if _, err := os.Stat(program); err != nil {
		return javaruntime.Runtime{}, err
	}
	return javaruntime.Runtime{Home: home, Executable: program, Version: "21.0.1+1", Major: 21}, nil
}

// tarEntry describes one file of a test archive.
type tarEntry struct {
	name     string
	content  string
	mode     int64
	typeflag byte
	linkname string
}

func makeTarGz(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		typeflag := e.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		h := &tar.Header{
			Name: e.name, Mode: mode, Size: int64(len(e.content)), Typeflag: typeflag, Linkname: e.linkname,
		}
		if typeflag != tar.TypeReg {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			if _, err := io.WriteString(tw, e.content); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// zipEntry describes one file of a test zip.
type zipEntry struct {
	name    string
	content string
	mode    fs.FileMode
}

func makeZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Store}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, e.content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// testAdoptiumAsset mirrors the part of Adoptium's answer that Ensure reads.
type testAdoptiumAsset struct {
	Binary      testAdoptiumBinary  `json:"binary"`
	ReleaseName string              `json:"release_name"`
	Version     testAdoptiumVersion `json:"version"`
	Vendor      string              `json:"vendor"`
}

type testAdoptiumBinary struct {
	OS           string              `json:"os"`
	Architecture string              `json:"architecture"`
	ImageType    string              `json:"image_type"`
	Package      testAdoptiumPackage `json:"package"`
}

type testAdoptiumPackage struct {
	Checksum string `json:"checksum"`
	Link     string `json:"link"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
}

type testAdoptiumVersion struct {
	Major          int    `json:"major"`
	OpenJDKVersion string `json:"openjdk_version"`
}

func adoptiumEntry() testAdoptiumAsset {
	return testAdoptiumAsset{
		Binary: testAdoptiumBinary{
			OS: "linux", Architecture: "x64", ImageType: "jre",
			Package: testAdoptiumPackage{
				Checksum: strings.Repeat("ab", 32), Link: testAdoptiumLink,
				Name: "OpenJDK21U-jre_x64_linux_hotspot.tar.gz", Size: 100,
			},
		},
		ReleaseName: "jdk-21.0.1+1",
		Version:     testAdoptiumVersion{Major: 21, OpenJDKVersion: "21.0.1+1"},
		Vendor:      "eclipse",
	}
}

func adoptiumBody(t *testing.T, entries ...testAdoptiumAsset) []byte {
	t.Helper()
	data, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func adoptiumResponse(t *testing.T, major int, osName, arch, name, link string, archive []byte) []byte {
	t.Helper()
	entry := adoptiumEntry()
	entry.Version = testAdoptiumVersion{Major: major, OpenJDKVersion: fmt.Sprintf("%d.0.1+1", major)}
	entry.Binary.OS, entry.Binary.Architecture = osName, arch
	entry.Binary.Package.Checksum = sha256Hex(archive)
	entry.Binary.Package.Link = link
	entry.Binary.Package.Name = name
	entry.Binary.Package.Size = int64(len(archive))
	return adoptiumBody(t, entry)
}

func tinyTarGz(t *testing.T) []byte {
	t.Helper()
	return makeTarGz(t, []tarEntry{
		{name: "jdk-21.0.1+1-jre/", mode: 0o755, typeflag: tar.TypeDir},
		{name: "jdk-21.0.1+1-jre/bin/java", content: "#!/bin/sh\n", mode: 0o755},
		{name: "jdk-21.0.1+1-jre/release", content: "JAVA_VERSION=21\n", mode: 0o644},
	})
}

func newEnsureQuery(dir string, f Fetcher) EnsureQuery {
	return EnsureQuery{
		Major: 21, Dir: dir, OS: "linux", Arch: "amd64", Fetcher: f, Progress: nil,
	}
}

func hasLeftovers(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return
		}
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if name == "temurin-21" || strings.HasSuffix(name, ".part") || strings.HasPrefix(name, ".temurin-21-") {
			t.Errorf("leftover %s in %s", name, dir)
		}
	}
}

func TestPlatformFor(t *testing.T) {
	for _, c := range []struct {
		goos, goarch, wantOS, wantArch string
		ok                             bool
	}{
		{"linux", "amd64", "linux", "x64", true},
		{"linux", "arm64", "linux", "aarch64", true},
		{"darwin", "amd64", "mac", "x64", true},
		{"darwin", "arm64", "mac", "aarch64", true},
		{"windows", "amd64", "windows", "x64", true},
		{"windows", "arm64", "windows", "aarch64", true},
		{"linux", "386", "linux", "x86", true},
		{"linux", "arm", "linux", "arm", true},
		{"linux", "ppc64le", "linux", "ppc64le", true},
		{"linux", "s390x", "linux", "s390x", true},
		{"linux", "riscv64", "linux", "riscv64", true},
		{"plan9", "amd64", "", "", false},
		{"linux", "mips", "", "", false},
	} {
		osName, archName, err := platformFor(c.goos, c.goarch)
		if (err == nil) != c.ok || osName != c.wantOS || archName != c.wantArch {
			t.Errorf("platformFor(%s, %s) = %q, %q, %v", c.goos, c.goarch, osName, archName, err)
		}
		if err != nil && model.CodeOf(err) != model.CodePlatform {
			t.Errorf("platformFor(%s, %s): code %s", c.goos, c.goarch, model.CodeOf(err))
		}
	}
}

func TestEnsureRequestShapeAndReuse(t *testing.T) {
	archive := tinyTarGz(t)
	f := &ensureFetcher{
		api:     adoptiumResponse(t, 21, "linux", "x64", "OpenJDK21U-jre_x64_linux_hotspot.tar.gz", testAdoptiumLink, archive),
		archive: archive,
	}
	dir := filepath.Join(t.TempDir(), "java")
	var events []EnsureProgress
	q := newEnsureQuery(dir, f)
	q.Progress = func(p EnsureProgress) { events = append(events, p) }
	probe := &probeStub{}
	found, err := ensure(context.Background(), q, ensureLookup{probe: probe.probe})
	if err != nil {
		t.Fatal(err)
	}
	wantAPI := "https://api.adoptium.net/v3/assets/latest/21/hotspot?architecture=x64&image_type=jre&os=linux&vendor=eclipse"
	if len(f.asked) != 2 || f.asked[0] != wantAPI || f.asked[1] != testAdoptiumLink || f.limit != adoptiumMetaLimit {
		t.Fatalf("asked %q limit %d", f.asked, f.limit)
	}
	if probe.calls != 1 {
		t.Errorf("probed %d times", probe.calls)
	}
	wantPath := filepath.Join(dir, "temurin-21", "bin", "java")
	if found.Path != wantPath || found.Major != 21 || found.Version != "21.0.1+1" {
		t.Errorf("found %+v, want %s", found, wantPath)
	}
	if _, err := os.Stat(filepath.Join(dir, "temurin-21", "jdk-21.0.1+1-jre")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the top folder was not stripped: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "temurin-21", "release")); err != nil {
		t.Errorf("release missing: %v", err)
	}
	if info, err := os.Stat(wantPath); err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Errorf("java not executable: %v %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "temurin-21", javaMarkerName)); err != nil {
		t.Errorf("no marker: %v", err)
	}
	if !hasProgressMessage(events, "getting Java 21 from Adoptium") {
		t.Errorf("no progress message in %+v", events)
	}
	if !hasProgressDone(events, int64(len(archive))) {
		t.Errorf("no final byte count in %+v", events)
	}

	// A second call with no fetcher and no probe uses the managed Java.
	again := &ensureFetcher{}
	probe2 := &probeStub{}
	q = newEnsureQuery(dir, again)
	second, err := ensure(context.Background(), q, ensureLookup{probe: probe2.probe})
	if err != nil || second != found {
		t.Fatalf("%+v %v", second, err)
	}
	if len(again.asked) != 0 || probe2.calls != 0 {
		t.Errorf("asked %q, probed %d times", again.asked, probe2.calls)
	}

	// Without its binary the marker is not enough: Adoptium is asked again.
	if err := os.Remove(wantPath); err != nil {
		t.Fatal(err)
	}
	again.getErr = errors.New("no network")
	if _, err := ensure(context.Background(), q, ensureLookup{probe: probe2.probe}); model.CodeOf(err) != model.CodeNetwork || len(again.asked) != 1 {
		t.Errorf("after removing the binary: %v, asked %q", err, again.asked)
	}
}

func hasProgressMessage(events []EnsureProgress, part string) bool {
	for _, e := range events {
		if strings.Contains(e.Message, part) {
			return true
		}
	}
	return false
}

func hasProgressDone(events []EnsureProgress, total int64) bool {
	for _, e := range events {
		if e.Done == 1 && e.Total == 1 && e.Bytes == total && e.TotalBytes == total {
			return true
		}
	}
	return false
}

// Windows gets a zip with another layout.
func TestEnsureZipForWindows(t *testing.T) {
	archive := makeZip(t, []zipEntry{
		{name: "jdk-21.0.1+1-jre/bin/java.exe", content: "MZ", mode: 0o755},
		{name: "jdk-21.0.1+1-jre/release", content: "JAVA_VERSION=21\n", mode: 0o644},
	})
	link := "https://github.com/adoptium/temurin21-binaries/releases/download/jdk/tiny.zip"
	f := &ensureFetcher{
		api:     adoptiumResponse(t, 21, "windows", "x64", "OpenJDK21U-jre_x64_windows_hotspot.zip", link, archive),
		archive: archive,
	}
	dir := filepath.Join(t.TempDir(), "java")
	q := EnsureQuery{Major: 21, Dir: dir, OS: "windows", Arch: "amd64", Fetcher: f, Progress: nil}
	probe := &probeStub{runtime: javaruntime.Runtime{
		Home: "", Executable: "", Version: "21.0.1+1", Major: 21,
	}}
	gotHome := ""
	probe.check = func(home string) error {
		gotHome = home
		probe.runtime.Home = home
		probe.runtime.Executable = filepath.Join(home, "bin", "java.exe")
		info, err := os.Stat(probe.runtime.Executable)
		if err != nil {
			return err
		}
		if info.Mode().Perm()&0o111 == 0 {
			return errors.New("not executable")
		}
		return nil
	}
	found, err := ensure(context.Background(), q, ensureLookup{probe: probe.probe})
	if err != nil {
		t.Fatal(err)
	}
	if gotHome != filepath.Join(dir, ".temurin-21-") && !strings.HasPrefix(gotHome, filepath.Join(dir, ".temurin-21-")) {
		t.Errorf("probe home %q", gotHome)
	}
	if want := filepath.Join(dir, "temurin-21", "bin", "java.exe"); found.Path != want || found.Major != 21 {
		t.Errorf("found %+v, want %s", found, want)
	}
}

func TestEnsureInvalidAPI(t *testing.T) {
	mutate := func(change func(*testAdoptiumAsset)) []byte {
		entry := adoptiumEntry()
		change(&entry)
		return adoptiumBody(t, entry)
	}
	for name, body := range map[string][]byte{
		"not json":       []byte("{"),
		"empty":          []byte("[]"),
		"wrong os":       mutate(func(e *testAdoptiumAsset) { e.Binary.OS = "windows" }),
		"wrong arch":     mutate(func(e *testAdoptiumAsset) { e.Binary.Architecture = "aarch64" }),
		"not a jre":      mutate(func(e *testAdoptiumAsset) { e.Binary.ImageType = "jdk" }),
		"wrong major":    mutate(func(e *testAdoptiumAsset) { e.Version.Major = 17 }),
		"plain http":     mutate(func(e *testAdoptiumAsset) { e.Binary.Package.Link = "http://example.org/tiny.tar.gz" }),
		"no host":        mutate(func(e *testAdoptiumAsset) { e.Binary.Package.Link = "https:///tiny.tar.gz" }),
		"with user":      mutate(func(e *testAdoptiumAsset) { e.Binary.Package.Link = "https://user:pw@example.org/tiny.tar.gz" }),
		"short checksum": mutate(func(e *testAdoptiumAsset) { e.Binary.Package.Checksum = "abcd" }),
		"bad checksum":   mutate(func(e *testAdoptiumAsset) { e.Binary.Package.Checksum = strings.Repeat("zz", 32) }),
		"no size":        mutate(func(e *testAdoptiumAsset) { e.Binary.Package.Size = 0 }),
		"huge size":      mutate(func(e *testAdoptiumAsset) { e.Binary.Package.Size = 2 << 30 }),
		"no name":        mutate(func(e *testAdoptiumAsset) { e.Binary.Package.Name = "" }),
		"wrong archive":  mutate(func(e *testAdoptiumAsset) { e.Binary.Package.Name = "tiny.zip" }),
	} {
		t.Run(name, func(t *testing.T) {
			f := &ensureFetcher{api: body, archive: tinyTarGz(t)}
			dir := filepath.Join(t.TempDir(), "java")
			probe := &probeStub{}
			found, err := ensure(context.Background(), newEnsureQuery(dir, f), ensureLookup{probe: probe.probe})
			if model.CodeOf(err) != model.CodePlatform || found.Path != "" {
				t.Fatalf("got %+v %v (%s)", found, err, model.CodeOf(err))
			}
			if len(f.asked) != 1 || probe.calls != 0 {
				t.Errorf("asked %q, probe calls %d", f.asked, probe.calls)
			}
			hasLeftovers(t, dir)
		})
	}
}

func TestEnsureChecksumAndSize(t *testing.T) {
	archive := tinyTarGz(t)
	goodAPI := func(size int, checksum string) []byte {
		entry := adoptiumEntry()
		entry.Binary.Package.Size, entry.Binary.Package.Checksum = int64(size), checksum
		return adoptiumBody(t, entry)
	}
	for name, c := range map[string]struct {
		api     []byte
		archive []byte
		reader  io.Reader
		code    model.Code
		part    string
	}{
		"checksum mismatch": {
			api: goodAPI(len(archive), sha256Hex([]byte("other"))), archive: archive,
			code: model.CodeIntegrity, part: "does not match its published SHA-256",
		},
		"shorter": {
			api: goodAPI(len(archive)+10, sha256Hex(archive)), archive: archive,
			code: model.CodeIntegrity, part: "shorter than its published size",
		},
		"larger": {
			api: goodAPI(len(archive)-10, sha256Hex(archive)), archive: archive,
			code: model.CodeIntegrity, part: "larger than its published size",
		},
		"read failure": {
			api: goodAPI(len(archive), sha256Hex(archive)), archive: archive,
			reader: io.MultiReader(bytes.NewReader(archive[:2]), errorReader{err: errors.New("connection reset")}),
			code:   model.CodeNetwork, part: "needs a connection",
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := &ensureFetcher{api: c.api, archive: c.archive, archiveReader: c.reader}
			dir := filepath.Join(t.TempDir(), "java")
			probe := &probeStub{}
			_, err := ensure(context.Background(), newEnsureQuery(dir, f), ensureLookup{probe: probe.probe})
			if model.CodeOf(err) != c.code || !strings.Contains(err.Error(), c.part) {
				t.Fatalf("got %v (%s), want %s and %q", err, model.CodeOf(err), c.code, c.part)
			}
			if !strings.Contains(err.Error(), "Java 21") || !strings.Contains(err.Error(), "Adoptium") {
				t.Errorf("error does not name Java 21 and Adoptium: %v", err)
			}
			hasLeftovers(t, dir)
			if probe.calls != 0 {
				t.Errorf("probed %d times", probe.calls)
			}
		})
	}
}

type errorReader struct{ err error }

func (e errorReader) Read([]byte) (int, error) { return 0, e.err }

func TestEnsureNetworkAndPlatformErrors(t *testing.T) {
	archive := tinyTarGz(t)
	api := adoptiumResponse(t, 21, "linux", "x64", "OpenJDK21U-jre_x64_linux_hotspot.tar.gz", testAdoptiumLink, archive)
	network := &model.Error{Code: model.CodeNetwork, Message: "no network", Hint: "", Entries: nil, Err: nil}
	platform := &model.Error{Code: model.CodePlatform, Message: "not found", Hint: "", Entries: nil, Err: nil}
	for name, c := range map[string]struct {
		getErr, openErr error
		code            model.Code
		hint            string
		asks            int
	}{
		"api network":     {getErr: network, code: model.CodeNetwork, hint: "java_paths", asks: 1},
		"api generic":     {getErr: errors.New("dial tcp: no route"), code: model.CodeNetwork, hint: "java_paths", asks: 1},
		"api platform":    {getErr: platform, code: model.CodePlatform, asks: 1},
		"archive network": {openErr: network, code: model.CodeNetwork, hint: "java_paths", asks: 2},
		"archive generic": {openErr: errors.New("reset"), code: model.CodeNetwork, hint: "java_paths", asks: 2},
		"archive status":  {openErr: platform, code: model.CodePlatform, asks: 2},
	} {
		t.Run(name, func(t *testing.T) {
			f := &ensureFetcher{api: api, archive: archive, getErr: c.getErr, openErr: c.openErr}
			dir := filepath.Join(t.TempDir(), "java")
			probe := &probeStub{}
			_, err := ensure(context.Background(), newEnsureQuery(dir, f), ensureLookup{probe: probe.probe})
			if model.CodeOf(err) != c.code || len(f.asked) != c.asks {
				t.Fatalf("got %v (%s), asked %q", err, model.CodeOf(err), f.asked)
			}
			if c.code == model.CodeNetwork {
				if !strings.Contains(err.Error(), "Java 21") || !strings.Contains(err.Error(), "needs a connection") {
					t.Errorf("message %q", err.Error())
				}
				var e *model.Error
				if !errors.As(err, &e) || !strings.Contains(e.Hint, c.hint) {
					t.Errorf("hint %+v", err)
				}
			}
			hasLeftovers(t, dir)
		})
	}
}

func TestEnsureProbeFailure(t *testing.T) {
	archive := tinyTarGz(t)
	dir := filepath.Join(t.TempDir(), "java")
	for name, c := range map[string]struct {
		probe *probeStub
		part  string
	}{
		"cannot run": {probe: &probeStub{err: errors.New("exec format error")}, part: "cannot run"},
		"wrong major": {probe: &probeStub{runtime: javaruntime.Runtime{
			Home: "", Executable: "", Version: "17.0.1", Major: 17,
		}}, part: "instead of Java 21"},
		"outside": {probe: &probeStub{runtime: javaruntime.Runtime{
			Home: "", Executable: "/etc/passwd", Version: "21.0.1", Major: 21,
		}}, part: "not in its folder"},
	} {
		t.Run(name, func(t *testing.T) {
			if c.probe.runtime.Major == 17 {
				c.probe.check = func(home string) error {
					c.probe.runtime.Executable = filepath.Join(home, "bin", "java")
					return nil
				}
			}
			f := &ensureFetcher{
				api:     adoptiumResponse(t, 21, "linux", "x64", "OpenJDK21U-jre_x64_linux_hotspot.tar.gz", testAdoptiumLink, archive),
				archive: archive,
			}
			_, err := ensure(context.Background(), newEnsureQuery(dir, f), ensureLookup{probe: c.probe.probe})
			if model.CodeOf(err) != model.CodeIntegrity || !strings.Contains(err.Error(), c.part) {
				t.Fatalf("got %v (%s), want %q", err, model.CodeOf(err), c.part)
			}
			if !strings.Contains(err.Error(), "Java 21") && !strings.Contains(err.Error(), "Java 17") {
				t.Errorf("error %q", err.Error())
			}
			hasLeftovers(t, dir)
		})
	}
}

func TestEnsurePreconditions(t *testing.T) {
	if _, err := Ensure(context.Background(), EnsureQuery{}); model.CodeOf(err) != model.CodeInternal {
		t.Errorf("Ensure without a version: %v", err)
	}
	dir := t.TempDir()
	for name, c := range map[string]struct {
		q    EnsureQuery
		code model.Code
	}{
		"no major":   {EnsureQuery{Dir: dir, Fetcher: &ensureFetcher{}}, model.CodeInternal},
		"relative":   {EnsureQuery{Major: 21, Dir: "java", Fetcher: &ensureFetcher{}}, model.CodeInternal},
		"empty dir":  {EnsureQuery{Major: 21, Fetcher: &ensureFetcher{}}, model.CodeInternal},
		"no fetcher": {EnsureQuery{Major: 21, Dir: dir}, model.CodeInternal},
		"bad system": {EnsureQuery{Major: 21, Dir: dir, OS: "plan9", Arch: "amd64", Fetcher: &ensureFetcher{}}, model.CodePlatform},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ensure(context.Background(), c.q, ensureLookup{probe: (&probeStub{}).probe})
			if model.CodeOf(err) != c.code {
				t.Fatalf("got %v (%s)", err, model.CodeOf(err))
			}
		})
	}
}

func TestEnsureDefaultsToThisSystem(t *testing.T) {
	if _, _, err := platformFor(runtime.GOOS, runtime.GOARCH); err != nil {
		t.Skip("Adoptium has no Java for this test machine")
	}
	f := &ensureFetcher{api: []byte("[]")}
	dir := filepath.Join(t.TempDir(), "java")
	q := EnsureQuery{Major: 21, Dir: dir, Fetcher: f}
	if _, err := ensure(context.Background(), q, ensureLookup{probe: (&probeStub{}).probe}); model.CodeOf(err) != model.CodePlatform {
		t.Fatalf("got %v", err)
	}
	wantOS, wantArch, _ := platformFor(runtime.GOOS, runtime.GOARCH)
	want := fmt.Sprintf("https://api.adoptium.net/v3/assets/latest/21/hotspot?architecture=%s&image_type=jre&os=%s&vendor=eclipse", wantArch, wantOS)
	if len(f.asked) != 1 || f.asked[0] != want {
		t.Errorf("asked %q, want %q", f.asked, want)
	}
}

func TestEnsureExtractionUnsafe(t *testing.T) {
	tarArchive := func(entries ...tarEntry) []byte { return makeTarGz(t, entries) }
	zipArchive := func(entries ...zipEntry) []byte { return makeZip(t, entries) }
	cases := map[string]struct {
		osName, arch, name string
		archive            []byte
	}{
		"tar traversal": {
			"linux", "x64", "tiny.tar.gz",
			tarArchive(tarEntry{name: "../evil", content: "x"}),
		},
		"tar absolute": {
			"linux", "x64", "tiny.tar.gz",
			tarArchive(tarEntry{name: "/evil", content: "x"}),
		},
		"tar symlink": {
			"linux", "x64", "tiny.tar.gz",
			tarArchive(tarEntry{name: "jdk/bin/java", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"}),
		},
		"tar relative link escape": {
			"linux", "x64", "tiny.tar.gz",
			tarArchive(tarEntry{name: "jdk/link", typeflag: tar.TypeSymlink, linkname: "../../evil"}),
		},
		"tar hardlink": {
			"linux", "x64", "tiny.tar.gz",
			tarArchive(tarEntry{name: "jdk/bin/java", typeflag: tar.TypeLink, linkname: "jdk/release"}),
		},
		"tar device": {
			"linux", "x64", "tiny.tar.gz",
			tarArchive(tarEntry{name: "jdk/null", typeflag: tar.TypeChar}),
		},
		"tar fifo": {
			"linux", "x64", "tiny.tar.gz",
			tarArchive(tarEntry{name: "jdk/pipe", typeflag: tar.TypeFifo}),
		},
		"zip traversal": {
			"windows", "x64", "tiny.zip",
			zipArchive(zipEntry{name: "../evil", content: "x", mode: 0o644}),
		},
		"zip symlink": {
			"windows", "x64", "tiny.zip",
			archiveWithZipSymlink(t),
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "java")
			link := "https://github.com/adoptium/temurin21-binaries/releases/download/jdk/" + c.name
			f := &ensureFetcher{
				api:     adoptiumResponse(t, 21, c.osName, c.arch, c.name, link, c.archive),
				archive: c.archive,
			}
			q := EnsureQuery{Major: 21, Dir: dir, OS: c.osName, Arch: "amd64", Fetcher: f}
			probe := &probeStub{}
			_, err := ensure(context.Background(), q, ensureLookup{probe: probe.probe})
			if model.CodeOf(err) != model.CodeUnsafePath {
				t.Fatalf("got %v (%s)", err, model.CodeOf(err))
			}
			if probe.calls != 0 {
				t.Errorf("probed %d times", probe.calls)
			}
			if _, err := os.Lstat(filepath.Join(root, "evil")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("a file escaped the archive: %v", err)
			}
			hasLeftovers(t, dir)
		})
	}
}

func TestEnsureKeepsInternalSymlink(t *testing.T) {
	archive := makeTarGz(t, []tarEntry{
		{name: "jdk/legal/java.base/LICENSE", content: "licence"},
		{name: "jdk/legal/java.xml/LICENSE", typeflag: tar.TypeSymlink, linkname: "../java.base/LICENSE"},
	})
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	if err := os.MkdirAll(out, 0o750); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "jdk.tar.gz")
	if err := os.WriteFile(path, archive, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := extractArchive(path, archiveTarGz, out, 21, defaultExtractLimits()); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(out, "jdk", "legal", "java.xml", "LICENSE")
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&fs.ModeSymlink == 0 {
		t.Fatalf("the internal link was not kept: %v %v", info, err)
	}
	if target, err := os.Readlink(link); err != nil || target != filepath.FromSlash("../java.base/LICENSE") {
		t.Errorf("link target %q %v", target, err)
	}
}

func archiveWithZipSymlink(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	h := &zip.FileHeader{Name: "jdk/bin/java", Method: zip.Store}
	h.SetMode(fs.ModeSymlink | 0o777)
	w, err := zw.CreateHeader(h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, "/etc/passwd"); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestExtractLimits(t *testing.T) {
	dir := t.TempDir()
	two := makeTarGz(t, []tarEntry{
		{name: "jdk/a", content: strings.Repeat("a", 100)},
		{name: "jdk/b", content: strings.Repeat("b", 100)},
	})
	for name, c := range map[string]struct {
		archive []byte
		kind    archiveKind
		limits  extractLimits
		code    model.Code
	}{
		"too many files": {two, archiveTarGz, extractLimits{Files: 1, Total: 1000, File: 1000}, model.CodeIntegrity},
		"too big total":  {two, archiveTarGz, extractLimits{Files: 10, Total: 150, File: 1000}, model.CodeIntegrity},
		"too big file":   {two, archiveTarGz, extractLimits{Files: 10, Total: 1000, File: 50}, model.CodeIntegrity},
		"not gzip":       {[]byte("not gzip"), archiveTarGz, defaultExtractLimits(), model.CodeIntegrity},
		"not zip":        {[]byte("not zip"), archiveZip, defaultExtractLimits(), model.CodeIntegrity},
		"not tar":        {makeGzip(t, []byte("not tar")), archiveTarGz, defaultExtractLimits(), model.CodeIntegrity},
		"unknown kind":   {two, archiveKind(99), defaultExtractLimits(), model.CodeInternal},
	} {
		t.Run(name, func(t *testing.T) {
			target := filepath.Join(dir, name)
			if err := os.MkdirAll(target, 0o750); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, name+".bin")
			if err := os.WriteFile(path, c.archive, 0o600); err != nil {
				t.Fatal(err)
			}
			err := extractArchive(path, c.kind, target, 21, c.limits)
			if model.CodeOf(err) != c.code {
				t.Fatalf("got %v (%s)", err, model.CodeOf(err))
			}
			if err != nil && c.code != model.CodeInternal &&
				(!strings.Contains(err.Error(), "Java 21") || !strings.Contains(err.Error(), "Adoptium")) {
				t.Errorf("error %q", err.Error())
			}
		})
	}
}

func makeGzip(t *testing.T, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	if _, err := gz.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestExtractWithoutTopFolder(t *testing.T) {
	archive := makeTarGz(t, []tarEntry{
		{name: "bin/java", content: "#!/bin/sh\n", mode: 0o755},
		{name: "release", content: "JAVA_VERSION=21\n"},
	})
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "tiny.tar.gz")
	if err := os.WriteFile(path, archive, 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "out")
	if err := os.MkdirAll(target, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := extractArchive(path, archiveTarGz, target, 21, defaultExtractLimits()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "bin", "java")); err != nil {
		t.Fatal(err)
	}
	home := extractedHome(target)
	if home != target {
		t.Errorf("extractedHome %q, want %q", home, target)
	}
}

func TestReadJavaMarker(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "bin", "java")
	if err := os.MkdirAll(filepath.Dir(program), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(program, []byte("x"), 0o755); err != nil { //nolint:gosec // a test program
		t.Fatal(err)
	}
	good := javaMarker{
		Format: javaMarkerFormat, Major: 21, Version: "21.0.1+1", Executable: "bin/java",
		Archive: "tiny.tar.gz", SHA256: strings.Repeat("ab", 32), Release: "jdk-21.0.1+1", Source: "Adoptium Temurin",
	}
	write := func(m javaMarker) {
		t.Helper()
		data, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, javaMarkerName), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(good)
	if found, ok := readJavaMarker(dir, 21); !ok || found.Path != program || found.Major != 21 || found.Version != "21.0.1+1" {
		t.Fatalf("good marker: %+v %v", found, ok)
	}
	if _, ok := readJavaMarker(dir, 17); ok {
		t.Error("a marker of Java 21 was used for Java 17")
	}
	for name, change := range map[string]func(*javaMarker){
		"format":     func(m *javaMarker) { m.Format = 2 },
		"major":      func(m *javaMarker) { m.Major = 17 },
		"version":    func(m *javaMarker) { m.Version = "" },
		"no exe":     func(m *javaMarker) { m.Executable = "" },
		"absolute":   func(m *javaMarker) { m.Executable = program },
		"escape":     func(m *javaMarker) { m.Executable = "../java/bin/java" },
		"missing":    func(m *javaMarker) { m.Executable = "bin/missing" },
		"not a file": func(m *javaMarker) { m.Executable = "bin" },
	} {
		t.Run(name, func(t *testing.T) {
			m := good
			change(&m)
			write(m)
			if _, ok := readJavaMarker(dir, 21); ok {
				t.Errorf("marker %+v was accepted", m)
			}
		})
	}
	t.Run("not executable", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows has no execute bit")
		}
		if err := os.Chmod(program, 0o644); err != nil { //nolint:gosec // a test program
			t.Fatal(err)
		}
		write(good)
		if _, ok := readJavaMarker(dir, 21); ok {
			t.Error("a non-executable binary was accepted")
		}
		if err := os.Chmod(program, 0o755); err != nil { //nolint:gosec // a test program
			t.Fatal(err)
		}
	})
	t.Run("no marker", func(t *testing.T) {
		if err := os.Remove(filepath.Join(dir, javaMarkerName)); err != nil {
			t.Fatal(err)
		}
		if _, ok := readJavaMarker(dir, 21); ok {
			t.Error("a folder without a marker was accepted")
		}
	})
	t.Run("bad json", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(dir, javaMarkerName), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ok := readJavaMarker(dir, 21); ok {
			t.Error("a broken marker was accepted")
		}
	})
}

// Each link stays inside by its name, but the second lies behind the first and
// so points outside.
func TestExtractChainedLinks(t *testing.T) {
	outer := t.TempDir()
	target := filepath.Join(outer, "a", "b", "out")
	outside := filepath.Join(outer, "a", "p")
	for _, dir := range []string{target, outside} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	archive := makeTarGz(t, []tarEntry{
		{name: "r/d/e/f/l1", typeflag: tar.TypeSymlink, linkname: "../../../r2"},
		{name: "r/r2/keep", content: "x"},
		{name: "r/d/e/f/l1/l2", typeflag: tar.TypeSymlink, linkname: "../../../../p"},
		{name: "r/d/e/f/l1/l2/evil", content: "x"},
	})
	path := filepath.Join(t.TempDir(), "links.tar.gz")
	if err := os.WriteFile(path, archive, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := extractArchive(path, archiveTarGz, target, 21, defaultExtractLimits()); model.CodeOf(err) != model.CodeUnsafePath {
		t.Errorf("got %v (%s)", err, model.CodeOf(err))
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Errorf("written outside: %v %v", entries, err)
	}
}
