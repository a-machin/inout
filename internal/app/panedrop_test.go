package app

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// rowOf is a window cell on tab's name in column 2.
func (h *harness) rowOf(tab string) (x, y int) {
	h.t.Helper()
	h.view()
	l := h.m.shell.list
	i := slices.IndexFunc(l.rows(h.m), func(r listRow) bool { return r.Tab == tab })
	r, ok := h.m.blockRect(BlockList)
	if i < l.top || !ok {
		h.t.Fatalf("no row for %s", tab)
	}
	return r.X + 6, r.Y + 1 + i - l.top
}

// dragTab presses tab's row and moves to x, y, the button still down.
func (h *harness) dragTab(tab string, x, y int) {
	h.t.Helper()
	fx, fy := h.rowOf(tab)
	h.update(click(fx, fy))
	h.update(drag(x, y))
}

// before is what a press may not change until the button comes up.
type before struct {
	focused  string
	block    BlockID
	on       rowID
	mode     mode
	splits   []layout.Panes
	notice   string
	screen   string
	scrolled int
}

func (h *harness) before() before {
	h.m.hover.on = false
	held := h.m.shell.list.held // the row looks pressed, and nothing else does
	h.m.shell.list.held = nil
	defer func() { h.m.shell.list.held = held }()
	screen := strings.Join(h.view(), "\n")
	return before{h.m.focused, h.m.shell.focus, h.m.shell.list.on, h.m.mode, slices.Clone(h.m.splits), h.m.notice, screen, h.m.scroll.top}
}

// wantAsBefore checks that nothing has changed since was, and that the server
// has been told nothing.
func (h *harness) wantAsBefore(when string, was before) {
	h.t.Helper()
	if now := h.before(); !reflect.DeepEqual(now, was) {
		h.t.Fatalf("%s: something changed\nwas %+v\nnow %+v", when, was, now)
	}
	for _, m := range h.srv.take() {
		if m.Type != protocol.TypeActive {
			h.t.Fatalf("%s: the server was sent %+v", when, m)
		}
	}
}

func paneWindow(t *testing.T, w, height int) *harness {
	t.Helper()
	h := start(t, testSettings(t), w, height, threeTabs)
	for _, tab := range []string{"a", "b", "c"} {
		h.server(paneScreen(tab))
	}
	h.view()
	h.srv.take()
	return h
}

func TestAClickOpensATabAsTheButtonComesUp(t *testing.T) {
	h := paneWindow(t, 200, 50)
	x, y := h.rowOf("b")
	was := h.before()
	h.update(click(x, y))
	h.wantAsBefore("the button down", was)
	h.m.hover.on = false
	h.view()
	if c := h.m.canvas.CellAt(x, y); c == nil || c.Style.Bg == nil || !colourIs(c.Style.Bg, h.m.theme.Selected) {
		t.Fatal("the row doesn't look pressed")
	}
	h.update(drag(x+9, y)) // a slip along the row
	h.update(release(x+9, y))
	wantFocusShow(t, h, "b")
	wantFocus(t, h, BlockTerminal, "a click")
}

func TestAPressKeepsToItsRow(t *testing.T) {
	h := paneWindow(t, 200, 50)
	x, y := h.rowOf("c")
	// A tab opens above it meanwhile.
	h.update(click(x, y))
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append([]protocol.TabInfo{{ID: "n", Name: "new", Kind: "shell", Order: -1}}, threeTabs...)})
	h.update(drag(x+1, y))
	h.update(release(x+1, y))
	if h.m.focused != "c" {
		t.Fatalf("the row moved, and %q opened", h.m.focused)
	}
	// It closes meanwhile: the row in its place isn't what was pressed.
	h = paneWindow(t, 200, 50)
	x, y = h.rowOf("b")
	h.update(click(x, y))
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{threeTabs[0], threeTabs[2]}})
	h.update(release(x, y))
	if h.m.focused != "a" {
		t.Fatalf("the row went, and %q opened", h.m.focused)
	}
}

func TestAPopUpDuringAPressTakesNoClick(t *testing.T) {
	h := paneWindow(t, 200, 50)
	x, y := h.rowOf("b")
	h.update(click(x, y))
	asked := false
	h.m.confirm = &confirmation{title: "Close?", yes: func() tea.Cmd { asked = true; return nil }}
	h.m.mode = modeConfirm
	h.update(release(x, y))
	if h.m.confirm == nil || asked || h.m.focused != "a" {
		t.Fatalf("the click answered the question, or opened %q", h.m.focused)
	}
}

