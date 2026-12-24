package vt

import (
	"image/color"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A wide character written over the first half of another leaves a blank where
// the other's second half was, in the background it had.
func TestAWideCharacterOverAnother(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"over the first half", "\x1b[1;2H世\x1b[1;1H界", "界 |"},
		{"over the second half", "\x1b[1;1H世\x1b[1;2H界", " 界|"},
		{"over two at once", "世世\x1b[1;2H界", " 界 |"},
		{"over the same place", "世\x1b[1;1H界", "界|"},
		{"at the edge", "\x1b[1;7H世\x1b[1;6H界", "     界 "},
	} {
		e := newTestTerminal(t, 8, 2)
		if strings.HasSuffix(tc.want, "|") { // a mark after what is written
			at := ansi.StringWidth(strings.TrimSuffix(tc.want, "|")) + 1
			tc.in += "\x1b[1;" + string(rune('0'+at)) + "H|"
		}
		e.WriteString(tc.in)
		got := ""
		for x := 0; x < 8; {
			c := e.CellAt(x, 0)
			if c.Width == 0 {
				t.Errorf("%s: a half with no character at %d", tc.name, x)
				got += "~"
				x++
				continue
			}
			got += c.Content
			x += c.Width
		}
		if strings.TrimRight(got, " ") != strings.TrimRight(tc.want, " ") {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	e := newTestTerminal(t, 8, 2)
	e.WriteString("\x1b[44m\x1b[1;2H世\x1b[0m\x1b[1;1H界")
	if bg := e.CellAt(2, 0).Style.Bg; bg != color.Color(ansi.Blue) {
		t.Errorf("the blank's background is %v", bg)
	}
}
