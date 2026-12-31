package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/magiconair/properties"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/java"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/server"
)

// Warning codes of run server.
const (
	WarnServerCrashed model.Code = "server_crashed"
	WarnServerKilled  model.Code = "server_killed"
)

// RunServerRequest describes one `run server`.
type RunServerRequest struct {
	WorkDir    string
	Check      bool
	AcceptEULA bool
	Frozen     bool
	Timeout    time.Duration // with Check
	Port       int           // 0 is the pack's, or with Check a free one
	Environ    []string      // as os.Environ
	// Confirm asks the user to accept the EULA; nil when nobody can be asked.
	Confirm  func(ctx context.Context, url string) (bool, error)
	Stdin    io.Reader // the server's console input
	Console  io.Writer // what the installer and server print
	Progress Progress
}

// RunServerResult says what became of the server. Text from the server has no
// control characters.
type RunServerResult struct {
	Folder        string    `json:"folder"`
	Minecraft     string    `json:"minecraft"`
	Loader        string    `json:"loader"`
	LoaderVersion string    `json:"loader_version"`
	Java          java.Java `json:"java"`
	// JavaSettings are the server settings of the pack and local.toml, with the
	// estimate where no memory is set. The folder's user_jvm_args.txt can still
	// override them.
	JavaSettings   JavaView `json:"java_settings"`
	Ready          bool     `json:"ready"`
	StartupSeconds float64  `json:"startup_seconds"`
	CrashReport    string   `json:"crash_report"`
	Reasons        []string `json:"reasons"`
	// Started is set when the server process was run.
	Started bool `json:"-"`
}

