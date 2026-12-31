package cli_test

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// runFakeJava is a java program that reports Java 21, installs a pretend
// NeoForge and plays its server. FAKE_SERVER in its environment says how the
// server behaves.
func runFakeJava() {
	self, err := os.Executable()
	if err != nil {
		os.Exit(99)
	}
	args := os.Args[1:]
	record := func(name string) {
		data := strings.Join(args, "\n") + "\n--\n" + strings.Join(os.Environ(), "\n")
		if err := os.WriteFile(name, []byte(data), 0o600); err != nil { // #nosec G703 -- a test program writing in its server folder
			os.Exit(98)
		}
	}
	switch {
	case len(args) > 0 && args[len(args)-1] == "-version":
		fmt.Printf("    java.version = 21.0.2\n    java.home = %s\n", filepath.Dir(filepath.Dir(self)))
	case len(args) == 4 && args[0] == "-jar" && args[2] == "--install-client":
		fakeClientInstaller(args[3])
	case slices.Contains(args, "--fakeGame"):
		record("game.seen")
		os.Exit(fakeGame(os.Getenv("FAKE_GAME")))
	case len(args) == 4 && args[0] == "-jar":
		dir := args[3]
		record(filepath.Join(dir, "installer.seen"))
		libraries := filepath.Join(dir, "libraries", "net", "neoforged", "neoforge", "21.1.200")
		if err := os.MkdirAll(libraries, 0o750); err != nil { // #nosec G703 -- as above
			os.Exit(97)
		}
		for _, name := range []string{"unix_args.txt", "win_args.txt"} {
			if err := os.WriteFile(filepath.Join(libraries, name), nil, 0o600); err != nil { // #nosec G703 -- as above
				os.Exit(96)
			}
		}
	default:
		record("server.seen")
		serve(os.Getenv("FAKE_SERVER"))
	}
}

func serve(mode string) {
	ready := func() {
		fmt.Println(`[12:00:00] [Server thread/INFO] [minecraft/DedicatedServer]: Done (1.234s)! For help, type "help"`)
	}
	waitForStop := func() {
		for in := bufio.NewScanner(os.Stdin); in.Scan(); {
			fmt.Println("got " + in.Text())
			if in.Text() == "stop" {
				return
			}
		}
	}
	fmt.Println("loading \x1b[31mmods")
	switch mode {
	case "ready":
		ready()
		waitForStop()
	case "ready-exit":
		ready()
	case "hang":
		waitForStop()
	case "collectors": // as Java 21 says it
		fmt.Println("Error occurred during initialization of VM\nMultiple garbage collectors selected")
		os.Exit(1)
	case "crash":
		report := "---- Minecraft Crash Report ----\nDescription: Mod loading failures\n\n\tFailure message: Mod \x1b[2Jbroken needs\a jei\n"
		if err := os.MkdirAll("crash-reports", 0o750); err != nil {
			os.Exit(95)
		}
		if err := os.WriteFile(filepath.Join("crash-reports", "crash-1-server.txt"), []byte(report), 0o600); err != nil {
			os.Exit(94)
		}
	}
}

// fakeClientInstaller is NeoForge's installer with --install-client.
func fakeClientInstaller(dir string) {
	profile := filepath.Join(dir, "versions", "neoforge-21.1.200")
	body := `{"inheritsFrom":"1.21.1","mainClass":"cpw.mods.Launch","libraries":[],"arguments":{"jvm":[],"game":[]}}`
	if os.MkdirAll(profile, 0o750) != nil || // #nosec G703 -- a test program
		os.WriteFile(filepath.Join(profile, "neoforge-21.1.200.json"), []byte(body), 0o600) != nil { // #nosec G703 -- as above
		os.Exit(93)
	}
}

// fakeGame stands for the game and returns its exit code.
func fakeGame(mode string) int {
	fmt.Println("up")
	switch mode {
	case "crash":
		if os.MkdirAll("crash-reports", 0o750) == nil {
			_ = os.WriteFile(filepath.Join("crash-reports", "crash-client.txt"),
				[]byte("Description: Ticking\n\njava.lang.Error: boom\n"), 0o600)
		}
		return 3
	case "hang":
		time.Sleep(time.Minute) // a test that forgets it must not leave it for ever
	}
	return 0
}
