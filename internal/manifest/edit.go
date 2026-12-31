package manifest

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

type splice struct {
	start, end int
	text       string
}

func apply(src []byte, splices []splice) []byte {
	slices.SortStableFunc(splices, func(a, b splice) int { return cmp.Compare(a.start, b.start) })
	var out []byte
	pos := 0
	for _, s := range splices {
		if s.start > pos {
			out = append(out, src[pos:s.start]...)
		}
		out = append(out, s.text...)
		pos = max(pos, s.end)
	}
	return append(out, src[pos:]...)
}

// document is a valid manifest being edited.
type document struct {
	src   []byte
	items []item
	eol   string
}

func open(src []byte) (*Manifest, document, error) {
	d := document{src: src, items: nil, eol: "\n"}
	m, err := Parse(src)
	if err != nil {
		return nil, d, err
	}
	if d.items, err = index(src); err != nil {
		return nil, d, decodeError(err)
	}
	if bytes.Contains(src, []byte("\r\n")) {
		d.eol = "\r\n"
	}
	return m, d, nil
}

// sites are the places that define one entry.
type sites struct {
	value  *item   // key = {...}
	header *item   // [table.key]
	fields []*item // lines below the header, or dotted keys
}

func (d document) find(table, key string) sites {
	var s sites
	for i := range d.items {
		it := &d.items[i]
		if len(it.path) < 2 || it.path[0] != table || it.path[1] != key {
			continue
		}
		switch {
		case len(it.path) == 2 && it.header:
			s.header = it
		case len(it.path) == 2:
			s.value = it
		default:
			s.fields = append(s.fields, it)
		}
	}
	return s
}

// insert adds a line after the line that ends at or after pos, indented like
// the line starting the anchor.
func (d document) insert(anchor item, text string) splice {
	start := lineStart(d.src, anchor.keyStart)
	indent := d.src[start : start+len(d.src[start:])-len(bytes.TrimLeft(d.src[start:], " \t"))]
	if anchor.header {
		indent = nil
	}
	pos := lineEnd(d.src, anchor.end)
	line := string(indent) + text
	if pos == len(d.src) && !bytes.HasSuffix(d.src, []byte("\n")) {
		return splice{start: pos, end: pos, text: d.eol + line}
	}
	return splice{start: pos, end: pos, text: line + d.eol}
}

// remove deletes the whole line or lines of an item.
func (d document) remove(it item) splice {
	start, end := lineStart(d.src, it.keyStart), lineEnd(d.src, it.end)
	if end == len(d.src) && !bytes.HasSuffix(d.src, []byte("\n")) && start > 0 {
		// Keep the file without a final newline.
		start--
		if start > 0 && d.src[start-1] == '\r' {
			start--
		}
	}
	return splice{start: start, end: end, text: ""}
}

// SetEntry adds or replaces one entry, leaving every other byte unchanged.
func SetEntry(src []byte, t model.Type, key string, e Entry) ([]byte, error) {
	m, d, err := open(src)
	if err != nil {
		return nil, err
	}
	table := t.Table()
	if !model.ValidKey(key) {
		return nil, invalid(fmt.Sprintf("%q is not a valid key", key), []string{key})
	}
	old, oldType, exists := m.Find(key)
	if exists && oldType != t {
		return nil, invalid(fmt.Sprintf("%s is already used in [%s]", key, oldType.Table()), []string{key})
	}
	// Reject a bad entry with its own message before touching the document.
	sample := &Manifest{
		Format: Format, Name: "x", Version: "1", Summary: "", Authors: nil, License: "",
		Minecraft: m.Minecraft, AcceptMinecraft: nil, Loader: m.Loader, ServerModsOnClient: false, Targets: nil, Prefer: nil, Java: model.Java{},
		Mods: map[string]Entry{key: e}, ResourcePacks: nil, Shaders: nil,
	}
	if _, err := Render(sample); err != nil {
		return nil, err
	}
	if exists && inlineEntry(old) == inlineEntry(e) {
		return slices.Clone(src), nil
	}

	byHand := &model.Error{
		Code: model.CodeManifestInvalid, Message: fmt.Sprintf("cannot edit %s in %s precisely", key, Filename),
		Hint:    fmt.Sprintf("Set this line under [%s] by hand: %s = %s", table, key, inlineEntry(e)),
		Entries: []string{key}, Err: nil,
	}
	var splices []splice
	if exists {
		splices = d.replace(d.find(table, key), entryValues(old), entryValues(e))
	} else {
		splices = d.add(table, key, inlineEntry(e))
	}
	if splices == nil {
		return nil, byHand
	}
	out := apply(src, splices)
	want := *m
	entries := maps.Clone(want.Table(t))
	if entries == nil {
		entries = map[string]Entry{}
	}
	entries[key] = e
	want.setTable(t, entries)
	if !unchanged(out, &want) {
		return nil, byHand
	}
	return out, nil
}

