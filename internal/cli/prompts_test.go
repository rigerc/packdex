package cli_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tripwire fails the test when anything is read from it. It stands in for stdin
// while prompts are off.
type tripwire struct{ t *testing.T }

func (w tripwire) Read([]byte) (int, error) {
	w.t.Helper()
	w.t.Error("stdin was read although prompts are off")
	return 0, io.EOF
}

// TestPromptsOffNeverReadStdin runs the commands that may prompt, with CI on
// and a stdin that fails the test when it is read.
func TestPromptsOffNeverReadStdin(t *testing.T) {
	t.Parallel()
	p := newEditPack(t)
	// A second pack, for the site prompt that several packs need.
	if code, _, stderr := p.run("init", "p2", "--minecraft", "1.21.1", "--loader-version", "21.1.200"); code != 0 {
		t.Fatalf("init p2: exit %d: %s", code, stderr)
	}
	p.env.Getenv = func(name string) string {
		if name == "CI" {
			return "true"
		}
		return ""
	}
	p.env.Stdin = tripwire{t: t}
	for _, c := range []struct {
		want int // the exit code; -1 is any failure
		args []string
	}{
		{2, []string{"init", "fresh"}},    // --minecraft is missing: usage, nothing asked
		{2, []string{"site", ".", "p2"}},  // several packs: --output is missing
		{-1, []string{"run", "server"}},   // the EULA needs --accept-eula here
		{0, []string{"add", "--missing"}}, // nothing is missing, so nothing is asked
		{2, []string{"play"}},             // no launcher is linked
		{2, []string{"pin"}},
		{2, []string{"why"}},
		{2, []string{"info"}},
		{2, []string{"search"}},
		{2, []string{"import"}},
		{2, []string{"config", "get"}},
		{2, []string{"config", "set"}},
		{2, []string{"config", "set", "catalog"}},
		{2, []string{"rm"}},               // keys may be picked
		{2, []string{"launcher", "link"}}, // launcher and instance may be picked
		{2, []string{"launcher", "create"}},
		{2, []string{"export"}},                    // the target may be picked
		{0, []string{"repo", "../ws", "--no-git"}}, // the pin and Pages have defaults
	} {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			code, _, stderr := p.run(c.args...)
			if code != c.want && (c.want != -1 || code == 0) {
				t.Fatalf("exit %d, want %d: %s", code, c.want, stderr)
			}
		})
	}
}

// TestPromptedCredentialPipe still reads a credential that is piped in, which
// is what CI gets instead of a prompt.
func TestPromptedCredentialPipe(t *testing.T) {
	t.Parallel()
	p := newEditPack(t)
	keyring := t.TempDir()
	p.env.Secrets = fileStore(keyring)
	p.env.Getenv = func(name string) string {
		if name == "CI" {
			return "true"
		}
		return ""
	}
	p.env.Stdin = strings.NewReader("s3cret-pipe\n")
	code, stdout, stderr := p.run("config", "set", "github_token")
	if code != 0 {
		t.Fatalf("exit %d: %s%s", code, stdout, stderr)
	}
	data, err := os.ReadFile(filepath.Join(keyring, "github_token")) // #nosec G304 -- a test keyring
	if err != nil || string(data) != "s3cret-pipe" {
		t.Fatalf("keyring holds %q, %v", data, err)
	}
}
