package app

import (
	"context"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/model"
)

// Disclosure is a ModDex note such as telemetry or AI use.
type Disclosure struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// InPack says how the pack holds a project.
type InPack struct {
	Key       string        `json:"key"`
	Version   string        `json:"version"`
	Source    model.Source  `json:"source"`
	Pairing   model.Pairing `json:"pairing"`
	Requested bool          `json:"requested"`
}

// InfoResult is the data of packdex info. When ModDexAvailable is false,
// rating, disclosures and delisting are unknown, not absent.
type InfoResult struct {
	Name            string                  `json:"name"`
	Slug            string                  `json:"slug"`
	Type            model.Type              `json:"type"`
	Summary         string                  `json:"summary"`
	License         string                  `json:"license,omitempty"`
	Pages           map[model.Source]string `json:"pages"`
	Archived        bool                    `json:"archived"`
	Delisted        *bool                   `json:"delisted"`
	Rating          *Rating                 `json:"rating"`
	Disclosures     []Disclosure            `json:"disclosures"`
	ModDexAvailable bool                    `json:"moddex_available"`
	InPack          *InPack                 `json:"in_pack,omitempty"`
}

// Info describes a project named by a pack key or by anything add accepts that
// lives on a platform.
func (d *Deps) Info(ctx context.Context, dir, ref string) (InfoResult, error) {
	var out InfoResult
	pack, err := d.openIfClear(dir)
	if err != nil && model.CodeOf(err) != model.CodePackNotFound {
		return out, err
	}
	var id catalog.Identity
	key, known := "", false
	if pack != nil {
		if e, ok := pack.Lock.Entries[ref]; ok && e.Source.Counterpart() != "" {
			id, key, known = identityOf(ref, e), ref, true
		}
	}
	if !known {
		parsed, err := parseRef(dir, ref)
		if err != nil {
			return out, err
		}
		if parsed.kind != refPlatform {
			return out, usage("info describes Modrinth and CurseForge projects only", "Give a key, slug, ID or project page URL")
		}
		id, err = d.Catalog.Lookup(ctx, catalog.Ref{Source: parsed.source, Value: parsed.value, Type: parsed.typ})
		if err != nil {
			return out, err
		}
		if pack != nil {
			key = matchIdentity(pack.Lock, id)
		}
	}
	info, err := d.Catalog.Info(ctx, id)
	if err != nil {
		return out, err
	}
	out = InfoResult{
		Name: info.Identity.Name, Slug: info.Identity.Slug, Type: info.Identity.Type, Summary: info.Summary,
		License: info.License, Pages: info.PageURLs, Archived: info.Archived, Delisted: nil, Rating: nil,
		Disclosures: nil, ModDexAvailable: info.ModDexAvailable, InPack: nil,
	}
	if info.ModDexAvailable {
		out.Delisted, out.Rating = &info.Delisted, ratingOf(info.Rating)
		out.Disclosures = []Disclosure{}
		for _, x := range info.Disclosures {
			out.Disclosures = append(out.Disclosures, Disclosure{Kind: x.Kind, Text: x.Text})
		}
	}
	if key != "" {
		e := pack.Lock.Entries[key]
		out.InPack = &InPack{Key: key, Version: e.Version, Source: e.Source, Pairing: e.Pairing, Requested: e.Request != nil}
	}
	return out, nil
}