// replace returns nil when the entry cannot be changed without losing something.
func (d document) replace(s sites, old, values []field) []splice {
	if s.value != nil {
		start := valueStart(d.src, s.value.keyEnd)
		span := d.src[start:s.value.end]
		if holdsComment(span) {
			return nil
		}
		return []splice{{start: start, end: s.value.end, text: inlineTable(values)}}
	}

	before, after := map[string]string{}, map[string]string{}
	for _, f := range old {
		before[f.name] = f.value
	}
	for _, f := range values {
		after[f.name] = f.value
	}
	var splices []splice
	present := map[string]bool{}
	for _, it := range s.fields {
		if it.inline || len(it.path) != 3 {
			return nil
		}
		name := it.path[2]
		present[name] = true
		value, keep := after[name]
		switch {
		case value == before[name]:
		case !keep:
			splices = append(splices, d.remove(*it))
		case holdsComment(d.src[valueStart(d.src, it.keyEnd):it.end]):
			return nil
		default:
			splices = append(splices, splice{start: valueStart(d.src, it.keyEnd), end: it.end, text: value})
		}
	}
	var anchor item
	prefix := ""
	switch {
	case len(s.fields) > 0:
		last := s.fields[len(s.fields)-1]
		anchor = *last
		if s.header == nil {
			prefix = string(d.src[last.keyStart:last.lastPart])
		}
	case s.header != nil:
		anchor = *s.header
	default:
		return nil
	}
	var lines []string
	for _, f := range values {
		if !present[f.name] {
			lines = append(lines, prefix+f.name+" = "+f.value)
		}
	}
	if len(values) == 0 && s.header == nil {
		// Dotted keys were the whole definition; the entry must not vanish.
		lines = []string{strings.TrimRight(prefix, " \t.") + " = {}"}
	}
	if len(lines) > 0 {
		start := lineStart(d.src, anchor.keyStart)
		indent := ""
		if !anchor.header {
			indent = string(d.src[start:anchor.keyStart])
		}
		splices = append(splices, d.insert(anchor, strings.Join(lines, d.eol+indent)))
	}
	return splices
}

// holdsComment reports whether replacing a value could lose a comment in it.
func holdsComment(value []byte) bool {
	return bytes.ContainsRune(value, '\n') && bytes.ContainsRune(value, '#')
}

// add puts a new entry at the end of its table.
func (d document) add(table, key, value string) []splice {
	line := key + " = " + value
	var header, rootDotted *item
	for i := range d.items {
		it := &d.items[i]
		if it.path[0] != table || it.inline {
			continue
		}
		switch {
		case it.header && len(it.path) == 1:
			header = it
		case !it.header && it.section < 0:
			if len(it.path) == 1 {
				return nil // the whole table is one inline value
			}
			rootDotted = it
		}
	}
	if header != nil {
		anchor := *header
		for _, it := range d.items {
			if !it.header && !it.inline && it.section >= 0 && d.items[it.section].keyStart == header.keyStart {
				anchor = it
			}
		}
		return []splice{d.insert(anchor, line)}
	}
	if rootDotted != nil {
		// A table made with dotted keys cannot get a [header] later.
		return []splice{d.insert(*rootDotted, table+"."+line)}
	}
	return d.appendTable(table, line)
}

// appendTable adds a new table at the end of the file.
func (d document) appendTable(name string, lines ...string) []splice {
	text := ""
	if len(d.src) > 0 && !bytes.HasSuffix(d.src, []byte("\n")) {
		text = d.eol
	}
	if !bytes.HasSuffix(d.src, []byte("\n\n")) && !bytes.HasSuffix(d.src, []byte("\n\r\n")) {
		text += d.eol
	}
	text += "[" + name + "]" + d.eol + strings.Join(lines, d.eol) + d.eol
	return []splice{{start: len(d.src), end: len(d.src), text: text}}
}

