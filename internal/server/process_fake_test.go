package server

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	fakeMode   = "PACKDEX_FAKE_MODE"
	fakeAddr   = "PACKDEX_FAKE_ADDR"
	fakeReport = "PACKDEX_FAKE_REPORT"

	doneLine = `[21:12:46] [Server thread/INFO] [minecraft/DedicatedServer]: Done (1.110s)! For help, type "help"`
)

func init() {
	helpers["server"] = fakeServer
	helpers["grandchild"] = grandchild
}

func say(line string) { fmt.Println(line) }

// hang ignores everything; the limit only matters if a test fails to kill it.
func hang() { time.Sleep(time.Minute) }

// serve obeys the console until "stop".
func serve(in io.Reader) {
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		say("got: " + lines.Text())
		if lines.Text() == "stop" {
			say("Stopping the server")
			return
		}
	}
	hang()
}

func report() {
	data, err := os.ReadFile(os.Getenv(fakeReport)) // #nosec G703 -- a test child process
	if err == nil {
		err = os.MkdirAll("crash-reports", 0o750)
	}
	if err == nil {
		err = os.WriteFile("crash-reports/crash-2026-12-29_21.11.35-fml.txt", data, 0o600) // #nosec G703 -- as above
	}
	if err != nil {
		say(err.Error())
		os.Exit(2)
	}
}

// spawn starts a grandchild that shares the output and waits until it is up.
func spawn() {
	cmd := exec.Command(os.Args[0]) //nolint:gosec // this test binary
	cmd.Env = append(os.Environ(), helperEnv+"=grandchild")
	cmd.Stderr = os.Stderr
	ready, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		say(err.Error())
		os.Exit(2)
	}
	if _, err := bufio.NewReader(ready).ReadString('\n'); err != nil {
		say(err.Error())
		os.Exit(2)
	}
}

// grandchild stays connected to the test until it is killed.
func grandchild() {
	conn, err := net.Dial("tcp", os.Getenv(fakeAddr)) //nolint:gosec // the test's own listener
	if err != nil {
		os.Exit(2)
	}
	say("up")
	_ = conn.SetReadDeadline(time.Now().Add(time.Minute))
	_, _ = conn.Read(make([]byte, 1))
}

func fakeServer() {
	switch os.Getenv(fakeMode) {
	case "ok":
		say("booting")
		say("\x1b[m\x1b[32m" + doneLine + "\x1b[m")
		serve(os.Stdin)
	case "slow": // never ready, but listening
		say("booting")
		serve(os.Stdin)
	case "deaf":
		say("booting")
		hang()
	case "deaf-ready":
		say(doneLine)
		hang()
	case "tree":
		spawn()
		say("booting")
		hang()
	case "leave": // exits and leaves a process holding the output
		spawn()
		say(doneLine)
	case "missing":
		say("booting")
		report()
		say("[21:12:42] [main/ERROR] [minecraft/Main]: Failed to start the minecraft server")
	case "crash-on-stop":
		say(doneLine)
		serve(os.Stdin)
		report()
	case "exit-on-stop":
		say(doneLine)
		serve(os.Stdin)
		os.Exit(3)
	case "long":
		chunk := strings.Repeat("x", 64<<10)
		for range 64 {
			fmt.Print(chunk)
		}
		say("")
		say(doneLine)
		serve(os.Stdin)
	case "spoof":
		say(`[21:12:46] [Server thread/INFO] [minecraft/MinecraftServer]: <Steve> Done (1.0s)! For help, type "help"`)
		say(`[21:12:46] [Server thread/INFO] [STDOUT/]: Done (1.0s)! For help, type "help"`)
		say(`Done (1.0s)! For help, type "help"`)
		fmt.Print("half a line")
	case "prompt":
		fmt.Print("Do you agree? ")
		serve(os.Stdin)
	case "jvm":
		fmt.Fprintln(os.Stderr, "Unrecognized VM option 'Bogus'")
		fmt.Fprintln(os.Stderr, "Error: Could not create the Java Virtual Machine.")
		os.Exit(1)
	case "inspect":
		say("args: " + strings.Join(os.Args[1:], " "))
		for _, name := range []string{"CURSEFORGE_API_KEY", "GITHUB_TOKEN", "JAVA_TOOL_OPTIONS"} {
			say(name + "=" + os.Getenv(name))
		}
	default:
		os.Exit(2)
	}
}
