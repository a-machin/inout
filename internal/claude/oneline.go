package claude

import (
	"path/filepath"
	"regexp"
	"slices"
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
	return Shorten(OneLineWhole(text), OneLineLength)
}

// OneLineWhole is OneLine without the cut: the whole text made safe to
// show, for a box that wraps it across as many rows as it needs.
func OneLineWhole(text string) string {
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "")
	text = newlineRun.ReplaceAllString(lineBreaks.Replace(text), " ")
	return strings.TrimSpace(strings.Map(plain, text))
}

// Lines is text made safe to show as rows, as OneLine but with its line
// breaks kept (a Windows line end, or a Unicode line or paragraph separator,
// is one newline), trimmed, and cut to n characters, the last "…" when it
// was cut.
func Lines(text string, n int) string {
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "")
	text = strings.ReplaceAll(lineBreaks.Replace(text), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(strings.Map(plain, l), " ")
	}
	return Shorten(strings.TrimSpace(strings.Join(lines, "\n")), n)
}

// plain maps a tab or lone return to a space and drops any other control
// character and the invisible characters that move text about.
func plain(r rune) rune {
	switch {
	case r == '\t' || r == '\r':
		return ' '
	case Unsafe(r):
		return -1
	}
	return r
}

// Unsafe reports whether r is a control character (the C0 ones, delete and
// the 8-bit C1 ones) or an invisible one that moves text about: the
// characters text from Claude never keeps. A tab and a newline are controls
// too, so a caller that keeps them handles them first.
func Unsafe(r rune) bool {
	return r < 0x20 || (r >= 0x7f && r < 0xa0) || invisible(r)
}

// Shorten is text cut to n characters (as the terminal counts them), the
// last "…" when it was cut (a space the cut lands after goes, so it is one
// fewer then).
func Shorten(text string, n int) string {
	rest, count := text, 0
	for rest != "" {
		c, _ := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		if count == n-1 && len(c) < len(rest) {
			// More than one character left: this one becomes the "…", with
			// no space before it.
			return strings.TrimRight(text[:len(text)-len(rest)], " ") + "…"
		}
		rest = rest[len(c):]
		count++
	}
	return text
}

// FlagLine is what a flag set with text says, as OneLine has it, or "" when
// text is nothing but quotes: asked for an empty line, a model sometimes
// gives the quotes.
func FlagLine(text string) string {
	line := OneLine(text)
	if strings.Trim(line, "\"'“”‘’` ") == "" {
		return ""
	}
	return line
}

// CommandShown is a command short enough for a line, with only the last part
// of each full path.
func CommandShown(command string) string {
	return ansi.Truncate(OneLine(ShortPaths(strings.Fields(command))), 40, "…")
}

// ShortPaths is words as one line, with only the last part of each full path.
func ShortPaths(words []string) string {
	words = slices.Clone(words)
	for i, w := range words {
		if filepath.IsAbs(w) {
			words[i] = filepath.Base(w)
		}
	}
	return strings.Join(words, " ")
}
