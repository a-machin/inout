package vt

import (
	"strings"
	"testing"
)

// The ends of rows a narrower screen cuts come back when it's wide again,
// unless the row has been written on, cleared or erased since.
func TestANarrowerScreenKeepsTheEndsOfRows(t *testing.T) {
	const two = "first long\r\nsecond one\r\n"
	narrow, wide := func(e *Emulator) { e.Resize(4, 6) }, func(e *Emulator) { e.Resize(12, 6) }
	say := func(s string) func(*Emulator) { return func(e *Emulator) { e.WriteString(s) } }
	size := func(w, h int) func(*Emulator) { return func(e *Emulator) { e.Resize(w, h) } }
	for _, c := range []struct {
		name          string
		do            []func(*Emulator) // to a screen 12 by 6
		history, want string
	}{
		{"narrow and wide", []func(*Emulator){say(two + "$ "), narrow, wide}, "", "first long\nsecond one\n$"},
		{"cut while it's narrow", []func(*Emulator){say(two + "$ "), narrow}, "", "firs\nseco\n$"},
		{"a bit at a time", []func(*Emulator){say(two), size(8, 6), size(4, 6), size(6, 6), size(9, 6), size(3, 6), wide}, "", "first long\nsecond one"},
		{"partly wide", []func(*Emulator){say(two), narrow, size(7, 6)}, "", "first l\nsecond"},
		{"wider than it was", []func(*Emulator){say(two), narrow, size(20, 6)}, "", "first long\nsecond one"},
		{"written on", []func(*Emulator){say(two), narrow, say("\x1b[1;1HX"), wide}, "", "Xirs\nsecond one"},
		{"other characters written on it", []func(*Emulator){say(two), narrow, say("\x1b[1;1Hé"), wide}, "", "éirs\nsecond one"},
		{"cleared", []func(*Emulator){say(two), narrow, say("\x1b[2J\x1b[HX"), wide}, "first long/second one", "X"},
		{"cleared from the cursor down", []func(*Emulator){say(two), narrow, say("\x1b[2;1H\x1b[J"), wide}, "", "first long"},
		{"cleared up to the cursor", []func(*Emulator){say(two), narrow, say("\x1b[1;4H\x1b[1J"), wide}, "", "\nsecond one"},
		{"its end erased", []func(*Emulator){say(two), narrow, say("\x1b[1;3H\x1b[K"), wide}, "", "fi\nsecond one"},
		{"its start erased", []func(*Emulator){say(two), narrow, say("\x1b[1;2H\x1b[1K"), wide}, "", "  rs\nsecond one"},
		{"all of it erased", []func(*Emulator){say(two), narrow, say("\x1b[1;1H\x1b[2K"), wide}, "", "\nsecond one"},
		{"characters erased", []func(*Emulator){say(two), narrow, say("\x1b[1;1H\x1b[2X"), wide}, "", "  rs\nsecond one"},
		{"characters deleted", []func(*Emulator){say(two), narrow, say("\x1b[1;1H\x1b[P"), wide}, "", "irs\nsecond one"},
		{"characters inserted", []func(*Emulator){say(two), narrow, say("\x1b[1;1H\x1b[@"), wide}, "", " fir\nsecond one"},
		{"scrolled away", []func(*Emulator){say(two), narrow, say("3\r\n4\r\n5\r\n6\r\n7"), wide}, "first long", "second one\n3\n4\n5\n6\n7"},
		{"a row put in above", []func(*Emulator){say(two), narrow, say("\x1b[1;1H\x1b[LX"), wide}, "", "X\nfirst long\nsecond one"},
		{"a row taken out above", []func(*Emulator){say(two), narrow, say("\x1b[1;1H\x1b[M"), wide}, "first long", "second one"},
		{"scrolled inside a region", []func(*Emulator){say(two + "third long"), narrow, say("\x1b[2;3r\x1b[3;1H\n"), wide}, "second one", "first long\nthird long"},
		{"scrolled down", []func(*Emulator){say(two), narrow, say("\x1b[T"), wide}, "", "\nfirst long\nsecond one"},
		{"shorter too", []func(*Emulator){say(two + "3\r\n4\r\n5\r\n$ "), size(4, 4), size(12, 4)}, "first long/second one", "3\n4\n5\n$"},
		{"shorter while it's narrow", []func(*Emulator){say(two + "3\r\n4\r\n5\r\n$ "), narrow, size(4, 5), size(12, 5)}, "first long", "second one\n3\n4\n5\n$"},
		{"reset", []func(*Emulator){say(two), narrow, say("\x1bc"), wide}, "", ""},
		{"a wide character at the cut", []func(*Emulator){say("abc世界d"), narrow, wide}, "", "abc世界d"},
		{"a wide character at the end", []func(*Emulator){say("abcde世"), narrow, wide, say("\x1b[1;9HX")}, "", "abcde世 X"},
		{"half a wide character at the cut", []func(*Emulator){say("abc世"), narrow, wide, say("\x1b[1;7HX")}, "", "abc世 X"},
		{"a coloured blank end isn't text to clear", []func(*Emulator){say("one\r\n\x1b[44m\x1b[K\x1b[m\r\ntwo"), narrow, say("\x1b[2J")}, "one/two", ""},
		{"nor a row to make room for", []func(*Emulator){say("one\r\ntwo\r\n$ \r\n\x1b[44m\x1b[K\r\n\x1b[K\r\n\x1b[K\x1b[m\x1b[3;1H"), narrow, size(4, 3)}, "", "one\ntwo\n$"},
		{"rows put in past the region's end", []func(*Emulator){say(two + "third long\r\nfourth one"), narrow, say("\x1b[1;3r\x1b[2;1H\x1b[9L"), wide}, "", "first long\n\n\nfourth one"},
		// As Claude and zsh do: up to the first row of their own, clear, draw.
		{"drawn again in place", []func(*Emulator){say(two + "+--------+\r\n> box here"), narrow, say("\r\x1b[A\x1b[J+--+\r\n> bo"), wide}, "", "first long\nsecond one\n+--+\n> bo"},
		{"drawn again row by row", []func(*Emulator){say(two + "+--------+\r\n> box here"), narrow, say("\x1b[2K\x1b[A\x1b[2K\r+--+\r\n> bo"), wide}, "", "first long\nsecond one\n+--+\n> bo"},
		{"a full-screen program's rows don't come back", []func(*Emulator){say(two + "\x1b[?1049h\x1b[Hprogram's row"), narrow, wide}, "", "prog\nw"},
		{"those under it do", []func(*Emulator){say(two + "\x1b[?1049h\x1b[Hprogram"), narrow, say("\x1b[2J"), wide, say("\x1b[?1049l")}, "", "first long\nsecond one"},
	} {
		for _, reference := range []bool{false, true} {
			e := newTestTerminal(t, 12, 6)
			e.reference = reference
			e.scrs[0].reference, e.scrs[1].reference = reference, reference
			for _, do := range c.do {
				do(e)
			}
			if got := history(e); got != c.history {
				t.Errorf("%s (reference %v): history %q, want %q", c.name, reference, got, c.history)
			}
			if got := rows(e); got != c.want {
				t.Errorf("%s (reference %v): got\n%s\nwant\n%s", c.name, reference, got, c.want)
			}
		}
	}
}

