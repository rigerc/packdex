package model

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

func TestCheckJavaFlagAllows(t *testing.T) {
	for _, flag := range []string{
		"-XX:+UseZGC", "-XX:-UseG1GC", "-XX:+ZGenerational", "-XX:ReservedCodeCacheSize=512m", "-XX:G1HeapRegionSize=8M",
		"-XX:MaxGCPauseMillis=200", "-XX:G1NewSizePercent=30", "-XX:MaxDirectMemorySize=2G", "-XX:ThreadStackSize=1024k",
		"-XX:+UnlockExperimentalVMOptions", "-XX:+UnlockDiagnosticVMOptions", "-XX:+IgnoreUnrecognizedVMOptions",
		"-XX:+AlwaysPreTouch", "-XX:+DisableExplicitGC", "-XX:+PerfDisableSharedMem", "-XX:+HeapDumpOnOutOfMemoryError",
		"-XX:+EnableDynamicAgentLoading", "-XX:TieredStopAtLevel=1", "-XX:+ExitOnOutOfMemoryError", "-XX:+UseProfiledLoopPredicate",
	} {
		if err := CheckJavaFlag(flag); err != nil {
			t.Errorf("%s: %v", flag, err)
		}
	}
}

func TestCheckJavaFlagRefuses(t *testing.T) {
	const launcher, memory = "launcher", "Use memory"
	for flag, hint := range map[string]string{
		"": launcher, "-XX:": launcher, "-XX:+": launcher, "-XX:Name": launcher, "-XX:Name=": launcher, "UseZGC": launcher,
		"-javaagent:mods/x.jar": launcher, "-agentlib:jdwp": launcher, "-agentpath:/tmp/x.so": launcher, "-Dfoo=bar": launcher,
		"-cp": launcher, "-jar": launcher, "@args.txt": launcher, "--add-opens=a/b=ALL-UNNAMED": launcher, "-Xss4m": launcher,
		"-XX:OnError=touch": launcher, "-XX:OnError=1": launcher, "-XX:OnOutOfMemoryError=1": launcher, "-XX:OnNNError=5": launcher,
		"-XX:Flags=1": launcher, "-XX:Flags=.hotspotrc": launcher, "-XX:VMOptionsFile=1": launcher, "-XX:VMOptionsFile=a": launcher,
		"-XX:SharedArchiveFile=1": launcher, "-XX:ArchiveClassesAtExit=1": launcher, "-XX:JVMCILibPath=1": launcher,
		"-XX:CompileCommandFile=1": launcher, "-XX:CompilerDirectivesFile=1": launcher, "-XX:HeapDumpPath=1": launcher,
		"-XX:ErrorFile=1": launcher, "-XX:LogFile=1": launcher, "-XX:AllocateHeapAt=1": launcher, "-XX:DumpLoadedClassList=1": launcher,
		"-XX:StartFlightRecording=1": launcher, "-XX:FlightRecorderOptions=1": launcher, "-XX:AOTCache=1": launcher,
		"-XX:AOTLibrary=1": launcher, "-XX:CRaCRestoreFrom=1": launcher, "-XX:CRaCEngine=1": launcher,
		"-XX:+ShowMessageBoxOnError": launcher, "-XX:-ShowMessageBoxOnError": launcher, "-XX:+PrintAssembly": launcher,
		"-XX:+PrintNMethods": launcher, "-XX:+PrintStubCode": launcher, "-XX:+UseOprofile": launcher, "-XX:+DumpSharedSpaces": launcher,
		"-XX:+Use ZGC": launcher, " -XX:+UseZGC": launcher, "-XX:+UseZGC ": launcher, "-XX:+UseZGC\n": launcher, "-XX:+UseZGC\x00": launcher,
		"-XX:+Use\"ZGC": launcher, "-XX:+Use_ZGC": launcher, "-XX:+1A": launcher, "-XX:+ÜseZGC": launcher, "-XX:A=1.5": launcher,
		"-XX:A=-1": launcher, "-XX:A=1t": launcher, "-XX:A=1kb": launcher, "-XX:A=0x10": launcher, "-XX:+A=1": launcher, "-XX:A=true": launcher,
		"-Xmx4G": memory, "-Xms1G": memory, "-XX:MaxHeapSize=1g": memory, "-XX:InitialHeapSize=1g": memory, "-XX:MinHeapSize=1g": memory,
		"-XX:SoftMaxHeapSize=1g": memory, "-XX:MaxRAMPercentage=50": memory, "-XX:MaxRAMPercentage=50.0": memory,
		"-XX:InitialRAMPercentage=5": memory, "-XX:MinRAMPercentage=5": memory, "-XX:MaxRAM=8g": memory, "-XX:MaxRAMFraction=1": memory,
		"-XX:+AggressiveHeap": memory,
	} {
		err := CheckJavaFlag(flag)
		var e *Error
		if !errors.As(err, &e) || e.Code != CodeUsage || !strings.Contains(e.Hint, hint) {
			t.Errorf("%q: %v", flag, err)
		}
	}
	// A value may be private, and the text may try to move the cursor.
	err := CheckJavaFlag("-D\x1b[2Jtoken=s3cret" + strings.Repeat("x", 200))
	if err == nil || strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "\x1b") {
		t.Errorf("unsafe message: %v", err)
	}
	if err := CheckJavaFlag(strings.Repeat("x", 500)); err == nil || len(err.Error()) > 250 {
		t.Errorf("long message: %v", err)
	}
}

