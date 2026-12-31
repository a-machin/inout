package server

import (
	"regexp"
	"slices"
	"strings"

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

// near is the row at, and the last n of rows with something on them: a question can be
// in a box, or have its answers under it, with the cursor hidden.
func near(rows []string, at, n int) (out []string) {
	if at >= 0 && at < len(rows) {
		out = append(out, rows[at])
	}
	for _, r := range slices.Backward(rows) {
		if n > 0 && bare(r) != "" {
			out, n = append(out, r), n-1
		}
	}
	return out
}

// bare is row without its indent and the edges of a box.
func bare(row string) string { return strings.Trim(row, " │┃|╎") }

const (
	askRows    = 4  // where a question can be, from the bottom
	choiceRows = 12 // and a list of choices
)

var (
	// asksHere is a row that ends in a question: "Go on?", "overwrite b? (y/n [n])",
	// "Is this OK? (yes)", "Press RETURN to continue".
	asksHere = regexp.MustCompile(`(?i)(\?|[\[(](yn|y|yes|n|no)([/|,][a-z\[\]]+)*( ?[\[(][a-z]+[\])])?[\])]|\b(press|type|enter|hit)\b.*\b(confirm|continue|proceed|accept|agree|approve|cancel|abort|delete)\b.*)[\s:>›❯.]*$`)
	// choosesHere is a row that starts as a question or a choice does.
	choosesHere = regexp.MustCompile(`^(\? +\S|[○◉◯◻◼▸►»] +\S|● .*○)`)
	// secretHere is a row that asks for something secret, with nothing typed after it
	// but what hides it. "code" needs a word with it, as countries have one too.
	secretHere = regexp.MustCompile(`(?i)\b(password|passphrase|passcode|pin|otp|2fa|token|secret|(api|access|secret|private|encryption|ssh|licen[cs]e)[ _-]?key|(verification|security|auth\w*|one[- ]time|access|login|confirmation|backup|recovery|2fa|\d[- ]digit) code)\b[^:?›>]*[:?›>][\s*•●]*$`)
	// pythonLine is a line of code at python's prompt.
	pythonLine = regexp.MustCompile(`^(>>>|\.\.\.)`)
	// lettered is an answer to pick by its letter: "[O]pen Read-Only, (E)dit anyway".
	lettered = regexp.MustCompile(`[\[(][A-Za-z][\])][a-z]`)
)

// showsAsk is whether a program whose screen is rows, with its cursor on row at, seems
// to ask something.
func showsAsk(rows []string, at int) bool {
	asks := func(row string) bool { return asksHere.MatchString(bare(row)) }
	// A shell's own prompt can be ❯ too, at the edge.
	chooses := func(row string) bool { return picked.MatchString(row) || choosesHere.MatchString(bare(row)) }
	return slices.ContainsFunc(near(rows, at, askRows), asks) || slices.ContainsFunc(near(rows, at, choiceRows), chooses) || asksSecret(rows, at)
}

// asksSecret is whether it seems to ask for something secret.
func asksSecret(rows []string, at int) bool {
	return slices.ContainsFunc(near(rows, at, askRows), isSecret)
}

func isSecret(row string) bool {
	row = bare(row)
	return secretHere.MatchString(row) && !pythonLine.MatchString(row)
}

// editorAsks is whether an editor or a pager asks something of its own, as vim does
// over a file it has a swap file for. It asks at the end of the screen, where its
// cursor then is: anywhere else a question is only part of a file.
func editorAsks(rows []string, at int) bool {
	if at < 0 || at >= len(rows) || strings.TrimSpace(strings.Join(rows[at+1:], "")) != "" {
		return false
	}
	letters := strings.Join(rows[max(at-3, 0):at+1], " ")
	return isSecret(rows[at]) || len(lettered.FindAllString(letters, 2)) == 2
}
