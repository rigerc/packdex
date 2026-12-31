package game

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/installer"
	"github.com/rigerc/packdex/internal/java"
	"github.com/rigerc/packdex/internal/model"
)

const noteFormat = 1

// loaderProfile is what packdex takes from the profile that the installer wrote.
type loaderProfile struct {
	MainClass string
	Libraries []library
	JVM, Game []Argument
}

// loaderNote lists what the loader's installer made, so that it runs again only
// when something of that is missing or changed.
type loaderNote struct {
	Format int        `json:"format"`
	Files  []noteFile `json:"files"`
}

type noteFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	SHA1 string `json:"sha1"`
}

func (p *preparation) notePath() string { return "ready/" + p.spec.ProfileID + ".loader.json" }

// loaderFiles returns the loader's profile and files, running its installer when
// they are not complete.
func (p *preparation) loaderFiles(ctx context.Context, with java.Java) (loaderProfile, []preparedFile, error) {
	var none loaderProfile
	note, complete := p.loaderComplete()
	if !complete {
		var err error
		if note, err = p.installLoader(ctx, with); err != nil {
			return none, nil, err
		}
	}
	profile, err := p.readProfile()
	if err != nil {
		return none, nil, err
	}
	files := make([]preparedFile, 0, len(note.Files))
	for _, f := range note.Files {
		files = append(files, preparedFile{path: f.Path, size: f.Size})
	}
	return profile, files, nil
}

// loaderComplete checks every file of the note, and removes those that changed.
func (p *preparation) loaderComplete() (loaderNote, bool) {
	note := loaderNote{Format: noteFormat, Files: nil}
	body, err := p.readFile(p.notePath())
	if err != nil || json.Unmarshal(body, &note) != nil || note.Format != noteFormat || len(note.Files) == 0 {
		return note, false
	}
	complete := true
	for _, f := range note.Files {
		target, err := p.join(f.Path)
		if err != nil {
			return note, false
		}
		if !fileMatches(target, f.Size, f.SHA1) {
			// The installer may keep a file that it finds.
			_ = os.Remove(target)
			complete = false
		}
	}
	return note, complete
}

func (p *preparation) installLoader(ctx context.Context, with java.Java) (loaderNote, error) {
	none := loaderNote{Format: noteFormat, Files: nil}
	spec := p.spec
	jar, cleanup, err := installer.Fetch(ctx, installer.Download{
		Source: p.q.Source, CacheDir: p.q.CacheDir, Loader: p.loader, Name: spec.InstallerName,
		URL: strings.Join([]string{spec.Repo, spec.Group, spec.Artifact, spec.Version, spec.InstallerName}, "/"),
	})
	if err != nil {
		return none, err
	}
	defer cleanup()

	if err := p.launcherProfiles(); err != nil {
		return none, err
	}
	// The installer writes through links, so none may lead out of the folder.
	for _, rel := range []string{"libraries", "versions", p.versionPath(spec.ProfileID, ".json")} {
		if _, err := p.join(rel); err != nil {
			return none, err
		}
	}
	profile, err := p.join(p.versionPath(spec.ProfileID, ".json"))
	if err != nil {
		return none, err
	}
	for _, old := range []string{profile, filepath.Join(p.q.Dir, filepath.FromSlash(p.notePath()))} {
		if err := os.Remove(old); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return none, prepareIOError(err, "cannot replace the old "+p.loader.Display()+" installation")
		}
	}
	if err := installer.Run(ctx, installer.Command{
		Loader: p.loader, Java: with.Path, Jar: jar,
		Args: p.client.ClientArgs(p.q.Minecraft, p.q.LoaderVersion, p.q.Dir), Env: p.q.Env, Log: p.q.Log,
	}); err != nil {
		return none, err
	}
	note, err := p.noteInstalled(jar)
	if err != nil {
		return none, err
	}
	body, err := json.Marshal(note)
	if err != nil {
		return none, prepareIOError(err, "cannot record the "+p.loader.Display()+" installation")
	}
	return note, p.writeFile(p.notePath(), body)
}

// launcherProfiles writes the file without which the installer refuses a folder.
func (p *preparation) launcherProfiles() error {
	const name = "launcher_profiles.json"
	target, err := p.join(name)
	if err != nil {
		return err
	}
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	return p.writeFile(name, []byte(`{"profiles":{}}`+"\n"))
}

func (p *preparation) readProfile() (loaderProfile, error) {
	var none loaderProfile
	rel := p.versionPath(p.spec.ProfileID, ".json")
	body, err := p.readFile(rel)
	if err != nil {
		return none, err
	}
	var v versionJSON
	if err := json.Unmarshal(body, &v); err != nil || v.MainClass == "" || v.InheritsFrom != p.q.Minecraft {
		return none, prepareDataError(err, "the profile "+rel+" of the installer is not valid for Minecraft "+p.q.Minecraft)
	}
	profile := loaderProfile{MainClass: v.MainClass, Libraries: nil, JVM: nil, Game: nil}
	if profile.Libraries, err = libraries(v.Libraries, p.q.System); err != nil {
		return none, err
	}
	if profile.JVM, err = parseArguments(v.Arguments.JVM); err != nil {
		return none, err
	}
	if profile.Game, err = parseArguments(v.Arguments.Game); err != nil {
		return none, err
	}
	return profile, nil
}

