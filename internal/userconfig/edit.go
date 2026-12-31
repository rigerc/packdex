package userconfig

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/pelletier/go-toml/v2"

	"github.com/rigerc/packdex/internal/model"
)

const credentialsTable = "credentials"

// Keys lists the settings in the order they are shown. Credentials carry their
// table name; Lookup also accepts them without it.
func Keys() []string {
	keys := []string{"catalog", "cache_dir", "concurrency", "java_paths", "accept_eula", "player_name"}
	for _, name := range model.LauncherNames() {
		keys = append(keys, "launchers."+string(name)+".command", "launchers."+string(name)+".dir")
	}
	return append(keys,
		"credentials.curseforge_api_key", "credentials.modrinth_token",
		"credentials.moddex_token", "credentials.github_token")
}

// launcherKey splits launchers.<name>.<field>; ok is false for other keys.
func launcherKey(key string) (name, field string, ok bool) {
	rest, found := strings.CutPrefix(key, "launchers.")
	if !found {
		return "", "", false
	}
	name, field, found = strings.Cut(rest, ".")
	if !found || !IsLauncherName(name) || field != "command" && field != "dir" {
		return "", "", false
	}
	return name, field, true
}

// CredentialKeys lists the settings that are secrets.
func CredentialKeys() []string {
	return slices.DeleteFunc(Keys(), func(key string) bool { return !strings.HasPrefix(key, credentialsTable+".") })
}

// field returns the credential with the given canonical key, or nil.
func (c *Credentials) field(key string) *string {
	switch key {
	case "credentials.curseforge_api_key":
		return &c.CurseForgeAPIKey
	case "credentials.modrinth_token":
		return &c.ModrinthToken
	case "credentials.moddex_token":
		return &c.ModDexToken
	case "credentials.github_token":
		return &c.GitHubToken
	}
	return nil
}

// AddFromKeyring puts a credential read from the keyring into c.
func (c *Config) AddFromKeyring(key, value string) {
	if field := c.Credentials.field(key); field != nil && value != "" {
		*field = value
		c.Keyring = append(c.Keyring, key)
	}
}

// KeysInFile lists the credentials that are still in config.toml.
func (c Config) KeysInFile() []string {
	return slices.DeleteFunc(CredentialKeys(), func(key string) bool { return *c.InFile.field(key) == "" })
}

// Lookup returns the canonical form of key and whether its value is a secret.
func Lookup(key string) (canonical string, secret bool, err error) {
	for _, k := range Keys() {
		name, isSecret := strings.CutPrefix(k, credentialsTable+".")
		if key == k || (isSecret && key == name) {
			return k, isSecret, nil
		}
	}
	// The key is not echoed: a secret typed in the wrong place must not show.
	return "", false, &model.Error{
		Code: model.CodeUsage, Message: "unknown setting", Hint: "Use one of " + strings.Join(Keys(), ", "),
		Entries: nil, Err: nil,
	}
}

// Value returns the text of a setting given by its canonical key.
func (c Config) Value(key string) string {
	switch key {
	case "catalog":
		return c.Catalog
	case "cache_dir":
		return c.CacheDir
	case "concurrency":
		if c.Concurrency == 0 {
			return ""
		}
		return strconv.Itoa(c.Concurrency)
	case "java_paths":
		return strings.Join(c.JavaPaths, string(os.PathListSeparator))
	case "accept_eula":
		return strconv.FormatBool(c.AcceptEULA)
	case "player_name":
		return c.PlayerName
	}
	if credential := c.Credentials.field(key); credential != nil {
		return *credential
	}
	if name, field, ok := launcherKey(key); ok {
		lc := c.Launchers[name]
		if field == "command" {
			return strings.Join(lc.Command, string(os.PathListSeparator))
		}
		return lc.Dir
	}
	return ""
}

