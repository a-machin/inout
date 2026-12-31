package notesview

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/unseen"
)

// tabStop is how many columns apart a tab character's stops are.
const tabStop = 8

// glyph is what's drawn as one character: a letter with its accents, or
// emoji joined into one. It's the characters [from, to) of its line, drawn
// as text w columns wide from column x of row, counted from the line's first.
type glyph struct {
	from, to  int
	row, x, w int
	text      string
}

// layout is where line's glyphs are drawn at width w. They're split and
// measured as the terminal a tab runs in does it (see cells in the app's
// copymoves.go). One that doesn't show has a mark, so that what something wrote in
// the notes can be seen. A glyph that doesn't fit on a row goes on the next.
func layout(line []rune, w int) []glyph {
	out := make([]glyph, 0, len(line))
	row, x, from := 0, 0, 0
	for rest := string(unseen.Marked(line, utf8.RuneError)); rest != ""; {
		text, gw := rest[:1], 1
		// A printable ASCII character with another after it is on its own.
		if !plainASCII(rest[0]) || len(rest) > 1 && !plainASCII(rest[1]) {
			text, gw = ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		}
		rest = rest[len(text):]
		to := from + utf8.RuneCountInString(text)
		first, _ := utf8.DecodeRuneInString(text)
		control := unicode.IsControl(first) // up to U+009F, which a terminal obeys too
		if gw == 0 && !control && len(out) > 0 {
			// Drawn over the one before it, or not at all.
			out[len(out)-1].to = to
			out[len(out)-1].text += text
			from = to
			continue
		}
		if x > 0 && (x >= w || text != "\t" && x+gw > w) {
			row, x = row+1, 0
		}
		switch {
		case text == "\t":
			gw = min(tabStop-x%tabStop, w-x)
			text = strings.Repeat(" ", gw)
		case control:
			// Sent as it is, it would be an instruction to the terminal.
			text, gw = controlPicture(first), 1
		case gw > w:
			text, gw = strings.Repeat(" ", w), w
		}
		out = append(out, glyph{from: from, to: to, row: row, x: x, w: gw, text: text})
		from, x = to, x+gw
	}
	return out
}

func plainASCII(b byte) bool { return b >= ' ' && b < 0x7f }

// controlPicture is the sign for a control character: ␛ for an escape, and
// for U+009B, which is an escape and its [ in one. The rest from U+0080 have
// no signs of their own.
func controlPicture(r rune) string {
	switch {
	case r == 0x7f:
		return "␡"
	case r == 0x9b:
		return "␛"
	case r > 0x7f:
		return "�"
	}
	return string(0x2400 + r)
}

// placeOf is the row and column of a cursor at character col of a line
// laid out as gs: that of the glyph it's on, or just past the last, which is
// on a row of its own when the last one's is full.
func placeOf(gs []glyph, col, w int) (row, x int) {
	for _, g := range gs {
		if col < g.to {
			return g.row, g.x
		}
		row, x = g.row, g.x+g.w
	}
	if x >= w {
		return row + 1, 0
	}
	return row, x
}

// charAt is the character drawn at column x of row in a line laid out as gs.
// Past the end of a row it's the row's last, and past the last row's the
// line's end.
func charAt(gs []glyph, row, x int) int {
	col := 0
	for i, g := range gs {
		if g.row > row {
			break
		}
		lastOfRow := i+1 < len(gs) && gs[i+1].row > g.row
		if col = g.to; g.row == row && (x < g.x+g.w || lastOfRow) {
			return g.from
		}
	}
	return col
}

// glyphAt is the characters [from, to) of line that are drawn as one with
// the character at col.
func glyphAt(line []rune, col int) (from, to int) {
	for _, g := range layout(line, len(line)*tabStop+1) {
		if col < g.to {
			return g.from, g.to
		}
	}
	return len(line), len(line)
}