// DeleteEntry removes one entry, leaving every other byte unchanged.
func DeleteEntry(src []byte, t model.Type, key string) ([]byte, error) {
	m, d, err := open(src)
	if err != nil {
		return nil, err
	}
	if _, ok := m.Table(t)[key]; !ok {
		return nil, &model.Error{
			Code: model.CodeNotFound, Message: fmt.Sprintf("%s is not in [%s]", key, t.Table()),
			Hint: "Check the key in " + Filename, Entries: []string{key}, Err: nil,
		}
	}
	byHand := &model.Error{
		Code: model.CodeManifestInvalid, Message: fmt.Sprintf("cannot remove %s from %s precisely", key, Filename),
		Hint:    fmt.Sprintf("Remove %s from [%s] by hand", key, t.Table()),
		Entries: []string{key}, Err: nil,
	}
	splices := d.drop(d.find(t.Table(), key))
	if splices == nil {
		return nil, byHand
	}
	out := apply(src, splices)
	want := *m
	entries := maps.Clone(want.Table(t))
	delete(entries, key)
	want.setTable(t, entries)
	if !unchanged(out, &want) {
		return nil, byHand
	}
	return out, nil
}

// drop removes everything that defines one entry. It returns nil when that is
// part of a larger inline value.
func (d document) drop(s sites) []splice {
	doomed := s.fields
	if s.value != nil {
		doomed = []*item{s.value} // its fields go with it
	}
	if s.header != nil {
		doomed = append(doomed, s.header)
	}
	var splices []splice
	for _, it := range doomed {
		if it.inline {
			return nil
		}
		splices = append(splices, d.remove(*it))
	}
	return splices
}

// SetJava replaces the Java settings of one side, leaving every other byte
// unchanged. The zero value removes its table. A manifest of an older format
// becomes format 3 when it gets settings.
func SetJava(src []byte, side model.Side, settings model.JavaSettings) ([]byte, error) {
	m, d, err := open(src)
	if err != nil {
		return nil, err
	}
	if err := settings.Check(); err != nil {
		return nil, err
	}
	old := m.Java.Get(side)
	s := d.find("java", string(side))
	defined := s.value != nil || s.header != nil || len(s.fields) > 0
	if old.Equal(settings) && defined != settings.IsZero() {
		return slices.Clone(src), nil
	}

	want := *m
	want.Java = m.Java.Set(side, settings)
	values := javaValues(settings)
	table := "java." + string(side)
	byHand := &model.Error{
		Code: model.CodeManifestInvalid, Message: fmt.Sprintf("cannot edit [%s] in %s precisely", table, Filename),
		Hint: "Remove " + table + " by hand", Entries: nil, Err: nil,
	}
	var splices []splice
	switch {
	case settings.IsZero():
		splices = d.drop(s)
	case defined:
		splices = d.replace(s, javaValues(old), values)
	default:
		splices = d.addJava(side, values)
	}
	if !settings.IsZero() {
		byHand.Hint = fmt.Sprintf("Set it by hand, with format = %d: %s = %s", FormatJava, table, inlineTable(values))
		if m.Format < FormatJava {
			want.Format = FormatJava
		}
	}
	if splices == nil {
		return nil, byHand
	}
	if want.Format != m.Format {
		for _, it := range d.items {
			if len(it.path) == 1 && it.path[0] == "format" {
				splices = append(splices, splice{start: valueStart(src, it.keyEnd), end: it.end, text: strconv.Itoa(want.Format)})
			}
		}
	}
	out := apply(src, splices)
	if !unchanged(out, &want) {
		return nil, byHand
	}
	return out, nil
}

// addJava adds a [java.<side>] table, or a line where [java] is already written
// in another form.
func (d document) addJava(side model.Side, values []field) []splice {
	for _, it := range d.items {
		if it.path[0] == "java" && (len(it.path) == 1 || !it.header && it.section < 0) {
			return d.add("java", string(side), inlineTable(values))
		}
	}
	lines := make([]string, len(values))
	for i, f := range values {
		lines[i] = f.name + " = " + f.value
	}
	return d.appendTable("java."+string(side), lines...)
}

