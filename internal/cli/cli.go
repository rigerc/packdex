// Package cli defines the packdex commands: flags, prompts, and text or JSON
// output. The work itself is in internal/app.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/secrets"
	"github.com/rigerc/packdex/internal/userconfig"
	"github.com/rigerc/packdex/internal/workspace"
)

// Env is what the process provides. Tests replace it.
type Env struct {
	Version string
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	Getenv  func(string) string
	// Environ is the whole environment, as for os.Environ. Programs that packdex
	// starts for a server get it without the credentials.
	Environ    []string
	Dir        string // working folder
	ConfigPath string // "" means the default
	Endpoints  app.Endpoints
	// Secrets is the keyring that holds the user's credentials; nil is none.
	Secrets secrets.Store
	// Open shows a file in the user's browser; nil is not possible.
	Open func(path string) error
	// Interactive is true when progress may be shown.
	Interactive bool
	// StdinTerminal is true when stdin and stderr are both terminals, which is
	// what a prompt needs.
	StdinTerminal bool
}

// Output is a command's result. Data goes into the JSON envelope; Text prints
// the same for people. A command may return both an Output and an error, for
// example a failed export check.
type Output struct {
	Data     json.Marshaler
	Text     func(w io.Writer) error
	Warnings []model.Warning
}

// JSON adapts any value to Output.Data.
type JSON[T any] struct{ V T }

// MarshalJSON implements json.Marshaler.
func (j JSON[T]) MarshalJSON() ([]byte, error) { return json.Marshal(j.V) }

type runner struct {
	env     Env
	json    bool
	yes     bool
	noInput bool
	catalog string
	dir     string // --dir, as given
	pack    string // --pack, as given
	// prompter is the one prompter of this run, created on demand. Sharing it
	// keeps answers that the reader has buffered for later questions.
	prompter prompter
}

// envOff reports whether a variable holds prompts back. It counts as set when
// it is not empty, 0 or false.
func (r *runner) envOff(name string) bool {
	v := strings.ToLower(r.env.Getenv(name))
	return v != "" && v != "0" && v != "false"
}

// canPrompt reports whether the EULA may be asked: stdin and stderr are
// terminals, and nothing asks packdex to hold back.
func (r *runner) canPrompt() bool {
	return r.env.StdinTerminal && !r.json && !r.noInput && !r.envOff("PACKDEX_NO_INPUT") && !r.envOff("CI")
}

// mayAsk reports whether any other prompt may be shown.
func (r *runner) mayAsk() bool { return r.canPrompt() && !r.yes }

// Run executes one command line and returns the exit code (SPEC section 8).
func Run(ctx context.Context, env Env, args []string) int {
	r := &runner{env: env, json: false, yes: false, catalog: "", dir: "", pack: ""}
	root := r.root()
	root.SetArgs(args)
	root.SetIn(env.Stdin)
	root.SetOut(env.Stdout)
	root.SetErr(env.Stderr)
	err := root.ExecuteContext(ctx)
	if err == nil {
		return 0
	}
	var done *reported
	if errors.As(err, &done) {
		return ExitCode(done.err)
	}
	// Cobra found the mistake: unknown command, bad flag, wrong arguments.
	// A flag error can stop parsing before --json is seen.
	r.json = r.json || wantsJSON(args)
	usage := &model.Error{Code: model.CodeUsage, Message: err.Error(), Hint: "Run packdex --help", Entries: nil, Err: nil}
	r.finish(Output{Data: nil, Text: nil, Warnings: nil}, false, usage)
	return ExitCode(usage)
}

// wantsJSON looks for --json where flag parsing did not get that far.
func wantsJSON(args []string) bool {
	want := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--json" {
			want = true
		} else if value, ok := strings.CutPrefix(arg, "--json="); ok {
			on, err := strconv.ParseBool(value)
			want = on || err != nil
		}
	}
	return want
}

// help is the body of a command that only groups others. Help is text, so with
// --json it is a usage error instead.
func (r *runner) help(cmd *cobra.Command, _ []string) error {
	if r.json {
		return errors.New(cmd.CommandPath() + " needs a command")
	}
	return cmd.Help()
}

// reported wraps an error that has already been shown.
type reported struct{ err error }

func (r *reported) Error() string { return r.err.Error() }
func (r *reported) Unwrap() error { return r.err }

