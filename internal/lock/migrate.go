package lock

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// fromVersion1 rewrites a version 1 lock as version 2. That one listed mod IDs
// without versions and ranges without a side, and said nothing about nested
// jars, so its entries count as not read in full.
func fromVersion1(data []byte) ([]byte, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	var entries map[string]map[string]json.RawMessage
	if raw, ok := doc["entries"]; ok {
		if err := json.Unmarshal(raw, &entries); err != nil {
			return nil, err
		}
		for key, e := range entries {
			if err := migrateEntry(e); err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
		}
		out, err := json.Marshal(entries)
		if err != nil {
			return nil, err
		}
		doc["entries"] = out
	}
	doc["lock_version"] = json.RawMessage("2")
	return json.Marshal(doc)
}

// fromVersion2 only changes the number: version 3 added the optional minecraft
// of an entry, and without one the file is for the pack's version.
func fromVersion2(data []byte) ([]byte, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	var entries map[string]map[string]json.RawMessage
	if raw, ok := doc["entries"]; ok {
		if err := json.Unmarshal(raw, &entries); err != nil {
			return nil, err
		}
	}
	for key, e := range entries {
		if _, ok := e["minecraft"]; ok {
			return nil, fmt.Errorf("%s: unknown field \"minecraft\"", key)
		}
	}
	doc["lock_version"] = json.RawMessage("3")
	return json.Marshal(doc)
}

func migrateEntry(e map[string]json.RawMessage) error {
	for _, field := range []string{"mods", "nested_mods"} {
		if _, ok := e[field]; ok {
			return fmt.Errorf("unknown field %q", field)
		}
	}
	if raw, ok := e["mod_ids"]; ok {
		var ids []string
		if err := json.Unmarshal(raw, &ids); err != nil {
			return err
		}
		mods := map[string]string{}
		for _, id := range ids {
			mods[id] = ""
		}
		if len(mods) != len(ids) {
			return errors.New("mod_ids must be distinct")
		}
		out, err := json.Marshal(mods)
		if err != nil {
			return err
		}
		delete(e, "mod_ids")
		e["mods"] = out
	}
	if raw, ok := e["requirements"]; ok {
		var ranges map[string][]string
		if err := json.Unmarshal(raw, &ranges); err != nil {
			return err
		}
		requirements := map[string][]requirementJSON{}
		for id, texts := range ranges {
			requirements[id] = []requirementJSON{}
			for _, text := range texts {
				requirements[id] = append(requirements[id], requirementJSON{Range: &text, Side: nil})
			}
		}
		out, err := json.Marshal(requirements)
		if err != nil {
			return err
		}
		e["requirements"] = out
	}
	return nil
}

// upgrade brings an older lock to the current version, in memory.
func upgrade(data []byte, version float64) ([]byte, error) {
	switch version {
	case Version:
		return data, nil
	case 1:
		out, err := fromVersion1(bytes.Clone(data))
		if err != nil {
			return nil, err
		}
		return fromVersion2(out)
	case 2:
		return fromVersion2(data)
	default:
		return nil, fmt.Errorf("lock_version must be 1 to %d", Version)
	}
}
