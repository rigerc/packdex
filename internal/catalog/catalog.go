// Package catalog defines the interface that finds and describes projects. A
// catalog never supplies downloads. The moddex and direct subpackages implement
// it, and Auto falls back from the first to the second.
package catalog

import (
	"context"
	"time"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// Ref is what a user typed, already split. Exactly one of ID/slug (Value) is
// used. Source is "" when the user did not name a platform.
type Ref struct {
	Source model.Source
	Value  string
	Type   model.Type // "" when unknown
}

// Identity is one project's IDs across services. Empty or zero is unknown.
type Identity struct {
	ModDexID     int64
	ModrinthID   string
	CurseForgeID string
	Slug         string
	Name         string
	Type         model.Type
}

// ID returns the project ID on source s.
func (i Identity) ID(s model.Source) string {
	switch s {
	case model.Modrinth:
		return i.ModrinthID
	case model.CurseForge:
		return i.CurseForgeID
	default:
		return ""
	}
}

// Rating is a ModDex review summary. It is never stored in the lock.
type Rating struct {
	Score float64
	Count int
	URL   string // link shown with "Reviews from ModDex"
}

// Hit is a search result.
type Hit struct {
	Identity Identity
	Summary  string
	From     []string // "moddex", "modrinth", "curseforge"
	PageURL  string
	Rating   *Rating
	// IconURL is the project's icon on its platform, and Downloads how often it
	// was downloaded. Both are zero when the catalog does not know them.
	IconURL   string
	Downloads int64
}

// Disclosure is a ModDex note such as telemetry or AI use.
type Disclosure struct {
	Kind string
	Text string
}

// Info is a detailed description.
type Info struct {
	Identity    Identity
	Summary     string
	License     string
	PageURLs    map[model.Source]string
	IconURL     string
	Archived    bool
	Delisted    bool
	Rating      *Rating // nil: unavailable
	Disclosures []Disclosure
	// ModDexAvailable is false when the ModDex-only fields are unavailable.
	ModDexAvailable bool
}

// Candidate is a file that may be the counterpart of another.
type Candidate struct {
	File      model.FileRef
	Version   string
	Published time.Time
}

// Candidates is a possibly incomplete list. When Complete is false, pairing
// must yield pending rather than none.
type Candidates struct {
	Items    []Candidate
	Complete bool
}

// Catalog finds and describes projects. Lookup reports several matches as
// CodeAmbiguous and none as CodeNotFound.
type Catalog interface {
	Name() string
	Search(ctx context.Context, q platform.Query) ([]Hit, error)
	Lookup(ctx context.Context, ref Ref) (Identity, error)
	// Counterparts lists the files identity id has on platform on.
	Counterparts(ctx context.Context, id Identity, on model.Source, f platform.Filter) (Candidates, error)
	Info(ctx context.Context, id Identity) (Info, error)
}
