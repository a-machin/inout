package vt

import (
	"strings"
	"testing"
)

func rows(e *Emulator) string {
	var out []string
	for y := range e.Height() {
		var b strings.Builder
		for x := range e.Width() {
			if c := e.CellAt(x, y); c != nil && c.Width > 0 {
				b.WriteString(c.Content)
			}
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

func TestSetWrap(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(e *Emulator)
		want string
	}{
		{"text wraps at it", func(e *Emulator) { e.SetWrap(4); e.WriteString("abcdefghi") }, "abcd\nefgh\ni"},
		{"other characters too", func(e *Emulator) { e.SetWrap(4); e.WriteString("éééééé") }, "éééé\néé"},
		{"a wide one goes down whole", func(e *Emulator) { e.SetWrap(4); e.WriteString("abc世d") }, "abc\n世d"},
		{"what's there stays", func(e *Emulator) { e.WriteString("abcdefgh\r\n"); e.SetWrap(4); e.WriteString("abcdef") }, "abcdefgh\nabcd\nef"},
		{"0 is the edge again", func(e *Emulator) { e.SetWrap(4); e.SetWrap(0); e.WriteString("abcdefghijkl") }, "abcdefghij\nkl"},
		{"wider than the screen is the edge", func(e *Emulator) { e.SetWrap(40); e.WriteString("abcdefghijkl") }, "abcdefghij\nkl"},
		{"a full row has room once it's wider", func(e *Emulator) { e.SetWrap(4); e.WriteString("abcd"); e.SetWrap(0); e.WriteString("ef") }, "abcdef"},
		{"past it, a character stays on its row", func(e *Emulator) { e.WriteString("abcdef"); e.SetWrap(4); e.WriteString("gh") }, "abcdefg\nh"},
		{"the cursor stops there going right", func(e *Emulator) { e.SetWrap(4); e.WriteString("a\r\nZ\x1b[A\r\x1b[99C\x1b[2Dok") }, "aok\nZ"},
		{"and sent to a column", func(e *Emulator) { e.SetWrap(4); e.WriteString("a\r\nZ\x1b[1;99H\x1b[2Dok") }, "aok\nZ"},
		{"and on a tab", func(e *Emulator) { e.SetWrap(4); e.WriteString("a\tb") }, "a  b"},
		{"already past it, it doesn't go back", func(e *Emulator) { e.WriteString("abcdef"); e.SetWrap(4); e.WriteString("\x1b[2Cg") }, "abcdefg"},
		{"no wrapping when that's off", func(e *Emulator) { e.WriteString("\x1b[?7l"); e.SetWrap(4); e.WriteString("abcdef") }, "abcdef"},
	} {
		for _, reference := range []bool{false, true} {
			e := newTestTerminal(t, 10, 5)
			e.reference = reference
			c.do(e)
			if got := rows(e); got != c.want {
				t.Errorf("%s (reference %v): got\n%s\nwant\n%s", c.name, reference, got, c.want)
			}
		}
	}
}