func TestHeadingsActOnThePress(t *testing.T) {
	h := keysWindow(t, "b")
	h.update(click(40, rowY(t, h, "SESSIONS")))
	if !strings.Contains(col2Text(h), "▸ SESSIONS") {
		t.Fatalf("a press on a heading didn't fold it:\n%s", col2Text(h))
	}
}

func TestDropOnEachSide(t *testing.T) {
	r := wholePanel
	midX, midY := r.X+r.W/2, r.Y+r.H/2
	for _, c := range []struct {
		x, y    int
		stacked bool
		tabs    []string
		words   string
	}{
		{r.X + 5, midY, false, []string{"b", "a"}, "to the left of"},
		{r.X + r.W - 5, midY, false, []string{"a", "b"}, "to the right of"},
		{midX, r.Y + 3, true, []string{"b", "a"}, "above"},
		{midX, r.Y + r.H - 3, true, []string{"a", "b"}, "below"},
	} {
		h := paneWindow(t, 200, 50)
		on := h.m.shell.list.on
		h.dragTab("b", c.x, c.y)
		d, ok := h.m.dropPane()
		if !ok || d.why != "" {
			t.Fatalf("%s: nowhere to drop: %+v", c.words, d)
		}
		if v := h.plain(); !strings.Contains(v, "Put claude · Top level "+c.words+" zsh · Top level") {
			t.Fatalf("the bar doesn't say %q:\n%s", c.words, v)
		}
		h.wantLit(c.words, d.rect, "claude · Top level")
		h.update(release(c.x, c.y))
		if len(h.m.splits) != 1 || h.m.splits[0].Stacked != c.stacked || !slices.Equal(h.m.splits[0].Tabs(), c.tabs) {
			t.Fatalf("%s: %+v", c.words, h.m.splits)
		}
		if got := h.m.paneRect("b"); got != d.rect {
			t.Errorf("%s: it lit %v and landed at %v", c.words, d.rect, got)
		}
		if h.m.focused != "a" || h.m.shell.list.on != on {
			t.Errorf("%s: the keys are with %q, the list on %+v", c.words, h.m.focused, h.m.shell.list.on)
		}
		wantFocus(t, h, BlockTerminal, "a drop")
	}
}

// wantLit checks that r and nothing else is lit, with name in it.
func (h *harness) wantLit(when string, r Rect, name string) {
	h.t.Helper()
	h.view()
	for y := range h.m.h {
		for x := range h.m.w {
			c := h.m.canvas.CellAt(x, y)
			lit := c != nil && c.Style.Bg != nil && colourIs(c.Style.Bg, h.m.theme.Open)
			if within(wholePanel, x, y) && c != nil && c.Width > 0 && lit != within(r, x, y) {
				h.t.Fatalf("%s: cell %d,%d lit is %v, want what's lit to be %v", when, x, y, lit, r)
			}
		}
	}
	if r.W > 0 && !strings.Contains(h.inside(r), name) {
		h.t.Fatalf("%s: what's lit doesn't name %q", when, name)
	}
}

// The lit area is where it lands with a split there already, at every point.
func TestDropLandsWhereItLights(t *testing.T) {
	for _, c := range []struct {
		name string
		tab  string
		with func(h *harness)
	}{
		{"a third pane", "c", func(h *harness) { h.m.AddPane("b", "a", layout.SideRight) }},
		{"one of two", "b", func(h *harness) { h.m.AddPane("b", "a", layout.SideRight) }},
		{"one of three", "c", func(h *harness) {
			h.m.AddPane("b", "a", layout.SideRight)
			h.m.AddPane("c", "b", layout.SideDown)
		}},
	} {
		for y := 2; y < 48; y += 9 {
			for x := wholePanel.X + 2; x < 199; x += 13 {
				h := paneWindow(t, 200, 50)
				c.with(h)
				h.srv.take()
				h.dragTab(c.tab, x, y)
				d, ok := h.m.dropPane()
				if !ok || d.why != "" {
					was := h.m.splits
					h.update(release(x, y))
					if !reflect.DeepEqual(h.m.splits, was) {
						t.Fatalf("%s at %d,%d: nothing lit, and it dropped", c.name, x, y)
					}
					continue
				}
				h.update(release(x, y))
				if got := h.m.paneRect(c.tab); got != d.rect || h.m.focused != "a" {
					t.Fatalf("%s at %d,%d: lit %v, landed at %v, keys with %s", c.name, x, y, d.rect, got, h.m.focused)
				}
			}
		}
	}
}

