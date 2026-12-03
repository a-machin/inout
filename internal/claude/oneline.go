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

// OneLine is text from Claude made safe to show on one row: NUL bytes gone,
// each run of whitespace with a newline in it one space, a tab or lone
// return a space, any other control character gone (they would upset the
// columns around it), trimmed, and cut to OneLineLength characters (as the
// terminal counts them), the last "…" when it was cut.
func OneLine(text string) string {
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "")
	text = newlineRun.ReplaceAllString(text, " ")
	text = strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\r':
			return ' '
		case r < 0x20 || (r >= 0x7f && r < 0xa0):
			return -1
		}
		return r
	}, text)
	text = strings.TrimSpace(text)
	rest, n := text, 0
	for rest != "" {
		c, _ := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		if n == OneLineLength-1 && len(c) < len(rest) {
			// More than one character left: this one becomes the "…".
			return strings.TrimRight(text[:len(text)-len(rest)], " ") + "…"
		}
		rest = rest[len(c):]
		n++
	}
	return text
}
