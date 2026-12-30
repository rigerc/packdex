package cli

import (
	"testing"
)

// TestPromptPolicy walks the policy table: the CI and PACKDEX_NO_INPUT values
// that hold prompts back and the ones that do not, with the flags and a
// terminal or not.
func TestPromptPolicy(t *testing.T) {
	t.Parallel()
	for _, ci := range []string{"", "true", "1", "false", "0", "TRUE"} {
		for _, noInput := range []string{"", "true", "1", "false", "0"} {
			for _, c := range []struct {
				terminal bool
				flag     string
			}{
				{true, ""}, {true, "--json"}, {true, "--yes"}, {true, "--no-input"}, {false, ""},
			} {
				ciOn := ci != "" && ci != "0" && ci != "false"
				envOn := noInput != "" && noInput != "0" && noInput != "false"
				r := &runner{env: Env{StdinTerminal: c.terminal, Getenv: func(k string) string {
					switch k {
					case "CI":
						return ci
					case "PACKDEX_NO_INPUT":
						return noInput
					}
					return ""
				}}}
				switch c.flag {
				case "--json":
					r.json = true
				case "--yes":
					r.yes = true
				case "--no-input":
					r.noInput = true
				}
				wantCan := c.terminal && !ciOn && !envOn && c.flag != "--json" && c.flag != "--no-input"
				wantMay := wantCan && c.flag != "--yes"
				if got := r.canPrompt(); got != wantCan {
					t.Errorf("CI=%q PACKDEX_NO_INPUT=%q %s terminal=%v: canPrompt %v, want %v", ci, noInput, c.flag, c.terminal, got, wantCan)
				}
				if got := r.mayAsk(); got != wantMay {
					t.Errorf("CI=%q PACKDEX_NO_INPUT=%q %s terminal=%v: mayAsk %v, want %v", ci, noInput, c.flag, c.terminal, got, wantMay)
				}
			}
		}
	}
}

// TestCredentialHow walks the decision of config set: a terminal asks, a
// terminal without prompts refuses without reading, and a pipe is read as it is.
func TestCredentialHow(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		terminal bool
		ask      bool
		want     credentialKind
	}{
		{true, true, askCredential},
		{true, false, denyCredential},
		{false, true, pipeCredential},
		{false, false, pipeCredential},
	} {
		if got := credentialHow(c.terminal, c.ask); got != c.want {
			t.Errorf("terminal=%v mayAsk=%v: how %v, want %v", c.terminal, c.ask, got, c.want)
		}
	}
	// The flags and the environment only reach the decision through mayAsk.
	r := &runner{env: Env{Getenv: func(k string) string {
		if k == "CI" {
			return "true"
		}
		return ""
	}}}
	if got := credentialHow(r.stdinTerminalFile(), r.mayAsk()); got != pipeCredential {
		t.Errorf("no terminal, CI=true: how %v, want pipe", got)
	}
}
