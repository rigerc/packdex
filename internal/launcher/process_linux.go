//go:build linux

package launcher

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ListProcesses reads the command lines and working folders of local processes
// from /proc. Processes that cannot be read are skipped.
func ListProcesses() ([]Process, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	self := os.Getpid()
	out := make([]Process, 0, 64)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == self {
			continue
		}
		dir := filepath.Join("/proc", entry.Name())
		raw, err := os.ReadFile(filepath.Join(dir, "cmdline")) //nolint:gosec // /proc of the same kernel
		if err != nil || len(raw) == 0 {
			continue
		}
		parts := strings.Split(string(raw), "\x00")
		for len(parts) > 0 && parts[len(parts)-1] == "" {
			parts = parts[:len(parts)-1]
		}
		if len(parts) == 0 {
			continue
		}
		cwd := ""
		if link, err := os.Readlink(filepath.Join(dir, "cwd")); err == nil {
			cwd = link
		}
		out = append(out, Process{Name: filepath.Base(parts[0]), Args: parts, Cwd: cwd})
	}
	return out, nil
}