func (r *runner) root() *cobra.Command {
	root := &cobra.Command{
		Use:           "packdex",
		Short:         "Build and maintain NeoForge, Fabric and Quilt modpacks for Modrinth and CurseForge",
		Version:       r.env.Version,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE:          r.help,
	}
	f := root.PersistentFlags()
	f.BoolVar(&r.json, "json", false, "print one JSON object on stdout")
	f.BoolVarP(&r.yes, "yes", "y", false, "skip optional prompts (never accepts the EULA)")
	f.BoolVar(&r.noInput, "no-input", false, "never prompt; fail when input is missing")
	f.StringVar(&r.catalog, "catalog", "", "where to look projects up: auto, moddex or direct")
	f.StringVarP(&r.dir, "dir", "C", "", "run as if started in this folder; a packdex.toml stands for its folder")
	// It only fails for a flag that does not exist.
	_ = root.MarkPersistentFlagDirname("dir")
	root.AddCommand(r.packCommands()...)
	root.AddCommand(r.packFlag(r.editCommands()...)...)
	root.AddCommand(r.packFlag(r.runCommand(), r.launcherCommand(), r.playCommand())...)
	return root
}

// action is a command body.
type action func(ctx context.Context, d *app.Deps) (Output, error)

// do builds the dependencies, runs fn and reports its result. Every RunE ends
// with it or with doLocal.
func (r *runner) do(cmd *cobra.Command, fn action) error { return r.run(cmd, fn, true) }

// doLocal is do for a command that needs no credential. It does not
// open the keyring, which may prompt.
func (r *runner) doLocal(cmd *cobra.Command, fn action) error { return r.run(cmd, fn, false) }

func (r *runner) run(cmd *cobra.Command, fn action, credentials bool) error {
	var (
		d        *app.Deps
		warnings []model.Warning
	)
	err := r.enterDir(cmd)
	if err == nil {
		d, warnings, err = r.deps(cmd.Context(), credentials)
	}
	if err == nil {
		err = r.enterPack(cmd, d)
	}
	if err != nil {
		r.finish(Output{Data: nil, Text: nil, Warnings: nil}, false, err)
		return &reported{err}
	}
	out, err := fn(cmd.Context(), d)
	// Asked for after fn, which may have moved a credential out of the file.
	out.Warnings = slices.Concat(d.CredentialsInFile(), warnings, out.Warnings, d.Catalog.Warnings())
	r.finish(out, d.Catalog.Degraded(), err)
	if err != nil {
		return &reported{err}
	}
	return nil
}

// enterDir makes the folder given with --dir the working folder of this run. An
// empty value is an error: it is most likely an unset variable, and going on
// would change the pack in the current folder.
func (r *runner) enterDir(cmd *cobra.Command) error {
	if !cmd.Flags().Changed("dir") {
		return nil
	}
	bad := func(message string, err error) error {
		return &model.Error{Code: model.CodeUsage, Message: message, Hint: "Give a folder or the path of a " + manifest.Filename, Entries: nil, Err: err}
	}
	if r.dir == "" {
		return bad("--dir is empty", nil)
	}
	dir := r.dir
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(r.env.Dir, dir)
	}
	dir = filepath.Clean(dir)
	info, err := os.Stat(dir)
	switch {
	case err != nil:
		return bad("cannot use --dir "+r.dir, err)
	case info.IsDir():
	case info.Mode().IsRegular() && filepath.Base(dir) == manifest.Filename:
		dir = filepath.Dir(dir)
	default:
		return bad("--dir "+r.dir+" is not a folder", nil)
	}
	r.env.Dir = dir
	return nil
}

// packFlag gives commands that work on a pack, and the ones below them, --pack.
func (r *runner) packFlag(cmds ...*cobra.Command) []*cobra.Command {
	for _, cmd := range cmds {
		cmd.PersistentFlags().StringVar(&r.pack, "pack", "", "use this pack of the workspace, by its folder name in packs/")
	}
	return cmds
}

// enterPack applies --pack, and says how a pack of the workspace is found when
// the command starts outside of one. Paths still start from the working folder.
func (r *runner) enterPack(cmd *cobra.Command, d *app.Deps) error {
	// Not held back by --json: it tells which pack a command changes.
	d.FoundPack = func(name string) {
		_, _ = fmt.Fprintln(r.env.Stderr, "Using "+workspace.PacksFolder+"/"+clean(name))
	}
	if r.mayAsk() {
		d.ChoosePack = func(names []string) (int, error) {
			return r.prompts().Select(cmd.Context(), "Pack:", names)
		}
	}
	if !cmd.Flags().Changed("pack") {
		return nil
	}
	return d.SelectPack(r.env.Dir, r.pack)
}