func TestNearestSide(t *testing.T) {
	r := Rect{X: 10, Y: 5, W: 100, H: 40}
	all := []layout.Side{layout.SideRight, layout.SideDown, layout.SideLeft, layout.SideUp}
	for _, c := range []struct {
		x, y  int
		sides []layout.Side
		want  layout.Side
	}{
		{12, 25, all, layout.SideLeft}, {107, 25, all, layout.SideRight},
		{60, 6, all, layout.SideUp}, {60, 43, all, layout.SideDown},
		{40, 25, all, layout.SideLeft}, // ten rows from the middle would be nearer, counted in cells
		{12, 20, []layout.Side{layout.SideDown, layout.SideUp}, layout.SideUp},
		{12, 30, []layout.Side{layout.SideDown, layout.SideUp}, layout.SideDown},
	} {
		if got := nearestSide(r, c.x, c.y, c.sides); got != c.want {
			t.Errorf("%d,%d of %v: side %d, want %d", c.x, c.y, c.sides, got, c.want)
		}
	}
}

func TestLettingGoOutsideOrEscChangesNothing(t *testing.T) {
	for _, split := range []bool{false, true} {
		h := paneWindow(t, 200, 50)
		if split {
			h.m.AddPane("b", "a", layout.SideRight)
			h.srv.take()
		}
		was := h.before()
		bar := h.m.shellLayout().Bar.Y
		col1, _ := h.m.blockRect(BlockProjects)
		cx, cy := h.rowOf("a")
		for _, at := range [][2]int{{10, bar}, {col1.X + 4, col1.Y + col1.H - 2}, {cx, cy}} {
			h.dragTab("c", 120, 20)
			h.update(drag(at[0], at[1]))
			h.update(release(at[0], at[1]))
			h.wantAsBefore("let go outside", was)
		}
		h.dragTab("c", 120, 20)
		h.press("esc")
		h.wantAsBefore("esc", was)
		h.update(drag(121, 20))
		h.update(release(121, 20))
		h.wantAsBefore("the button coming up after esc", was)
		// esc before the pointer has left the row.
		x, y := h.rowOf("c")
		h.update(click(x, y))
		h.press("esc")
		h.update(release(x, y))
		h.wantAsBefore("esc on the row", was)
		h.press("esc")
		if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a" && k.Tab != "" {
			t.Fatalf("the next esc went to %+v", k)
		}
		h.srv.take()
	}
}

func TestADragLeavesTheKeysInTheList(t *testing.T) {
	h := paneWindow(t, 200, 50)
	h.m.Focus(BlockList)
	was := h.before()
	h.dragTab("b", 120, 20)
	h.update(release(10, h.m.shellLayout().Bar.Y))
	h.wantAsBefore("with the keys in the list", was)
	wantFocus(t, h, BlockList, "a drag let go outside")
	h.dragTab("b", 120, 20)
	h.update(release(120, 20))
	wantFocus(t, h, BlockList, "a drop with the keys in the list")
	if h.m.focused != "a" || len(h.m.panes()) != 2 {
		t.Fatalf("focused %s, panes %v", h.m.focused, h.m.panes())
	}
}

func TestAnyTabGoesInAPaneButOnlySessionsOnProjects(t *testing.T) {
	for _, row := range []string{"Project harness", "# Forum", "1A1"} {
		h := keysWindow(t, "b")
		h.m.Focus(BlockTerminal)
		h.update(windowSize(200, 50))
		y := rowY(t, h, row)
		p, _ := h.m.blockRect(BlockProjects)
		h.srv.take()
		h.update(click(40, y))
		h.update(drag(p.X+4, p.Y+1))
		if h.m.shell.dragged != nil != (row == "1A1") {
			t.Errorf("%s: Projects sees %+v", row, h.m.shell.dragged)
		}
		h.update(drag(150, 25))
		d, ok := h.m.dropPane()
		if !ok || d.why != "" {
			t.Fatalf("%s: nowhere to drop: %+v", row, d)
		}
		h.update(release(150, 25))
		if len(h.m.panes()) != 2 || h.m.focused != "b" {
			t.Errorf("%s: panes %v, keys with %s", row, h.m.panes(), h.m.focused)
		}
	}
}

