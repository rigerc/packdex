package prism

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
)

// Settings of instance.cfg.
const (
	keyOverrideMemory = "OverrideMemory"
	keyMinMemory      = "MinMemAlloc"
	keyMaxMemory      = "MaxMemAlloc"
	keyOverrideArgs   = "OverrideJavaArgs"
	keyArgs           = "JvmArgs"
)

// Java implements launcher.Launcher.
func (p *Prism) Java(ctx context.Context, i launcher.Instance) (launcher.JavaState, error) {
	path, err := p.cfgPath(ctx, i)
	if err != nil {
		return launcher.JavaState{}, err
	}
	var state launcher.JavaState // without the file Prism uses its defaults
	data, _, err := launcher.ReadSettings(path)
	switch {
	case err == nil:
		state = javaState(parseConfig(data))
	case !errors.Is(err, fs.ErrNotExist):
		return state, err
	}
	state.Maximum = state.Settings.Memory
	if state.Maximum == 0 {
		state.Maximum = p.globalMemory()
	}
	return state, nil
}

// globalMemory is the maximum heap in Prism's own settings, or 0. The default
// that Prism uses without one depends on the computer.
func (p *Prism) globalMemory() int {
	dir, err := p.dataDir()
	if err != nil {
		return 0
	}
	data, err := os.ReadFile(filepath.Join(dir, configName)) //nolint:gosec // a launcher file inside the configured data folder
	if err != nil {
		return 0
	}
	return parseConfig(data).size(keyMaxMemory)
}

func (p *Prism) cfgPath(ctx context.Context, i launcher.Instance) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := launcher.CheckInstanceName(i.Name); err != nil {
		return "", err
	}
	dir, err := p.instanceDir(i.Name)
	return filepath.Join(dir, instanceCfg), err
}

func javaState(c *config) launcher.JavaState {
	var state launcher.JavaState
	if c.isTrue(keyOverrideMemory) {
		state.Settings.Memory, state.Settings.MinMemory = c.size(keyMaxMemory), c.size(keyMinMemory)
		state.Default = launcher.MemoryDefaults(state.Settings)
		// Prism's default maximum depends on the computer; it is a missing key.
		state.Default.Memory = false
		state.Shared = true
	}
	if c.isTrue(keyOverrideArgs) {
		args, _ := c.get(keyArgs)
		state.Settings.Flags = append([]string{}, strings.Fields(args)...)
	}
	return state
}

// SetJava implements launcher.Launcher. Like SetVersions, it refuses while
// Prism is open.
func (p *Prism) SetJava(ctx context.Context, i launcher.Instance, s model.JavaSettings) error {
	path, err := p.cfgPath(ctx, i)
	if err != nil {
		return err
	}
	data, mode, err := launcher.ReadSettings(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fail(model.CodeNotFound, "Open the instance in Prism Launcher, or create it again", nil,
			"instance %s has no %s", i.Name, instanceCfg)
	}
	if err != nil {
		return err
	}
	c := parseConfig(data)
	now := javaState(c).Settings
	changed := false
	if now.Memory != s.Memory || now.MinMemory != s.MinMemory {
		c.setMemory(s)
		changed = true
	}
	if (now.Flags == nil) != (s.Flags == nil) || !slices.Equal(now.Flags, s.Flags) {
		c.set(keyOverrideArgs, strconv.FormatBool(s.Flags != nil))
		if s.Flags == nil {
			c.remove(keyArgs)
		} else {
			c.set(keyArgs, strings.Join(s.Flags, " "))
		}
		changed = true
	}
	if !changed {
		return nil
	}
	if err := p.requireClosed(i); err != nil {
		return err
	}
	return launcher.ReplaceSettings(path, c.bytes(), mode)
}

// setMemory writes both sizes. Without a maximum it leaves the key out: Prism
// then uses its own default.
func (c *config) setMemory(s model.JavaSettings) {
	c.set(keyOverrideMemory, strconv.FormatBool(s.Memory != 0 || s.MinMemory != 0))
	if s.Memory != 0 {
		s = launcher.FillMemory(s)
	}
	for _, f := range []struct {
		key  string
		size int
	}{{keyMinMemory, s.MinMemory}, {keyMaxMemory, s.Memory}} {
		if f.size == 0 {
			c.remove(f.key)
		} else {
			c.set(f.key, strconv.Itoa(f.size))
		}
	}
}

// config is an instance.cfg. Its settings are in [General], or above the first
// section.
type config struct {
	lines []string // without line ends, but with the \r of a CRLF file
	eol   string   // \r or nothing
	// old means that the file has no ConfigVersion. Prism then reads it with a
	// parser that keeps most quotes as part of the value.
	old bool
}

func parseConfig(data []byte) *config {
	c := &config{lines: strings.Split(string(data), "\n"), eol: "", old: false}
	if strings.Contains(string(data), "\r\n") {
		c.eol = "\r"
	}
	_, versioned := c.get("ConfigVersion")
	c.old = !versioned
	return c
}

func (c *config) bytes() []byte { return []byte(strings.Join(c.lines, "\n")) }

// find lists the lines that set key, and where a new setting goes.
func (c *config) find(key string) (at []int, end int) {
	general, inSection := true, false
	seenGeneral := false
	end = 0
	for n, line := range c.lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			general = strings.EqualFold(strings.TrimSpace(strings.Trim(line, "[]")), "General")
			inSection = true
			if general && !seenGeneral {
				seenGeneral = true
				end = n + 1
			}
			continue
		}
		if !general || line == "" {
			continue
		}
		if !inSection || seenGeneral {
			end = n + 1
		}
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if name, _, ok := strings.Cut(line, "="); ok && strings.TrimSpace(name) == key {
			at = append(at, n)
		}
	}
	return at, end
}

// get returns the decoded value of key. The last line wins.
func (c *config) get(key string) (string, bool) {
	at, _ := c.find(key)
	if len(at) == 0 {
		return "", false
	}
	_, value, _ := strings.Cut(c.lines[at[len(at)-1]], "=")
	value = strings.TrimSpace(value)
	quoted := len(value) > 1 && value[0] == '"' && value[len(value)-1] == '"'
	if quoted && (!c.old || strings.ContainsAny(value, ";=,")) {
		value = value[1 : len(value)-1]
	}
	return strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\n`, "\n", `\t`, "\t", `\r`, "\r").Replace(value), true
}

func (c *config) isTrue(key string) bool {
	value, ok := c.get(key)
	value = strings.ToLower(value)
	return ok && value != "" && value != "0" && value != "false"
}

// size reads a memory size in MB, or 0 when there is none.
func (c *config) size(key string) int {
	value, _ := c.get(key)
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// set writes a number, a switch or JVM flags that passed model.CheckJavaFlag, so
// nothing needs an escape. The old format would keep quotes in the value.
func (c *config) set(key, value string) {
	if !c.old && strings.ContainsAny(value, " ;,=") {
		value = `"` + value + `"`
	}
	line := key + "=" + value + c.eol
	at, end := c.find(key)
	for _, n := range at {
		c.lines[n] = line
	}
	if len(at) > 0 {
		return
	}
	if end == len(c.lines) { // the last line has no line end
		c.lines[end-1] = strings.TrimSuffix(c.lines[end-1], "\r") + c.eol
		c.lines = append(c.lines, "")
	}
	c.lines = slices.Insert(c.lines, end, line)
}

func (c *config) remove(key string) {
	at, _ := c.find(key)
	for _, n := range slices.Backward(at) {
		c.lines = slices.Delete(c.lines, n, n+1)
	}
}
