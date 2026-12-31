package shellcmd

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Program is the name of the first program command starts, and nothing else of
// it, as the rest can hold a password. It's "" when that can't be told, and for
// a word that's neither a script's path nor a program this computer has, as that
// could be anything.
func Program(command string) string {
	runs := Runs(command, "")
	if len(runs) == 0 {
		return ""
	}
	word := runs[0].Words[0]
	name := filepath.Base(word)
	if !plainName.MatchString(name) {
		return ""
	}
	if !strings.Contains(word, "/") {
		if _, err := lookPath(word); err != nil {
			return ""
		}
	}
	return name
}

var (
	plainName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._+-]{0,30}$`)
	lookPath  = exec.LookPath
)
