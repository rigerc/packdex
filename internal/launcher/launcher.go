// Package launcher finds an instance of another program that owns the account
// and starts the game, and asks it to make or update instances and start them
// (SPEC section 4.4). Adapters never read, copy or write account files and
// never pass offline-name options.
package launcher

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/rigerc/packdex/internal/model"
)

// RunState says whether an instance is currently running.
type RunState int

// Run states. A launcher that cannot tell reports RunningUnknown.
const (
	RunningNo RunState = iota
	RunningYes
	RunningUnknown
)

// Instance is one game instance found in a launcher.
type Instance struct {
	Name          string // name or ID the launcher uses to address it
	Path          string // absolute game folder
	Minecraft     string
	Loader        string // as in the manifest, such as neoforge; "" when unknown
	LoaderVersion string
}

// Spec describes an instance to create or the versions to set on one.
type Spec struct {
	Name          string
	Minecraft     string
	Loader        string // as in the manifest, such as neoforge; "" when unknown
	LoaderVersion string
}

// Join optionally starts the game in a world or connects to a server.
type Join struct {
	World  string
	Server string
}

// Options are the per-launcher settings from the user's config.toml.
type Options struct {
	Command []string // program and leading arguments; nil means find the default on PATH
	Dir     string   // launcher data folder; "" means the platform default
}

// Runtime is what an adapter may use to run the launcher program.
type Runtime struct {
	Options Options
	Environ []string  // environment for the launcher; never contains packdex credentials
	Stdin   io.Reader // cmd-launcher uses it while the game runs
	Stdout  io.Writer
	Stderr  io.Writer
}

// Launcher is one supported launcher program (SPEC section 4.4).
type Launcher interface {
	Name() model.LauncherName
	Instances(ctx context.Context) ([]Instance, error)
	Create(ctx context.Context, s Spec) (Instance, error)
	SetVersions(ctx context.Context, i Instance, s Spec) error
	// Java reads what the instance itself sets for Java.
	Java(ctx context.Context, i Instance) (JavaState, error)
	// SetJava makes the instance set exactly s for Java. A field that is unset
	// in s is switched off, or gets the launcher's default when the launcher
	// cannot switch it off alone. A field that already has its value is not
	// touched. After an error nothing was changed.
	SetJava(ctx context.Context, i Instance, s model.JavaSettings) error
	Running(ctx context.Context, i Instance) (RunState, error)
	Start(ctx context.Context, i Instance, j Join) error
}

// DefaultDataDir is the launcher data folder when Options.Dir is empty
// (SPEC section 4.4): PrismLauncher and PandoraLauncher below XDG_DATA_HOME or
// ~/.local/share on Linux, and cmd-launcher's ~/.minecraft, with the usual
// per-platform application data folders elsewhere.
func DefaultDataDir(name model.LauncherName) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", &model.Error{Code: model.CodeInternal, Message: "cannot find the user's home folder", Hint: "", Entries: nil, Err: err}
	}
	folder := string(name)
	switch name {
	case model.LauncherPrism:
		folder = "PrismLauncher"
	case model.LauncherPandora:
		folder = "PandoraLauncher"
	case model.LauncherCmdLauncher:
		if runtime.GOOS == "windows" {
			if dir := os.Getenv("APPDATA"); dir != "" {
				return filepath.Join(dir, ".minecraft"), nil
			}
		}
		if runtime.GOOS == "darwin" {
			return filepath.Join(home, "Library", "Application Support", "minecraft"), nil
		}
		return filepath.Join(home, ".minecraft"), nil
	}
	if runtime.GOOS == "windows" {
		if dir := os.Getenv("APPDATA"); dir != "" {
			return filepath.Join(dir, folder), nil
		}
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", folder), nil
	}
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" && filepath.IsAbs(dir) {
		return filepath.Join(dir, folder), nil
	}
	return filepath.Join(home, ".local", "share", folder), nil
}