// RunServer installs the server side of the pack around WorkDir and its loader,
// and runs it (SPEC section 4.5). The folder's install lock is held until the
// server has ended.
func (d *Deps) RunServer(ctx context.Context, q RunServerRequest) (RunServerResult, []model.Warning, error) {
	res := RunServerResult{
		Folder: "", Minecraft: "", Loader: "", LoaderVersion: "", Java: java.Java{Path: "", Major: 0, Version: ""},
		JavaSettings: JavaView{},
		Ready:        false, StartupSeconds: 0, CrashReport: "", Reasons: []string{}, Started: false,
	}
	var warnings []model.Warning
	packDir, err := d.findPack(q.WorkDir)
	if err != nil {
		return res, nil, err
	}
	p, err := OpenPack(packDir)
	if err != nil {
		return res, nil, err
	}
	res.Minecraft, res.Loader, res.LoaderVersion = p.Manifest.Minecraft, p.Manifest.Loader.Name, p.Manifest.Loader.Version
	local, err := install.ReadLocal(packDir)
	if err != nil {
		return res, nil, err
	}
	if res.Folder, err = serverFolder(packDir, local, q.Check); err != nil {
		return res, nil, err
	}
	env := server.ChildEnv(q.Environ)

	// Everything that can fail cheaply comes before the downloads. The install
	// does not change the Java settings, so they are read only here.
	settings, err := mergeJava(p.Manifest, local, model.SideServer)
	if err != nil {
		return res, nil, err
	}
	res.JavaSettings, _ = javaView(p.Manifest, local, model.SideServer)
	if err := d.acceptedEULA(ctx, q, packDir, res.Folder, env); err != nil {
		return res, nil, err
	}
	source := serverSource{d.files}
	major, err := java.RequiredJava(ctx, source, res.Minecraft)
	if err != nil {
		return res, nil, err
	}
	chosen, warnings, err := java.FindJava(ctx, java.Query{
		Major: major, Paths: d.Config.JavaPaths,
	})
	if err != nil {
		return res, warnings, err
	}
	res.Java = chosen

	held, err := install.Acquire(res.Folder)
	if err != nil {
		return res, warnings, err
	}
	defer func() { _ = held.Close() }()
	if q.Check {
		if err := emptyCheckFolder(res.Folder, serverFiles(p.Manifest)); err != nil {
			return res, warnings, err
		}
	}
	to := ""
	if q.Check {
		to = res.Folder
	}
	_, found, err := d.install(ctx, InstallRequest{
		WorkDir: packDir, Source: "", To: to, Ref: "", Side: model.SideServer, Frozen: q.Frozen, Overwrite: false, Force: false,
		DryRun: false, Progress: q.Progress,
	}, installHold{lock: held, forget: q.Check})
	// The loader is installed below, so an older one in the folder is expected.
	warnings = append(warnings, slices.DeleteFunc(found, func(w model.Warning) bool { return w.Code == WarnLoaderMismatch })...)
	if err != nil {
		return res, warnings, err
	}
	if err := writeEULA(packDir, res.Folder, env); err != nil {
		return res, warnings, err
	}
	port := q.Port
	if q.Check {
		if err := bindLocal(res.Folder); err != nil {
			return res, warnings, err
		}
		if port == 0 {
			if port, err = freePort(ctx); err != nil {
				return res, warnings, err
			}
		}
	}

	q.Progress.say(StageLoader, "preparing %s %s", loader.Display(p.Manifest.Loader.Name), res.LoaderVersion)
	installed, err := server.InstallLoader(ctx, server.LoaderQuery{
		Dir: res.Folder, Minecraft: res.Minecraft, Loader: p.Manifest.Loader.Name, Version: res.LoaderVersion,
		Java: chosen, CacheDir: d.cacheDir, Source: source, Env: env, Log: q.Console,
	})
	if err != nil {
		return res, warnings, err
	}
	var args []string
	if port != 0 {
		args = []string{"--port", strconv.Itoa(port)}
	}
	if settings.Memory == 0 && !server.SetsHeap(res.Folder, env) {
		// The install can have changed the lock.
		if p, err = OpenPack(packDir); err != nil {
			return res, warnings, err
		}
		need, err := d.memoryNeed(p, model.SideServer)
		if err != nil {
			return res, warnings, err
		}
		settings.Memory = need.atLeast(settings.MinMemory)
		res.JavaSettings.Memory = estimated(settings.Memory)
		warnings = append(warnings, need.warnings()...)
	}
	q.Progress.say(StageStart, "starting the server%s", withSettings(res.JavaSettings))
	run, err := server.Run(ctx, server.RunQuery{
		Dir: res.Folder, Java: chosen, Settings: settings, Loader: p.Manifest.Loader.Name, LaunchFile: installed.LaunchFile, Args: args, Env: env, Stdin: q.Stdin,
		Console: q.Console, Check: q.Check, Timeout: q.Timeout, Grace: 0, Now: d.Now,
	})
	// An interrupted check is reported like any server that did not get ready.
	if err != nil && (ctx.Err() == nil || !errors.Is(err, ctx.Err())) {
		return res, warnings, err
	}
	res.Started, res.Ready = true, run.Ready
	res.StartupSeconds = run.Startup.Seconds()
	res.CrashReport = oneLine(run.CrashReport)
	for _, reason := range run.Reasons {
		res.Reasons = append(res.Reasons, oneLine(reason))
	}
	if !run.Ready {
		return res, warnings, notReady(ctx, q, res, run, !settings.IsZero())
	}
	// Ctrl+C is the normal end of a server; what it reports then is not a crash.
	if res.CrashReport != "" || len(res.Reasons) > 0 && ctx.Err() == nil {
		message := "the server failed after it was ready: " + strings.Join(res.Reasons, "; ")
		if res.CrashReport != "" {
			message += " (crash report: " + res.CrashReport + ")"
		}
		warnings = append(warnings, model.Warning{Code: WarnServerCrashed, Message: message, Entries: nil})
	}
	if run.Killed {
		warnings = append(warnings, model.Warning{
			Code: WarnServerKilled, Message: "the server did not stop in time and was ended", Entries: nil,
		})
	}
	return res, warnings, nil
}

