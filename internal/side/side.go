// Package side is what an agent shows A beside its session: a read-only
// view of some text it chose to put there. Everything that gets in is
// cleaned here, so what an agent sends can only ever be drawn.
package side

import (
	"errors"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/unseen"
)

// MaxText is the most text a view holds, in bytes, counted before it is
// cleaned.
const MaxText = 256 << 10

// titleLength is the most characters a title keeps.
const titleLength = 80

// Format says how a view's text is drawn.
type Format string

const (
	Markdown Format = "markdown"
	Text     Format = "text"
)

// View is one thing an agent has put beside its session.
type View struct {
	Title  string    `json:"title"`
	Text   string    `json:"text"`
	Format Format    `json:"format"`
	Rev    int64     `json:"rev"` // UnixNano when it was set
	At     time.Time `json:"at"`
}

// lineBreaks turns every kind of line end into a newline: Windows and old
// Mac ones, and Unicode's line and paragraph separators.
var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n")

// New is a view of text that is safe to draw. The title is one line of at
// most 80 characters. The text keeps its newlines and indentation (a tab
// becomes four spaces) and loses everything else that is not a visible
// character: escape sequences (CSI, OSC, DCS and the like, in their 7-bit
// and 8-bit forms), other control characters and the invisible ones that
// move text about. Bytes that are not UTF-8 become U+FFFD.
func New(title, text string, f Format, at time.Time) (View, error) {
	title = claude.Shorten(claude.OneLineWhole(unseen.Said(title)), titleLength)
	switch {
	case title == "":
		return View{}, errors.New("give it a title")
	case len(text) > MaxText:
		return View{}, errors.New("the text is over 256 KB")
	case f != Markdown && f != Text:
		return View{}, errors.New("format is markdown or text")
	}
	return View{Title: title, Text: cleanText(text), Format: f, Rev: at.UnixNano(), At: at}, nil
}

// cleanText is text with no escape sequence in it. Sequences are stripped
// first, then every escape and control character that is left is dropped
// as well (the escape itself, and the 8-bit forms of the same codes), so
// removing characters can't join what remains into a new sequence: no
// character that starts one is left to do it.
func cleanText(text string) string {
	text = strings.ToValidUTF8(text, "\ufffd")
	text, codes := unseen.Codes(text)
	text, hidden := unseen.Count(lineBreaks.Replace(text))
	if hidden += codes; hidden > 0 {
		text += "\n\n" + strings.TrimSpace(unseen.Note(hidden))
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case claude.Unsafe(r):
			return -1
		}
		return r
	}, strings.ReplaceAll(text, "\t", "    "))
}
