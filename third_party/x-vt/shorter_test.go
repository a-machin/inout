package vt

import (
	"fmt"
	"strings"
	"testing"
)

// history is the scrollback's lines, with / between them.
func history(e *Emulator) string {
	var out []string
	for i := range e.Scrollback().Len() {
		var b strings.Builder
		for _, c := range e.Scrollback().Line(i) {
			b.WriteString(c.Content)
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	return strings.Join(out, "/")
}

func TestAShorterScreenKeepsItsNewestRows(t *testing.T) {
	for _, c := range []struct {
		name          string
		write         string // to a screen 10 by 6
		width, height int
		history, want string
		after         string // what's written next lands where the cursor went
	}{
		{"full", "1\r\n2\r\n3\r\n4\r\n5\r\n$ ", 10, 3, "1/2/3", "4\n5\n$ X", "X"},
		{"room to spare", "1\r\n$ ", 10, 3, "", "1\n$ X", "X"},
		{"blank rows go before used ones", "1\r\n2\r\n3\r\n$ ", 10, 3, "1", "2\n3\n$ X", "X"},
		{"rows under the cursor stay", "1\r\n2\r\n3\r\n>\r\nend\x1b[A\r\x1b[C", 10, 3, "1/2", "3\n>X\nend", "X"},
		{"but the cursor does too", "1\x1b7\r\n2\r\n3\r\n4\r\n5\r\n6\x1b8", 10, 3, "", "1X\n2\n3", "X"},
		{"narrower as well keeps whole rows", "one long\r\n2\r\n3\r\n4\r\n5\r\n$ ", 4, 3, "one long/2/3", "4\n5\n$ X", "X"},
		{"inside a scroll region", "1\r\n2\r\n3\r\n4\r\n5\r\n6\x1b[2;4r\x1b[6;2H", 10, 3, "1/2/3", "4\n5\n6X", "X"},
		{"a saved cursor goes with its row", "1\r\n2\r\n3\r\n4\r\n5\x1b7\r\n6", 10, 3, "1/2/3", "4\n5X\n6", "\x1b8X"},
		{"under a full-screen program", "1\r\n2\r\n3\r\n4\r\n5\r\n$ \x1b[?1049hfull", 10, 3, "1/2/3", "4\n5\n$ X", "\x1b[?1049lX"},
		{"a full-screen program's own rows aren't history", "\x1b[?1049h1\r\n2\r\n3\r\n4\r\n5\r\n6", 10, 3, "", "1\n2\n3X", "X"},
	} {
		for _, reference := range []bool{false, true} {
			e := newTestTerminal(t, 10, 6)
			e.reference = reference
			e.scrs[0].reference, e.scrs[1].reference = reference, reference
			e.WriteString(c.write)
			e.Resize(c.width, c.height)
			e.WriteString(c.after)
			if got := history(e); got != c.history {
				t.Errorf("%s (reference %v): history %q, want %q", c.name, reference, got, c.history)
			}
			if got := rows(e); got != c.want {
				t.Errorf("%s (reference %v): got\n%s\nwant\n%s", c.name, reference, got, c.want)
			}
		}
	}
}

// Dragging a divider up and down puts each row in the history once, and no
// blank ones.
func TestShorterAndTallerAgainAddsNothing(t *testing.T) {
	e := newTestTerminal(t, 10, 20)
	for i := range 19 {
		e.WriteString(fmt.Sprintf("%d\r\n", i))
	}
	e.WriteString("$ ")
	for range 5 {
		e.Resize(10, 5)
		e.Resize(10, 20)
	}
	if got, want := history(e), "0/1/2/3/4/5/6/7/8/9/10/11/12/13/14"; got != want {
		t.Errorf("history %q, want %q", got, want)
	}
	if got, want := rows(e), "15\n16\n17\n18\n$"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