// withSettings names the Java settings in use for a progress line, "" for none.
func withSettings(v JavaView) string {
	var parts []string
	if v.Memory.From != JavaUnset {
		parts = append(parts, fmt.Sprintf("memory %s (%s)", v.Memory.Value, v.Memory.From))
	}
	if v.MinMemory.From != JavaUnset {
		parts = append(parts, fmt.Sprintf("min_memory %s (%s)", v.MinMemory.Value, v.MinMemory.From))
	}
	if v.Flags.From != JavaUnset {
		flags := "no JVM flags"
		if len(v.Flags.Value) > 0 {
			flags = "JVM flags " + strings.Join(v.Flags.Value, " ")
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", flags, v.Flags.From))
	}
	if len(parts) == 0 {
		return ""
	}
	return " with " + strings.Join(parts, ", ")
}

// notReady explains a server that did not get ready; configured says that
// packdex passed Java settings to it.
func notReady(ctx context.Context, q RunServerRequest, res RunServerResult, run server.RunResult, configured bool) error {
	message := "the server stopped before it was ready"
	hint := "See the logs in " + filepath.Join(res.Folder, "logs")
	switch {
	case run.TimedOut:
		message = "the server was not ready within " + q.Timeout.String() + " (timed out)"
	case ctx.Err() != nil:
		message = "interrupted before the server was ready"
	case configured && server.JVMRefused(run.Tail):
		message = "Java did not start with the server settings of packdex java and user_jvm_args.txt"
		hint = "Compare packdex java with " + filepath.Join(res.Folder, "user_jvm_args.txt") +
			": they may choose different garbage collectors, the memory may not fit, or this Java may not know a flag. " +
			"packdex java set --local --server -- replaces the pack's JVM flags on this computer, " +
			"and --memory and --min-memory its memory"
	}
	if res.CrashReport != "" {
		message += "\ncrash report: " + res.CrashReport
	}
	if len(run.Tail) > 0 {
		message += "\nlast lines:"
		for _, line := range run.Tail {
			message += "\n  " + oneLine(line)
		}
	}
	return &model.Error{
		Code: model.CodeServerFailed, Message: message, Hint: hint,
		Entries: slices.Clone(res.Reasons), Err: nil,
	}
}

// oneLine drops control characters: the text may come from a mod.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case unicode.IsControl(r):
			return '?'
		}
		return r
	}, s)
}

// freePort asks the system for a port that is free now.
func freePort(ctx context.Context) (int, error) {
	var config net.ListenConfig
	listener, err := config.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, ioError("cannot find a free port", err)
	}
	address, ok := listener.Addr().(*net.TCPAddr)
	if err := listener.Close(); err != nil || !ok {
		return 0, ioError("cannot find a free port", errors.Join(err, errors.ErrUnsupported))
	}
	return address.Port, nil
}

// bindLocal makes the check server listen on this machine only and keeps the
// pack's other settings.
func bindLocal(dir string) error {
	const name = "server.properties"
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ioError("cannot open "+dir, err)
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return ioError("cannot read "+name, err)
	}
	// Minecraft does not expand ${}, so neither may this.
	loader := properties.Loader{Encoding: properties.UTF8, DisableExpansion: true, IgnoreMissing: false}
	settings, err := loader.LoadBytes(data)
	if err != nil {
		return ioError("cannot parse "+name, err)
	}
	settings.DisableExpansion = true
	settings.WriteSeparator = "="
	if _, _, err := settings.Set("server-ip", "127.0.0.1"); err != nil {
		return ioError("cannot set server-ip in "+name, err)
	}
	var out bytes.Buffer
	if _, err := settings.WriteComment(&out, "# ", properties.UTF8); err != nil {
		return ioError("cannot encode "+name, err)
	}
	if err := root.WriteFile(name, out.Bytes(), 0o644); err != nil {
		return ioError("cannot write "+name, err)
	}
	return nil
}
