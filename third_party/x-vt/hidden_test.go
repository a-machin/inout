package vt

import (
	"math/rand/v2"
	"slices"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

func cellsOf(e *Emulator) []uv.Line {
	var rows []uv.Line
	for _, line := range e.scr.buf.Lines {
		rows = append(rows, slices.Clone(line))
	}
	return rows
}

func sameCells(t *testing.T, got, want []uv.Line) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%d rows, want %d", len(got), len(want))
	}
	for y := range want {
		if !slices.Equal(got[y], want[y]) {
			t.Fatalf("row %d is\n%q, want\n%q", y, got[y].String(), want[y].String())
		}
	}
}

// What a program does on the alternate screen leaves the main one as it was,
// whatever was on it.
func TestMainScreenComesBackAsItWas(t *testing.T) {
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 2))
		e := NewEmulator(1+r.IntN(60), 1+r.IntN(20))
		e.Write(fuzzStream(r, 200))
		e.Write([]byte("\x18\x1b[?1049l")) // ends a sequence left half way
		for range 3 {
			want, lines := cellsOf(e), e.Scrollback().Len()
			e.Write([]byte("\x1b[?1049h"))
			for y, line := range e.scr.buf.Lines {
				for x := range line {
					if !isPlainEmpty(&line[x]) {
						t.Fatalf("seed %d: the alternate screen starts with %q at %d,%d", seed, line[x].Content, x, y)
					}
				}
			}
			e.Write([]byte("\x1b[44m\x1b[2Jpicture 世界\x1b[5;1Hmore\x1b[m"))
			e.Write([]byte("\x1b[?1049l"))
			sameCells(t, cellsOf(e), want)
			if got := e.Scrollback().Len(); got != lines {
				t.Fatalf("seed %d: %d lines of history, want %d", seed, got, lines)
			}
			e.Write([]byte("shell\r\n"))
		}
	}
}

// A main screen that is hidden is resized as one on show is.
func TestHiddenMainScreenIsResized(t *testing.T) {
	const text = "\x1b[31mthe first row, a long one\x1b[m\r\nsecond 世界 row, also long\r\nthird\r\nfourth"
	for _, sizes := range [][][2]int{{{10, 4}}, {{10, 4}, {30, 4}}, {{30, 2}}, {{30, 2}, {40, 8}}, {{12, 3}, {12, 3}, {26, 6}}} {
		shown, hidden := NewEmulator(30, 4), NewEmulator(30, 4)
		shown.Write([]byte(text))
		hidden.Write([]byte(text + "\x1b[?1049hfull screen"))
		for _, s := range sizes {
			shown.Resize(s[0], s[1])
			hidden.Resize(s[0], s[1])
			if hidden.Width() != s[0] || hidden.Height() != s[1] {
				t.Fatalf("it's %dx%d, want %v", hidden.Width(), hidden.Height(), s)
			}
		}
		hidden.Write([]byte("\x1b[?1049l"))
		sameCells(t, cellsOf(hidden), cellsOf(shown))
		if got, want := hidden.Scrollback().Len(), shown.Scrollback().Len(); got != want {
			t.Errorf("%v: %d lines of history, want %d", sizes, got, want)
		}
	}
}

// A reset on the alternate screen clears the main one too.
func TestResetClearsTheHiddenScreen(t *testing.T) {
	e := NewEmulator(10, 3)
	e.Write([]byte("shell\x1b[?1049hfull\x1bc\x1b[?1049l"))
	sameCells(t, cellsOf(e), cellsOf(NewEmulator(10, 3)))
}

// Its cursors, and the rows it had marked as changed, are as they were too.
func TestHiddenMainScreenKeepsTheRest(t *testing.T) {
	e := NewEmulator(20, 5)
	e.Write([]byte("one\x1b[3;4H\x1b7\x1b[2;2Htwo"))
	was, touched := e.scrs[0], slices.Clone(e.Touched())
	e.Write([]byte("\x1b[?1047h\x1b[4;4Hfull\x1b7\x1b[?1047l"))
	if e.scr.cur != was.cur || e.scr.saved != was.saved {
		t.Errorf("the cursors are %v and %v, want %v and %v", e.scr.cur, e.scr.saved, was.cur, was.saved)
	}
	if !slices.Equal(e.Touched(), touched) {
		t.Error("the rows marked as changed aren't as they were")
	}
}

// After a reset on the main screen, the alternate one scrolls all its rows.
func TestResetLeavesTheAlternateScreenItsMargins(t *testing.T) {
	e := NewEmulator(10, 3)
	e.Write([]byte("\x1bc\x1b[?1049h"))
	if got := e.scr.ScrollRegion(); got != uv.Rect(0, 0, 10, 3) {
		t.Errorf("it scrolls %v", got)
	}
}

func TestOnlyTheScreenOnShowHasCells(t *testing.T) {
	e := NewEmulator(20, 5)
	for _, step := range []func(){
		func() {},
		func() { e.Write([]byte("\x1b[?1049h")) },
		func() { e.Resize(30, 6) },
		func() { e.Write([]byte("\x1bc")) },
		func() { e.Write([]byte("\x1b[?1049l")) },
		func() { e.Resize(20, 5) },
	} {
		step()
		for i := range e.scrs {
			if s := &e.scrs[i]; s != e.scr && s.buf.Lines != nil {
				t.Errorf("screen %d is hidden and has cells", i)
			}
		}
	}
}

func BenchmarkSwitchScreens(b *testing.B) {
	e := NewEmulator(200, 60)
	r := rand.New(rand.NewPCG(1, 2))
	e.Write(fuzzStream(r, 4000))
	e.Write([]byte("\x18\x1b[?1049l"))
	b.ReportAllocs()
	for b.Loop() {
		e.Write([]byte("\x1b[?1049h\x1b[?1049l"))
	}
}

func BenchmarkResizeWhileHidden(b *testing.B) {
	e := NewEmulator(200, 60)
	r := rand.New(rand.NewPCG(1, 2))
	e.Write(fuzzStream(r, 4000))
	e.Write([]byte("\x18\x1b[?1049h"))
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		e.Resize(200-i%2, 60)
	}
}

// The main screen's cursor can be past its edge once the alternate one was
// made narrower.
func TestTabStopPastTheEdge(t *testing.T) {
	for _, stop := range []string{"\x1bH", "\x1b[g"} {
		e := NewEmulator(47, 8)
		e.Write([]byte("\x1b[1;40H\x1b[?1047h"))
		e.Resize(21, 3)
		e.Write([]byte("\x1b[?1047l"))
		if x := e.CursorPosition().X; x < 21 {
			t.Fatalf("the cursor is at column %d, not past the edge", x)
		}
		e.Write([]byte(stop))
	}
}