func TestDropWithoutRoom(t *testing.T) {
	h := paneWindow(t, 170, 14)
	h.m.AddPane("b", "a", layout.SideRight)
	r := h.m.paneRect("a")
	h.srv.take()
	was := h.before()
	h.dragTab("c", r.X+r.W/2, r.Y+4)
	if d, ok := h.m.dropPane(); !ok || d.why != noPaneRoom {
		t.Fatalf("%+v", d)
	}
	h.wantLit("no room", Rect{}, "")
	if v := h.plain(); strings.Count(v, noPaneRoom) != 2 {
		t.Fatalf("it's not on the pane and in the bar:\n%s", v)
	}
	h.update(release(r.X+r.W/2, r.Y+4))
	if h.m.notice != noPaneRoom {
		t.Errorf("notice %q", h.m.notice)
	}
	h.m.notice = ""
	h.wantAsBefore("no room", was)
}

// Too narrow for two side by side, every point means above or below.
func TestDropTakesASideWithRoom(t *testing.T) {
	h := paneWindow(t, 150, 50)
	h.m.AddPane("b", "a", layout.SideRight)
	r := h.m.paneRect("a")
	if r.W >= 2*layout.PaneMinW {
		t.Fatalf("a is %v", r)
	}
	h.dragTab("c", r.X+2, r.Y+10)
	if d, ok := h.m.dropPane(); !ok || d.why != "" || d.side != layout.SideUp {
		t.Fatalf("%+v", d)
	}
}

func TestDropOnItself(t *testing.T) {
	h := paneWindow(t, 200, 50)
	was := h.before()
	h.dragTab("a", 120, 20)
	if d, ok := h.m.dropPane(); !ok || d.why != samePane {
		t.Fatalf("%+v", d)
	}
	h.wantLit("itself", Rect{}, "")
	h.update(release(120, 20))
	h.m.notice = ""
	h.wantAsBefore("on itself", was)
}

// The strip runs under the whole split, open or not, and takes no drop itself.
func TestDropWithTheStrip(t *testing.T) {
	for _, open := range []bool{false, true} {
		h := dockWindow(t)
		h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
		if open {
			h.press("ctrl+shift+j")
		}
		if h.m.dock.in != open {
			t.Fatalf("the strip open is %v, want %v", h.m.dock.in, open)
		}
		other := "a2"
		h.view()
		_, box := h.m.dockSplit(h.m.dockOver())
		h.dragTab(other, box.X+20, box.Y+1)
		if d, ok := h.m.dropPane(); ok {
			t.Fatalf("on the strip: %+v", d)
		}
		h.update(drag(80, 20))
		d, ok := h.m.dropPane()
		if !ok || d.why != "" {
			t.Fatalf("over the strip: %+v", d)
		}
		h.update(release(80, 20))
		if got := h.m.paneRect(other); got != d.rect || h.m.dock.in != open || h.m.focused != "a1" {
			t.Fatalf("open %v: lit %v, landed at %v, in the strip %v", open, d.rect, got, h.m.dock.in)
		}
	}
}

// A press on a row beside a float closes it, so that waits for the release too.
func TestDragBesideAFloat(t *testing.T) {
	h := splitWindow(t)
	openFloat(t, h)
	r := h.m.slotRect(h.m.shell.float)
	id := BlockNone
	x, y := h.rowOf("c")
	if x = r.X - 1; x > 0 {
		id, _, _ = h.m.BlockAt(x, y)
	}
	h.srv.take()
	if id == BlockList {
		h.update(click(x, y))
		if h.m.shell.float == nil {
			t.Fatal("the press closed the float")
		}
	} else {
		// The float covers the list, as here: a drag begun before it opened.
		h.m.shell.list.held = &heldPress{paneTab: paneTab{tab: "c"}, dragging: true}
		h.m.shell.drag = BlockList
	}
	h.update(drag(r.X+r.W/2, r.Y+r.H/2))
	if d, ok := h.m.dropPane(); ok {
		t.Fatalf("under a float: %+v", d)
	}
	h.update(release(r.X+r.W/2, r.Y+r.H/2))
	if h.m.shell.float == nil || len(h.m.splits[0].Tabs()) != 2 {
		t.Fatalf("it dropped under the float: %v", h.m.splits)
	}
}

