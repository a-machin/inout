package layout

import "testing"

// With a top bar everything but the bottom bar starts a row lower, column 1
// takes its foot's row as the bar says what the foot did, and the terminal
// keeps its columns.
func TestTopBarMovesEverythingDown(t *testing.T) {
	for _, cols := range []int{80, 100, 130, 200} {
		was, s := ShellFor(cols, 40, false, false, false, Widest{}), ShellFor(cols, 40, false, false, true, Widest{})
		if s.Top != (Rect{0, 0, cols, 1}) {
			t.Fatalf("%d columns: the top bar is %+v", cols, s.Top)
		}
		if s.Bar != was.Bar || s.Mode != was.Mode {
			t.Errorf("%d columns: bar %+v mode %v, want %+v %v", cols, s.Bar, s.Mode, was.Bar, was.Mode)
		}
		if want := (Rect{was.Term.X, 1, was.Term.W, was.Term.H - 1}); s.Term != want {
			t.Errorf("%d columns: terminal %+v, want %+v", cols, s.Term, want)
		}
		if s.Foot != (Rect{}) {
			t.Errorf("%d columns: foot %+v, want none", cols, s.Foot)
		}
		for _, r := range []Rect{s.Col1, s.Col2, s.Rail} {
			if r.W > 0 && (r.Y != 1 || r.Y+r.H != s.Bar.Y) {
				t.Errorf("%d columns: %+v doesn't run from the top bar to the bottom one", cols, r)
			}
		}
	}
}

func TestNoTopBar(t *testing.T) {
	if s := ShellFor(200, TopFrom-1, false, false, true, Widest{}); s != ShellFor(200, TopFrom-1, false, false, false, Widest{}) {
		t.Errorf("a short window has one: %+v", s.Top)
	}
	if s := ShellFor(200, 40, true, false, true, Widest{}); s != ShellFor(200, 40, true, false, false, Widest{}) {
		t.Errorf("a zoomed window has one: %+v", s.Top)
	}
}

func TestSlideOutUnderTheTopBar(t *testing.T) {
	s := ShellFor(100, 40, false, false, true, Widest{}).SlideOut(1)
	if s.Col1.Y != 1 || s.Col1.Y+s.Col1.H != s.Bar.Y {
		t.Errorf("the column out is %+v", s.Col1)
	}
}
