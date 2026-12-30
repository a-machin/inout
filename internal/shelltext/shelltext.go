// Package shelltext says whether a command can be typed in a shell for the
// user to read and then enter.
package shelltext

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// misread is what makes a shell run something else than a line reads as: a !, or
// a ^ in front, takes a line from its history, and so do fc and zsh's r, and
// what's after a # is a comment to the reader and in a script, but not at zsh's
// prompt.
var misread = regexp.MustCompile("(!)|^(\\^)|(?:^|[\\s;&|(){}<>`])(#)|(?:^|[^\\w./=:@%+-])(r|fc)(?:$|[^\\w./=:@%+-])")

// WhyNot is why command can't be shown and typed in a shell as it is, as words
// that follow "as", and "" when it can. Somebody else may have written it, so
// what the user reads has to be what their enter runs. Only the characters of a
// plain keyboard are let through, which leaves out all that could enter it, act
// on the terminal, or draw as nothing or as something else, and nothing that's
// misread. What a program it names then does isn't looked at.
func WhyNot(command string, most int) string {
	switch {
	case command == "":
		return "it's empty"
	case command != strings.TrimSpace(command):
		return "there's a space at one end"
	case len(command) > most:
		return fmt.Sprintf("it's longer than %d characters", most)
	}
	for _, r := range command {
		switch {
		case !unicode.IsPrint(r):
			return "it has a character that can't be seen"
		case r > '~':
			return string(r) + " isn't on a plain keyboard"
		}
	}
	m := misread.FindStringSubmatch(command)
	if m == nil {
		return ""
	}
	if m[4] != "" {
		return "r and fc run something from the shell's history"
	}
	return "of the " + m[1] + m[2] + m[3] + ", which a shell can take as something else"
}
