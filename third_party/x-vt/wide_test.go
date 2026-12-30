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

// A narrower screen's edge can cut a wide character in half. Once its other half
// is forgotten, as something is written on the row, the first half goes too: left
// there, it took the character beside it when it was written over.
func TestAWideCharacterCutInHalf(t *testing.T) {
	e := newTestTerminal(t, 7, 2)
	e.WriteString("\x1b[1;5H世")
	e.Resize(5, 2)
	e.Resize(7, 2)
	if c, half := e.CellAt(4, 0), e.CellAt(5, 0); c.Content != "世" || half.Width != 0 {
		t.Errorf("with nothing written it came back as %+v %+v", c, half)
	}
	e.Resize(5, 2)
	e.WriteString("\x1b[1;3H界")
	if c := e.CellAt(4, 0); c.Width > 1 {
		t.Errorf("half of %q is left", c.Content)
	}
	e.Resize(17, 2)
	e.WriteString("\x1b[1;6Hk\x1b[1;5Hn")
	got := ""
	for x := range 7 {
		got += e.CellAt(x, 0).Content
	}
	if got != "  界nk " {
		t.Errorf("the row is %q", got)
	}
}
