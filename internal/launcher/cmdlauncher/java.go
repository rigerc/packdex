package cmdlauncher

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
)

// javaConfig are the Java settings of the [config] table. cmd-launcher has no
// switches: 0 and an empty text leave the option out, and it writes 512 and 4096
// into every new instance.
type javaConfig struct {
	MinMemory int    `toml:"min_memory"`
	MaxMemory int    `toml:"max_memory"`
	JavaArgs  string `toml:"java_args"`
}

// Java reads the Java settings of instance.toml.
func (l *Launcher) Java(_ context.Context, i launcher.Instance) (launcher.JavaState, error) {
	_, data, _, err := l.readInstance(i)
	if err != nil {
		return launcher.JavaState{}, err
	}
	c, err := decodeJava(data)
	return javaState(c), err
}

func (l *Launcher) readInstance(i launcher.Instance) (string, []byte, fs.FileMode, error) {
	root, err := l.instanceRoot(i)
	if err != nil {
		return "", nil, 0, err
	}
	path := filepath.Join(root, "instance.toml")
	data, mode, err := launcher.ReadSettings(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil, 0, notFound(i.Name, err)
	}
	return path, data, mode, err
}

func decodeJava(data []byte) (javaConfig, error) {
	var doc struct {
		Config javaConfig `toml:"config"`
	}
	if err := toml.Unmarshal(data, &doc); err != nil {
		return javaConfig{}, stateError("cmd-launcher instance.toml has unreadable Java settings", err)
	}
	return doc.Config, nil
}

func javaState(c javaConfig) launcher.JavaState {
	settings := model.JavaSettings{
		Memory: max(c.MaxMemory, 0), MinMemory: max(c.MinMemory, 0),
		Flags: append([]string{}, strings.Fields(c.JavaArgs)...),
	}
	defaults := launcher.MemoryDefaults(settings)
	defaults.Flags = len(settings.Flags) == 0
	return launcher.JavaState{Settings: settings, Maximum: settings.Memory, Default: defaults, Shared: false}
}

// SetJava changes the Java settings in instance.toml and keeps everything else,
// with its comments.
func (l *Launcher) SetJava(ctx context.Context, i launcher.Instance, s model.JavaSettings) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, data, mode, err := l.readInstance(i)
	if err != nil {
		return err
	}
	old, err := decodeJava(data)
	if err != nil {
		return err
	}
	now := javaState(old).Settings
	// An unset size goes back to the default, but one that is left out stays out.
	filled := launcher.FillMemory(s)
	if s.Memory == 0 && now.Memory == 0 {
		filled.Memory = 0
	}
	if s.MinMemory == 0 && now.MinMemory == 0 {
		filled.MinMemory = 0
	}
	next := old
	var edits []edit
	if filled.MinMemory != now.MinMemory {
		next.MinMemory = filled.MinMemory
		edits = append(edits, edit{"min_memory", strconv.Itoa(next.MinMemory)})
	}
	if filled.Memory != now.Memory {
		next.MaxMemory = filled.Memory
		edits = append(edits, edit{"max_memory", strconv.Itoa(next.MaxMemory)})
	}
	if !slices.Equal(s.Flags, now.Flags) {
		next.JavaArgs = strings.Join(s.Flags, " ")
		edits = append(edits, edit{"java_args", quoteTOML(next.JavaArgs)})
	}
	if len(edits) == 0 {
		return nil
	}
	out := editConfig(string(data), edits)
	if !onlyJavaChanged(data, out, next) {
		return stateError("cmd-launcher instance.toml writes its [config] table in a way packdex cannot change", nil)
	}
	return launcher.ReplaceSettings(path, out, mode)
}

// edit is a key of the [config] table and its new TOML value.
type edit struct{ key, value string }

var (
	configHeader = regexp.MustCompile(`^\s*\[\s*config\s*\]\s*(#.*)?$`)
	configValue  = regexp.MustCompile(`^(\s*([A-Za-z0-9_-]+)\s*=\s*)('[^']*'|"(?:[^"\\]|\\.)*"|[^\s#'"]+)(\s*(?:#.*)?)$`)
)

// editConfig replaces values in the lines of [config] and adds missing ones. It
// does not know all of TOML: the caller checks the result.
func editConfig(text string, edits []edit) []byte {
	eol := ""
	if strings.Contains(text, "\r\n") {
		eol = "\r"
	}
	lines := strings.Split(text, "\n")
	header := slices.IndexFunc(lines, configHeader.MatchString)
	if header < 0 {
		if lines[len(lines)-1] != "" {
			lines[len(lines)-1] += eol
			lines = append(lines, "")
		}
		header = len(lines)
		lines = append(lines[:header-1], eol, "[config]"+eol, "")
	}
	for _, e := range edits {
		found := false
		for n := header + 1; n < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[n]), "["); n++ {
			if m := configValue.FindStringSubmatch(lines[n]); m != nil && m[2] == e.key {
				lines[n] = m[1] + e.value + m[4]
				found = true
				break
			}
		}
		if found {
			continue
		}
		if header == len(lines)-1 { // the header has no line end
			lines[header] += eol
			lines = append(lines, "")
		}
		lines = slices.Insert(lines, header+1, e.key+" = "+e.value+eol)
	}
	return []byte(strings.Join(lines, "\n"))
}

// onlyJavaChanged reports whether out has the Java settings want and is
// otherwise the same document as old.
func onlyJavaChanged(old, out []byte, want javaConfig) bool {
	if got, err := decodeJava(out); err != nil || got != want {
		return false
	}
	var rest [2][]byte
	for n, data := range [][]byte{old, out} {
		var doc map[string]any
		if err := toml.Unmarshal(data, &doc); err != nil {
			return false
		}
		config, _ := doc["config"].(map[string]any)
		for _, key := range []string{"min_memory", "max_memory", "java_args"} {
			delete(config, key)
		}
		if len(config) == 0 {
			delete(doc, "config")
		}
		var err error
		if rest[n], err = toml.Marshal(doc); err != nil { // with sorted keys
			return false
		}
	}
	return bytes.Equal(rest[0], rest[1])
}
