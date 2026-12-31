package pane

import "strings"

// How many columns text takes on a terminal, and cutting it to fit, as the
// mod measures it. Counting characters draws a Chinese,
// Japanese or Korean title, or one with emoji, wider than its row: those take
// two columns a character. Every place the pane fits or cuts text measures
// with these.

// isZeroWidth is a character that takes no column of its own: combining
// marks, joiners and variation selectors.
func isZeroWidth(r rune) bool {
	return (r >= 0x300 && r <= 0x36f) ||
		(r >= 0x1ab0 && r <= 0x1aff) ||
		(r >= 0x1dc0 && r <= 0x1dff) ||
		(r >= 0x200b && r <= 0x200f) ||
		(r >= 0x20d0 && r <= 0x20ff) ||
		(r >= 0xfe00 && r <= 0xfe0f) ||
		(r >= 0xfe20 && r <= 0xfe2f) ||
		(r >= 0x1f3fb && r <= 0x1f3ff) ||
		(r >= 0xe0100 && r <= 0xe01ef)
}

// isWide is an East Asian wide or full-width character, or an emoji.
func isWide(r rune) bool {
	return (r >= 0x1100 && r <= 0x115f) ||
		(r >= 0x2e80 && r <= 0x303e) ||
		(r >= 0x3041 && r <= 0x33ff) ||
		(r >= 0x3400 && r <= 0x4dbf) ||
		(r >= 0x4e00 && r <= 0x9fff) ||
		(r >= 0xa000 && r <= 0xa4cf) ||
		(r >= 0xac00 && r <= 0xd7a3) ||
		(r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe30 && r <= 0xfe4f) ||
		(r >= 0xff00 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6) ||
		(r >= 0x1f300 && r <= 0x1f64f) ||
		(r >= 0x1f680 && r <= 0x1f6ff) ||
		(r >= 0x1f900 && r <= 0x1f9ff) ||
		(r >= 0x1fa70 && r <= 0x1faff) ||
		(r >= 0x20000 && r <= 0x3fffd)
}

func charWidth(r rune) int {
	switch {
	case isZeroWidth(r):
		return 0
	case isWide(r):
		return 2
	}
	return 1
}

// DisplayWidth is the columns text takes on a terminal.
func DisplayWidth(text string) int {
	w := 0
	for _, r := range text {
		w += charWidth(r)
	}
	return w
}

// SplitAtColumns is the longest start of text that fits in columns, and the
// rest. A combining mark stays with the character before it. When not even
// the first character fits it is taken anyway, so a wrap always moves on.
func SplitAtColumns(text string, columns int) (string, string) {
	w, at := 0, 0
	for i, r := range text {
		cw := charWidth(r)
		if cw > 0 && w+cw > columns && i > 0 {
			break
		}
		w += cw
		at = i + len(string(r))
	}
	return text[:at], text[at:]
}

// CutToWidth is text cut to columns with … when it is wider.
func CutToWidth(text string, columns int) string {
	if DisplayWidth(text) <= columns {
		return text
	}
	room := columns - 1
	head := ""
	if room > 0 {
		head, _ = SplitAtColumns(text, room)
	}
	if DisplayWidth(head) <= room {
		return head + "…"
	}
	return "…"
}

// PadToWidth is text with spaces after it up to columns.
func PadToWidth(text string, columns int) string {
	return text + strings.Repeat(" ", max(0, columns-DisplayWidth(text)))
}

// wrapLines wraps text at spaces to width, breaking a word longer than the
// width.
func wrapLines(text string, width int) []string {
	room := max(1, width)
	var lines []string
	for _, paragraph := range strings.Split(text, "\n") {
		line := ""
		for _, word := range strings.Fields(paragraph) {
			rest := word
			for DisplayWidth(rest) > room {
				if line != "" {
					lines = append(lines, line)
					line = ""
				}
				head, tail := SplitAtColumns(rest, room)
				lines = append(lines, head)
				rest = tail
			}
			switch {
			case line == "":
				line = rest
			case DisplayWidth(line)+1+DisplayWidth(rest) <= room:
				line += " " + rest
			default:
				lines = append(lines, line)
				line = rest
			}
		}
		lines = append(lines, line)
	}
	var out []string
	for i, l := range lines {
		if l != "" || i < len(lines)-1 {
			out = append(out, l)
		}
	}
	return out
}

// capLines is at most n lines of text wrapped to width, the last cut with …
// when more was left out.
func capLines(text string, width, n int) ([]string, bool) {
	all := wrapLines(text, width)
	if len(all) <= n {
		return all, false
	}
	kept := append([]string(nil), all[:max(1, n)]...)
	last := len(kept) - 1
	if DisplayWidth(kept[last]) >= width {
		kept[last] = CutToWidth(kept[last]+"…", width)
	} else {
		kept[last] += "…"
	}
	return kept, true
}
