package launcher

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestProcessHelpers(t *testing.T) {
	if ProcessBase(Process{Name: "C:\\Program Files\\Java\\java.EXE"}) != "java.exe" {
		t.Error("base from name")
	}
	if ProcessBase(Process{Name: "x", Args: []string{"/usr/bin/javaw", "--x"}}) != "javaw" {
		t.Error("base from args")
	}
	for _, name := range []string{"java", "javaw", "java.exe", "JAVAW.EXE"} {
		if !IsJava(Process{Name: name, Args: []string{name}}) {
			t.Errorf("%s is not Java", name)
		}
	}
	if IsJava(Process{Name: "javac"}) || IsJava(Process{Name: "notjava"}) {
		t.Error("non-Java was Java")
	}
	procs := []Process{{Name: "a"}, {Name: "java"}}
	if !AnyProcess(procs, IsJava) || AnyProcess(procs, func(p Process) bool { return p.Name == "b" }) {
		t.Error("AnyProcess wrong")
	}
	if SamePath("", "x") || SamePath("x", "") {
		t.Error("empty path matched")
	}
	// The comparison must follow a link to the same folder.
	folder := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(folder, link); err != nil {
		t.Log("no symlinks:", err)
	} else if !SamePath(folder, link) {
		t.Error("symlinked folder did not match")
	}
	if JavaUsing("", procs) || JavaUsing(folder, []Process{{Name: "bash", Cwd: folder}}) {
		t.Error("JavaUsing matched wrongly")
	}
	for name, p := range map[string]Process{
		"game dir":    {Name: "java", Args: []string{"java", "--gameDir", folder}},
		"equals":      {Name: "javaw", Args: []string{"javaw", "--gameDir=" + folder}},
		"user dir":    {Name: "java", Args: []string{"java", "-Duser.dir=" + folder}},
		"cwd":         {Name: "java", Args: []string{"java", "--gameDir"}, Cwd: folder},
		"cwd, no arg": {Name: "java", Cwd: folder},
	} {
		if !JavaUsing(folder, []Process{p}) {
			t.Errorf("JavaUsing missed %s", name)
		}
	}
	if runtime.GOOS == "linux" {
		got, err := ListProcesses()
		if err != nil {
			t.Skip("cannot read /proc:", err)
		}
		if len(got) == 0 {
			t.Error("no processes listed")
		}
	}
}
