package pkgio

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/fetch"
	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

func content(name string) []byte { return []byte("content of " + name + "\n") }

func hashesOf(t testing.TB, data []byte) model.Hashes {
	t.Helper()
	h, _, err := jar.HashAll(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// fakeFetcher serves content(filename) and remembers what it was asked for.
type fakeFetcher struct {
	t     testing.TB
	dir   string
	asked []string
	err   error
}

func newFetcher(t testing.TB) *fakeFetcher {
	return &fakeFetcher{t: t, dir: t.TempDir(), asked: nil, err: nil}
}

// FetchAll implements Fetcher.
func (f *fakeFetcher) FetchAll(_ context.Context, refs map[string]model.FileRef) (map[string]fetch.Result, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := map[string]fetch.Result{}
	for _, key := range sortedKeys(refs) {
		f.asked = append(f.asked, key)
		data := content(refs[key].Filename)
		file := filepath.Join(f.dir, fmt.Sprintf("%d", len(f.asked)))
		if err := os.WriteFile(file, data, 0o600); err != nil {
			f.t.Fatal(err)
		}
		out[key] = fetch.Result{Path: file, Hashes: hashesOf(f.t, data), Size: int64(len(data))}
	}
	slices.Sort(f.asked)
	return out, nil
}

// fakePlatform serves releases registered by add.
type fakePlatform struct {
	source   model.Source
	projects map[string]platform.Project
	releases []platform.Release
}

func newPlatform(source model.Source) *fakePlatform {
	return &fakePlatform{source: source, projects: map[string]platform.Project{}, releases: nil}
}

// add registers a project with one release whose content is content(filename).
func (p *fakePlatform) add(t testing.TB, projectID, fileID, slug, filename string, typ model.Type, side model.Side) platform.Release {
	t.Helper()
	p.projects[projectID] = platform.Project{
		Source: p.source, ID: projectID, Slug: slug, Name: strings.ToUpper(slug), Summary: "", Type: typ, Side: side,
		License: "MIT", PageURL: "", Downloads: 0, Archived: false, Distribution: nil,
		IconURL: "", Categories: nil,
	}
	data := content(filename)
	var r platform.Release
	r.Version = "1.0"
	r.File.Source, r.File.ProjectID, r.File.FileID, r.File.Filename = p.source, projectID, fileID, filename
	r.File.Size, r.File.Hashes = int64(len(data)), hashesOf(t, data)
	if p.source == model.Modrinth {
		r.File.URL = "https://cdn.modrinth.com/data/" + projectID + "/versions/" + fileID + "/" + filename
		r.File.Hashes.Fingerprint = 0
	}
	p.releases = append(p.releases, r)
	return r
}

func (p *fakePlatform) Name() model.Source { return p.source }

func (p *fakePlatform) Project(_ context.Context, ref string) (platform.Project, error) {
	return p.projects[ref], nil
}

func (p *fakePlatform) Projects(_ context.Context, ids []string) (map[string]platform.Project, error) {
	out := map[string]platform.Project{}
	for _, id := range ids {
		if found, ok := p.projects[id]; ok {
			out[id] = found
		}
	}
	return out, nil
}

func (p *fakePlatform) Search(context.Context, platform.Query) ([]platform.Project, error) {
	return nil, platform.ErrUnsupported
}

func (p *fakePlatform) Releases(context.Context, string, platform.Filter) ([]platform.Release, error) {
	return nil, platform.ErrUnsupported
}

func (p *fakePlatform) Release(_ context.Context, projectID, fileID string) (platform.Release, error) {
	for _, r := range p.releases {
		if r.File.ProjectID == projectID && r.File.FileID == fileID {
			return r, nil
		}
	}
	var none platform.Release
	return none, &model.Error{Code: model.CodeNotFound, Message: "no release " + fileID, Hint: "", Entries: nil, Err: nil}
}

func (p *fakePlatform) ByHash(_ context.Context, hashes []model.Hashes) (map[model.Hashes]platform.Release, error) {
	out := map[model.Hashes]platform.Release{}
	for _, h := range hashes {
		for _, r := range p.releases {
			if r.File.Hashes.SHA1 == h.SHA1 || h.SHA512 != "" && r.File.Hashes.SHA512 == h.SHA512 {
				out[h] = r
			}
		}
	}
	return out, nil
}

func (p *fakePlatform) Open(context.Context, model.FileRef) (io.ReadCloser, error) {
	return nil, platform.ErrUnsupported
}

type zipFile struct {
	name string
	data string
	mode os.FileMode
}

func makeZip(t testing.TB, files ...zipFile) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		var h zip.FileHeader
		h.Name, h.Method = f.name, zip.Deflate
		if f.mode != 0 {
			h.SetMode(f.mode)
		}
		w, err := zw.CreateHeader(&h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, f.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(t.TempDir(), "pack.zip")
	if err := os.WriteFile(name, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

func file(name, data string) zipFile { return zipFile{name: name, data: data, mode: 0} }

func readZip(t testing.TB, name string) map[string]string {
	t.Helper()
	zr, err := zip.OpenReader(name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	out := map[string]string{}
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Close()
		out[f.Name] = string(data)
	}
	return out
}

func zipModes(t testing.TB, name string) map[string]os.FileMode {
	t.Helper()
	zr, err := zip.OpenReader(name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	out := map[string]os.FileMode{}
	for _, f := range zr.File {
		out[f.Name] = f.Mode()
	}
	return out
}

func writeFiles(t testing.TB, root string, files map[string]string) {
	t.Helper()
	for name, data := range files {
		target := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func dependencyOn(projectID string) platform.Dependency {
	return platform.Dependency{Kind: platform.DependencyRequired, ProjectID: projectID, VersionID: ""}
}
