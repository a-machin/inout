package layout

import (
	"reflect"
	"testing"
)

// nested is a on the left, and b above a row of c and d on the right, in
// 200 by 40: a is 100 wide, b and the row 20 high, c and d 50 wide.
func nested() Panes {
	return OnePane("a").Beside("a", "b", SideRight).Beside("b", "c", SideDown).Beside("c", "d", SideRight)
}

var nestedArea = Rect{X: 10, Y: 2, W: 200, H: 40}

func rectsOf(t *testing.T, p Panes, area Rect) map[string]Rect {
	t.Helper()
	panes, fits := p.Rects(area)
	if !fits {
		t.Fatal("it doesn't fit")
	}
	out := map[string]Rect{}
	for _, one := range panes {
		out[one.Tab] = one.Rect
	}
	return out
}

func TestEdgeAtIsTheBorderBetweenTwoPanes(t *testing.T) {
	for _, c := range []struct {
		name string
		x, y int
		want Rect // none for no edge
	}{
		{"the left one's border", 109, 20, Rect{109, 2, 2, 40}},
		{"the right one's border", 110, 20, Rect{109, 2, 2, 40}},
		{"the bottom of the one above", 140, 21, Rect{110, 21, 100, 1}},
		{"between the two at the bottom", 159, 30, Rect{159, 22, 2, 20}},
		{"the title of the one below", 140, 22, Rect{}},
		{"inside a pane", 60, 20, Rect{}},
		{"the outside border", 10, 20, Rect{}},
		{"the bottom of the split", 140, 41, Rect{}},
	} {
		e, ok := nested().EdgeAt(nestedArea, c.x, c.y)
		if ok != (c.want != Rect{}) {
			t.Errorf("%s: found %v", c.name, ok)
		} else if ok && nested().EdgeRect(nestedArea, e) != c.want {
			t.Errorf("%s: it's at %v, want %v", c.name, nested().EdgeRect(nestedArea, e), c.want)
		}
	}
	if _, ok := nested().EdgeAt(Rect{W: 100, H: 40}, 50, 20); ok {
		t.Error("an edge of a split there's no room for")
	}
}

func TestEdgeMovedChangesOnlyThePanesBesideIt(t *testing.T) {
	e, _ := nested().EdgeAt(nestedArea, 159, 30)
	to, went := nested().EdgeMoved(nestedArea, e, -5)
	was, is := rectsOf(t, nested(), nestedArea), rectsOf(t, to, nestedArea)
	if went != -5 || is["a"] != was["a"] || is["b"] != was["b"] || is["c"].W != 45 || is["d"].W != 55 {
		t.Fatalf("it went %d, to %v", went, is)
	}
	if got := to.EdgeRect(nestedArea, e); got != (Rect{154, 22, 2, 20}) {
		t.Fatalf("the edge is at %v", got)
	}
	// As far as it goes, and a move of none is what there was.
	if to, went = nested().EdgeMoved(nestedArea, e, 30); went != 8 || rectsOf(t, to, nestedArea)["d"].W != PaneMinW {
		t.Fatalf("it went %d", went)
	}
	e, _ = nested().EdgeAt(nestedArea, 140, 21)
	if to, went = nested().EdgeMoved(nestedArea, e, -30); went != -12 || rectsOf(t, to, nestedArea)["b"].H != PaneMinH {
		t.Fatalf("it went %d up", went)
	}
	before := nested()
	if to, _ = before.EdgeMoved(nestedArea, e, 0); !reflect.DeepEqual(to, before) {
		t.Fatalf("no move made %v", to)
	}
	before.EdgeMoved(nestedArea, e, 4)
	if !reflect.DeepEqual(before, nested()) {
		t.Fatal("the split it was moved from changed")
	}
}

func TestEdgeEvenLeavesTheOthersAlone(t *testing.T) {
	area := Rect{W: 240, H: 40}
	row := OnePane("a").Beside("a", "b", SideRight).Beside("b", "c", SideRight) // 120, 60, 60
	e, _ := row.EdgeAt(area, 120, 20)
	is := rectsOf(t, row.EdgeEven(area, e), area)
	if is["a"].W != 90 || is["b"].W != 90 || is["c"].W != 60 {
		t.Fatalf("panes %v", is)
	}
}
