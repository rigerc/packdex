package sysmem

import (
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func total() uint64 {
	var info unix.Sysinfo_t
	if err := unix.Sysinfo(&info); err != nil {
		return 0
	}
	// Both fields have another width on 32-bit systems.
	physical := uint64(info.Totalram) * uint64(info.Unit) //nolint:unconvert,nolintlint // see above
	return limited(physical, os.DirFS("/"))
}

// limited lowers physical to the limits of the control groups this process is
// in. root is the file system.
func limited(physical uint64, root fs.FS) uint64 {
	lowest := physical
	for _, file := range limitFiles(root) {
		data, err := fs.ReadFile(root, file)
		if err != nil {
			continue
		}
		// "max" is no limit.
		if n, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64); err == nil && n > 0 {
			lowest = min(lowest, n)
		}
	}
	return lowest
}

// limitFiles lists the files that may hold a limit: a group cannot use more than
// any group above it.
func limitFiles(root fs.FS) []string {
	data, err := fs.ReadFile(root, "proc/self/cgroup")
	if err != nil {
		return nil
	}
	var files []string
	for line := range strings.Lines(string(data)) {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(parts) != 3 {
			continue
		}
		base, name := "sys/fs/cgroup", "memory.max"
		if parts[1] != "" { // version 1 has a tree for each controller
			if parts[1] != "memory" {
				continue
			}
			base, name = "sys/fs/cgroup/memory", "memory.limit_in_bytes"
		}
		for group := path.Clean("/" + parts[2]); ; group = path.Dir(group) {
			files = append(files, path.Join(base, group, name))
			if group == "/" {
				break
			}
		}
	}
	return files
}
