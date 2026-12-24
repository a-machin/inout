package layout

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

// wantRects checks where p's panes go in area.
func wantRects(t *testing.T, p Panes, area Rect, want ...Pane) {
	t.Helper()
	got, fits := p.Rects(area)
	if !fits || !slices.Equal(got, want) {
		t.Fatalf("panes in %v: %v, fits %v; want %v", area, got, fits, want)
	}
}

func TestBesideEachSide(t *testing.T) {
	area := Rect{0, 0, 100, 40}
	left, right := Rect{0, 0, 50, 40}, Rect{50, 0, 50, 40}
	top, bottom := Rect{0, 0, 100, 20}, Rect{0, 20, 100, 20}
	for side, want := range map[Side][]Pane{
		SideRight: {{"a", left}, {"b", right}},
		SideLeft:  {{"b", left}, {"a", right}},
		SideDown:  {{"a", top}, {"b", bottom}},
		SideUp:    {{"b", top}, {"a", bottom}},
	} {
		wantRects(t, OnePane("a").Beside("a", "b", side), area, want...)
	}
}

func TestBesideTakesHalfOfItsNeighbour(t *testing.T) {
	p := OnePane("a").Beside("a", "b", SideRight).Beside("b", "c", SideRight)
	wantRects(t, p, Rect{0, 0, 200, 40},
		Pane{"a", Rect{0, 0, 100, 40}}, Pane{"b", Rect{100, 0, 50, 40}}, Pane{"c", Rect{150, 0, 50, 40}})
	if len(p.Kids) != 3 {
		t.Fatalf("three panes side by side are %d groups' worth: %+v", len(p.Kids), p)
	}
}

func TestBesideAcross(t *testing.T) {
	p := OnePane("a").Beside("a", "b", SideRight).Beside("b", "c", SideDown)
	wantRects(t, p, Rect{10, 5, 100, 40},
		Pane{"a", Rect{10, 5, 50, 40}}, Pane{"b", Rect{60, 5, 50, 20}}, Pane{"c", Rect{60, 25, 50, 20}})
}

func TestBesideLeavesTheOldValueAlone(t *testing.T) {
	was := OnePane("a").Beside("a", "b", SideRight)
	same := OnePane("a").Beside("a", "b", SideRight)
	was.Beside("a", "c", SideRight)
	was.Beside("b", "d", SideDown)
	was.Without("a")
	if !reflect.DeepEqual(was, same) {
		t.Fatalf("a change altered the panes it was made from: %+v", was)
	}
}

func TestBesideATabThatIsntThere(t *testing.T) {
	p := OnePane("a").Beside("a", "b", SideRight)
	if got := p.Beside("z", "c", SideRight); !reflect.DeepEqual(got, p) {
		t.Fatalf("beside no pane: %+v", got)
	}
}

func TestWithoutFillsTheSpace(t *testing.T) {
	area := Rect{0, 0, 100, 40}
	p := OnePane("a").Beside("a", "b", SideRight).Beside("b", "c", SideDown)
	wantRects(t, p.Without("b"), area, Pane{"a", Rect{0, 0, 50, 40}}, Pane{"c", Rect{50, 0, 50, 40}})
	wantRects(t, p.Without("a"), area, Pane{"b", Rect{0, 0, 100, 20}}, Pane{"c", Rect{0, 20, 100, 20}})
	wantRects(t, p.Without("a").Without("b"), area, Pane{"c", area})
	if last := p.Without("a").Without("b").Without("c"); len(last.Tabs()) != 0 {
		t.Fatalf("with none left: %+v", last)
	}
	if got := p.Without("z"); !reflect.DeepEqual(got, p) {
		t.Fatalf("without a tab that isn't there: %+v", got)
	}
}

func TestWithoutJoinsGroupsGoingTheSameWay(t *testing.T) {
	p := OnePane("a").Beside("a", "b", SideDown).Beside("b", "c", SideRight).Beside("c", "d", SideDown).Without("b")
	if !p.Stacked || len(p.Kids) != 3 {
		t.Fatalf("a over c over d is one stack: %+v", p)
	}
	wantRects(t, p, Rect{0, 0, 100, 40},
		Pane{"a", Rect{0, 0, 100, 20}}, Pane{"c", Rect{0, 20, 100, 10}}, Pane{"d", Rect{0, 30, 100, 10}})
}

