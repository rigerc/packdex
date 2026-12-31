package pandora

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
)

const infoName = "info_v1.json"

// object is a JSON object whose unknown fields stay as they were.
type object map[string]json.RawMessage

type memoryConfig struct {
	Enabled bool `json:"enabled"`
	Min     int  `json:"min"`
	Max     int  `json:"max"`
}

type flagsConfig struct {
	Enabled bool   `json:"enabled"`
	Flags   string `json:"flags"`
}

// Java reads the memory and jvm_flags of info_v1.json. Like Pandora, it takes a
// value of the wrong shape as not set.
func (l *Launcher) Java(_ context.Context, i launcher.Instance) (launcher.JavaState, error) {
	_, doc, _, err := l.readInfo(i)
	if err != nil {
		return launcher.JavaState{}, err
	}
	return javaState(doc), nil
}

func (l *Launcher) readInfo(i launcher.Instance) (string, object, fs.FileMode, error) {
	root, err := l.instanceRoot(i)
	if err != nil {
		return "", nil, 0, err
	}
	path := filepath.Join(root, infoName)
	data, mode, err := launcher.ReadSettings(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil, 0, notFound(i.Name, err)
	}
	if err != nil {
		return "", nil, 0, err
	}
	var doc object
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", nil, 0, stateError("Pandora instance settings are not valid JSON", err)
	}
	if doc == nil {
		return "", nil, 0, stateError("Pandora instance settings are not a JSON object", nil)
	}
	return path, doc, mode, nil
}

func javaState(doc object) launcher.JavaState {
	var state launcher.JavaState
	var memory memoryConfig
	if json.Unmarshal(doc["memory"], &memory) == nil && memory.Enabled && memory.Min >= 0 && memory.Max >= 0 {
		state.Settings.Memory, state.Settings.MinMemory = memory.Max, memory.Min
		state.Default = launcher.MemoryDefaults(state.Settings)
		state.Shared = true
	}
	state.Maximum = cmp.Or(state.Settings.Memory, launcher.DefaultMaxMemory)
	var flags flagsConfig
	if json.Unmarshal(doc["jvm_flags"], &flags) == nil && flags.Enabled {
		state.Settings.Flags = append([]string{}, strings.Fields(flags.Flags)...)
	}
	return state
}

// merge sets the fields of v in the object called name and keeps its others.
func merge[T memoryConfig | flagsConfig](doc object, name string, v T) error {
	data, err := json.Marshal(v)
	if err != nil {
		return ioError("cannot encode Pandora instance settings", err)
	}
	var old object
	if json.Unmarshal(doc[name], &old) != nil || old == nil {
		old = object{} // Pandora ignores a value of another shape
	}
	if err := json.Unmarshal(data, &old); err != nil {
		return ioError("cannot encode Pandora instance settings", err)
	}
	if data, err = json.Marshal(old); err != nil {
		return ioError("cannot encode Pandora instance settings", err)
	}
	doc[name] = data
	return nil
}

// SetJava changes memory and jvm_flags in info_v1.json. Pandora may be open: it
// watches the file and reads it again before it uses or changes a setting.
func (l *Launcher) SetJava(ctx context.Context, i launcher.Instance, s model.JavaSettings) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, doc, mode, err := l.readInfo(i)
	if err != nil {
		return err
	}
	now := javaState(doc).Settings
	changed := false
	if now.Memory != s.Memory || now.MinMemory != s.MinMemory {
		filled := launcher.FillMemory(s)
		if err := merge(doc, "memory", memoryConfig{
			Enabled: s.Memory != 0 || s.MinMemory != 0, Min: filled.MinMemory, Max: filled.Memory,
		}); err != nil {
			return err
		}
		changed = true
	}
	if (now.Flags == nil) != (s.Flags == nil) || !slices.Equal(now.Flags, s.Flags) {
		if err := merge(doc, "jvm_flags", flagsConfig{Enabled: s.Flags != nil, Flags: strings.Join(s.Flags, " ")}); err != nil {
			return err
		}
		changed = true
	}
	if !changed {
		return nil
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return ioError("cannot encode Pandora instance settings", err)
	}
	if err := launcher.ReplaceSettings(path, out, mode); err != nil {
		return err
	}
	l.waitForPandora(ctx)
	return nil
}

// waitForPandora gives an open Pandora time to notice the change: it collects
// file events for 100 ms, and would start the game with the old settings before.
func (l *Launcher) waitForPandora(ctx context.Context) {
	if procs, err := l.processes(); err == nil && !launcher.AnyProcess(procs, isPandora) {
		return
	}
	select {
	case <-ctx.Done(): // the file is written, so this is not a failure
	case <-time.After(l.settle):
	}
}
