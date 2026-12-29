package prism

import (
	"path/filepath"
	"strings"
)

type process struct {
	name string
	args []string
	cwd  string
}

type processLister func() ([]process, error)

func processBase(p process) string {
	name := p.name
	if len(p.args) > 0 && p.args[0] != "" {
		name = p.args[0]
	}
	return strings.ToLower(filepath.Base(strings.ReplaceAll(name, `\`, "/")))
}

func isJava(p process) bool {
	switch processBase(p) {
	case "java", "javaw", "java.exe", "javaw.exe":
		return true
	default:
		return false
	}
}

func isPrismProgram(p process) bool {
	return strings.Contains(processBase(p), "prismlauncher")
}

func anyProcess(procs []process, match func(process) bool) bool {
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

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.EqualFold(filepath.ToSlash(canonical(a)), filepath.ToSlash(canonical(b)))
}

// javaUsing reports whether a Java process is using gameDir.
func javaUsing(gameDir string, procs []process) bool {
	want := canonical(gameDir)
	if want == "" {
		return false
	}
	for _, proc := range procs {
		if !isJava(proc) {
			continue
		}
		for i, arg := range proc.args {
			switch {
			case arg == "--gameDir" && i+1 < len(proc.args):
				if samePath(proc.args[i+1], want) {
					return true
				}
			case strings.HasPrefix(arg, "--gameDir=") && samePath(strings.TrimPrefix(arg, "--gameDir="), want):
				return true
			case strings.HasPrefix(arg, "-Duser.dir=") && samePath(strings.TrimPrefix(arg, "-Duser.dir="), want):
				return true
			}
		}
		if proc.cwd != "" && samePath(proc.cwd, want) {
			return true
		}
	}
	return false
}