func TestNothingDropsOnWhatCoversAPane(t *testing.T) {
	h := splitWithView(t)
	h.m.goToSide()
	h.update(nil)
	h.dragTab("c", 120, 20)
	if d, ok := h.m.dropPane(); ok {
		t.Fatalf("on a side view over the panes: %+v", d)
	}
	h = paneWindow(t, 200, 50)
	h.dragTab("b", 120, 20)
	h.m.mode, h.m.confirm = modeConfirm, &confirmation{title: "Close?"}
	if d, ok := h.m.dropPane(); ok {
		t.Fatalf("with a question up: %+v", d)
	}
	h.update(release(120, 20))
	if len(h.m.splits) != 0 || h.m.confirm == nil {
		t.Fatal("it dropped under a question, or answered it")
	}
}

// Beside a side view the whole panel lights, as a split has no view in it.
func TestDropBesideASideView(t *testing.T) {
	h := splitWithView(t)
	h.m.LeaveSplit("b")
	h.update(nil)
	s := h.m.mainSplit()
	if s.Side.W == 0 {
		t.Skip("no side view beside the session")
	}
	h.dragTab("c", s.Term.X+3, 20)
	d, ok := h.m.dropPane()
	if !ok || d.rect != leftPane {
		t.Fatalf("lit %+v, want %v", d, leftPane)
	}
	h.update(release(s.Term.X+3, 20))
	if got := h.m.paneRect("c"); got != d.rect {
		t.Fatalf("landed at %v", got)
	}
}

func TestADragEndsWithTheWindowsFocus(t *testing.T) {
	h := paneWindow(t, 200, 50)
	was := h.before()
	h.dragTab("b", 120, 20)
	h.update(tea.BlurMsg{})
	// The server is told only that the user has gone to another app.
	if sent := h.srv.take(); len(sent) != 1 || sent[0].Type != protocol.TypeShow || !sent[0].Behind || sent[0].Focused != "a" || len(sent[0].Shown) != 1 || sent[0].Shown[0].Tab != "a" {
		t.Fatalf("as the window lost focus the server was sent %+v", sent)
	}
	h.update(release(120, 20))
	h.wantAsBefore("the window lost focus", was)
}

// A terminal may not tell of a release outside it. The pointer coming back with
// no button down ends the drag.
func TestALostReleaseEndsTheDrag(t *testing.T) {
	h := paneWindow(t, 200, 50)
	was := h.before()
	h.dragTab("b", 120, 20)
	h.update(Filter(h.m, tea.MouseMotionMsg{X: 121, Y: 20}))
	h.wantAsBefore("back with no button down", was)
	if _, ok := h.m.dropPane(); ok || h.m.shell.drag != BlockNone {
		t.Fatal("it's still being dragged")
	}
}

// A release that comes while the server is gone ends the press all the same.
func TestAReleaseWithTheLinkDown(t *testing.T) {
	h := paneWindow(t, 200, 50)
	x, y := h.rowOf("b")
	h.update(click(x, y))
	h.m.link = linkReconnecting
	h.update(release(x, y))
	h.m.link = linkUp
	if h.m.shell.list.held != nil || h.m.shell.drag != BlockNone || h.m.focused != "a" {
		t.Fatalf("held %+v, open %s", h.m.shell.list.held, h.m.focused)
	}
}

// Let go somewhere else with no move told of before it, that's a drag too.
func TestAReleaseElsewhereWithNoMove(t *testing.T) {
	h := paneWindow(t, 200, 50)
	x, y := h.rowOf("b")
	h.update(click(x, y))
	h.update(release(75, 20))
	if h.m.focused != "a" || len(h.m.splits) != 1 {
		t.Fatalf("open %s, splits %v", h.m.focused, h.m.splits)
	}
}

