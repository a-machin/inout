package app

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// edgeWindow is splitWindow on a server that keeps splits.
func edgeWindow(t *testing.T) *harness { return keptWindow(t, beside("a", "b")) }

// edgeX is the edge between its panes: leftPane's last column.
var edgeX = leftPane.X + leftPane.W - 1

// clocked gives h a clock that only moves when it's told to.
func (h *harness) clocked() *time.Time {
	at := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	h.m.now = func() time.Time { return at }
	return &at
}

// widths is how wide each of tabs' panes is.
func (h *harness) widths(tabs ...string) (out []int) {
	for _, tab := range tabs {
		out = append(out, h.m.paneRect(tab).W)
	}
	return out
}

func (h *harness) wantWide(when string, a, b int) {
	h.t.Helper()
	if got := h.widths("a", "b"); !reflect.DeepEqual(got, []int{a, b}) {
		h.t.Fatalf("%s: the panes are %v wide, want %d and %d", when, got, a, b)
	}
}

func TestDraggingAnEdgeResizesAsItMovesAndIsKeptOnce(t *testing.T) {
	for _, x := range []int{edgeX, edgeX + 1} { // either pane's border
		h := edgeWindow(t)
		at := h.clocked()
		h.srv.take()
		h.update(click(x, 20))
		h.wantWide("pressed", 65, 66)
		h.srv.none(t, protocol.TypeShow)
		h.update(drag(x+5, 22))
		h.wantWide("dragged", 70, 61)
		show := h.srv.last(t, protocol.TypeShow).Shown
		if show[0].Cols != 68 || show[1].Cols != 59 {
			t.Fatalf("the programs were given %v", show)
		}
		h.view()
		h.srv.take()
		// Sooner than programs keep up with, it waits.
		h.update(drag(x+6, 22))
		h.update(drag(x+7, 22))
		h.wantWide("too soon", 70, 61)
		if !h.m.edgeDue().Equal(at.Add(edgeEvery)) {
			t.Fatalf("due at %v", h.m.edgeDue())
		}
		h.srv.none(t, protocol.TypeShow)
		*at = at.Add(edgeEvery)
		h.update(drag(x+8, 22))
		h.wantWide("in time", 73, 58)
		h.srv.none(t, protocol.TypeSplits)
		h.update(release(x+9, 22))
		h.wantWide("let go", 74, 57)
		if got := h.srv.last(t, protocol.TypeSplits); !reflect.DeepEqual(got.Splits, h.m.splits) || got.Asked != h.m.splitsAsked {
			t.Fatalf("the server was sent %v, asked %d", got.Splits, got.Asked)
		}
		if h.m.focused != "a" {
			t.Fatalf("the keys went to %s", h.m.focused)
		}
		// The pointer moving on does nothing more.
		h.srv.take()
		h.update(tea.MouseMotionMsg{X: x + 20, Y: 22})
		h.wantWide("after", 74, 57)
		h.srv.none(t, protocol.TypeSplits)
	}
}

func TestDraggingAnEdgeUpAndDown(t *testing.T) {
	h := edgeWindow(t)
	h.m.AddPane("c", "b", layout.SideDown)
	h.view()
	r := h.m.paneRect("b")
	y := r.Y + r.H - 1
	h.update(click(r.X+20, y))
	h.update(drag(r.X+20, y-6))
	h.update(release(r.X+20, y-6))
	if got := h.m.paneRect("b"); got.H != r.H-6 || got.W != r.W {
		t.Fatalf("b was %v and is %v", r, got)
	}
	if got := h.m.paneRect("c"); got.Y != r.Y+r.H-6 || got.Y+got.H != 49 {
		t.Fatalf("c is %v", got)
	}
}

func TestAnEdgeStopsAtTheLeastAPaneNeeds(t *testing.T) {
	h := edgeWindow(t)
	h.update(click(edgeX, 20))
	h.update(drag(edgeX-60, 20))
	h.wantWide("far left", 42, 89)
	if bar := h.view()[49]; !strings.Contains(ansi.Strip(bar), edgeStopSays) {
		t.Fatalf("the bar says %q", ansi.Strip(bar))
	}
	h.m.heldEdge().shown = time.Time{}
	h.update(drag(edgeX-10, 20)) // back from where the pointer is, not from the stop
	h.wantWide("part of the way back", 55, 76)
	h.update(release(edgeX-10, 20))
	h.wantWide("let go", 55, 76)
}

