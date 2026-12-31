package model

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Limits of a memory size, in MB. Less cannot run Minecraft's Java, and more is
// a typing mistake.
const (
	minJavaMemory = 64
	maxJavaMemory = 1024 * 1024
)

// JavaSettings are the memory and JVM flags of one side of a pack. The zero
// value sets nothing.
type JavaSettings struct {
	Memory    int // maximum heap in MB; 0 is unset
	MinMemory int // starting heap in MB; 0 is unset
	// Flags are extra JVM flags. nil is unset; empty but not nil means no flags.
	Flags []string
}

// IsZero reports whether nothing is set.
func (s JavaSettings) IsZero() bool { return s.Memory == 0 && s.MinMemory == 0 && s.Flags == nil }

// Equal reports whether both set the same values. An empty list of flags
// differs from an unset one.
func (s JavaSettings) Equal(o JavaSettings) bool {
	return s.Memory == o.Memory && s.MinMemory == o.MinMemory &&
		(s.Flags == nil) == (o.Flags == nil) && slices.Equal(s.Flags, o.Flags)
}

// Check validates the settings as a whole. The error has code usage.
func (s JavaSettings) Check() error {
	for _, mb := range []int{s.Memory, s.MinMemory} {
		if mb != 0 && (mb < minJavaMemory || mb > maxJavaMemory) {
			return badMemory()
		}
	}
	if s.Memory != 0 && s.MinMemory > s.Memory {
		return javaError(fmt.Sprintf("min_memory %s is more than memory %s", FormatMemory(s.MinMemory), FormatMemory(s.Memory)),
			"Lower min_memory or raise memory")
	}
	for _, flag := range s.Flags {
		if err := CheckJavaFlag(flag); err != nil {
			return err
		}
	}
	return nil
}

// Table returns the settings as they are written in a file.
func (s JavaSettings) Table() JavaTable {
	var t JavaTable
	if s.Memory != 0 {
		v := FormatMemory(s.Memory)
		t.Memory = &v
	}
	if s.MinMemory != 0 {
		v := FormatMemory(s.MinMemory)
		t.MinMemory = &v
	}
	if s.Flags != nil {
		v := slices.Clone(s.Flags)
		t.Flags = &v
	}
	return t
}

// MergeJava lays the settings of local.toml over those of the pack, field by
// field. Local flags replace the pack's: a merged list could, for example,
// select two garbage collectors.
func MergeJava(pack, local JavaSettings) (JavaSettings, error) {
	out := pack
	if local.Memory != 0 {
		out.Memory = local.Memory
	}
	if local.MinMemory != 0 {
		out.MinMemory = local.MinMemory
	}
	if local.Flags != nil {
		out.Flags = local.Flags
	}
	out.Flags = slices.Clone(out.Flags)
	return out, out.Check()
}

// Java holds the settings of both sides.
type Java struct{ Client, Server JavaSettings }

// Get returns the settings of a side.
func (j Java) Get(side Side) JavaSettings {
	if side == SideServer {
		return j.Server
	}
	return j.Client
}

// Set returns j with the settings of a side replaced.
func (j Java) Set(side Side, s JavaSettings) Java {
	if side == SideServer {
		j.Server = s
	} else {
		j.Client = s
	}
	return j
}

// JavaTable is a [java.client] or [java.server] table as written in a TOML
// file. nil fields are absent.
type JavaTable struct {
	Memory    *string   `toml:"memory,omitempty"`
	MinMemory *string   `toml:"min_memory,omitempty"`
	Flags     *[]string `toml:"flags,omitempty"`
}

// JavaTables is the [java] table.
type JavaTables struct {
	Client *JavaTable `toml:"client,omitempty"`
	Server *JavaTable `toml:"server,omitempty"`
}

// Settings validates the table. On failure it also names the wrong field.
func (t JavaTable) Settings() (JavaSettings, string, error) {
	var s JavaSettings
	for _, f := range []struct {
		name string
		text *string
		to   *int
	}{{"memory", t.Memory, &s.Memory}, {"min_memory", t.MinMemory, &s.MinMemory}} {
		if f.text == nil {
			continue
		}
		mb, err := ParseMemory(*f.text)
		if err != nil {
			return JavaSettings{}, f.name, err
		}
		*f.to = mb
	}
	if err := s.Check(); err != nil {
		return JavaSettings{}, "min_memory", err
	}
	if t.Flags != nil {
		s.Flags = append([]string{}, *t.Flags...)
	}
	if err := s.Check(); err != nil {
		return JavaSettings{}, "flags", err
	}
	return s, "", nil
}

var memoryPattern = regexp.MustCompile(`^[1-9][0-9]{0,6}[MmGg]$`)

// ParseMemory reads a size such as 512M or 10G and returns whole MB. The error
// has code usage.
func ParseMemory(text string) (int, error) {
	if !memoryPattern.MatchString(text) {
		return 0, badMemory()
	}
	mb, err := strconv.Atoi(text[:len(text)-1])
	if err != nil {
		return 0, badMemory()
	}
	if unit := text[len(text)-1]; unit == 'G' || unit == 'g' {
		mb *= 1024
	}
	if mb < minJavaMemory || mb > maxJavaMemory {
		return 0, badMemory()
	}
	return mb, nil
}