func TestRectsKeepTheMinimums(t *testing.T) {
	p := Panes{Kids: []Panes{{Tab: "a", Share: 9}, {Tab: "b", Share: 1}}}
	wantRects(t, p, Rect{0, 0, 100, 40}, Pane{"a", Rect{0, 0, 58, 40}}, Pane{"b", Rect{58, 0, 42, 40}})
	stack := OnePane("a").Beside("a", "b", SideDown)
	for _, c := range []struct {
		p    Panes
		area Rect
		fits bool
	}{
		{p, Rect{W: 84, H: 8}, true}, {p, Rect{W: 83, H: 8}, false}, {p, Rect{W: 84, H: 7}, false},
		{stack, Rect{W: 42, H: 16}, true}, {stack, Rect{W: 42, H: 15}, false}, {stack, Rect{W: 41, H: 16}, false},
	} {
		if _, fits := c.p.Rects(c.area); fits != c.fits {
			t.Errorf("%+v in %v fits: %v", c.p, c.area, fits)
		}
	}
}

func TestRectsTile(t *testing.T) {
	two := OnePane("a").Beside("a", "b", SideRight)
	for _, p := range []Panes{
		OnePane("a"), two, two.Beside("a", "c", SideRight), two.Beside("b", "c", SideDown),
		two.Beside("a", "c", SideUp).Beside("c", "d", SideLeft),
		{Stacked: true, Kids: []Panes{{Tab: "a"}, {Tab: "b", Share: 7}, {Tab: "c", Share: 3}}}, // a share left out
	} {
		for w := PaneMinW; w <= 220; w += 3 {
			for h := PaneMinH; h <= 60; h++ {
				area := Rect{4, 2, w, h}
				panes, fits := p.Rects(area)
				if !fits {
					continue
				}
				cells := 0
				for i, a := range panes {
					cells += a.W * a.H
					if a.W < PaneMinW || a.H < PaneMinH || a.X < 4 || a.Y < 2 || a.X+a.W > 4+w || a.Y+a.H > 2+h {
						t.Fatalf("%+v in %v has %v", p, area, a)
					}
					for _, b := range panes[:i] {
						if a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H {
							t.Fatalf("%+v in %v: %v is over %v", p, area, a, b)
						}
					}
				}
				if cells != w*h {
					t.Fatalf("%+v in %v covers %d cells of %d", p, area, cells, w*h)
				}
			}
		}
	}
}

func TestTowards(t *testing.T) {
	p := OnePane("a").Beside("a", "b", SideRight).Beside("b", "c", SideDown)
	panes, _ := p.Rects(Rect{0, 0, 100, 40})
	uneven := []Pane{{"a", Rect{0, 0, 50, 40}}, {"b", Rect{50, 0, 50, 10}}, {"c", Rect{50, 10, 50, 30}}}
	odd, _ := p.Rects(Rect{0, 0, 100, 49}) // 24 rows and 25: as good as the same
	for _, c := range []struct {
		panes []Pane
		from  string
		side  Side
		want  string
	}{
		{panes, "a", SideRight, "b"}, {uneven, "a", SideRight, "c"}, {odd, "a", SideRight, "b"},
		{panes, "b", SideLeft, "a"}, {panes, "c", SideLeft, "a"},
		{panes, "c", SideUp, "b"}, {panes, "b", SideDown, "c"},
		{panes, "a", SideLeft, ""}, {panes, "a", SideUp, ""}, {panes, "a", SideDown, ""}, {panes, "c", SideRight, ""},
		{panes, "z", SideRight, ""}, {nil, "a", SideRight, ""},
	} {
		if got := Towards(c.panes, c.from, c.side); got != c.want {
			t.Errorf("side %d of %s: %q, want %q", c.side, c.from, got, c.want)
		}
	}
}

func TestPanesJSON(t *testing.T) {
	p := OnePane("a").Beside("a", "b", SideRight).Beside("b", "c", SideDown)
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var back Panes
	if err := json.Unmarshal(raw, &back); err != nil || !reflect.DeepEqual(back, p) {
		t.Fatalf("%s came back as %+v (%v)", raw, back, err)
	}
	if !slices.Equal(back.Tabs(), []string{"a", "b", "c"}) || !back.Has("c") || back.Has("z") {
		t.Fatalf("tabs %v", back.Tabs())
	}
}

