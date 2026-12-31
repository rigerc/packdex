package install

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// GitOptions describes the pack repository of an install.
type GitOptions struct {
	URL string // may hold credentials; they are used but never stored
	Ref string // tag, branch or commit; "" is the remote's default branch
	Git string // executable; "" is "git" from PATH
	Env []string
}

// Checkout is the pack checked out below the game folder.
type Checkout struct {
	Dir    string // use as the pack folder
	Origin Origin // for Options.Origin
}

var (
	// transportPrefix matches git's remote helper syntax, such as ext::sh -c.
	transportPrefix = regexp.MustCompile(`^[A-Za-z0-9+.-]*::`)
	refPattern      = regexp.MustCompile(`^[^\x00-\x20~^:?*\[\\\x7f]+$`)
	hexPattern      = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
)

var gitProtocols = []string{"https", "http", "ssh", "git", "file"}

// checkRemote accepts URLs of known transports, scp-like remotes and paths, and
// nothing git would read as an option or a command.
func checkRemote(remote string) error {
	bad := func(why string) error {
		return fail(model.CodeUsage, "Use an https, ssh, git or file URL, or a folder", nil,
			"refusing Git URL %q: %s", StripCredentials(remote), why)
	}
	switch {
	case remote == "" || strings.HasPrefix(remote, "-"):
		return bad("it is empty or looks like an option")
	case strings.ContainsAny(remote, "\x00\r\n"):
		return bad("it has control characters")
	case transportPrefix.MatchString(remote):
		return bad("remote helpers can run commands")
	}
	host := remote
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil {
			return bad("it is not a valid URL")
		}
		if !slices.Contains(gitProtocols, u.Scheme) {
			return bad("the transport is not allowed")
		}
		host = u.Host
		if u.User != nil && strings.HasPrefix(u.User.Username(), "-") {
			return bad("the user looks like an option")
		}
		if strings.HasPrefix(u.Hostname(), "-") {
			return bad("the host looks like an option")
		}
	} else if at := strings.LastIndex(remote, "@"); at >= 0 {
		host = remote[at+1:]
	}
	if strings.HasPrefix(host, "-") {
		return bad("the host looks like an option")
	}
	return nil
}

func checkRef(ref string) error {
	if ref != "" && (strings.HasPrefix(ref, "-") || strings.HasPrefix(ref, "+") ||
		strings.Contains(ref, "..") || strings.Contains(ref, "@{") || !refPattern.MatchString(ref)) {
		return fail(model.CodeUsage, "Give a tag, branch or commit", nil, "%q is not a valid ref", ref)
	}
	return nil
}

type gitRunner struct {
	ctx    context.Context //nolint:containedctx // one short-lived helper per checkout
	exe    string
	env    []string
	remote string
}

// gitLocation are variables that would point git at another repository.
var gitLocation = map[string]bool{
	"GIT_DIR": true, "GIT_WORK_TREE": true, "GIT_INDEX_FILE": true, "GIT_OBJECT_DIRECTORY": true,
	"GIT_COMMON_DIR": true, "GIT_NAMESPACE": true, "GIT_ALTERNATE_OBJECT_DIRECTORIES": true,
}

// GitEnv strips the variables that would point git at another repository and
// turns prompts off, for running git from a command that is not a checkout.
func GitEnv(base []string) []string { return gitEnv(base) }

func gitEnv(base []string) []string {
	if base == nil {
		base = os.Environ()
	}
	env := slices.DeleteFunc(slices.Clone(base), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return gitLocation[name]
	})
	return append(env, "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL="+strings.Join(gitProtocols, ":"))
}

// run returns git's output without surrounding space.
func (g gitRunner) run(args ...string) (string, error) {
	out, err := g.output(args...)
	return strings.TrimSpace(out), err
}

// output returns git's output as written.
func (g gitRunner) output(args ...string) (string, error) {
	// Line endings must not change installed files between systems.
	full := append([]string{"-c", "core.autocrlf=false", "-c", "core.eol=lf", "-c", "core.longpaths=true"}, args...)
	cmd := exec.CommandContext(g.ctx, g.exe, full...) //nolint:gosec // an argument list; URL and ref are validated
	cmd.Env = g.env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if text := strings.TrimSpace(stderr.String()); text != "" {
			err = errors.New(g.redact(text))
		}
		return "", err
	}
	return stdout.String(), nil
}

// redact removes the credentials of the remote from git's output.
func (g gitRunner) redact(text string) string {
	text = strings.ReplaceAll(text, g.remote, StripCredentials(g.remote))
	if u, err := url.Parse(g.remote); err == nil && u.User != nil {
		secrets := []string{u.User.String(), u.RawQuery}
		if password, ok := u.User.Password(); ok {
			secrets = append(secrets, password)
		} else if u.Scheme != "ssh" {
			secrets = append(secrets, u.User.Username()) // a token used as the user name
		}
		for _, s := range secrets {
			if s != "" {
				text = strings.ReplaceAll(text, s, "***")
			}
		}
	}
	text = userinfoPattern.ReplaceAllString(text, "://")
	return queryPattern.ReplaceAllString(text, "$1")
}

var queryPattern = regexp.MustCompile(`(://[^\s'"?]*)\?[^\s'"]*`)

