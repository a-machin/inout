package server

import (
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/term"
)

// This file is telling from a screen that a program asks something. It goes by how
// questions are usually written, so it's a second check wherever there can be a first.

// rowsOf is tm's screen as plain text, and the row its cursor is on.
func rowsOf(tm *term.Term) (rows []string, at int) {
	lines, cursor, _ := tm.Screen()
	for _, l := range lines {
		rows = append(rows, ansi.Strip(l))
	}
	return rows, cursor.Y
}

// near is where in rows a question can be: the row the cursor is on, at, and the last n
// with something on them, as one can be in a box or have its answers under it, with the
// cursor hidden. Under a prompt it's only the prompt's row: what's above has been answered.
func near(rows []string, at, n int) (out []string) {
	if at >= 0 && at < len(rows) {
		out = append(out, rows[at])
		if promptEnd().MatchString(rows[at]) {
			return out
		}
	}
	for _, r := range slices.Backward(rows) {
		if n > 0 && bare(r) != "" {
			out, n = append(out, r), n-1
		}
	}
	return out
}

// bare is row without its indent and the edges of a box.
func bare(row string) string {
	return strings.Trim(row, " │┃|╎┌┐└┘├┤╭╮╰╯─━")
}

// onceRegexp is a pattern made when it's first used. Every inout that starts sets up
// what this package has, each tab's holder and each hook too, and few ask anything of a
// screen.
func onceRegexp(pattern string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(pattern) })
}

const (
	askRows    = 4  // where a question can be, from the bottom
	choiceRows = 12 // and a list of choices
)

var (
	// promptEnd is a prompt with nothing typed at it, a shell's or psql's say. A lone >
	// is where some programs have an answer typed.
	promptEnd = onceRegexp(`(^\s*[$#%]|\S.*[$#%>])\s*$|^>>>`)
	// asksHere is a row that ends in a question: "Go on?", "overwrite b? (y/n [n])",
	// "Is this OK? (yes)", "Press RETURN to continue".
	asksHere = onceRegexp(`(?i)(\?|[\[(](yn|y|yes|n|no)([/|,][a-z\[\]]+)*( ?[\[(][a-z]+[\])])?[\])]|\b(press|type|enter|hit)\b.*\b(confirm|continue|proceed|accept|agree|approve|cancel|abort|delete)\b.*|\bonly 'yes' will be accepted\b.*)[\s:>›❯.]*$`)
	// shellAsksYou is a shell's own yes or no, as zsh's before "rm *". A prompt can end
	// in ? as well.
	shellAsksYou = onceRegexp(`(?i)[\[(](nyae|yn|ny|y/n)[\])][\s:?]*$`)
	// choosesHere is a row that starts as a question or a choice does. onePicked and oneOther are
	// the picked and the others of a list, which only count beside each other: a test
	// run has rows that start with either.
	choosesHere = onceRegexp(`^(\? +\S|[◻◼] +\S|● .*○)`)
	onePicked   = onceRegexp(`^[●◉] +\S`)
	oneOther    = onceRegexp(`^[○◯] +\S`)
	// pickedFile is a file's name after ❯, as vitest has.
	pickedFile = onceRegexp(`❯\s+\S*(/|:\d)`)
	// pythonLine is a line of code at python's prompt.
	pythonLine = onceRegexp(`^(>>>|\.\.\.)`)
	// lettered is an answer to pick by its letter: "[O]pen Read-Only, (E)dit anyway".
	lettered = onceRegexp(`[\[(][A-Za-z][\])][a-z]`)
)

// secretAsked names something secret. "code" needs a word with it, as countries have one.
const secretAsked = `(?i)(^|[^a-z])(password|passphrase|passcode|pin|otp|2fa|token|secret|(api|access|secret|private|encryption|ssh|licen[cs]e)[ _-]?key|(verification|security|auth\w*|one[- ]time|access|login|confirmation|backup|recovery|2fa|\d[- ]digit) code)\b`

var (
	// secretHere is a row that asks for something secret, with nothing typed after it but
	// what hides it.
	secretHere = onceRegexp(secretAsked + `('[^']*'|"[^"]*"|[^:?›'"])*[:?›]\s*(\[(input is )?hidden\])?[\s*•●▪]*$`)
	// secretBox is a box or a step with something secret as its heading.
	secretBox = onceRegexp(`^\s*[┌╭◆].*` + secretAsked)
	// hiddenTyping is a row with nothing on it but what hides what's typed.
	hiddenTyping = onceRegexp(`^[\s*•●▪_]*$`)
)

// showsAsk is whether a program whose screen is rows, with its cursor on row at, seems
// to ask something.
func showsAsk(rows []string, at int) bool {
	asks := func(row string) bool { return asksHere().MatchString(bare(row)) }
	// A shell's own prompt can be ❯ too, at the edge.
	chooses := func(row string) bool {
		return picked.MatchString(row) && !pickedFile().MatchString(row) || choosesHere().MatchString(bare(row))
	}
	choices := near(rows, at, choiceRows)
	if slices.ContainsFunc(near(rows, at, askRows), asks) || slices.ContainsFunc(choices, chooses) || asksSecret(rows, at) {
		return true
	}
	for i := 1; i < len(choices); i++ {
		a, b := bare(choices[i-1]), bare(choices[i])
		if onePicked().MatchString(a) && oneOther().MatchString(b) || oneOther().MatchString(a) && onePicked().MatchString(b) {
			return true
		}
	}
	return false
}

// asksSecret is whether it seems to ask for something secret: on the cursor's row, or on
// the last with anything on it but what's typed, hidden. One above that has been answered.
func asksSecret(rows []string, at int) bool {
	if at >= 0 && at < len(rows) && isSecret(rows[at]) {
		return true
	}
	for _, r := range slices.Backward(rows) {
		if !hiddenTyping().MatchString(bare(r)) {
			return isSecret(r) || secretBox().MatchString(r)
		}
	}
	return false
}

func isSecret(row string) bool {
	row = bare(row)
	return secretHere().MatchString(row) && !pythonLine().MatchString(row)
}

// choicesShown is what a question says can be typed, as in "Go on? [y/N]", or is taken if
// nothing is.
var choicesShown = onceRegexp(`^(\s*(\[[^\]]*\]|\([^)]*\)))+\s*[:?›>]?`)

// beganAnswer is whether row is a question with something typed after it.
func beganAnswer(row string) bool {
	for i, r := range row {
		if r == ' ' && strings.TrimSpace(choicesShown().ReplaceAllString(row[i:], "")) != "" && asksHere().MatchString(row[:i]) {
			return true
		}
	}
	return false
}

// editorSecret is whether an editor asks for something secret, on the screen's last row
// with its cursor there. A search or a command typed there can have the word in it.
func editorSecret(rows []string, at int) bool {
	return atEnd(rows, at) && isSecret(rows[at]) && !strings.ContainsAny(rows[at][:1], "/?:")
}

// atEnd is whether row at is the last with anything on it.
func atEnd(rows []string, at int) bool {
	return at >= 0 && at < len(rows) && rows[at] != "" && strings.TrimSpace(strings.Join(rows[at+1:], "")) == ""
}

// editorAsks is whether an editor or a pager asks something of its own, as vim does
// over a file it has a swap file for. It asks at the end of the screen, where its
// cursor then is: anywhere else a question is only part of a file.
func editorAsks(rows []string, at int) bool {
	if !atEnd(rows, at) {
		return false
	}
	letters := strings.Join(rows[max(at-3, 0):at+1], " ")
	return editorSecret(rows, at) || len(lettered().FindAllString(letters, 2)) == 2
}
