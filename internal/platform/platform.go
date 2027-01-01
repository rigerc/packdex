// Package platform defines the interface to services that supply verifiable
// files. Implementations live in the modrinth, curseforge and github
// subpackages.
package platform

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/rigerc/packdex/internal/model"
)

// ErrUnsupported is returned by methods a platform cannot implement.
var ErrUnsupported = errors.New("not supported by this platform")

// Project describes a project on one platform.
type Project struct {
	Source       model.Source
	ID           string
	Slug         string
	Name         string
	Summary      string
	Type         model.Type
	Side         model.Side // detected; "" when the platform does not say
	License      string     // SPDX ID or LicenseRef-*; "" when unknown
	PageURL      string
	Downloads    int64
	Archived     bool
	Distribution *bool // CurseForge allowModDistribution; nil is unknown
	IconURL      string
	// Categories are Modrinth's, such as "technology", without loaders. Other
	// platforms and search results have none.
	Categories []string
}

// DependencyKind classifies a declared dependency.
type DependencyKind string

// Dependency kinds. Implementations drop every other kind.
const (
	DependencyRequired     DependencyKind = "required"
	DependencyOptional     DependencyKind = "optional"
	DependencyIncompatible DependencyKind = "incompatible"
)

// Dependency is a relation declared by a release, in the platform's own IDs.
type Dependency struct {
	Kind      DependencyKind
	ProjectID string // may be empty when only VersionID is known
	VersionID string // set when an exact version is named
}

// Release is one version of a project with its primary file.
type Release struct {
	File         model.FileRef
	Name         string
	Version      string // version number as shown to people
	Channel      model.Channel
	Published    time.Time
	Minecraft    []string
	Loaders      []string // lowercase
	Dependencies []Dependency
}

// Filter restricts Releases. Zero fields do not filter. Loaders is ignored for
// resource packs and shaders by leaving it empty.
type Filter struct {
	Minecraft string
	Loaders   []string
}

// Query is a platform search.
type Query struct {
	Text      string
	Type      model.Type
	Minecraft string
	Loader    string
	Limit     int
	Source    model.Source
}

// Needs names what is about to be asked of a platform one by one.
type Needs struct {
	Projects []string // IDs or slugs
	Releases []string // version IDs
	Hashes   []model.Hashes
	Newest   []NewestQuery
}

// NewestQuery asks for the newest release of a project that a pack can use.
type NewestQuery struct {
	Project string // ID or slug
	// SHA512 of any file of the project, such as the locked one. "" is unknown.
	SHA512  string
	Filter  Filter // Loaders are in order of preference
	Channel model.Channel
}

// Warmer is a Platform that can fetch many answers in a few requests and keep
// them for the calls that follow.
type Warmer interface {
	Warm(ctx context.Context, n Needs)
	// Newest returns the answer to a NewestQuery that Warm was given. It is false
	// when that is not known, which does not mean that there is no release.
	Newest(projectID string, f Filter, channel model.Channel) (Release, bool)
}

// Warm lets p fetch n in bulk if it can. It changes no result, only how many
// requests it takes.
func Warm(ctx context.Context, p Platform, n Needs) {
	if w, ok := p.(Warmer); ok {
		w.Warm(ctx, n)
	}
}

// NeedsOf is what is about to be asked of each platform.
type NeedsOf map[model.Source]*Needs

// On returns the needs of one platform, to add to.
func (n NeedsOf) On(source model.Source) *Needs {
	if n[source] == nil {
		n[source] = &Needs{Projects: nil, Releases: nil, Hashes: nil, Newest: nil}
	}
	return n[source]
}

// Warm lets each platform fetch its needs in bulk if it can.
func (n NeedsOf) Warm(ctx context.Context, platforms map[model.Source]Platform) {
	for _, source := range []model.Source{model.Modrinth, model.CurseForge} {
		if needs := n[source]; needs != nil {
			Warm(ctx, platforms[source], *needs)
		}
	}
}

// Newest returns the newest release that Warm found, if p can and did.
func Newest(p Platform, projectID string, f Filter, channel model.Channel) (Release, bool) {
	if w, ok := p.(Warmer); ok {
		return w.Newest(projectID, f, channel)
	}
	return Release{}, false
}

// Platform can supply a file that can be verified. Errors are *model.Error
// where a code applies: CodeNotFound, CodeNetwork, CodePlatform,
// CodeRateLimited, CodeUnauthorized, CodeKeyMissing, CodeManualDownload.
type Platform interface {
	Name() model.Source
	// Project accepts an ID or slug.
	Project(ctx context.Context, ref string) (Project, error)
	// Projects omits unknown IDs from the result.
	Projects(ctx context.Context, ids []string) (map[string]Project, error)
	Search(ctx context.Context, q Query) ([]Project, error)
	// Releases returns every matching release, all pages, newest first.
	Releases(ctx context.Context, projectID string, f Filter) ([]Release, error)
	// Release returns one release by its version or file ID.
	Release(ctx context.Context, projectID, fileID string) (Release, error)
	// ByHash is keyed by the exact input value and omits misses. Modrinth
	// matches SHA512 then SHA1; CurseForge matches Fingerprint.
	ByHash(ctx context.Context, h []model.Hashes) (map[model.Hashes]Release, error)
	// Open starts the download. The caller verifies the content.
	Open(ctx context.Context, f model.FileRef) (io.ReadCloser, error)
}