// FuzzCheckJavaFlag checks that nothing outside the allowed forms gets through.
func FuzzCheckJavaFlag(f *testing.F) {
	for _, seed := range []string{"-XX:+UseZGC", "-XX:A=1g", "-javaagent:x", "-XX:Flags=1", "-XX:+A\n-javaagent:x", "@x", "-XX:OnError=a b"} {
		f.Add(seed)
	}
	allowed := regexp.MustCompile(`\A-XX:(?:[+-][A-Za-z][A-Za-z0-9]*|[A-Za-z][A-Za-z0-9]*=[0-9]+[kKmMgG]?)\z`)
	f.Fuzz(func(t *testing.T, flag string) {
		err := CheckJavaFlag(flag)
		if err == nil && (!allowed.MatchString(flag) || strings.Contains(flag, "File=") || strings.HasPrefix(flag, "-XX:On") && strings.Contains(flag, "Error=")) {
			t.Fatalf("allowed %q", flag)
		}
		if err != nil && CodeOf(err) != CodeUsage {
			t.Fatalf("%q: %v", flag, err)
		}
	})
}

func TestMemory(t *testing.T) {
	for text, want := range map[string]int{"64M": 64, "512M": 512, "512m": 512, "10G": 10240, "10g": 10240, "1024G": 1 << 20, "1048576M": 1 << 20} {
		mb, err := ParseMemory(text)
		if err != nil || mb != want {
			t.Errorf("%s: %d %v", text, mb, err)
		}
		if again, err := ParseMemory(FormatMemory(mb)); err != nil || again != mb {
			t.Errorf("%s does not survive formatting: %d %v", text, again, err)
		}
	}
	if FormatMemory(2048) != "2G" || FormatMemory(1536) != "1536M" {
		t.Error(FormatMemory(2048), FormatMemory(1536))
	}
	for _, text := range []string{
		"", "0G", "0M", "10", "G", "-1G", "+1G", "1.5G", "1 G", " 1G", "1G\n", "1K", "1T", "1GB", "01G", "63M", "1025G", "1048577M",
		"99999999999999999999G", "9007199254740993G", "١G",
	} {
		if mb, err := ParseMemory(text); err == nil || CodeOf(err) != CodeUsage {
			t.Errorf("%q: %d %v", text, mb, err)
		}
	}
}

