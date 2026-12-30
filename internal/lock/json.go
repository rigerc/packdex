package lock

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// Version is the lock_version this package writes.
const Version = 3

// The structs below declare fields in byte order of their JSON names, which is
// the order the canonical form requires.

type lockJSON struct {
	Entries     map[string]entryJSON `json:"entries"`
	Loader      *loaderJSON          `json:"loader"`
	LockVersion int                  `json:"lock_version"`
	Minecraft   string               `json:"minecraft"`
}

type loaderJSON struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type entryJSON struct {
	Dependencies []string                     `json:"dependencies"`
	Files        filesJSON                    `json:"files"`
	License      *string                      `json:"license,omitempty"`
	Minecraft    *string                      `json:"minecraft,omitempty"`
	ModDexID     *int64                       `json:"moddex_id,omitempty"`
	Mods         map[string]string            `json:"mods,omitempty"`
	Name         string                       `json:"name"`
	NestedMods   map[string]string            `json:"nested_mods,omitzero"`
	Pairing      string                       `json:"pairing"`
	Request      *requestJSON                 `json:"request,omitempty"`
	Requirements map[string][]requirementJSON `json:"requirements,omitempty"`
	Side         string                       `json:"side"`
	Source       string                       `json:"source"`
	Type         string                       `json:"type"`
	Version      string                       `json:"version"`
}

type requirementJSON struct {
	Range *string `json:"range,omitempty"`
	Side  *string `json:"side,omitempty"`
}

type requestJSON struct {
	Asset              *string     `json:"asset,omitempty"`
	Channel            *string     `json:"channel,omitempty"`
	CurseForge         *projectRef `json:"curseforge,omitempty"`
	IgnoreDependencies []string    `json:"ignore_dependencies,omitempty"`
	Modrinth           *string     `json:"modrinth,omitempty"`
	Path               *string     `json:"path,omitempty"`
	Pin                *string     `json:"pin,omitempty"`
	Repo               *string     `json:"repo,omitempty"`
	SHA512             *string     `json:"sha512,omitempty"`
	Source             *string     `json:"source,omitempty"`
	Tag                *string     `json:"tag,omitempty"`
	URL                *string     `json:"url,omitempty"`
}

// projectRef is a CurseForge ID, written as an integer, or a slug.
type projectRef string

func (r projectRef) MarshalJSON() ([]byte, error) {
	if n, err := strconv.ParseInt(string(r), 10, 64); err == nil && n > 0 && strconv.FormatInt(n, 10) == string(r) {
		return []byte(r), nil
	}
	return marshal(string(r))
}

func (r *projectRef) UnmarshalJSON(data []byte) error {
	if bytes.HasPrefix(data, []byte(`"`)) {
		var s string
		err := json.Unmarshal(data, &s)
		*r = projectRef(s)
		return err
	}
	n, err := strconv.ParseInt(string(data), 10, 64)
	if err != nil || n < 1 {
		return errors.New("curseforge must be a project ID of at least 1 or a slug")
	}
	*r = projectRef(data)
	return nil
}

type filesJSON struct {
	CurseForge *curseForgeJSON `json:"curseforge,omitempty"`
	GitHub     *githubJSON     `json:"github,omitempty"`
	Local      *localJSON      `json:"local,omitempty"`
	Modrinth   *modrinthJSON   `json:"modrinth,omitempty"`
	URL        *urlJSON        `json:"url,omitempty"`
}

type modrinthJSON struct {
	Filename  string `json:"filename"`
	ProjectID string `json:"project_id"`
	SHA1      string `json:"sha1"`
	SHA512    string `json:"sha512"`
	Size      int64  `json:"size"`
	URL       string `json:"url"`
	VersionID string `json:"version_id"`
}

type curseForgeJSON struct {
	Distribution *bool   `json:"distribution,omitempty"`
	FileID       int64   `json:"file_id"`
	Filename     string  `json:"filename"`
	Fingerprint  uint32  `json:"fingerprint,omitempty"`
	ProjectID    int64   `json:"project_id"`
	SHA1         *string `json:"sha1,omitempty"`
	SHA512       *string `json:"sha512,omitempty"`
	Size         int64   `json:"size"`
}

type githubJSON struct {
	Filename string `json:"filename"`
	Repo     string `json:"repo"`
	SHA512   string `json:"sha512"`
	Size     int64  `json:"size"`
	Tag      string `json:"tag"`
	URL      string `json:"url"`
}

type urlJSON struct {
	Filename string `json:"filename"`
	SHA512   string `json:"sha512"`
	Size     int64  `json:"size"`
	URL      string `json:"url"`
}

type localJSON struct {
	Filename string `json:"filename"`
	Path     string `json:"path"`
	SHA512   string `json:"sha512"`
	Size     int64  `json:"size"`
}

// marshal encodes compactly without escaping <, > and &.
func marshal(v string) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), err
}

// checkKeys rejects what encoding/json would silently accept: duplicate keys,
// keys differing only in case from a field name, null, and trailing data.
func checkKeys(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	type frame struct {
		object bool
		modIDs bool // the keys are mod IDs, which are not field names
		key    bool // the next string is a key
		seen   []string
	}
	var stack []*frame
	values := 0
	for {
		token, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		var top *frame
		if len(stack) > 0 {
			top = stack[len(stack)-1]
		}
		if name, ok := token.(string); ok && top != nil && top.object && top.key {
			if !top.modIDs && (strings.ToLower(name) != name || strings.ContainsFunc(name, func(r rune) bool { return r > 127 })) {
				return fmt.Errorf("unknown field %q", name)
			}
			if slices.Contains(top.seen, name) {
				return fmt.Errorf("duplicate field %q", name)
			}
			top.seen, top.key = append(top.seen, name), false
			continue
		}
		switch token {
		case nil:
			return errors.New("null is not allowed; leave the field out")
		case json.Delim('}'), json.Delim(']'):
			stack = stack[:len(stack)-1]
			continue
		}
		// token starts a value.
		if top == nil {
			if values++; values > 1 {
				return errors.New("data after the lock object")
			}
		} else if top.object {
			top.key = true
		}
		if token == json.Delim('{') {
			// The document, entries and the entry are open around a field.
			field := len(stack) == 3 && slices.Contains([]string{"mods", "nested_mods", "requirements"}, last(top.seen))
			stack = append(stack, &frame{object: true, modIDs: field, key: true, seen: nil})
		} else if token == json.Delim('[') {
			stack = append(stack, &frame{object: false, modIDs: false, key: false, seen: nil})
		}
	}
}

func last(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return names[len(names)-1]
}
