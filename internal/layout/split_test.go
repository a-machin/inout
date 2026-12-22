package layout

import "testing"

func TestSplitMain(t *testing.T) {
	for w := 20; w <= 400; w++ {
		main := Rect{X: 69, Y: 0, W: w, H: 50}
		s := SplitMain(main, false)
		if s.Beside != (w >= 124) {
			t.Fatalf("%d columns: beside %v, want it from 124", w, s.Beside)
		}
		if !s.Beside {
			if s.Term != main || s.Side != (Rect{}) {
				t.Fatalf("%d columns: %+v, want the session on all of it", w, s)
			}
		} else {
			if s.Term.W < 82 || s.Side.W < SideMin || s.Side.W > w/2 {
				t.Fatalf("%d columns: the session %d and the view %d", w, s.Term.W, s.Side.W)
			}
			if s.Term.X != main.X || s.Side.X != s.Term.X+s.Term.W || s.Term.W+s.Side.W != w ||
				s.Term.Y != main.Y || s.Side.Y != main.Y || s.Term.H != main.H || s.Side.H != main.H {
				t.Fatalf("%d columns: %+v doesn't cover %+v without overlap", w, s, main)
			}
		}
		if big := SplitMain(main, true); big != (Split{Term: s.Term, Side: main}) {
			t.Fatalf("%d columns, big: %+v, want the view on all of it and the session as it was, %+v", w, big, s.Term)
		}
	}
	if s := SplitMain(Rect{W: 131, H: 50}, false); s.Term.W != 82 || s.Side.W != 49 {
		t.Fatalf("131 columns: %d and %d, want 82 and 49", s.Term.W, s.Side.W)
	}
}