func TestEscPutsAnEdgeBack(t *testing.T) {
	h := edgeWindow(t)
	was := h.m.splits
	h.update(click(edgeX, 20))
	h.update(drag(edgeX+9, 20))
	h.srv.take()
	h.press("esc")
	h.wantWide("esc", 65, 66)
	if !reflect.DeepEqual(h.m.splits, was) || !reflect.DeepEqual(h.srv.last(t, protocol.TypeSplits).Splits, was) {
		t.Fatalf("splits %v", h.m.splits)
	}
	h.srv.none(t, protocol.TypeKey)
	h.update(drag(edgeX+4, 20))
	h.update(release(edgeX+4, 20))
	h.wantWide("the rest of the drag", 65, 66)
}

func TestTheEdgeUnderThePointerLights(t *testing.T) {
	h := edgeWindow(t)
	h.view()
	if !h.point(edgeX, 20) {
		t.Fatal("moving onto the edge draws nothing")
	}
	row := func(y int) string { return ansi.Strip(ansi.Cut(h.view()[y], edgeX, edgeX+2)) }
	if row(20) != "┃┃" || row(24) != "◂▸" {
		t.Fatalf("the edge is %q, and %q in its middle", row(20), row(24))
	}
	if bar := ansi.Strip(h.view()[49]); !strings.Contains(bar, edgeSays) {
		t.Fatalf("the bar says %q", bar)
	}
	if h.point(edgeX+1, 30) {
		t.Fatal("moving along the edge draws the window again")
	}
	h.point(edgeX-10, 20)
	if row(20) != "││" || strings.Contains(h.plain(), edgeSays) {
		t.Fatalf("off the edge it's still %q", row(20))
	}
	// A title is for dragging its pane.
	h.point(edgeX, 0)
	if _, ok := h.m.edgeAt(edgeX, 0); ok || row(20) != "││" {
		t.Fatal("the end of a title is an edge")
	}
	// One above the other.
	h.m.AddPane("c", "b", layout.SideDown)
	r := h.m.paneRect("b")
	h.point(r.X+5, r.Y+r.H-1)
	if line := ansi.Strip(ansi.Cut(h.view()[r.Y+r.H-1], r.X, r.X+r.W)); !strings.Contains(line, "━▴▾━") || strings.ContainsAny(line, "─╯") {
		t.Fatalf("the edge is %q", line)
	}
}

func TestDoubleClickingAnEdgeMakesTheTwoTheSame(t *testing.T) {
	h := edgeWindow(t)
	at := h.clocked()
	h.update(click(edgeX, 20))
	h.update(drag(edgeX+15, 20))
	h.update(release(edgeX+15, 20))
	h.wantWide("dragged", 80, 51)
	*at = at.Add(time.Second)
	x := edgeX + 15
	press := func() {
		h.point(x, 20)
		h.view()
		h.update(click(x, 20))
		h.view()
		h.update(release(x, 20))
		h.view()
	}
	press()
	h.wantWide("one click", 80, 51)
	*at = at.Add(doubleClick)
	press()
	h.wantWide("a slow second click", 80, 51)
	*at = at.Add(200 * time.Millisecond)
	h.srv.take()
	press()
	h.wantWide("a double click", 65, 66)
	h.srv.last(t, protocol.TypeSplits)
}

func TestAClickOnAPanesBorderStillGoesToIt(t *testing.T) {
	h := edgeWindow(t)
	h.clicked(edgeX+1, 20)
	if h.m.focused != "b" {
		t.Fatalf("the keys are with %s", h.m.focused)
	}
	h.wantWide("clicked", 65, 66)
}

// Selecting text, a program's own mouse and dragging a tab go over an edge as
// if it weren't there.
func TestOtherDragsCrossAnEdge(t *testing.T) {
	h := edgeWindow(t)
	h.update(click(leftPane.X+10, 20))
	h.update(drag(edgeX, 21))
	if _, lit := h.m.litEdge(edgeX, 21); lit || h.m.copy == nil || h.m.copy.sel != selChars {
		t.Fatal("selecting up to an edge took hold of it")
	}
	h.update(drag(edgeX+10, 21))
	h.update(release(edgeX+10, 21))
	h.wantWide("selected over it", 65, 66)

	h = edgeWindow(t)
	h.m.screens["a"].wantsMouse, h.m.screens["a"].wantsMotion = true, true
	h.srv.take()
	h.update(click(leftPane.X+10, 20))
	h.update(drag(edgeX, 20))
	if got := h.srv.last(t, protocol.TypeMouse); got.Tab != "a" || got.Mouse.Kind != protocol.MouseMotion {
		t.Fatalf("the program got %+v", got)
	}
	h.update(release(edgeX, 20))
	h.wantWide("dragged in a program", 65, 66)
	h.srv.take()
	h.update(click(edgeX, 20))
	h.update(drag(edgeX-4, 20)) // over the program now
	h.update(release(edgeX-4, 20))
	h.srv.none(t, protocol.TypeMouse)
	h.wantWide("the edge", 61, 70)

	h = edgeWindow(t)
	h.dragTab("c", edgeX, 20)
	if _, lit := h.m.litEdge(edgeX, 20); lit {
		t.Fatal("an edge lights under a tab being dragged")
	}
	h.update(release(edgeX, 20))
	if len(h.m.splits) != 1 || !h.m.splits[0].Has("c") {
		t.Fatalf("the tab let go on an edge didn't go in a pane: %v", h.m.splits)
	}
}