// What's under a pointer that hasn't moved can go, and that's no drag.
func TestAStillPointerDragsNothing(t *testing.T) {
	h := splitWindow(t)
	h.m.AddPane("c", "b", layout.SideRight)
	r := h.m.paneRect("b")
	h.update(click(r.X+2, r.Y))
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs[:2]})
	if h.m.titleAt(r.X+2, r.Y) == "b" {
		t.Fatal("b's title is still under the pointer")
	}
	h.update(release(r.X+2, r.Y))
	if got := h.m.splits[0]; got.Stacked || !slices.Equal(got.Tabs(), []string{"a", "b"}) || h.m.notice != "" {
		t.Fatalf("a title that moved: %+v, %q", got, h.m.notice)
	}
	h = paneWindow(t, 200, 50)
	x, y := h.rowOf("b")
	h.update(click(x, y))
	h.update(windowSize(110, 50))
	h.update(release(x, y))
	if len(h.m.splits) != 0 || h.m.focused != "a" {
		t.Fatalf("a list that went: %v, open %s", h.m.splits, h.m.focused)
	}
}

func TestNothingDropsOnProjectsUnderAQuestion(t *testing.T) {
	h := listWindow(t, "a1")
	x, y := cellOf(t, h, "3 Beta")
	h.srv.take()
	h.update(click(40, 11))
	h.update(drag(x, y))
	h.m.mode, h.m.confirm = modeConfirm, &confirmation{title: "Close?"}
	h.update(release(x, y))
	h.srv.none(t, protocol.TypeMoveTab)
	h.m.mode, h.m.confirm = modeTab, nil
	h.update(click(40, 11))
	h.update(drag(x, y))
	h.m.mode = modeRename
	h.update(release(x, y))
	h.srv.none(t, protocol.TypeMoveTab)
}

// A float opening meanwhile isn't what the press was for.
func TestAFloatDuringAPress(t *testing.T) {
	h := splitWindow(t)
	x, y := h.rowOf("c")
	h.update(click(x, y))
	openFloat(t, h)
	h.update(release(x, y))
	if h.m.shell.float == nil || h.m.focused != "a" {
		t.Fatalf("float %v, open %s", h.m.shell.float, h.m.focused)
	}
}

// Copy mode is part of what's on screen: a drag let go outside leaves it.
func TestADragLeavesCopyMode(t *testing.T) {
	h := paneWindow(t, 200, 50)
	h.press("ctrl+b", "[")
	if h.m.mode != modeCopy {
		t.Fatalf("mode %d", h.m.mode)
	}
	h.srv.take()
	was := h.before()
	h.dragTab("b", 120, 20)
	h.update(release(10, h.m.shellLayout().Bar.Y))
	h.wantAsBefore("in copy mode", was)
	h.dragTab("b", 120, 20)
	h.press("esc")
	h.wantAsBefore("esc in copy mode", was)
}

func TestDraggingAPaneByItsTitle(t *testing.T) {
	h := splitWindow(t)
	h.srv.take()
	was := h.before()
	h.update(click(rightPane.X+4, 0))
	h.wantAsBefore("the button down on a title", was)
	h.update(drag(leftPane.X+2, 20))
	d, ok := h.m.dropPane()
	if !ok || d.side != layout.SideLeft || d.rect != leftPane {
		t.Fatalf("%+v", d)
	}
	h.update(release(leftPane.X+2, 20))
	if got := h.m.splits[0].Tabs(); !slices.Equal(got, []string{"b", "a"}) || h.m.focused != "a" {
		t.Fatalf("panes %v, keys with %s", got, h.m.focused)
	}
	// A click there gives it the keys, as before.
	h.clicked(leftPane.X+4, 0)
	if h.m.focused != "b" {
		t.Fatalf("a click on b's title: the keys are with %s", h.m.focused)
	}
}

func TestATitleOutsideASplitIsAsItWas(t *testing.T) {
	h := paneWindow(t, 200, 50)
	h.update(click(wholePanel.X+4, wholePanel.Y))
	if h.m.shell.list.held != nil {
		t.Fatal("a press on the title is kept with no split")
	}
	h.update(release(wholePanel.X+4, wholePanel.Y))
	h = splitWithView(t)
	x := strings.Index(ansi.Strip(h.view()[0]), "Plan")
	x = ansi.StringWidth(ansi.Strip(h.view()[0])[:x])
	h.clicked(x, 0)
	wantFocus(t, h, BlockSide, "a click on the side view's name")
}