// with returns c with one setting replaced and the TOML text of the new value,
// "" when the setting is removed.
func (c Config) with(key, value string) (Config, string, error) {
	bad := func(msg string) (Config, string, error) {
		return c, "", &model.Error{Code: model.CodeUsage, Message: msg, Hint: "", Entries: nil, Err: nil}
	}
	if strings.ContainsFunc(value, unicode.IsControl) {
		return bad(key + ": the value holds control characters")
	}
	if credential := c.InFile.field(key); credential != nil {
		if value != "" {
			return bad(key + " is a credential, which config.toml must not hold")
		}
		*credential = ""
		return c, "", nil
	}
	literal := ""
	if value != "" && key != "concurrency" && key != "java_paths" && key != "accept_eula" {
		data, err := toml.Marshal(map[string]string{"v": value})
		if err != nil {
			return bad(key + ": the value cannot be written")
		}
		literal = strings.TrimPrefix(strings.TrimSpace(string(data)), "v = ")
	}
	switch key {
	case "catalog":
		if value != "" && value != "auto" && value != "moddex" && value != "direct" {
			return bad("catalog must be auto, moddex or direct")
		}
		c.Catalog = value
	case "cache_dir":
		if value != "" && !filepath.IsAbs(value) {
			return bad("cache_dir must be an absolute path")
		}
		c.CacheDir = value
	case "concurrency":
		n := 0
		if value != "" {
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < 1 || parsed > MaxConcurrency {
				return bad("concurrency must be a number from 1 to 32")
			}
			n, literal = parsed, strconv.Itoa(parsed)
		}
		c.Concurrency = n
	case "java_paths":
		c.JavaPaths = nil
		if value != "" {
			c.JavaPaths = filepath.SplitList(value)
			if len(c.JavaPaths) == 0 || slices.ContainsFunc(c.JavaPaths, relative) {
				return bad("java_paths must be absolute paths")
			}
			data, err := toml.Marshal(map[string][]string{"v": c.JavaPaths})
			if err != nil {
				return bad(key + ": the value cannot be written")
			}
			literal = strings.TrimPrefix(strings.TrimSpace(string(data)), "v = ")
		}
	case "accept_eula":
		if value != "" && value != "true" && value != "false" {
			return bad("accept_eula must be true or false")
		}
		c.AcceptEULA, literal = value == "true", value
	case "player_name":
		if value != "" && model.CheckPlayerName(value) != nil {
			return bad("player_name must be 3 to 16 characters of A-Z, a-z, 0-9 and _")
		}
		c.PlayerName = value
	default:
		name, field, ok := launcherKey(key)
		if !ok {
			return bad("unknown setting")
		}
		next := maps.Clone(c.Launchers)
		if next == nil {
			next = map[string]LauncherConfig{}
		}
		lc := next[name]
		switch field {
		case "command":
			lc.Command, literal = nil, ""
			if value != "" {
				args := filepath.SplitList(value)
				if len(args) == 0 || slices.ContainsFunc(args, func(a string) bool { return a == "" }) {
					return bad(key + " needs one or more non-empty arguments")
				}
				if err := CheckCommand(args); err != nil {
					return bad(key + " " + err.Error())
				}
				lc.Command = args
				data, err := toml.Marshal(map[string][]string{"v": args})
				if err != nil {
					return bad(key + ": the value cannot be written")
				}
				literal = strings.TrimPrefix(strings.TrimSpace(string(data)), "v = ")
			}
		case "dir":
			if value != "" && !filepath.IsAbs(value) {
				return bad("launchers." + name + ".dir must be an absolute path")
			}
			lc.Dir = value
		}
		if len(lc.Command) == 0 && lc.Dir == "" {
			delete(next, name)
		} else {
			next[name] = lc
		}
		if len(next) == 0 {
			c.Launchers = nil
		} else {
			c.Launchers = next
		}
	}
	return c, literal, nil
}