// FormatMemory writes a size so that ParseMemory reads it back.
func FormatMemory(mb int) string {
	if mb%1024 == 0 {
		return strconv.Itoa(mb/1024) + "G"
	}
	return strconv.Itoa(mb) + "M"
}

func badMemory() error {
	return javaError("a memory size must be a whole number and M or G, from 64M to 1024G", "Write it like 512M or 10G")
}

func javaError(message, hint string) error {
	return &Error{Code: CodeUsage, Message: message, Hint: hint, Entries: nil, Err: nil}
}

// javaFlagPattern allows switches and numbers only: no text value, so no path,
// command or class name.
var javaFlagPattern = regexp.MustCompile(`^-XX:([+-][A-Za-z][A-Za-z0-9]*|[A-Za-z][A-Za-z0-9]*=[0-9]+[kKmMgG]?)$`)

// CheckJavaFlag refuses every JVM flag that could do more than tune the JVM. It
// is a security boundary: packs come from strangers, and a flag such as
// -javaagent or -XX:OnError runs a program (SPEC section 2.4). The error has
// code usage.
func CheckJavaFlag(flag string) error {
	if !javaFlagPattern.MatchString(flag) {
		if heapOption(flag) {
			return heapFlag(flag)
		}
		return javaError(fmt.Sprintf("the JVM flag %s is not allowed; only -XX:+Name, -XX:-Name and -XX:Name=number are", flagName(flag)), launcherHint)
	}
	name, _, valued := strings.Cut(strings.TrimPrefix(flag, "-XX:"), "=")
	name = strings.TrimLeft(name, "+-")
	switch {
	case slices.Contains(heapFlags(), name):
		return heapFlag(flag)
	case valued && namesText(name), loadsOrRuns(name):
		return javaError(fmt.Sprintf("the JVM flag %s is not allowed: it can run a program, load code, or use a file", flagName(flag)), launcherHint)
	}
	return nil
}

const launcherHint = "Leave it out. You can still set it yourself in your launcher's Java settings"

func heapFlag(flag string) error {
	return javaError(fmt.Sprintf("the JVM flag %s sets the heap size", flagName(flag)), "Use memory and min_memory instead")
}

// flagName is a flag without its value, which could be private, quoted because
// the text comes from a stranger.
func flagName(flag string) string {
	const longest = 80
	name, _, _ := strings.Cut(flag, "=")
	if len(name) > longest {
		name = name[:longest] + "..."
	}
	return strconv.Quote(name)
}

func heapOption(flag string) bool {
	return strings.HasPrefix(flag, "-Xmx") || strings.HasPrefix(flag, "-Xms") ||
		slices.ContainsFunc(heapFlags(), func(name string) bool { return strings.HasPrefix(flag, "-XX:"+name+"=") })
}

// IsHeapOption reports whether a JVM option sets a heap size, in any form.
func IsHeapOption(option string) bool {
	return heapOption(option) || option == "-XX:+AggressiveHeap"
}

// heapFlags would fight with memory and min_memory.
func heapFlags() []string {
	return []string{
		"MaxHeapSize", "InitialHeapSize", "MinHeapSize", "SoftMaxHeapSize", "ErgoHeapSizeLimit", "AggressiveHeap",
		"MaxRAM", "MaxRAMPercentage", "InitialRAMPercentage", "MinRAMPercentage",
		"MaxRAMFraction", "InitialRAMFraction", "MinRAMFraction", "DefaultMaxRAMFraction",
	}
}

// namesText reports whether a flag takes text rather than a number. The JVM
// accepts digits there too: -XX:Flags=1 and -XX:VMOptionsFile=1 read more
// options from a file named 1, which a pack can put in the game folder. Parts
// of names cover flags of other and newer JVMs.
func namesText(name string) bool {
	// On...Error options run a command.
	if strings.HasPrefix(name, "On") && strings.HasSuffix(name, "Error") {
		return true
	}
	if slices.Contains([]string{
		"Flags", "AllocateHeapAt", "JVMCILibDumpJNIConfig", "StartFlightRecording",
	}, name) {
		return true
	}
	return slices.ContainsFunc([]string{
		"File", "Path", "Command", "Options", "Archive", "ClassList", "Directory", "Library", "Agent", "AOT", "CRaC", "CacheDataStore", "ProfileLog",
	}, func(part string) bool { return strings.Contains(name, part) })
}

// loadsOrRuns lists the switches that start a program or load a library by its
// bare name, which some systems look for in the current folder.
func loadsOrRuns(name string) bool {
	return slices.Contains([]string{
		"ShowMessageBoxOnError", // offers to start a debugger
		"UseOprofile",           // libopagent
		// These load the hsdis disassembler.
		"PrintAssembly", "PrintOptoAssembly", "PrintInterpreter", "PrintStubCode", "PrintNMethods", "PrintNativeNMethods",
		"PrintSignatureHandlers", "PrintMethodHandleStubs", "PrintAdapterHandlers",
		// These write the JDK's own class archive.
		"DumpSharedSpaces", "DynamicDumpSharedSpaces",
	}, name)
}