// noteInstalled checks what the installer left and lists it.
func (p *preparation) noteInstalled(jar string) (loaderNote, error) {
	none := loaderNote{Format: noteFormat, Files: nil}
	profile, err := p.readProfile()
	if errors.Is(err, fs.ErrNotExist) {
		return none, p.notCreated(p.versionPath(p.spec.ProfileID, ".json"), err)
	}
	if err != nil {
		return none, err
	}
	generated, err := generatedFiles(jar)
	if err != nil {
		return none, err
	}
	// The files of the profile must be there, the others may be.
	required := []remoteFile{{Path: p.versionPath(p.spec.ProfileID, ".json"), URL: "", SHA1: "", Size: 0}}
	for _, l := range profile.Libraries {
		required = append(required, l.file)
	}
	note := loaderNote{Format: noteFormat, Files: nil}
	seen := map[string]bool{}
	add := func(want remoteFile, must bool) error {
		if seen[want.Path] {
			return nil
		}
		target, err := p.join(want.Path)
		if err != nil {
			return err
		}
		size, sum, err := hashFile(target)
		if errors.Is(err, fs.ErrNotExist) && !must {
			return nil
		}
		if err != nil {
			return p.notCreated(want.Path, err)
		}
		if want.SHA1 != "" && (sum != want.SHA1 || want.Size > 0 && size != want.Size) {
			_ = os.Remove(target)
			return &model.Error{
				Code: model.CodeIntegrity, Message: want.Path + " does not match the size and SHA-1 in the loader's profile",
				Hint: "Try again", Entries: nil, Err: nil,
			}
		}
		seen[want.Path] = true
		note.Files = append(note.Files, noteFile{Path: want.Path, Size: size, SHA1: sum})
		return nil
	}
	for _, want := range required {
		if err := add(want, true); err != nil {
			return none, err
		}
	}
	for _, rel := range generated {
		if err := add(remoteFile{Path: rel, URL: "", SHA1: "", Size: 0}, false); err != nil {
			return none, err
		}
	}
	return note, nil
}

func (p *preparation) notCreated(rel string, err error) error {
	return &model.Error{
		Code: model.CodeServerFailed, Message: "the " + p.loader.Display() + " installer did not create " + rel,
		Hint: "Try again", Entries: nil, Err: err,
	}
}

// generatedFiles lists the libraries that the installer's processors make for the
// client. They are in no profile, but the game needs some of them.
func generatedFiles(jar string) ([]string, error) {
	bad := func(err error) error {
		return prepareDataError(err, "the installer has no install_profile.json that packdex can read")
	}
	archive, err := zip.OpenReader(jar)
	if err != nil {
		return nil, bad(err)
	}
	defer func() { _ = archive.Close() }()
	f, err := archive.Open("install_profile.json")
	if err != nil {
		return nil, bad(err)
	}
	defer func() { _ = f.Close() }()
	var install struct {
		Data map[string]struct {
			Client string `json:"client"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(f, prepareDataLimit)).Decode(&install); err != nil {
		return nil, bad(err)
	}
	var out []string
	for _, value := range install.Data {
		// Other values are literals or files inside the installer.
		inner, opened := strings.CutPrefix(value.Client, "[")
		name, closed := strings.CutSuffix(inner, "]")
		if !opened || !closed {
			continue
		}
		_, file, err := mavenName(name)
		if err != nil {
			return nil, err
		}
		out = append(out, path.Join("libraries", file))
	}
	slices.Sort(out)
	return out, nil
}

// profileJar puts the client jar under the name of the profile: NeoForge does not
// start with the plain one. It is a hard link, or a copy where linking fails.
func (p *preparation) profileJar(ctx context.Context, client prepareDownload) (preparedFile, error) {
	var none preparedFile
	rel := p.versionPath(p.spec.ProfileID, ".jar")
	source, err := p.join(client.path)
	if err != nil {
		return none, err
	}
	target, err := p.join(rel)
	if err != nil {
		return none, err
	}
	done := preparedFile{path: rel, size: client.size}
	if fileMatches(target, client.size, client.sha1) {
		return done, nil
	}
	if err := ctx.Err(); err != nil {
		return none, err
	}
	if err := os.MkdirAll(filepath.Dir(target), prepareDirMode); err != nil {
		return none, prepareIOError(err, "cannot create a folder for "+rel)
	}
	if err := linkOrCopy(os.Link, source, target); err != nil {
		return none, err
	}
	return done, nil
}

// linkOrCopy replaces target with source.
func linkOrCopy(link func(oldname, newname string) error, source, target string) error {
	temporary := target + ".part-link"
	_ = os.Remove(temporary)
	defer func() { _ = os.Remove(temporary) }() // fails once renamed
	if link(source, temporary) == nil {
		if err := os.Rename(temporary, target); err != nil {
			return prepareIOError(err, "cannot write "+target)
		}
		return nil
	}
	in, err := os.Open(source) //nolint:gosec // a checked path in the game folder
	if err != nil {
		return prepareIOError(err, "cannot read "+source)
	}
	defer func() { _ = in.Close() }()
	return prepareWrite(target, func(out io.Writer) error {
		if _, err := io.Copy(out, in); err != nil {
			return prepareIOError(err, "cannot write "+target)
		}
		return nil
	})
}