// SetVersions changes the Minecraft and loader version, leaving every other
// byte unchanged. The new Minecraft version is taken out of accept_minecraft,
// where it cannot stay.
func SetVersions(src []byte, minecraft, loaderVersion string) ([]byte, error) {
	m, d, err := open(src)
	if err != nil {
		return nil, err
	}
	want := *m
	want.Minecraft, want.Loader.Version = minecraft, loaderVersion
	want.AcceptMinecraft = slices.DeleteFunc(slices.Clone(m.AcceptMinecraft), func(v string) bool { return v == minecraft })
	sample := want
	sample.Mods, sample.ResourcePacks, sample.Shaders = nil, nil, nil
	if _, err := Render(&sample); err != nil {
		return nil, err
	}
	var splices []splice
	for _, it := range d.items {
		value := ""
		switch strings.Join(it.path, ".") {
		case "minecraft":
			value = quote(minecraft)
		case "loader.version":
			value = quote(loaderVersion)
		case "accept_minecraft":
			if len(want.AcceptMinecraft) == len(m.AcceptMinecraft) {
				continue
			}
			if len(want.AcceptMinecraft) == 0 {
				splices = append(splices, d.remove(it))
				continue
			}
			value = quoteList(want.AcceptMinecraft)
		default:
			continue
		}
		splices = append(splices, splice{start: valueStart(d.src, it.keyEnd), end: it.end, text: value})
	}
	out := apply(src, splices)
	if !unchanged(out, &want) {
		return nil, &model.Error{
			Code: model.CodeManifestInvalid, Message: "cannot change the versions in " + Filename + " precisely",
			Hint: fmt.Sprintf("Set minecraft = %s and the loader's version = %s by hand, then run packdex install", quote(minecraft), quote(loaderVersion)), Entries: nil, Err: nil,
		}
	}
	return out, nil
}

func (m *Manifest) setTable(t model.Type, entries map[string]Entry) {
	switch t {
	case model.TypeResourcePack:
		m.ResourcePacks = entries
	case model.TypeShader:
		m.Shaders = entries
	default:
		m.Mods = entries
	}
}

// unchanged reports whether data decodes to exactly the wanted manifest. Empty
// and missing are the same, as are spellings of an entry that render alike.
func unchanged(data []byte, want *Manifest) bool {
	got, err := Parse(data)
	if err != nil {
		return false
	}
	for _, t := range model.Types() {
		if !maps.EqualFunc(got.Table(t), want.Table(t), func(a, b Entry) bool { return inlineEntry(a) == inlineEntry(b) }) {
			return false
		}
	}
	if !got.Java.Client.Equal(want.Java.Client) || !got.Java.Server.Equal(want.Java.Server) {
		return false
	}
	return got.Format == want.Format && got.Name == want.Name && got.Version == want.Version &&
		got.Summary == want.Summary && got.License == want.License && got.Minecraft == want.Minecraft &&
		got.Loader == want.Loader && slices.Equal(got.Authors, want.Authors) && slices.Equal(got.AcceptMinecraft, want.AcceptMinecraft) &&
		slices.Equal(got.Targets, want.Targets) && slices.Equal(got.Prefer, want.Prefer)
}

// PackFields are the descriptive fields of a pack. nil leaves a field alone. An
// empty Summary takes the line out.
type PackFields struct {
	Name, Version, Summary *string
}

// SetPack changes the name, version and summary of the pack, leaving every other
// byte unchanged.
func SetPack(src []byte, f PackFields) ([]byte, error) {
	m, d, err := open(src)
	if err != nil {
		return nil, err
	}
	want := *m
	if f.Name != nil {
		want.Name = *f.Name
	}
	if f.Version != nil {
		want.Version = *f.Version
	}
	if f.Summary != nil {
		want.Summary = *f.Summary
	}
	// The same checks as for a file that is read, with a message for each field.
	sample := want
	sample.Mods, sample.ResourcePacks, sample.Shaders = nil, nil, nil
	if _, err := Render(&sample); err != nil {
		return nil, err
	}
	var splices []splice
	var versionLine *item
	seen := map[string]bool{}
	for i := range d.items {
		it := d.items[i]
		if len(it.path) != 1 || it.header || it.section >= 0 {
			continue
		}
		value := ""
		switch it.path[0] {
		case "version":
			versionLine = &d.items[i]
			if f.Version == nil {
				continue
			}
			value = quote(want.Version)
		case "name":
			if f.Name == nil {
				continue
			}
			value = quote(want.Name)
		case "summary":
			seen["summary"] = true
			switch {
			case f.Summary == nil:
				continue
			case want.Summary == "":
				splices = append(splices, d.remove(it))
				continue
			}
			value = quote(want.Summary)
		default:
			continue
		}
		splices = append(splices, splice{start: valueStart(d.src, it.keyEnd), end: it.end, text: value})
	}
	if f.Summary != nil && want.Summary != "" && !seen["summary"] && versionLine != nil {
		splices = append(splices, d.insert(*versionLine, "summary = "+quote(want.Summary)))
	}
	out := apply(src, splices)
	if !unchanged(out, &want) {
		return nil, &model.Error{
			Code: model.CodeManifestInvalid, Message: "cannot change the name, version and summary in " + Filename + " precisely",
			Hint: "Change them by hand, then run packdex install", Entries: nil, Err: nil,
		}
	}
	return out, nil
}
