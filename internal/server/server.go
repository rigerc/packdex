// Package server runs a local test server of the pack's loader: it chooses
// Java, installs the loader, checks the EULA, and starts and watches the
// process (SPEC section 4.5).
// It never prints; output goes to the writers it is given.
package server

import (
	"context"
	"io"
	"time"

	"github.com/rigerc/packdex/internal/model"
)

// EULAURL is shown when the EULA has not been accepted.
const EULAURL = "https://aka.ms/MinecraftEULA"

// Source fetches files over HTTPS. Bodies are not trusted.
type Source interface {
	// Get reads a small file of at most limit bytes.
	Get(ctx context.Context, url string, limit int64) ([]byte, error)
	// Open streams a large one.
	Open(ctx context.Context, url string) (io.ReadCloser, error)
}

// Java is a Java program that was started once to learn its version.
type Java struct {
	Path    string `json:"path"`
	Major   int    `json:"major"`
	Version string `json:"version"`
}

// JavaQuery says which Java is wanted and where to look.
type JavaQuery struct {
	Major int
	Paths []string // java_paths of config.toml, tried first
}

// LoaderQuery describes the loader to install.
type LoaderQuery struct {
	Dir       string // the server folder
	Minecraft string
	Loader    string // the pack's loader, as in the manifest: such as "neoforge"
	Version   string // as in the manifest: 47.1.106, not 1.20.1-47.1.106
	Java      Java
	CacheDir  string // keeps verified installers
	Source    Source
	Env       []string  // from ChildEnv
	Log       io.Writer // the installer's output
}

// Loader is an installed loader.
type Loader struct {
	LaunchFile string // the file to start the server from, relative to Dir with forward slashes
	Installed  bool   // false when it was already there
}

// RunQuery describes one start of the server.
type RunQuery struct {
	Dir  string
	Java Java
	// Settings go before user_jvm_args.txt, so that file wins.
	Settings model.JavaSettings
	// Loader is the pack's loader. It decides how the server is started and
	// what it prints when it is ready.
	Loader     string
	LaunchFile string
	Args       []string // after --nogui
	Env        []string // from ChildEnv
	Stdin      io.Reader
	Console    io.Writer // everything the server prints
	// Check stops the server once it is ready. Without it the server runs until it
	// ends, or until ctx is done.
	Check   bool
	Timeout time.Duration // with Check: how long it may take to be ready
	Grace   time.Duration // between asking the server to stop and killing it; 0 means 30 s
	Now     func() time.Time
}

// RunResult is what became of the server.
type RunResult struct {
	Ready       bool     // it reported that it is ready
	Stopped     bool     // packdex asked it to stop
	TimedOut    bool     // Check: not ready in time
	Killed      bool     // it did not stop within Grace
	CrashReport string   // newest report written during this run, "" for none
	Reasons     []string // failure messages found in the crash report, at most 20
	Tail        []string // last 40 console lines, without colour codes
	Startup     time.Duration
}