// Checkout fetches the repository into <game>/.packdex/source and resets that
// checkout, and nothing else, to the ref. A changed URL is cloned afresh; the
// old checkout stays until the new one is complete.
func (l *Lock) Checkout(ctx context.Context, opts GitOptions) (Checkout, error) {
	var out Checkout
	if err := checkRemote(opts.URL); err != nil {
		return out, err
	}
	if err := checkRef(opts.Ref); err != nil {
		return out, err
	}
	if err := checkMeta(l.game); err != nil {
		return out, err
	}
	exe := opts.Git
	if exe == "" {
		exe = "git"
	}
	exe, err := exec.LookPath(exe)
	if err != nil {
		return out, fail(model.CodePlatform, "Install Git and put it on PATH", err, "git was not found")
	}
	g := gitRunner{ctx: ctx, exe: exe, env: gitEnv(opts.Env), remote: opts.URL}
	public := StripCredentials(opts.URL)

	dir := filepath.Join(l.game, metaDir, sourceName)
	work := dir
	if !g.isCheckoutOf(dir, public) {
		work = dir + ".new"
		if err := os.RemoveAll(work); err != nil {
			return out, ioFail(err, "cannot remove %s", work)
		}
		if err := g.initRepo(work, public); err != nil {
			return out, fail(model.CodeInternal, "", err, "cannot create a checkout in %s", work)
		}
		defer func() { _ = os.RemoveAll(work) }()
	}
	commit, err := g.fetch(work, opts.URL, opts.Ref)
	if err != nil {
		return out, err
	}
	// -C keeps clean from being limited to the caller's current folder.
	repo := []string{"-C", work, "--git-dir", ".git", "--work-tree", "."}
	for _, args := range [][]string{
		{"checkout", "--quiet", "--force", "--detach", "--no-recurse-submodules", commit, "--"},
		{"clean", "--quiet", "-ffdx"},
	} {
		if _, err := g.run(append(slices.Clone(repo), args...)...); err != nil {
			return out, fail(model.CodeInternal, "Delete .packdex/source and try again", err, "cannot check out %s", commit)
		}
	}
	if work != dir {
		if err := os.RemoveAll(dir); err != nil {
			return out, ioFail(err, "cannot remove the old checkout")
		}
		if err := os.Rename(work, dir); err != nil {
			return out, ioFail(err, "cannot move the new checkout into place")
		}
	}
	out.Dir = dir
	out.Origin = Origin{Type: OriginGit, URL: public, Ref: opts.Ref, Commit: commit, Path: ""}
	return out, refuseLinkedPackFiles(dir)
}

// refuseLinkedPackFiles stops a repository from making packdex read a file of
// this machine in place of its own manifest or lock.
func refuseLinkedPackFiles(dir string) error {
	for _, name := range []string{"packdex.toml", "packdex.lock", "files", "jars"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fail(model.CodeUnsafePath, "Replace the link in the repository", nil, "%s is a symlink", name)
		}
	}
	return nil
}

func (g gitRunner) isCheckoutOf(dir, public string) bool {
	info, err := os.Lstat(filepath.Join(dir, ".git"))
	if err != nil || !info.IsDir() {
		return false
	}
	got, err := g.run("--git-dir", filepath.Join(dir, ".git"), "config", "--get", "remote.origin.url")
	return err == nil && got == public
}

func (g gitRunner) initRepo(dir, public string) error {
	if _, err := g.run("init", "--quiet", "--", dir); err != nil {
		return err
	}
	_, err := g.run("--git-dir", filepath.Join(dir, ".git"), "config", "remote.origin.url", public)
	return err
}

// fetch updates the branches and tags and returns the commit of ref. The URL is
// passed each time, so credentials are never written into the checkout.
func (g gitRunner) fetch(dir, remote, ref string) (string, error) {
	gitDir := filepath.Join(dir, ".git")
	fetch := func(specs ...string) error {
		args := []string{
			"--git-dir", gitDir, "fetch", "--quiet", "--force", "--prune",
			"--no-recurse-submodules", "--no-write-fetch-head", "--", remote,
		}
		_, err := g.run(append(args, specs...)...)
		return err
	}
	unreachable := func(cause error) error {
		return fail(model.CodeNetwork, "Check the URL, the network and this server's Git credentials", cause,
			"cannot fetch %s", StripCredentials(remote))
	}
	if err := fetch("+refs/heads/*:refs/remotes/origin/*", "+refs/tags/*:refs/tags/*"); err != nil {
		return "", unreachable(err)
	}
	resolve := func(name string) (string, bool) {
		commit, err := g.run("--git-dir", gitDir, "rev-parse", "--verify", "--quiet", "--end-of-options", name+"^{commit}")
		return commit, err == nil && commitPattern.MatchString(commit)
	}
	if ref == "" {
		head, err := g.run("--git-dir", gitDir, "ls-remote", "--symref", "--", remote, "HEAD")
		if err != nil {
			return "", unreachable(err)
		}
		for line := range strings.Lines(head) {
			if target, ok := strings.CutPrefix(line, "ref: refs/heads/"); ok {
				name, _, _ := strings.Cut(target, "\t")
				if commit, ok := resolve("refs/remotes/origin/" + name); ok {
					return commit, nil
				}
			}
		}
		return "", fail(model.CodeNotFound, "Name a branch with --ref", nil,
			"%s has no default branch", StripCredentials(remote))
	}
	names := []string{"refs/tags/" + ref, "refs/remotes/origin/" + ref}
	if hexPattern.MatchString(ref) {
		names = append(names, ref)
	}
	for _, name := range names {
		if commit, ok := resolve(name); ok {
			return commit, nil
		}
	}
	// A commit no branch or tag reaches must be asked for by its full name.
	if commitPattern.MatchString(ref) && fetch(ref) == nil {
		if commit, ok := resolve(ref); ok {
			return commit, nil
		}
	}
	return "", fail(model.CodeNotFound, "Check the tag, branch or commit", nil,
		"%q does not exist in %s", ref, StripCredentials(remote))
}
