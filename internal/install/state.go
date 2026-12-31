package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

// StateVersion is the state format this build writes.
const StateVersion = 2

// Origin types.
const (
	OriginGit     = "git"
	OriginFolder  = "folder"
	OriginArchive = "archive" // since version 2
)

// State is the content of .packdex/state.json: what packdex installed.
type State struct {
	Side      model.Side
	Pack      PackInfo
	Minecraft string
	Loader    model.Loader
	Files     map[string]FileState // keyed by game folder path
}

// PackInfo describes the installed pack.
type PackInfo struct {
	Name    string
	Version string
	Origin  Origin
}

// Origin says where the pack came from. URL, Ref and Commit belong to git;
// Path to folder and archive.
type Origin struct {
	Type   string
	URL    string
	Ref    string
	Commit string
	Path   string
}

// FileState is what packdex last wrote, or wanted, at one path.
type FileState struct {
	SHA512 string
	Size   int64
	From   From
}

// From names the source of a file: exactly one field is set.
type From struct {
	Entry string // manifest or lock key
	File  string // pack path below files/, such as files/common/a.toml
}

// The wire types list their fields in byte order of their names, which gives
// the sorted keys the canonical form needs.
type wireState struct {
	Files     map[string]wireFile `json:"files"`
	Loader    wireLoader          `json:"loader"`
	Minecraft string              `json:"minecraft"`
	Pack      wirePack            `json:"pack"`
	Side      model.Side          `json:"side"`
	Version   int                 `json:"state_version"`
}

type wireFile struct {
	From   wireFrom `json:"from"`
	SHA512 string   `json:"sha512"`
	Size   int64    `json:"size"`
}

type wireFrom struct {
	Entry string `json:"entry,omitempty"`
	File  string `json:"file,omitempty"`
}

type wireLoader struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type wirePack struct {
	Name    string     `json:"name"`
	Origin  wireOrigin `json:"origin"`
	Version string     `json:"version"`
}

type wireOrigin struct {
	Commit string `json:"commit,omitempty"`
	Path   string `json:"path,omitempty"`
	Ref    string `json:"ref,omitempty"`
	Type   string `json:"type"`
	URL    string `json:"url,omitempty"`
}

var (
	sha512Pattern    = regexp.MustCompile(`^[0-9a-f]{128}$`)
	commitPattern    = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
	minecraftPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+){1,2}$`)
)

// EncodeState writes the canonical form: the rules of SPEC section 3.1. Any
// credential in a Git URL is removed.
func EncodeState(s State) ([]byte, error) {
	s.Pack.Origin.URL = StripCredentials(s.Pack.Origin.URL)
	if err := validateState(s); err != nil {
		return nil, err
	}
	w := wireState{
		Files:     make(map[string]wireFile, len(s.Files)),
		Loader:    wireLoader{Name: s.Loader.Name, Version: s.Loader.Version},
		Minecraft: s.Minecraft,
		Pack: wirePack{Name: s.Pack.Name, Version: s.Pack.Version, Origin: wireOrigin{
			Commit: s.Pack.Origin.Commit, Path: s.Pack.Origin.Path, Ref: s.Pack.Origin.Ref,
			Type: s.Pack.Origin.Type, URL: s.Pack.Origin.URL,
		}},
		Side:    s.Side,
		Version: StateVersion,
	}
	for p, f := range s.Files {
		w.Files[p] = wireFile{From: wireFrom{Entry: f.From.Entry, File: f.From.File}, SHA512: f.SHA512, Size: f.Size}
	}
	return encodeJSON(w)
}

func encodeJSON[T any](v T) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, fail(model.CodeInternal, "", err, "cannot encode JSON")
	}
	return buf.Bytes(), nil
}

// ParseState strictly reads a state file. A newer format is CodeFormatTooNew.
func ParseState(data []byte) (State, error) {
	var head struct {
		Version int `json:"state_version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return State{}, invalidState(err, "state.json is not valid JSON")
	}
	if head.Version > StateVersion {
		return State{}, fail(model.CodeFormatTooNew, "Upgrade packdex", nil,
			"state.json has version %d, newer than this packdex knows", head.Version)
	}
	var w wireState
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&w); err != nil {
		return State{}, invalidState(err, "state.json has an unexpected shape")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return State{}, invalidState(nil, "state.json has data after the object")
	}
	if w.Version < 1 || !sameShape(data, w) {
		return State{}, invalidState(nil, "state.json has missing, null, misspelled or repeated fields")
	}
	if w.Version < 2 && w.Pack.Origin.Type == OriginArchive {
		return State{}, invalidState(nil, "state.json has an origin that its version does not know")
	}
	s := State{
		Side: w.Side,
		Pack: PackInfo{Name: w.Pack.Name, Version: w.Pack.Version, Origin: Origin{
			Type: w.Pack.Origin.Type, URL: w.Pack.Origin.URL, Ref: w.Pack.Origin.Ref,
			Commit: w.Pack.Origin.Commit, Path: w.Pack.Origin.Path,
		}},
		Minecraft: w.Minecraft,
		Loader:    model.Loader{Name: w.Loader.Name, Version: w.Loader.Version},
		Files:     make(map[string]FileState, len(w.Files)),
	}
	for p, f := range w.Files {
		s.Files[p] = FileState{SHA512: f.SHA512, Size: f.Size, From: From{Entry: f.From.Entry, File: f.From.File}}
	}
	return s, validateState(s)
}

