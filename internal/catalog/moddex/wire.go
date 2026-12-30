package moddex

import (
	"strconv"
	"time"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/model"
)

// The wire types hold only the fields packdex reads. wireProject covers the
// summary, list and detail shapes, which extend each other.
type wireProject struct {
	ID         int64         `json:"id"`
	Name       string        `json:"name"`
	Slug       string        `json:"slug"`
	Type       string        `json:"type"`
	Available  *bool         `json:"available"`
	Summary    string        `json:"summary"`
	LogoURL    string        `json:"logo_url"`
	CurseForge *wireCFList   `json:"curseforge"`
	Modrinth   *wireModrinth `json:"modrinth"`
	Rating     *struct {
		Average *float64 `json:"average"`
		Count   int      `json:"count"`
	} `json:"rating"`
	Links struct {
		Web     string `json:"web"`
		Reviews string `json:"reviews"`
	} `json:"links"`
	License *struct {
		Name string `json:"name"`
	} `json:"license"`
	About *struct {
		Disclosures []struct {
			Kind  string `json:"kind"`
			Label string `json:"label"`
			Note  string `json:"note"`
		} `json:"disclosures"`
		Archived *struct {
			Source string `json:"source"`
		} `json:"archived"`
	} `json:"about"`
	Sources []wireSource `json:"sources"`
}

type wireListing struct {
	Slug       string  `json:"slug"`
	URL        string  `json:"url"`
	DelistedAt *string `json:"delisted_at"`
}

type wireCFList struct {
	ID int64 `json:"id"`
	wireListing
}

type wireModrinth struct {
	ID string `json:"id"`
	wireListing
}

type wireSource struct {
	Platform   string `json:"platform"`
	PlatformID string `json:"platform_id"`
	Loaders    []struct {
		Slug string `json:"slug"`
	} `json:"loaders"`
}

// identity converts p. The slug is the one on the platform the user named,
// else Modrinth's, CurseForge's, then ModDex's own.
func (p wireProject) identity(named model.Source) catalog.Identity {
	id := catalog.Identity{ModDexID: p.ID, Name: p.Name}
	var mr, cf string
	if p.Modrinth != nil {
		id.ModrinthID, mr = p.Modrinth.ID, p.Modrinth.Slug
	}
	if p.CurseForge != nil && p.CurseForge.ID > 0 {
		id.CurseForgeID, cf = strconv.FormatInt(p.CurseForge.ID, 10), p.CurseForge.Slug
	}
	slugs := []string{mr, cf, p.Slug}
	if named == model.CurseForge {
		slugs = []string{cf, mr, p.Slug}
	}
	for _, slug := range slugs {
		if slug != "" {
			id.Slug = slug
			break
		}
	}
	if p.Type == string(model.TypeMod) {
		id.Type = model.TypeMod
	}
	return id
}

// rating is nil for an unrated project, so it is never shown as zero.
func (p wireProject) rating() *catalog.Rating {
	if p.Rating == nil || p.Rating.Average == nil {
		return nil
	}
	link := p.Links.Reviews
	if link == "" {
		link = p.Links.Web
	}
	return &catalog.Rating{Score: *p.Rating.Average, Count: p.Rating.Count, URL: link}
}

func (p wireProject) info(named model.Source) catalog.Info {
	info := catalog.Info{
		Identity:        p.identity(named),
		Summary:         p.Summary,
		License:         "",
		PageURLs:        map[model.Source]string{},
		IconURL:         p.LogoURL,
		Archived:        false,
		Delisted:        p.Available != nil && !*p.Available,
		Rating:          p.rating(),
		Disclosures:     nil,
		ModDexAvailable: true,
	}
	listings := map[model.Source]*wireListing{}
	if p.Modrinth != nil {
		listings[model.Modrinth] = &p.Modrinth.wireListing
	}
	if p.CurseForge != nil {
		listings[model.CurseForge] = &p.CurseForge.wireListing
	}
	for source, listing := range listings {
		if listing.URL != "" {
			info.PageURLs[source] = listing.URL
		}
		info.Delisted = info.Delisted || listing.DelistedAt != nil
	}
	if p.License != nil {
		info.License = p.License.Name
	}
	if p.About != nil {
		info.Archived = p.About.Archived != nil
		for _, d := range p.About.Disclosures {
			text := d.Label
			if d.Note != "" {
				text += ": " + d.Note
			}
			info.Disclosures = append(info.Disclosures, catalog.Disclosure{Kind: d.Kind, Text: text})
		}
	}
	return info
}

type wireFile struct {
	Platform          string    `json:"platform"`
	CurseForgeFileID  string    `json:"curseforge_file_id"`
	ModrinthVersionID string    `json:"modrinth_version_id"`
	SHA1              string    `json:"sha1"`
	DisplayName       string    `json:"display_name"`
	VersionNumber     string    `json:"version_number"`
	ReleaseType       string    `json:"release_type"`
	Minecraft         []string  `json:"minecraft_versions"`
	Loaders           []string  `json:"loaders"`
	FileName          string    `json:"file_name"`
	FileSize          int64     `json:"file_size"`
	Released          time.Time `json:"released_at"`
}

type wireMeta struct {
	LastPage  int      `json:"last_page"`
	Platform  string   `json:"platform"`
	Platforms []string `json:"platforms"`
}

type wireDependency struct {
	RelationType string       `json:"relation_type"`
	Name         string       `json:"name"`
	CurseForgeID int64        `json:"curseforge_id"`
	ModrinthID   string       `json:"modrinth_id"`
	Project      *wireProject `json:"project"`
}