// Set changes one setting in the file at path; "" removes it. Comments and
// order are kept unless the file is written in a form that cannot be edited by
// line. The file is replaced atomically with mode 0600. A credential can only be
// removed.
func Set(path, key, value string) error {
	key, _, err := Lookup(key)
	if err != nil {
		return err
	}
	// A linked config file, as dotfile managers make, stays a link.
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	old, err := read(path)
	if err != nil {
		return err
	}
	want, literal, err := old.with(key, value)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path) // #nosec G304 -- the user's own config file
	if errors.Is(err, fs.ErrNotExist) {
		data, err = []byte("format = 1\n"), nil
	}
	if err != nil {
		return invalid("cannot read config.toml", err)
	}
	table, name := "", key
	if i := strings.LastIndex(key, "."); i >= 0 {
		table, name = key[:i], key[i+1:]
	}
	edited := editLines(string(data), table, name, literal)
	var got Config
	got.Format = 1
	if err := toml.NewDecoder(strings.NewReader(edited)).DisallowUnknownFields().Decode(&got); err != nil || !same(got, want) {
		out, err := toml.Marshal(want)
		if err != nil {
			return invalid("cannot encode config.toml", nil)
		}
		edited = string(out)
	}
	return write(path, []byte(edited))
}

// same compares settings as they would be written.
func same(a, b Config) bool {
	x, errX := toml.Marshal(a)
	y, errY := toml.Marshal(b)
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

var headerPattern = regexp.MustCompile(`^\s*\[\s*([^\]]*?)\s*\]`)

// editLines sets name in table to literal, or removes it when literal is "".
func editLines(src, table, name, literal string) string {
	lines := strings.SplitAfter(src, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	assignment := regexp.MustCompile(`^(\s*)` + regexp.QuoteMeta(name) + `\s*=`)
	current, last := "", -1 // last is the final non-blank line of the table
	for i, line := range lines {
		if m := headerPattern.FindStringSubmatch(line); m != nil {
			current = m[1]
			if current == table {
				last = i
			}
			continue
		}
		if current != table {
			continue
		}
		if m := assignment.FindStringSubmatch(line); m != nil {
			if literal == "" {
				return strings.Join(slices.Delete(lines, i, i+1), "")
			}
			lines[i] = m[1] + name + " = " + literal + comment(line) + "\n"
			return strings.Join(lines, "")
		}
		if strings.TrimSpace(line) != "" {
			last = i
		}
	}
	if literal == "" {
		return src
	}
	added := name + " = " + literal + "\n"
	if len(lines) > 0 && !strings.HasSuffix(lines[len(lines)-1], "\n") {
		lines[len(lines)-1] += "\n"
	}
	if last < 0 && table != "" {
		return strings.Join(lines, "") + "\n[" + table + "]\n" + added
	}
	return strings.Join(slices.Insert(lines, last+1, added), "")
}

// comment returns the trailing comment of an assignment with its leading space:
// the first '#' before which the line is complete TOML.
func comment(line string) string {
	line = strings.TrimRight(line, "\r\n")
	for i := range len(line) {
		if line[i] != '#' {
			continue
		}
		var probe map[string]any
		head := strings.TrimRight(line[:i], " \t")
		if toml.Unmarshal([]byte(head), &probe) == nil {
			return line[len(head):]
		}
	}
	return ""
}

// write replaces path. The temporary file is created with mode 0600, so the
// secrets are never readable by others and a looser old mode is repaired.
func write(path string, data []byte) error {
	fail := func(err error) error {
		return &model.Error{Code: model.CodeInternal, Message: "cannot write config.toml", Hint: "", Entries: nil, Err: err}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fail(err)
	}
	f, err := os.CreateTemp(dir, ".config-*.toml")
	if err != nil {
		return fail(err)
	}
	defer func() { _ = os.Remove(f.Name()) }() // gone after the rename
	_, werr := bytes.NewReader(data).WriteTo(f)
	serr := f.Sync()
	if err := errors.Join(werr, serr, f.Close()); err != nil {
		return fail(err)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fail(err)
	}
	return nil
}