func (r *runner) deps(ctx context.Context, credentials bool) (*app.Deps, []model.Warning, error) {
	path := r.env.ConfigPath
	if path == "" {
		p, err := userconfig.Path()
		if err != nil {
			return nil, nil, err
		}
		path = p
	}
	cfg, err := userconfig.Load(path, r.env.Getenv)
	if err != nil {
		return nil, nil, err
	}
	switch r.catalog {
	case "":
	case "auto", "moddex", "direct":
		cfg.Catalog = r.catalog
	default:
		return nil, nil, &model.Error{Code: model.CodeUsage, Message: "--catalog must be auto, moddex or direct", Hint: "", Entries: nil, Err: nil}
	}
	var store secrets.Store = secrets.None{}
	if r.env.Secrets != nil {
		store = r.env.Secrets
	}
	var warnings []model.Warning
	if credentials {
		warnings = app.LoadCredentials(ctx, &cfg, store)
	}
	d, err := app.NewDeps(r.env.Version, cfg, path, r.env.Endpoints)
	if err != nil {
		return nil, nil, err
	}
	d.Secrets = store
	return d, warnings, nil
}

type envelopeError struct {
	Code    model.Code `json:"code"`
	Message string     `json:"message"`
	Hint    string     `json:"hint,omitempty"`
	Entries []string   `json:"entries,omitempty"`
}

type envelope struct {
	Schema   int             `json:"schema"`
	OK       bool            `json:"ok"`
	Degraded bool            `json:"degraded"`
	Data     json.Marshaler  `json:"data"`
	Warnings []model.Warning `json:"warnings"`
	Error    *envelopeError  `json:"error,omitempty"`
}

// finish prints the one result of a run.
func (r *runner) finish(out Output, degraded bool, err error) {
	if r.json {
		r.finishJSON(out, degraded, err)
		return
	}
	if out.Text != nil {
		if werr := out.Text(r.env.Stdout); werr != nil && err == nil {
			_, _ = fmt.Fprintln(r.env.Stderr, "error:", werr)
		}
	}
	for _, w := range out.Warnings {
		_, _ = fmt.Fprintln(r.env.Stderr, "warning:", w.Message)
	}
	if err == nil {
		return
	}
	_, _ = fmt.Fprintln(r.env.Stderr, "error:", err)
	var me *model.Error
	if errors.As(err, &me) {
		for _, e := range me.Entries {
			_, _ = fmt.Fprintln(r.env.Stderr, "  -", clean(e))
		}
		if me.Hint != "" {
			_, _ = fmt.Fprintln(r.env.Stderr, "hint:", me.Hint)
		}
	}
}

func (r *runner) finishJSON(out Output, degraded bool, err error) {
	e := envelope{Schema: 1, OK: err == nil, Degraded: degraded, Data: out.Data, Warnings: out.Warnings, Error: nil}
	if e.Data == nil {
		e.Data = JSON[struct{}]{}
	}
	if e.Warnings == nil {
		e.Warnings = []model.Warning{}
	}
	if err != nil {
		e.Error = &envelopeError{Code: model.CodeOf(err), Message: err.Error(), Hint: "", Entries: nil}
		var me *model.Error
		if errors.As(err, &me) {
			e.Error.Hint, e.Error.Entries = me.Hint, me.Entries
		}
	}
	enc := json.NewEncoder(r.env.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if werr := enc.Encode(e); werr != nil {
		_, _ = fmt.Fprintln(r.env.Stderr, "error:", werr)
	}
}

// ExitCode maps an error to the process exit code (SPEC section 8).
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	switch model.CodeOf(err) {
	case model.CodeUsage, model.CodePackAmbiguous:
		return 2
	case model.CodePackNotFound, model.CodeManifestInvalid, model.CodeLockInvalid, model.CodeLockStale,
		model.CodeFormatTooNew, model.CodeStateInvalid, model.CodeImportInvalid:
		return 3
	case model.CodeNoVersion, model.CodeConflict, model.CodeAmbiguous, model.CodeNotFound,
		model.CodeLoaderUnsatisfied:
		return 4
	case model.CodeNetwork, model.CodePlatform, model.CodeUnauthorized, model.CodeRateLimited,
		model.CodeKeyMissing, model.CodeManualDownload:
		return 5
	case model.CodeIntegrity, model.CodeUnsafePath:
		return 6
	case model.CodeBundleBlocked, model.CodeStrict, model.CodeUpdatesFound, model.CodeEULA:
		return 7
	case model.CodeServerFailed, model.CodeGameFailed:
		return 8
	default:
		return 1
	}
}
