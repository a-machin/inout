package claude

// This file keeps what a command is given out of what's shown, saved and passed
// on, as it can be a password. Only the program's name is taken from a command,
// and what Claude says of it when that repeats nothing that could be one.

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/AaronMachin/inout/internal/shellcmd"
)

// Describes is description, what Claude says command does, or "" when it has
// something of the command's in it that isn't an ordinary word.
func Describes(description, command string) string {
	description, command = oneLine(description), oneLine(command)
	said, has := plainly(description), plainly(command)
	if said == "" || strings.Contains(has, said) || strings.Contains(has, " ") && strings.Contains(said, has) {
		return ""
	}
	afterSecret := 0 // how many more words could be the secret one names
	for _, w := range strings.Fields(description) {
		word := strings.TrimFunc(visible(w), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
		if len([]rune(word)) > 2 && (afterSecret > 0 || !ordinary(word)) && strings.Contains(has, plainly(word)) {
			return ""
		}
		afterSecret--
		if namesSecret.MatchString(word) {
			afterSecret = 2
		}
	}
	return description
}

// plainly is text with nothing in it that can differ in a copy of it: quotes,
// characters that can't be seen, and capitals.
func plainly(text string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if strings.ContainsRune("'\"`\\“”‘’", r) {
			return -1
		}
		return r
	}, visible(text)))
}

func visible(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cf, unicode.Cc) {
			return -1
		}
		return r
	}, text)
}

// ordinary reports whether word is a plain word, a short number, or a file or
// folder named in plain words.
func ordinary(word string) bool { return plainWord.MatchString(word) }

var (
	plainWord   = regexp.MustCompile(`^([A-Z]?[a-z]+|[A-Z]+|[0-9]{1,5})([./_-]+([A-Z]?[a-z]+|[A-Z]+))*$`)
	namesSecret = regexp.MustCompile(`(?i)(password|passphrase|passcode|token|secret|key|credentials?|pin)$`)
)

// commandSummary is what a tab says of command: what Claude says it does, or else the
// name of the program it starts, or "".
func commandSummary(description, command string) string {
	if said := Describes(description, command); said != "" {
		return cut(said, SummaryLength)
	}
	return shellcmd.Program(command)
}

// AskShown is what an agent asks leave for, without the command that can be in
// it: "approve Bash: make" of Claude's "approve Bash: make KEY=abc". It's "" when
// what's said can't be told from a command.
func AskShown(ask string) string {
	if rest, ok := strings.CutPrefix(ask, "approve "); ok {
		tool, command, _ := strings.Cut(rest, ":")
		if !toolName.MatchString(tool) {
			return ""
		}
		if tool == "Bash" {
			if program := shellcmd.Program(command); program != "" {
				tool += ": " + program
			}
		}
		return "approve " + tool
	}
	if i := strings.IndexAny(ask, ":$`'\""); i >= 0 {
		ask = ask[:i]
	}
	words := strings.Fields(ask)
	if slices.ContainsFunc(words, func(w string) bool { return !ordinary(strings.TrimRight(w, "?.,!…")) }) {
		return ""
	}
	return strings.Join(words, " ")
}

// toolName is a tool as Claude names it: "Bash", "Edit Notebook", "mcp__till__ring".
var toolName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*( [A-Z][a-z]+)*$`)

// CutDown is a tool's line as an InOut from before saved it, which could have the
// command in it. Those now have a colon.
func CutDown(line string) string {
	if strings.HasPrefix(line, "Bash ") {
		return "Bash"
	}
	return line
}
