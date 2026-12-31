package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/rigerc/packdex/internal/installer"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

const loaderUserArgs = "user_jvm_args.txt"

// InstallLoader makes sure this loader version is installed in q.Dir.
func InstallLoader(ctx context.Context, q LoaderQuery) (Loader, error) {
	none := Loader{LaunchFile: "", Installed: false}
	if err := model.CheckMinecraft(q.Minecraft); err != nil {
		return none, err
	}
	l, err := loader.Get(q.Loader)
	if err != nil {
		return none, err
	}
	badVersion := func() error {
		return &model.Error{
			Code:    model.CodeManifestInvalid,
			Message: fmt.Sprintf("invalid %s version %q", l.Display(), q.Version),
			Hint:    "Use a version as " + l.Display() + " publishes it, such as " + l.VersionExample(),
			Entries: nil,
			Err:     nil,
		}
	}
	if !l.ValidVersion(q.Version) {
		return none, badVersion()
	}
	if err := loader.CheckLine(q.Loader, q.Minecraft, q.Version); err != nil {
		return none, err
	}
	serverInstall, err := loader.Server(q.Loader)
	if err != nil {
		return none, err
	}
	spec, ok := serverInstall.ServerInstall(q.Minecraft, q.Version, runtime.GOOS)
	if !ok {
		return none, badVersion()
	}
	dir, err := filepath.Abs(q.Dir)
	if err != nil || q.Dir == "" {
		return none, loaderIOError(err, "no server folder")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return none, loaderIOError(err, "cannot create the server folder")
	}
	if err := loaderCheckLinks(dir, spec); err != nil {
		return none, err
	}
	launch, err := model.SafeJoin(dir, spec.LaunchFile)
	if err != nil {
		return none, err
	}
	marker, err := model.SafeJoin(dir, spec.Marker)
	if err != nil {
		return none, err
	}
	// The marker tells what the launch file is for: Fabric's has the same name for
	// every version.
	if noted, err := os.ReadFile(marker); err == nil && loaderIsFile(launch) && //nolint:gosec // a checked path in the server folder
		strings.TrimSpace(string(noted)) == spec.Installed {
		return Loader{LaunchFile: spec.LaunchFile, Installed: false}, nil
	}

	installerURL := strings.Join([]string{spec.Repo, spec.Group, spec.Artifact, spec.Version, spec.InstallerName}, "/")
	jar, cleanup, err := installer.Fetch(ctx, installer.Download{
		Source: q.Source, CacheDir: q.CacheDir, Loader: l, URL: installerURL, Name: spec.InstallerName,
	})
	if err != nil {
		return none, err
	}
	defer cleanup()

	// From here on the old installation, if any, does not count.
	for _, file := range []string{marker, launch} {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return none, loaderIOError(err, "cannot replace the old "+l.Display()+" installation")
		}
	}
	if err := loaderRun(ctx, q, l, jar, serverInstall.InstallArgs(q.Minecraft, q.Version, dir), dir); err != nil {
		return none, err
	}
	if launch, err = model.SafeJoin(dir, spec.LaunchFile); err != nil {
		return none, err
	}
	if !loaderIsFile(launch) {
		return none, &model.Error{
			Code:    model.CodeServerFailed,
			Message: "the " + l.Display() + " installer finished but did not create " + spec.LaunchFile,
			Hint:    "Delete the server folder's libraries folder and try again",
			Entries: nil,
			Err:     nil,
		}
	}
	if marker, err = model.SafeJoin(dir, spec.Marker); err != nil {
		return none, err
	}
	if err := os.WriteFile(marker, []byte(spec.Installed+"\n"), 0o600); err != nil {
		return none, loaderIOError(err, "cannot record the "+l.Display()+" installation")
	}
	return Loader{LaunchFile: spec.LaunchFile, Installed: true}, nil
}

func loaderIOError(err error, message string) error {
	return &model.Error{Code: model.CodeInternal, Message: message, Hint: "", Entries: nil, Err: err}
}

func loaderIsFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

// loaderCheckLinks refuses links through which the installer, or the server
// later, would reach outside dir.
func loaderCheckLinks(dir string, spec loader.ServerSpec) error {
	names := []string{"libraries", "run.sh", "run.bat", loaderUserArgs, spec.LaunchFile}
	if spec.Extra != "" {
		names = append(names, spec.Extra)
	}
	for _, rel := range names {
		if _, err := model.SafeJoin(dir, rel); err != nil {
			return err
		}
	}
	libraries, err := filepath.EvalSymlinks(filepath.Join(dir, "libraries"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return loaderIOError(err, "cannot inspect the libraries folder")
	}
	return filepath.WalkDir(libraries, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return loaderIOError(err, "cannot inspect the libraries folder")
		}
		// Windows reports junctions as irregular files.
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
			return nil
		}
		rel, err := filepath.Rel(libraries, p)
		if err != nil {
			return loaderIOError(err, "cannot inspect the libraries folder")
		}
		_, err = model.SafeJoin(dir, path.Join("libraries", filepath.ToSlash(rel)))
		return err
	})
}

// loaderRun runs the installer and keeps the user's user_jvm_args.txt.
func loaderRun(ctx context.Context, q LoaderQuery, l loader.Loader, jar string, args []string, dir string) (result error) {
	userArgs := filepath.Join(dir, loaderUserArgs)
	before, err := os.ReadFile(userArgs) //nolint:gosec // checked by loaderCheckLinks
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return loaderIOError(err, "cannot read "+loaderUserArgs)
	default:
		defer func() {
			after, err := os.ReadFile(userArgs) //nolint:gosec // as above
			if err == nil && string(after) == string(before) {
				return
			}
			if err := os.WriteFile(userArgs, before, 0o600); err != nil && result == nil { //nolint:gosec // as above
				result = loaderIOError(err, "cannot restore "+loaderUserArgs)
			}
		}()
	}

	return installer.Run(ctx, installer.Command{
		Loader: l, Java: q.Java.Path, Jar: jar, Args: args, Env: q.Env, Log: q.Log,
	})
}
