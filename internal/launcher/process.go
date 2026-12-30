package launcher

import (
	"path/filepath"
	"strings"
)

// Process is a local process as far as the adapters need to know it.
type Process struct {
	Name string
	Args []string
	Cwd  string
}

// ProcessLister lists the local processes; tests pass their own.
type ProcessLister func() ([]Process, error)

// ProcessBase is the lower-case program name of p, without its folder.
func ProcessBase(p Process) string {
	name := p.Name
	if len(p.Args) > 0 && p.Args[0] != "" {
		name = p.Args[0]
	}
	return strings.ToLower(filepath.Base(strings.ReplaceAll(name, `\`, "/")))
}

// IsJava reports whether p is a Java runtime.
func IsJava(p Process) bool {
	switch ProcessBase(p) {
	case "java", "javaw", "java.exe", "javaw.exe":
		return true
	default:
		return false
	}
}

// AnyProcess reports whether one of procs matches.
func AnyProcess(procs []Process, match func(Process) bool) bool {
	for _, proc := range procs {
		if match(proc) {
			return true
		}
	}
	return false
}

func canonical(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	return abs
}

// SamePath reports whether two paths name the same folder.
func SamePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.EqualFold(filepath.ToSlash(canonical(a)), filepath.ToSlash(canonical(b)))
}

// JavaUsing reports whether a Java process is using gameDir.
func JavaUsing(gameDir string, procs []Process) bool {
	want := canonical(gameDir)
	if want == "" {
		return false
	}
	for _, proc := range procs {
		if !IsJava(proc) {
			continue
		}
		for i, arg := range proc.Args {
			switch {
			case arg == "--gameDir" && i+1 < len(proc.Args):
				if SamePath(proc.Args[i+1], want) {
					return true
				}
			case strings.HasPrefix(arg, "--gameDir=") && SamePath(strings.TrimPrefix(arg, "--gameDir="), want):
				return true
			case strings.HasPrefix(arg, "-Duser.dir=") && SamePath(strings.TrimPrefix(arg, "-Duser.dir="), want):
				return true
			}
		}
		if proc.Cwd != "" && SamePath(proc.Cwd, want) {
			return true
		}
	}
	return false
}
