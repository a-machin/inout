package server

// This file is what last ran in a shell, kept so that one brought back after
// its program was lost says which shell it was. Only a cut-down form of the
// command is ever saved, as the whole of it may have a password in it. It is
// only shown, never run.

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	ranProgram = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
	ranWord    = regexp.MustCompile(`^[a-z][a-z:_-]*$`)
	ranScript  = regexp.MustCompile(`^[A-Za-z][A-Za-z_-]*\.(sh|bash|zsh|py|rb|pl|php|js|mjs|ts)$`)
	// ranSecret is a word that what follows may be the secret of.
	ranSecret = regexp.MustCompile(`pass|pwd|secret|token|auth|login|key|cred|unlock|unseal|crypt|phrase`)
)

// ranSays are the programs whose words are often a secret on its way into a
// pipe, so none after one of them are kept, wherever it comes ("time echo").
var ranSays = []string{"echo", "print", "printf"}

// ranWords is how many words are kept after the program's name.
const ranWords = 2

// ranCommand is the command args as it's safe to save: the program's name,
// then at most ranWords plain words or a script's file name, up to the first
// argument that is anything else, or that follows a word a secret might. It
// ends with "…" when there was more. It is "" for a shell on its own, and for
// a name that isn't a plain one.
func ranCommand(args []string) string {
	// npm and the like put their whole command in the first and blank the rest.
	args = slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "" })
	if len(args) == 0 {
		return ""
	}
	if !strings.HasPrefix(args[0], "/") {
		args = append(strings.Fields(args[0]), args[1:]...)
	}
	if len(args) == 0 {
		return ""
	}
	name := strings.TrimPrefix(filepath.Base(args[0]), "-")
	if !ranProgram.MatchString(name) {
		return ""
	}
	out, more := []string{name}, false
	for _, a := range args[1:] {
		if more = slices.Contains(ranSays, out[len(out)-1]); more {
			break
		}
		if script := filepath.Base(a); len(out) == 1 && ranScript.MatchString(script) {
			a = script
		} else if !ranWord.MatchString(a) {
			more = true
		}
		if more = more || len(out) > ranWords || ranSecret.MatchString(out[len(out)-1]); more {
			break
		}
		out = append(out, a)
	}
	if len(out) == 1 && slices.Contains([]string{"sh", "bash", "zsh", "fish", "dash", "ksh", "login"}, name) {
		return ""
	}
	if more {
		out = append(out, "…")
	}
	return strings.Join(out, " ")
}
