package lock

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// fieldError keeps the unsafe_path code of a path problem.
func fieldError(key, where string, err error) *model.Error {
	out := invalid(fmt.Sprintf("%s: %s: %s", key, where, err), key)
	if model.CodeOf(err) == model.CodeUnsafePath {
		out.Code = model.CodeUnsafePath
	}
	return out
}

func checkPack(l *Lock) error {
	if err := model.CheckMinecraft(l.Minecraft); err != nil {
		return invalid(err.Error())
	}
	if !loader.Valid(l.Loader.Name) || l.Loader.Version == "" {
		return invalid("loader must be " + loader.Names() + " with a version")
	}
	return nil
}

func unique[T comparable](values []T, ok func(T) bool) bool {
	for i, v := range values {
		if !ok(v) || slices.Contains(values[:i], v) {
			return false
		}
	}
	return true
}

func validModID(id string) bool {
	return id != "" && len(id) <= 64 && !strings.ContainsFunc(id, func(r rune) bool {
		return r > 127 || !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("_.-", r)
	})
}

func validMods(mods map[string]string) bool {
	for id, version := range mods {
		if !validModID(id) || strings.ContainsFunc(version, unicode.IsControl) {
			return false
		}
	}
	return true
}

// checkEntry applies the shape rules of the lock schema to one entry.
func checkEntry(key string, e Entry) error {
	fail := func(message string) error { return invalid(key+": "+message, key) }
	switch {
	case !model.ValidKey(key):
		return fail("not a valid key")
	case !slices.Contains(model.Types(), e.Type):
		return fail("unknown type " + strconv.Quote(string(e.Type)))
	case e.Name == "" || e.Version == "":
		return fail("name and version are required")
	case e.Side != model.SideBoth && e.Side != model.SideClient && e.Side != model.SideServer:
		return fail("side must be both, client or server")
	case !unique(e.Dependencies, model.ValidKey):
		return fail("dependencies must be distinct keys")
	case !validMods(e.Mods) || !validMods(e.NestedMods):
		return fail("mods and nested_mods must map mod ids to versions")
	case e.Minecraft != "" && !model.IsMinecraftVersion(e.Minecraft):
		return fail("minecraft must be a release version")
	case e.ModDexID < 0:
		return fail("moddex_id must be at least 1")
	}
	for _, id := range slices.Sorted(maps.Keys(e.Requirements)) {
		if !validModID(id) {
			return fail("requirements holds the mod id " + strconv.Quote(id))
		}
		if len(e.Requirements[id]) == 0 {
			return fail("requirements of " + id + " is empty")
		}
		if !unique(e.Requirements[id], func(r model.Requirement) bool { return !strings.ContainsFunc(r.Range, unicode.IsControl) }) {
			return fail("requirements of " + id + " must be distinct and printable")
		}
	}
	for _, source := range slices.Sorted(maps.Keys(e.Files)) {
		if err := checkFile(source, e.Files[source]); err != nil {
			return fieldError(key, "files."+string(source), err)
		}
	}
	if _, ok := e.Files[e.Source]; !ok {
		return fail("no file record for source " + strconv.Quote(string(e.Source)))
	}
	_, mr := e.Files[model.Modrinth]
	_, cf := e.Files[model.CurseForge]
	switch {
	case e.Pairing.Strength() == 0 && e.Pairing != model.PairPending:
		return fail("unknown pairing " + strconv.Quote(string(e.Pairing)))
	case e.Pairing.Paired() && (!mr || !cf):
		return fail("pairing " + string(e.Pairing) + " needs both a modrinth and a curseforge record")
	case !e.Pairing.Paired() && mr && cf:
		return fail("pairing " + string(e.Pairing) + " cannot have both platform records")
	}
	return nil
}

func isHex(s string, n int) bool { return len(s) == n && strings.Trim(s, "0123456789abcdef") == "" }

