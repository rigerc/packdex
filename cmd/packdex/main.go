// Package main is the packdex command.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"golang.org/x/term"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/cli"
	"github.com/rigerc/packdex/internal/secrets"
)

// version is set by release builds with -ldflags "-X main.version=...".
var version = ""

func main() { os.Exit(run()) }

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "error: cannot find the current folder:", err)
		return 1
	}
	interactive := term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stderr.Fd())) // #nosec G115 -- file descriptors are small
	return cli.Run(ctx, cli.Env{
		Version: resolveVersion(), Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv,
		Environ: os.Environ(),
		Dir:     dir, ConfigPath: "", Interactive: interactive, StdinTerminal: interactive, Open: cli.OpenFile,
		Endpoints: app.Endpoints{ModDex: "", Modrinth: "", CurseForge: "", GitHub: "", Transport: nil},
		Secrets:   secrets.System(),
	}, os.Args[1:])
}

func resolveVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}
