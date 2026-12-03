package claude

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// OneLineLength is the most characters OneLine keeps: text from Claude
// shown on one row (a look line, a path in a pop-up).
const OneLineLength = 200

// newlineRun is a run of whitespace with a newline in it.
var newlineRun = regexp.MustCompile(`\s*\n\s*`)

// lineBreaks turns Unicode's line and paragraph separators into newlines.
var lineBreaks = strings.NewReplacer("\u2028", "\n", "\u2029", "\n")

// invisible reports whether r is a character that takes no room but can
// upset the row it's on: the bidi marks, embeddings, overrides and
// isolates, and the zero-width space, word joiner and byte order mark. The
// zero-width joiner stays: emoji are built with it.
func invisible(r rune) bool {
	switch {
	case r == '\u200b' || r == '\u200e' || r == '\u200f' || r == '\u2060' || r == '\ufeff':
		return true
	case r >= '\u202a' && r <= '\u202e', r >= '\u2066' && r <= '\u2069':
		return true
	}
	return false
}

// OneLine is text from Claude made safe to show on one row: NUL bytes gone,
// each run of whitespace with a newline (or a Unicode line or paragraph
// separator) in it one space, a tab or lone return a space, any other
// control character and the invisible characters that move text about gone
// (they would upset the columns around it), trimmed, and cut to
// OneLineLength characters (as the terminal counts them), the last "…" when
// it was cut (a space the cut lands after goes, so it is one fewer then).
func OneLine(text string) string {
	text = OneLineWhole(text)
	rest, n := text, 0
	for rest != "" {
		c, _ := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		if n == OneLineLength-1 && len(c) < len(rest) {
			// More than one character left: this one becomes the "…", with
			// no space before it.
			return strings.TrimRight(text[:len(text)-len(rest)], " ") + "…"
		}
		rest = rest[len(c):]
		n++
	}
	return text
}

// OneLineWhole is OneLine without the cut: the whole text made safe to
// show, for a box that wraps it across as many rows as it needs.
func OneLineWhole(text string) string {
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "")
	text = newlineRun.ReplaceAllString(lineBreaks.Replace(text), " ")
	text = strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\r':
			return ' '
		case r < 0x20 || (r >= 0x7f && r < 0xa0) || invisible(r):
			return -1
		}
		return r
	}, text)
	return strings.TrimSpace(text)
}