// Blank ends cost nothing to keep, and once it's all shown again nothing is.
func TestNothingIsKeptOfBlankEnds(t *testing.T) {
	e := newTestTerminal(t, 100, 6)
	e.WriteString("short\r\n" + strings.Repeat("x", 60))
	e.Resize(40, 6)
	if c := e.scrs[0].cut; len(c) != 6 || c[0].end != nil || len(c[1].end) != 20 {
		t.Errorf("kept %d rows", len(c))
	}
	e.Resize(100, 6)
	if e.scrs[0].cut != nil {
		t.Error("something is still kept")
	}
}

// A cursor put back where a taller screen had it is below this one. Nothing it
// does there may touch the rows' ends.
func TestWritingBelowANarrowerScreen(t *testing.T) {
	for _, seq := range []string{"X", "é", "\x1b[K", "\x1b[1K", "\x1b[2K", "\x1b[X", "\x1b[J", "\x1b[1J", "\x1b[P", "\x1b[@", "\x1b[L", "\x1b[M"} {
		e := newTestTerminal(t, 12, 6)
		e.WriteString("first long\x1b[6;1H\x1b7\x1b[1;1H")
		e.Resize(4, 3)
		e.WriteString("\x1b8" + seq)
		e.Resize(12, 3)
	}
}

// Whether a row in the history ran on into the next is as it was on the screen
// it was written on, whatever the width has been since.
func TestARowInTheHistoryThatFilledItsScreen(t *testing.T) {
	scroll := "\r\n\r\n\r\n\r\n\r\n\r\n"
	for _, c := range []struct {
		name, first string
		between     int // the width it goes in at
		want        bool
	}{
		{"a short row", "short\r\nnext", 12, false},
		{"a wrapped one", "twelve wide.next", 12, true},
		{"cut, with an end past a gap", "ab      end\r\nnext", 4, false},
		{"cut, and wrapped", "twelve wide.next", 4, true},
		{"filling only the narrow screen", "abcdefgh\r\nnext", 4, false},
		{"wrapped at a wide character", "ten wide..世next", 12, true},
	} {
		e := newTestTerminal(t, 12, 6)
		e.WriteString(c.first)
		e.Resize(c.between, 6)
		e.WriteString(scroll)
		for _, w := range []int{4, 12, 20} {
			e.Resize(w, 6)
			if got := e.Scrollback().Full(0); got != c.want {
				t.Errorf("%s, now %d wide: %v", c.name, w, got)
			}
		}
	}
}

// Scrolling once nothing is cut any more allocates no more than before.
func TestScrollingAfterACutAllocatesNothing(t *testing.T) {
	e := newTestTerminal(t, 12, 6)
	e.WriteString("first long")
	e.Resize(4, 6)
	e.WriteString("\x1b[2K")
	s := e.scrs[0]
	if n := testing.AllocsPerRun(100, func() { s.rotateCut(0, 6, 1) }); n != 0 {
		t.Errorf("%v allocations", n)
	}
}

// A cursor put back where a taller or wider screen had it is on this one, so a
// resize before anything is written doesn't take rows off it.
func TestARestoredCursorIsOnTheScreen(t *testing.T) {
	e := newTestTerminal(t, 12, 6)
	e.WriteString("first long\x1b[6;12H\x1b7\x1b[1;1H")
	e.Resize(4, 3)
	e.WriteString("\x1b8")
	if p := e.CursorPosition(); p.X != 3 || p.Y != 2 {
		t.Errorf("the cursor is at %v", p)
	}
	e.Resize(5, 3)
	if got := history(e); got != "" {
		t.Errorf("history %q", got)
	}
	if got := rows(e); got != "first" {
		t.Errorf("rows %q", got)
	}
}
