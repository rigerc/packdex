package sysmem

import (
	"testing"
	"testing/fstest"
)

func TestLimited(t *testing.T) {
	const physical = 32 << 30
	file := func(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }
	for name, c := range map[string]struct {
		files fstest.MapFS
		want  uint64
	}{
		"no control groups": {files: fstest.MapFS{}, want: physical},
		"a container": {files: fstest.MapFS{
			"proc/self/cgroup": file("0::/\n"), "sys/fs/cgroup/memory.max": file("4294967296\n"),
		}, want: 4 << 30},
		"a parent limits": {files: fstest.MapFS{
			"proc/self/cgroup":                              file("0::/user.slice/app.scope\n"),
			"sys/fs/cgroup/user.slice/memory.max":           file("8589934592\n"),
			"sys/fs/cgroup/user.slice/app.scope/memory.max": file("max\n"),
		}, want: 8 << 30},
		"version 1": {files: fstest.MapFS{
			"proc/self/cgroup":                           file("5:cpu:/docker/a\n4:memory:/docker/a\nbroken\n"),
			"sys/fs/cgroup/memory/memory.limit_in_bytes": file("2147483648\n"),
		}, want: 2 << 30},
		"no limit in version 1": {files: fstest.MapFS{
			"proc/self/cgroup": file("4:memory:/\n"), "sys/fs/cgroup/memory/memory.limit_in_bytes": file("9223372036854771712\n"),
		}, want: physical},
		"a limit above the memory": {files: fstest.MapFS{
			"proc/self/cgroup": file("0::/\n"), "sys/fs/cgroup/memory.max": file("99999999999999\n"),
		}, want: physical},
	} {
		if got := limited(physical, c.files); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

func TestTotal(t *testing.T) {
	if got := Total(); got < 64 {
		t.Errorf("this computer has %d MiB", got)
	}
	if toMiB(1<<62) != 0 || toMiB(3<<20) != 3 {
		t.Error("wrong sizes")
	}
}
