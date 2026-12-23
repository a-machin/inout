package layout

import "testing"

func TestShellForWide(t *testing.T) {
	s := ShellFor(200, 50, false, false, false, Widest{})
	want := Shell{
		Mode: ShellFull,
		Col1: Rect{0, 0, 32, 48},
		Col2: Rect{32, 0, 37, 49},
		Foot: Rect{0, 48, 32, 1},
		Bar:  Rect{0, 49, 200, 1},
		Term: Rect{69, 0, 131, 49},
	}
	if s != want {
		t.Errorf("ShellFor(200, 50, false, Widest{}) = %+v, want %+v", s, want)
	}
}

func TestShellForWidths(t *testing.T) {
	for _, c := range []struct {
		cols         int
		mode         ShellMode
		c1, c2, term int
	}{
		{220, ShellFull, 32, 37, 151},
		{151, ShellFull, 32, 37, 82},
		{140, ShellFull, 27, 31, 82},
		{139, ShellStrip, 10, 37, 92},
		{129, ShellStrip, 10, 37, 82},
		{120, ShellStrip, 10, 28, 82},
		{119, ShellRail, 0, 0, 115},
		{86, ShellRail, 0, 0, 82},
		{85, ShellTermOnly, 0, 0, 85},
	} {
		s := ShellFor(c.cols, 40, false, false, false, Widest{})
		if s.Mode != c.mode || s.Col1.W != c.c1 || s.Col2.W != c.c2 || s.Term.W != c.term {
			t.Errorf("ShellFor(%d, false, Widest{}): mode %v, col1 %d, col2 %d, term %d; want %v, %d, %d, %d",
				c.cols, s.Mode, s.Col1.W, s.Col2.W, s.Term.W, c.mode, c.c1, c.c2, c.term)
		}
	}
}

// The program in the terminal never gets under 80 columns because of what
// shows beside it, and the parts fill the window without overlapping.
func TestShellKeepsTheTerminalAndFillsTheWindow(t *testing.T) {
	const rows = 30
	for cols := 40; cols <= 240; cols++ {
		s := ShellFor(cols, rows, false, false, false, Widest{})
		if least := min(80, cols-FrameCols); s.Term.W-FrameCols < least {
			t.Errorf("%d columns: the program gets %d, want %d or more", cols, s.Term.W-FrameCols, least)
		}
		seen := map[[2]int]int{}
		for _, r := range []Rect{s.Col1, s.Col2, s.Foot, s.Rail, s.Bar, s.Term} {
			for y := r.Y; y < r.Y+r.H; y++ {
				for x := r.X; x < r.X+r.W; x++ {
					seen[[2]int{x, y}]++
				}
			}
		}
		for y := range rows {
			for x := range cols {
				if seen[[2]int{x, y}] != 1 {
					t.Fatalf("%d columns: cell %d,%d is in %d parts", cols, x, y, seen[[2]int{x, y}])
				}
			}
		}
	}
}

func TestSlideOut(t *testing.T) {
	s := ShellFor(100, 30, false, false, false, Widest{})
	for col, want := range map[int]Rect{1: {0, 0, Col1Max, 29}, 2: {0, 0, Col2Max, 29}} {
		out := s.SlideOut(col)
		got := out.Col1
		if col == 2 {
			got = out.Col2
		}
		if out.Over != col || got != want || out.Term != s.Term || out.Bar != s.Bar {
			t.Errorf("SlideOut(%d) = %+v", col, out)
		}
	}
	if out := ShellFor(20, 10, false, false, false, Widest{}).SlideOut(1); out.Col1.W != 20 {
		t.Errorf("in 20 columns the column is %d wide", out.Col1.W)
	}
}

func TestShellForZoom(t *testing.T) {
	if s := ShellFor(200, 50, true, false, false, Widest{}); s.Mode != ShellTermOnly || s.Term.W != 200 {
		t.Errorf("zoomed ShellFor = %+v, want the terminal alone", s)
	}
}
