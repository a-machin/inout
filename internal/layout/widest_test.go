package layout

import "testing"

// Whatever the columns may be, the session keeps its 80 columns, the parts
// fill the window, and the narrowest window with both shows them as before.
func TestAnyWidestKeepsTheSession(t *testing.T) {
	for _, w := range []Widest{{}, {Col1Least, Col2Min}, {Col1Most, Col2Most}, {Col1Most, Col2Min}, {Col1Least, Col2Most}} {
		most := w.orUsual()
		for cols := 40; cols <= 300; cols++ {
			for _, compact := range []bool{false, true} {
				s, usual := ShellFor(cols, 40, false, compact, false, w), ShellFor(cols, 40, false, compact, false, Widest{})
				if s.Mode != usual.Mode {
					t.Fatalf("%+v at %d: mode %v, want %v", w, cols, s.Mode, usual.Mode)
				}
				if s.Term.W-FrameCols < min(80, cols-FrameCols) {
					t.Errorf("%+v at %d: the program gets %d", w, cols, s.Term.W-FrameCols)
				}
				if s.Rail.W+s.Col1.W+s.Col2.W+s.Term.W != cols {
					t.Errorf("%+v at %d: %+v", w, cols, s)
				}
				if s.Col1.W > most.Col1 || s.Col2.W > most.Col2 {
					t.Errorf("%+v at %d: columns of %d and %d", w, cols, s.Col1.W, s.Col2.W)
				}
				if s.Columns() && s.Col2.W < Col2Min || s.Mode == ShellFull && s.Col1.W < Col1Least {
					t.Errorf("%+v at %d: columns of %d and %d are too narrow", w, cols, s.Col1.W, s.Col2.W)
				}
			}
		}
		if s := ShellFor(FullFrom, 40, false, false, false, w); s.Term.W < TermMin {
			t.Errorf("%+v: the session has %d", w, s.Term.W)
		}
	}
}

func TestWiderColumns(t *testing.T) {
	s := ShellFor(250, 40, false, false, false, Widest{50, 60})
	if s.Col1.W != 50 || s.Col2.W != 60 || s.Term.W != 140 {
		t.Errorf("columns of %d and %d, session %d", s.Col1.W, s.Col2.W, s.Term.W)
	}
	// What one has no use for, the other gets.
	s = ShellFor(170, 40, false, false, false, Widest{60, 28})
	if s.Col1.W != 60 || s.Col2.W != 28 {
		t.Errorf("columns of %d and %d", s.Col1.W, s.Col2.W)
	}
	if out := ShellFor(100, 40, false, false, false, Widest{50, 60}).SlideOut(2); out.Col2.W != 60 {
		t.Errorf("slid out, column 2 is %d", out.Col2.W)
	}
}