// Copy mode in the pane with the keys ends when that changes size, as it does
// with the resize keys, and a click on the edge leaves it be.
func TestAnEdgeInCopyMode(t *testing.T) {
	h := edgeWindow(t)
	h.m.startCopy()
	h.clicked(edgeX, 20)
	if h.m.mode != modeCopy {
		t.Fatal("a click on the edge ended copy mode")
	}
	h.update(click(edgeX, 20))
	h.update(drag(edgeX+4, 20))
	h.update(release(edgeX+4, 20))
	h.wantWide("dragged", 69, 62)
	if h.m.mode != modeTab || h.m.copy != nil {
		t.Fatal("copy mode is still on rows of another width")
	}
}

func TestAnEdgeWhileArranging(t *testing.T) {
	h := edgeWindow(t)
	h.m.startArranging()
	h.update(click(edgeX, 20))
	h.update(drag(edgeX+4, 20))
	h.update(release(edgeX+4, 20))
	h.wantWide("arranging", 69, 62)
	if h.m.mode != modeArrange {
		t.Fatal("it ended arranging")
	}
}

// What the server says of the split from before the drag doesn't undo it, and a
// pane that closes ends it.
func TestTheSplitChangingUnderADrag(t *testing.T) {
	h := edgeWindow(t)
	old := protocol.Message{Type: protocol.TypeSplits, Splits: h.m.splits, Asked: h.m.splitsAsked}
	h.update(click(edgeX, 20))
	h.update(drag(edgeX+5, 20))
	h.server(old)
	h.wantWide("the server's answer to the change before", 70, 61)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{threeTabs[0], threeTabs[2]}})
	h.view()
	h.update(drag(edgeX+9, 20))
	h.update(release(edgeX+9, 20))
	if len(h.m.splits) != 0 || h.m.heldEdge() != nil {
		t.Fatalf("splits %v", h.m.splits)
	}
}

func TestNoEdgeWithSomethingOverIt(t *testing.T) {
	h := edgeWindow(t)
	h.m.fillPanel()
	if _, ok := h.m.edgeAt(edgeX, 20); ok {
		t.Error("a pane fills the panel")
	}
	h.m.fillPanel()
	if _, ok := h.m.edgeAt(edgeX, 20); !ok {
		t.Fatal("no edge")
	}
	h.press("ctrl+b", "?")
	if h.m.shell.float == nil {
		t.Fatal("help isn't open")
	}
	if _, ok := h.m.edgeAt(edgeX, 20); ok {
		t.Error("help is over it")
	}
}

// With the pointer still, the panes catch up with it on the pace's own tick,
// and a fast drag gives the programs no more than a size every edgeEvery.
func TestADragIsPacedAndCatchesUp(t *testing.T) {
	r, open, _ := pacedSplit(t)
	m := r.p.window.model()
	m.now = r.p.now
	sizes := func() int { return m.paneRect(open).W }
	was := sizes()
	x := m.paneRect(open).X + was - 1
	r.send(click(x, 20))
	changes, last := 0, was
	for i := 1; i <= 20; i++ { // 20 cells in 200 ms
		r.send(drag(x-i, 20))
		r.wait(5 * time.Millisecond)
		if now := sizes(); now != last {
			changes, last = changes+1, now
		}
	}
	if changes < 4 || changes > 8 {
		t.Errorf("%d sizes in a fifth of a second", changes)
	}
	r.wait(2 * edgeEvery)
	if sizes() != was-20 {
		t.Fatalf("the pointer stopped 20 cells on, and the pane went from %d to %d", was, sizes())
	}
	if fresh := m.View().Content; r.shown != fresh {
		t.Fatal("what's on screen isn't how the window is now")
	}
	asked := r.asked
	r.wait(time.Second)
	if r.asked > asked+2 {
		t.Fatalf("%d ticks with the pointer still", r.asked-asked)
	}
}