func TestJavaSettingsCheck(t *testing.T) {
	for _, s := range []JavaSettings{
		{}, {Memory: 4096, MinMemory: 4096}, {MinMemory: 4096}, {Flags: []string{}}, {Memory: 64, Flags: []string{"-XX:+UseZGC"}},
	} {
		if err := s.Check(); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
	}
	for _, s := range []JavaSettings{
		{Memory: 1024, MinMemory: 2048}, {Memory: -1}, {MinMemory: 1}, {Memory: 1 << 30}, {Flags: []string{"-XX:+UseZGC", "-Da=b"}},
	} {
		if err := s.Check(); CodeOf(err) != CodeUsage || err == nil {
			t.Errorf("%+v: %v", s, err)
		}
	}
}

func TestMergeJava(t *testing.T) {
	pack := JavaSettings{Memory: 10240, MinMemory: 512, Flags: []string{"-XX:+UseZGC"}}
	for _, tt := range []struct{ local, want JavaSettings }{
		{JavaSettings{}, pack},
		{JavaSettings{Memory: 4096}, JavaSettings{Memory: 4096, MinMemory: 512, Flags: pack.Flags}},
		{JavaSettings{MinMemory: 1024}, JavaSettings{Memory: 10240, MinMemory: 1024, Flags: pack.Flags}},
		{JavaSettings{Flags: []string{"-XX:+UseG1GC"}}, JavaSettings{Memory: 10240, MinMemory: 512, Flags: []string{"-XX:+UseG1GC"}}},
		{JavaSettings{Flags: []string{}}, JavaSettings{Memory: 10240, MinMemory: 512, Flags: []string{}}},
	} {
		got, err := MergeJava(pack, tt.local)
		if err != nil || !got.Equal(tt.want) {
			t.Errorf("%+v: %+v %v", tt.local, got, err)
		}
	}
	if got, err := MergeJava(JavaSettings{}, JavaSettings{}); err != nil || !got.IsZero() {
		t.Errorf("nothing set: %+v %v", got, err)
	}
	// Each file is fine alone.
	if _, err := MergeJava(JavaSettings{MinMemory: 8192}, JavaSettings{Memory: 4096}); err == nil || !strings.Contains(err.Error(), "min_memory 8G") {
		t.Errorf("min above max: %v", err)
	}
	merged, err := MergeJava(pack, JavaSettings{})
	if err != nil {
		t.Fatal(err)
	}
	merged.Flags[0] = "changed"
	if pack.Flags[0] != "-XX:+UseZGC" {
		t.Error("the merged list shares memory with the pack's")
	}
}

func TestJavaSidesAndTables(t *testing.T) {
	client, server := JavaSettings{Memory: 1024, MinMemory: 512, Flags: []string{}}, JavaSettings{Flags: []string{"-XX:+UseZGC"}}
	j := Java{}.Set(SideClient, client).Set(SideServer, server)
	if !j.Get(SideClient).Equal(client) || !j.Get(SideServer).Equal(server) || j.Client.Equal(j.Server) {
		t.Fatalf("%+v", j)
	}
	if (JavaSettings{}).Equal(JavaSettings{Flags: []string{}}) || (JavaSettings{Flags: []string{}}).IsZero() {
		t.Error("an empty list counts as unset")
	}
	for _, s := range []JavaSettings{{}, client, server} {
		if got, _, err := s.Table().Settings(); err != nil || !got.Equal(s) {
			t.Errorf("%+v became %+v, %v", s, got, err)
		}
	}
	bad, big, small, flags := "x", "2G", "1G", []string{"-cp"}
	for field, table := range map[string][]JavaTable{
		"memory":     {{Memory: &bad}},
		"min_memory": {{MinMemory: &bad}, {Memory: &small, MinMemory: &big}},
		"flags":      {{Flags: &flags}},
	} {
		for _, table := range table {
			if _, got, err := table.Settings(); err == nil || got != field {
				t.Errorf("%s: %q %v", field, got, err)
			}
		}
	}
}