// sameShape catches what encoding/json lets through: absent or null fields,
// keys in the wrong case and repeated keys.
func sameShape(data []byte, w wireState) bool {
	again, err := json.Marshal(w)
	if err != nil {
		return false
	}
	want, ok := normalise(data)
	got, again2 := normalise(again)
	return ok && again2 && bytes.Equal(want, got) && countKeys(data) == countKeys(again)
}

// normalise rewrites JSON with sorted keys and no spacing.
func normalise(data []byte) ([]byte, bool) {
	var v any
	if json.Unmarshal(data, &v) != nil {
		return nil, false
	}
	out, err := json.Marshal(v)
	return out, err == nil
}

// countKeys counts string tokens, which differs when a key is repeated.
func countKeys(data []byte) int {
	dec := json.NewDecoder(bytes.NewReader(data))
	n := 0
	for {
		token, err := dec.Token()
		if err != nil {
			return n
		}
		if _, ok := token.(string); ok {
			n++
		}
	}
}

func invalidState(cause error, message string) error {
	return fail(model.CodeStateInvalid,
		"Restore .packdex/state.json, or remove it to treat every file as not installed by packdex", cause, "%s", message)
}

func validateState(s State) error {
	o := s.Pack.Origin
	git := o.Type == OriginGit && o.URL != "" && commitPattern.MatchString(o.Commit) && o.Path == ""
	local := (o.Type == OriginFolder || o.Type == OriginArchive) && o.Path != "" && o.URL == "" && o.Ref == "" && o.Commit == ""
	okLoader := loader.Valid(s.Loader.Name)
	switch {
	case s.Side != model.SideClient && s.Side != model.SideServer:
		return invalidState(nil, "state has no client or server side")
	case s.Pack.Name == "" || s.Pack.Version == "":
		return invalidState(nil, "state has no pack name or version")
	case !git && !local:
		return invalidState(nil, "state has an incomplete pack origin")
	case o.Type == OriginGit && StripCredentials(o.URL) != o.URL:
		return invalidState(nil, "state has a Git URL with credentials")
	case !minecraftPattern.MatchString(s.Minecraft) || !okLoader || s.Loader.Version == "":
		return invalidState(nil, "state has no valid Minecraft and loader version")
	}
	seen := make(map[string]bool, len(s.Files))
	for _, p := range slices.Sorted(maps.Keys(s.Files)) {
		f := s.Files[p]
		if err := checkPath(p); err != nil {
			return err
		}
		fold := model.FoldPath(p)
		if seen[fold] {
			return invalidState(nil, "state lists "+p+" twice")
		}
		seen[fold] = true
		if !sha512Pattern.MatchString(f.SHA512) || f.Size < 0 {
			return invalidState(nil, "state has a bad hash or size for "+p)
		}
		switch {
		case f.From.Entry != "" && f.From.File == "" && model.ValidKey(f.From.Entry):
		case f.From.File != "" && f.From.Entry == "" && model.CheckRelPath(f.From.File) == nil:
		default:
			return invalidState(nil, "state has a bad origin for "+p)
		}
	}
	return nil
}

// checkPath is model.CheckRelPath plus a guard for packdex's own folder, which
// must hold whatever the model accepts.
func checkPath(p string) error {
	if err := model.CheckRelPath(p); err != nil {
		return err
	}
	first, _, _ := strings.Cut(p, "/")
	if strings.EqualFold(first, metaDir) {
		return fail(model.CodeUnsafePath, "", nil, "%q is inside %s", p, metaDir)
	}
	return nil
}

// ReadState reads <game>/.packdex/state.json. found is false when there is none.
func ReadState(gameDir string) (s State, found bool, err error) {
	path := filepath.Join(gameDir, metaDir, stateName)
	data, err := os.ReadFile(path) //nolint:gosec // inside the game folder the user chose
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, ioFail(err, "cannot read %s", path)
	}
	s, err = ParseState(data)
	return s, err == nil, err
}

// StripCredentials removes secrets from a Git remote: the user name and
// password of http(s) URLs, their query and fragment, and any password of other
// URLs. The user name of an ssh remote is an account name and stays.
func StripCredentials(remote string) string {
	if !strings.Contains(remote, "://") {
		return remote // a path or scp-like user@host:path, which holds no password
	}
	u, err := url.Parse(remote)
	if err != nil {
		return userinfoPattern.ReplaceAllString(remote, "://")
	}
	if u.Opaque != "" {
		return userinfoPattern.ReplaceAllString(remote, "://")
	}
	switch {
	case u.Scheme == "http" || u.Scheme == "https":
		u.User, u.RawQuery, u.Fragment, u.ForceQuery = nil, "", "", false
	case u.User != nil:
		if _, secret := u.User.Password(); secret {
			u.User = url.User(u.User.Username())
		}
	}
	return u.String()
}

var userinfoPattern = regexp.MustCompile(`://[^/\s]*@`)
