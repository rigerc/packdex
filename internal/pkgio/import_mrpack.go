package pkgio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

func (b *builder) mrpack(ctx context.Context) error {
	data, err := b.src.bytes("modrinth.index.json")
	if err != nil {
		return err
	}
	var index mrIndex
	if err := json.Unmarshal(data, &index); err != nil {
		e := invalid("modrinth.index.json is not valid")
		e.Err = err
		return e
	}
	if index.FormatVersion != 1 || index.Game != "minecraft" {
		return invalid("only formatVersion 1 Minecraft packs are supported")
	}
	for name := range index.Dependencies {
		if name != "minecraft" && !loader.Valid(name) {
			return invalid("the pack needs %s; only %s is supported", strconv.Quote(name), loader.Supported())
		}
	}
	if err := b.setVersions(index.Name, index.VersionID, index.Dependencies["minecraft"], index.Dependencies[model.LoaderNeoForge]); err != nil {
		return err
	}
	b.out.Manifest.Summary = truncate(index.Summary, 256)
	if err := b.indexFiles(ctx, index.Files); err != nil {
		return err
	}
	return b.overrides(ctx, []overrideDir{
		{prefix: "overrides", side: model.SideBoth},
		{prefix: "client-overrides", side: model.SideClient},
		{prefix: "server-overrides", side: model.SideServer},
	})
}

func (b *builder) indexFiles(ctx context.Context, files []mrFile) error {
	if len(files) > b.src.limits.Files {
		return invalid("the pack lists more than %d files", b.src.limits.Files)
	}
	slices.SortStableFunc(files, func(x, y mrFile) int { return strings.Compare(x.Path, y.Path) })
	keys := make([]model.Hashes, len(files))
	for i, f := range files {
		if err := model.CheckRelPath(f.Path); err != nil {
			return err
		}
		if len(f.Downloads) == 0 {
			return invalid("%s has no download address", f.Path)
		}
		sha1, sha512 := strings.ToLower(f.Hashes.SHA1), strings.ToLower(f.Hashes.SHA512)
		if !isDigest(sha1, 40) || !isDigest(sha512, 128) || f.FileSize <= 0 {
			return invalid("%s lacks a valid sha1, sha512 or size", f.Path)
		}
		files[i].Hashes = mrHashes{SHA1: sha1, SHA512: sha512}
		keys[i] = model.Hashes{SHA1: sha1, SHA512: sha512, Fingerprint: 0}
	}
	releases := map[model.Hashes]platform.Release{}
	if len(keys) > 0 {
		found, err := b.opts.Modrinth.ByHash(ctx, keys)
		if err != nil {
			return fmt.Errorf("look up files by hash: %w", err)
		}
		releases = found
	}
	var ids []string
	for _, r := range releases {
		ids = append(ids, r.File.ProjectID)
	}
	projects, err := lookupProjects(ctx, b.opts.Modrinth, ids)
	if err != nil {
		return err
	}
	for i, f := range files {
		release, found := releases[keys[i]]
		if err := b.indexFile(ctx, f, release, found, projects[release.File.ProjectID]); err != nil {
			return err
		}
	}
	return nil
}

func (b *builder) indexFile(ctx context.Context, f mrFile, release platform.Release, found bool, project platform.Project) error {
	var ref model.FileRef
	ref.Filename, ref.Size = path.Base(f.Path), f.FileSize
	ref.Hashes = model.Hashes{SHA1: f.Hashes.SHA1, SHA512: f.Hashes.SHA512, Fingerprint: 0}

	side, optional := envSide(f.Env)
	folder, rest, _ := strings.Cut(f.Path, "/")
	typ := model.Type("")
	for _, t := range model.Types() {
		if folder == t.Folder() && rest != "" && !strings.Contains(rest, "/") {
			typ = t
		}
	}
	if typ == "" || (found && project.Type != "" && project.Type != typ) {
		return b.download(ctx, f, ref, side)
	}

	var in incoming
	address := cdnAddress(f.Downloads)
	if address == "" && found {
		address = release.File.URL
	}
	if found && strings.HasPrefix(address, "https://cdn.modrinth.com/") {
		ref.Source, ref.ProjectID, ref.FileID, ref.URL = model.Modrinth, release.File.ProjectID, release.File.FileID, address
		slug := project.Slug
		if slug == "" {
			slug = stem(ref.Filename)
		}
		in = newIncoming(typ, slug, project.Name, release.Version, ref, project.Side, side)
		in.entry.License, in.deps = project.License, release.Dependencies
	} else {
		web, rule, err := webRef(f.Downloads[0], ref)
		if err != nil {
			return err
		}
		// Hashes in github and url records are sha512 only.
		web.Hashes.SHA1 = ""
		in = newIncoming(typ, stem(ref.Filename), "", web.Tag, web, "", side)
		rule.Side = in.rule.Side
		in.rule = rule
	}
	if optional {
		in.rule.Optional = true
	}
	_, err := b.add(in)
	return err
}

// download keeps a listed file that no entry can describe, such as a data pack.
func (b *builder) download(ctx context.Context, f mrFile, ref model.FileRef, side model.Side) error {
	if b.opts.Fetcher == nil {
		return invalid("%s is outside the mod and pack folders and cannot be downloaded", f.Path)
	}
	web, _, err := webRef(f.Downloads[0], ref)
	if err != nil {
		return err
	}
	web.Source = model.URL
	results, err := b.opts.Fetcher.FetchAll(ctx, map[string]model.FileRef{f.Path: web})
	if err != nil {
		return fmt.Errorf("download %s: %w", f.Path, err)
	}
	staged, err := b.stageCopy(results[f.Path].Path)
	if err != nil {
		return err
	}
	if side == "" {
		side = model.SideBoth
	}
	b.warn(f.Path + " cannot be an entry, so it was downloaded into files/")
	dir := overrideDir{prefix: "", side: side}
	return b.keep("files/"+dir.folder()+"/"+f.Path, staged)
}

func (b *builder) stageCopy(file string) (string, error) {
	staged := b.stagePath()
	in, err := os.Open(file) //nolint:gosec // a file of the verified cache
	if err != nil {
		return "", fmt.Errorf("copy download: %w", err)
	}
	defer func() { _ = in.Close() }()
	err = atomicFile(staged, func(w io.Writer) error {
		_, err := io.Copy(w, in)
		return err
	})
	return staged, err
}

func cdnAddress(downloads []string) string {
	for _, d := range downloads {
		if strings.HasPrefix(d, "https://cdn.modrinth.com/") {
			return encodeURL(d)
		}
	}
	return ""
}

// envSide maps env to a side ("" when absent) and whether the file is optional.
func envSide(env *mrEnv) (model.Side, bool) {
	if env == nil {
		return "", false
	}
	client, server := env.Client != "unsupported", env.Server != "unsupported"
	optional := env.Client != "required" && env.Server != "required" &&
		(env.Client == "optional" || env.Server == "optional")
	switch {
	case client && !server:
		return model.SideClient, optional
	case server && !client:
		return model.SideServer, optional
	default:
		return model.SideBoth, optional
	}
}

func isDigest(s string, length int) bool {
	return len(s) == length && strings.Trim(s, "0123456789abcdef") == ""
}
