package layout

// SideMin is the narrowest a side view beside the session gets, its border
// included. Under TermMin and this, the two take turns.
const SideMin = 42

// Split is how the main area is shared between the open session and its
// side view. Side is the zero Rect when it has no place, and Beside is
// whether both show.
type Split struct {
	Term, Side Rect
	Beside     bool
}

// SplitMain shares out main. With room for both, the session gets at least
// TermMin and the view the rest, up to half. Without, the session has all of
// it. big puts the view over all of main, and the session keeps the size it
// would have had, so its program isn't resized.
func SplitMain(main Rect, big bool) Split {
	s := Split{Term: main}
	if main.W >= TermMin+SideMin {
		w := min(main.W-TermMin, main.W/2)
		s.Term.W = main.W - w
		s.Side = Rect{X: main.X + s.Term.W, Y: main.Y, W: w, H: main.H}
		s.Beside = true
	}
	if big {
		s.Side, s.Beside = main, false
	}
	return s
}