func TestWithoutJoinsAGroupInTheMiddle(t *testing.T) {
	inner := Panes{Stacked: true, Kids: []Panes{{Tab: "c", Share: 1}, {Tab: "d", Share: 1}}, Share: 1}
	p := Panes{Stacked: true, Kids: []Panes{
		{Tab: "a", Share: 1},
		{Kids: []Panes{{Tab: "b", Share: 1}, inner}, Share: 2},
		{Tab: "e", Share: 1},
	}}
	wantRects(t, p.Without("b"), Rect{0, 0, 100, 40}, Pane{"a", Rect{0, 0, 100, 10}},
		Pane{"c", Rect{0, 10, 100, 10}}, Pane{"d", Rect{0, 20, 100, 10}}, Pane{"e", Rect{0, 30, 100, 10}})
}

// row is a, b and c side by side in 200 columns: 100, 50 and 50.
func row() Panes {
	return OnePane("a").Beside("a", "b", SideRight).Beside("b", "c", SideRight)
}

// wantSizes checks the widths, or with tall the heights, of p's panes in area.
func wantSizes(t *testing.T, when string, p Panes, area Rect, tall bool, want ...int) {
	t.Helper()
	panes, _ := p.Rects(area)
	var got []int
	for _, r := range panes {
		if tall {
			got = append(got, r.H)
		} else {
			got = append(got, r.W)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%s: sizes %v, want %v", when, got, want)
	}
}

// The edge goes the way of the key, whichever side of it the pane is on.
func TestResizedMovesTheEdgeThatWay(t *testing.T) {
	area := Rect{69, 1, 131, 45}
	two := OnePane("a").Beside("a", "b", SideRight)
	stack := OnePane("a").Beside("a", "b", SideDown)
	for _, c := range []struct {
		p    Panes
		at   string
		side Side
		want []int
	}{
		{two, "a", SideRight, []int{69, 62}}, {two, "a", SideLeft, []int{61, 70}},
		{two, "b", SideRight, []int{69, 62}}, {two, "b", SideLeft, []int{61, 70}},
		{stack, "a", SideDown, []int{26, 19}}, {stack, "a", SideUp, []int{18, 27}},
		{stack, "b", SideDown, []int{26, 19}}, {stack, "b", SideUp, []int{18, 27}},
	} {
		got, found := c.p.Resized(area, c.at, c.side, 4)
		if !found {
			t.Fatalf("no edge %d of %s", c.side, c.at)
		}
		wantSizes(t, "side "+c.at, got, area, c.p.Stacked, c.want...)
	}
}

// One in the middle has two edges: its right one moves. The last has only its
// left one. The pane beyond the edge's two stays as it was.
func TestResizedInARowOfThree(t *testing.T) {
	area := Rect{0, 0, 200, 40}
	for at, want := range map[string][]int{"a": {104, 46, 50}, "b": {100, 54, 46}, "c": {100, 54, 46}} {
		got, _ := row().Resized(area, at, SideRight, 4)
		wantSizes(t, at, got, area, false, want...)
	}
}

func TestResizedStopsAtTheLeastSize(t *testing.T) {
	area := Rect{0, 0, 200, 40}
	p := row()
	for range 3 {
		p, _ = p.Resized(area, "b", SideRight, 4)
	}
	wantSizes(t, "the last press goes the 0 left of 8", p, area, false, 100, 58, 42)
	p, _ = row().Resized(area, "b", SideRight, 7)
	p, _ = p.Resized(area, "b", SideRight, 4)
	wantSizes(t, "the last press goes the 1 left of 8", p, area, false, 100, 58, 42)
	same, found := p.Resized(area, "b", SideRight, 4)
	if !found || !reflect.DeepEqual(same, p) {
		t.Fatalf("past the end: %+v, found %v", same, found)
	}
	// c is a row of two itself, once it's in a stack: the edge leaves room for both.
	p = OnePane("a").Beside("a", "b", SideRight).Beside("b", "c", SideDown).Beside("c", "d", SideRight)
	p, _ = p.Resized(area, "a", SideRight, 100)
	wantSizes(t, "a stack with a row in it", p, area, false, 116, 84, 42, 42)
}

// The innermost edge that way is the pane's own.
func TestResizedInAStackInARow(t *testing.T) {
	area := Rect{0, 0, 200, 40}
	p := OnePane("a").Beside("a", "b", SideRight).Beside("b", "c", SideDown)
	got, _ := p.Resized(area, "c", SideUp, 2)
	wantSizes(t, "c up", got, area, true, 40, 18, 22)
	got, _ = got.Resized(area, "c", SideLeft, 4)
	wantRects(t, got, area, Pane{"a", Rect{0, 0, 96, 40}}, Pane{"b", Rect{96, 0, 104, 18}}, Pane{"c", Rect{96, 18, 104, 22}})
	if _, found := got.Resized(area, "a", SideDown, 2); found {
		t.Error("a has nothing above or below it")
	}
}

func TestResizedWithNoEdge(t *testing.T) {
	area := Rect{0, 0, 200, 40}
	for name, c := range map[string]struct {
		p    Panes
		area Rect
		at   string
	}{"one pane": {OnePane("a"), area, "a"}, "not in it": {row(), area, "z"}, "no room": {row(), Rect{0, 0, 80, 40}, "a"}} {
		if got, found := c.p.Resized(c.area, c.at, SideRight, 4); found || !reflect.DeepEqual(got, c.p) {
			t.Errorf("%s: %+v, found %v", name, got, found)
		}
	}
}

func TestSwapped(t *testing.T) {
	area := Rect{0, 0, 200, 40}
	p := OnePane("a").Beside("a", "b", SideRight).Beside("b", "c", SideDown)
	p, _ = p.Resized(area, "a", SideRight, 10)
	wantRects(t, p.Swapped("a", "c"), area,
		Pane{"c", Rect{0, 0, 110, 40}}, Pane{"b", Rect{110, 0, 90, 20}}, Pane{"a", Rect{110, 20, 90, 20}})
	if got := p.Swapped("a", "z"); !reflect.DeepEqual(got, p) {
		t.Errorf("with a tab that isn't there: %+v", got)
	}
}

func TestResizedAndSwappedLeaveTheOldValueAlone(t *testing.T) {
	fresh := func() Panes { return OnePane("a").Beside("a", "b", SideRight).Beside("b", "c", SideDown) }
	was := fresh()
	was.Resized(Rect{0, 0, 200, 40}, "c", SideUp, 2)
	was.Resized(Rect{0, 0, 200, 40}, "a", SideLeft, 4)
	was.Swapped("a", "c")
	if !reflect.DeepEqual(was, fresh()) {
		t.Fatalf("a change altered the panes it was made from: %+v", was)
	}
}

// Room comes from the pane after, then the one before, then round the group,
// and Back says whether the other way undoes it.
func TestGrown(t *testing.T) {
	area := Rect{0, 0, 200, 40}
	p, edge, back := row().Grown(area, "b", false, 4) // 100, 50, 50
	wantSizes(t, "from the one after", p, area, false, 100, 54, 46)
	if !edge || !back {
		t.Error("the other way undoes that")
	}
	p, _, _ = p.Grown(area, "b", false, -4)
	wantSizes(t, "and back", p, area, false, 100, 50, 50)
	p, _, back = p.Grown(area, "b", false, 30)
	least, _ := OnePane("a").Least()
	wantSizes(t, "cut short", p, area, false, 100, 100-least, least)
	if back {
		t.Error("the other way takes more than was given")
	}
	p, _, back = p.Grown(area, "b", false, 10)
	wantSizes(t, "from the one before", p, area, false, 90, 110-least, least)
	if back {
		t.Error("the other way gives it to the one after")
	}
	if _, edge, _ := row().Grown(area, "b", true, 4); edge {
		t.Error("nothing is above or below it")
	}
	// b, c over d, in a row with a: once b has no more, a gives c room.
	nested := OnePane("a").Beside("a", "b", SideRight).Beside("b", "d", SideDown).Beside("b", "c", SideRight)
	of := func(p Panes, tab string) int {
		panes, _ := p.Rects(area)
		return panes[slices.IndexFunc(panes, func(p Pane) bool { return p.Tab == tab })].W
	}
	for range 3 {
		nested, _, _ = nested.Grown(area, "c", false, 20)
	}
	if of(nested, "a") >= 100 || of(nested, "c") <= 100-of(nested, "b") {
		t.Errorf("a is %d, b %d and c %d", of(nested, "a"), of(nested, "b"), of(nested, "c"))
	}
}