func isID(s string) bool {
	return len(s) == 8 && !strings.ContainsFunc(s, func(r rune) bool {
		return r > 127 || !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func positive(s string) bool {
	n, err := strconv.ParseInt(s, 10, 64)
	return err == nil && n > 0
}

// underHost reports whether u is below the given https prefix, without spaces.
func underHost(u, prefix string) bool {
	return strings.HasPrefix(u, prefix) && len(u) > len(prefix) && !strings.ContainsFunc(u, unicode.IsSpace)
}

// checkFile checks one record. Messages never quote URLs.
func checkFile(source model.Source, f model.FileRef) error {
	if f.Source != "" && f.Source != source {
		return fmt.Errorf("record says source %q", f.Source)
	}
	if err := model.CheckFilename(f.Filename); err != nil {
		return err
	}
	if f.Size < 1 {
		return fmt.Errorf("size must be at least 1")
	}
	sha1, sha512 := isHex(f.Hashes.SHA1, 40), isHex(f.Hashes.SHA512, 128)
	if f.Hashes.SHA1 != "" && !sha1 || f.Hashes.SHA512 != "" && !sha512 {
		return fmt.Errorf("hashes must be lowercase hex of the right length")
	}
	ok := false
	switch source {
	case model.Modrinth:
		ok = isID(f.ProjectID) && isID(f.FileID) && sha1 && sha512 && underHost(f.URL, "https://cdn.modrinth.com/")
	case model.CurseForge:
		ok = positive(f.ProjectID) && positive(f.FileID)
	case model.GitHub:
		ok = manifest.CheckField("repo", f.Repo) == nil && f.Tag != "" && sha512 && underHost(f.URL, "https://github.com/")
	case model.URL:
		ok = manifest.CheckField("url", f.URL) == nil && sha512
	case model.Local:
		if err := manifest.CheckField("path", f.Path); err != nil {
			return err
		}
		ok = sha512
	default:
		return fmt.Errorf("unknown source")
	}
	if !ok {
		return fmt.Errorf("a required field is missing or malformed")
	}
	return nil
}

// Validate applies the "invalid" rules of SPEC section 3.5. m may be nil.
func Validate(l *Lock, m *manifest.Manifest) error {
	if err := checkPack(l); err != nil {
		return err
	}
	// Parse lets this through, so that a lock written before packdex checked it
	// is stale, and keeps its entries, once packdex.toml is corrected.
	if err := loader.CheckLine(l.Loader.Name, l.Minecraft, l.Loader.Version); err != nil {
		return invalid(err.Error())
	}
	keys := slices.Sorted(maps.Keys(l.Entries))
	for _, key := range keys {
		e := l.Entries[key]
		if err := checkEntry(key, e); err != nil {
			return err
		}
		if e.Source == model.CurseForge && e.File().Hashes.SHA512 == "" {
			return invalid(key+": a CurseForge entry needs the sha512 of its download", key)
		}
		for _, d := range e.Dependencies {
			if _, ok := l.Entries[d]; !ok {
				return invalid(fmt.Sprintf("%s depends on %s, which is not in the lock", key, d), key, d)
			}
		}
	}
	needed := reachable(l)
	for _, key := range keys {
		if !needed[key] {
			return invalid(key+" was not requested and nothing requested depends on it", key)
		}
	}
	return collisions(l, m, keys)
}

// collisions finds entries that would share a path or mod ID on some side.
func collisions(l *Lock, m *manifest.Manifest, keys []string) error {
	type owner struct {
		key  string
		side model.Side
	}
	paths, mods := map[string][]owner{}, map[string][]owner{}
	claim := func(taken map[string][]owner, name string, who owner) (string, bool) {
		for _, other := range taken[name] {
			if other.key != who.key && (other.side == model.SideBoth || who.side == model.SideBoth || other.side == who.side) {
				return other.key, false
			}
		}
		taken[name] = append(taken[name], who)
		return "", true
	}
	for _, key := range keys {
		e := l.Entries[key]
		var override manifest.Entry
		if m != nil {
			override, _, _ = m.Find(key)
		}
		who := owner{key: key, side: e.EffectiveSide(override)}
		if other, ok := claim(paths, model.FoldPath(e.Path()), who); !ok {
			return invalid(fmt.Sprintf("%s and %s both install %s", other, key, e.Path()), other, key)
		}
		if !override.StartsOn() {
			continue
		}
		for _, id := range slices.Sorted(maps.Keys(e.Mods)) {
			if other, ok := claim(mods, id, who); !ok {
				return invalid(fmt.Sprintf("%s and %s both contain the mod %q", other, key, id), other, key)
			}
		}
	}
	return nil
}

// reachable marks entries that are requested or needed by a requested one, so
// a cycle of dependencies cannot keep itself alive.
func reachable(l *Lock) map[string]bool {
	seen := map[string]bool{}
	var visit func(string)
	visit = func(key string) {
		e, ok := l.Entries[key]
		if !ok || seen[key] {
			return
		}
		seen[key] = true
		for _, d := range e.Dependencies {
			visit(d)
		}
	}
	for key, e := range l.Entries {
		if e.Request != nil {
			visit(key)
		}
	}
	return seen
}

// Prune removes entries without a request that nothing needs, and returns
// their sorted keys.
func Prune(l *Lock) []string {
	needed := reachable(l)
	var removed []string
	for _, key := range slices.Sorted(maps.Keys(l.Entries)) {
		if !needed[key] {
			delete(l.Entries, key)
			removed = append(removed, key)
		}
	}
	return removed
}

// Staleness lists the differences that make the lock stale.
type Staleness struct {
	Pack    bool     // minecraft or loader differs
	Added   []string // in the manifest without a request in the lock
	Removed []string // has a request but is not in the manifest
	Changed []string // type or resolution fields differ, or the file's Minecraft version is no longer accepted
}

// Stale reports whether anything differs.
func (s Staleness) Stale() bool {
	return s.Pack || len(s.Added)+len(s.Removed)+len(s.Changed) > 0
}

// refused reports whether an entry's file is for a Minecraft version that the
// manifest does not accept any more.
func refused(e Entry, m *manifest.Manifest) bool {
	return e.Minecraft != "" && e.Minecraft != m.Minecraft && !slices.Contains(m.AcceptMinecraft, e.Minecraft)
}

// Compare finds how the lock is stale against the manifest.
func Compare(l *Lock, m *manifest.Manifest) Staleness {
	s := Staleness{Pack: l.Minecraft != m.Minecraft || l.Loader != m.Loader, Added: nil, Removed: nil, Changed: nil}
	for _, t := range model.Types() {
		for key, want := range m.Table(t) {
			switch have, ok := l.Entries[key]; {
			case !ok || have.Request == nil:
				s.Added = append(s.Added, key)
			case have.Type != t || !have.Request.Equal(want.Request) || refused(have, m):
				s.Changed = append(s.Changed, key)
			}
		}
	}
	for key, e := range l.Entries {
		switch _, _, ok := m.Find(key); {
		case !ok && e.Request != nil:
			s.Removed = append(s.Removed, key)
		case !ok && refused(e, m):
			s.Changed = append(s.Changed, key)
		}
	}
	slices.Sort(s.Added)
	slices.Sort(s.Removed)
	slices.Sort(s.Changed)
	return s
}