// Esc puts the edge back when the window has changed size since, and the bar
// stops offering it once the edge isn't drawn.
func TestEscPutsAnEdgeBackAfterTheWindowChangesSize(t *testing.T) {
	h := edgeWindow(t)
	was := h.m.splits
	h.update(click(edgeX, 20))
	h.update(drag(edgeX+9, 20))
	h.srv.take()
	h.update(tea.WindowSizeMsg{Width: 190, Height: 50})
	if v := ansi.Strip(strings.Join(h.view(), "\n")); strings.Contains(v, edgeDragSays) {
		t.Error("the bar still says to let go")
	}
	h.press("esc")
	if !reflect.DeepEqual(h.m.splits, was) || !reflect.DeepEqual(h.srv.last(t, protocol.TypeSplits).Splits, was) {
		t.Fatalf("splits %v, want %v", h.m.splits, was)
	}
}

// Another window's change to another split, while an edge is held here, is
// taken and isn't undone by letting go or by esc.
func TestAnotherWindowsChangeDuringADragIsKept(t *testing.T) {
	for _, end := range []string{"let go", "esc"} {
		h := edgeWindow(t)
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(threeTabs), protocol.TabInfo{ID: "d", Name: "d", Kind: "shell"})})
		h.update(click(edgeX, 20))
		h.update(drag(edgeX+5, 20))
		theirs := beside("c", "d")
		h.server(protocol.Message{Type: protocol.TypeSplits, Splits: []layout.Panes{beside("a", "b"), theirs}, Asked: h.m.splitsAsked})
		h.wantWide("their change came", 70, 61)
		want := 74
		if end == "esc" {
			want = 65
			h.press("esc")
		} else {
			h.update(release(edgeX+9, 20))
		}
		h.wantWide(end, want, 131-want)
		if got := h.srv.last(t, protocol.TypeSplits).Splits; len(got) != 2 || !reflect.DeepEqual(got[1], theirs) {
			t.Errorf("%s: the server was sent %v", end, got)
		}
	}
}

// A press on an edge isn't a click on a float that opens before it's let go.
func TestAFloatOpenedOverAPressedEdgeIsntClicked(t *testing.T) {
	h := edgeWindow(t)
	h.update(click(edgeX, 2))
	h.press("ctrl+b", "?")
	if h.m.shell.float == nil {
		t.Fatal("help isn't open")
	}
	h.view()
	h.update(release(edgeX, 2))
	if h.m.shell.float == nil {
		t.Fatal("letting go closed the help")
	}
}

// Nothing is due to an edge whose split has changed under it.
func TestNoSizeIsDueOnceTheSplitChanges(t *testing.T) {
	h := edgeWindow(t)
	h.clocked()
	h.update(click(edgeX, 20))
	h.update(drag(edgeX+5, 20))
	h.update(drag(edgeX+6, 20)) // too soon
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{threeTabs[0], threeTabs[2]}})
	if at := h.m.edgeDue(); !at.IsZero() {
		t.Fatalf("due at %v", at)
	}
}

// The first click of the two may be what moves the keys to the pane.
func TestDoubleClickingTheEdgeOfThePaneWithoutTheKeys(t *testing.T) {
	h := edgeWindow(t)
	h.clocked()
	h.update(click(edgeX, 20))
	h.update(drag(edgeX+15, 20))
	h.update(release(edgeX+15, 20))
	for range 2 {
		h.clicked(edgeX+16, 20) // b's border
	}
	h.wantWide("a double click", 65, 66)
}

// A drag with a pane showing its past: the first size ends rewinding, as any
// change of size does. The drag goes on, esc straight after puts the edge back
// as at any other time, and no program gets any of it.
func TestDraggingTheEdgeOfAPaneShowingItsPast(t *testing.T) {
	for _, reading := range []bool{false, true} {
		for _, end := range []string{"let go", "esc"} {
			p := startPastTable(t)
			p.server(protocol.Message{Type: protocol.TypeSplits, Splits: []layout.Panes{beside("a", "b")}})
			p.screens()
			p.view()
			p.rewind(reading)
			p.view()
			a := p.m.paneRect("a")
			x := a.X + a.W - 1
			p.input(click(x, 5))
			if p.m.heldEdge() == nil {
				t.Fatal("the edge wasn't taken")
			}
			p.input(drag(x+4, 5), drag(x+8, 5))
			if p.m.copy != nil {
				t.Error("it's still rewound at another size")
			}
			want := a.W + 8
			if end == "esc" {
				p.input(key("esc"), drag(x+12, 5), release(x+12, 5))
				want = a.W
			} else {
				p.input(release(x+8, 5))
			}
			if got := p.m.paneRect("a").W; got != want || p.m.heldEdge() != nil {
				t.Errorf("reading %v, %s: a is %d wide, want %d", reading, end, got, want)
			}
			if p.settled(); len(p.got) != 0 {
				t.Errorf("a program was given %v", p.got)
			}
		}
	}
}
