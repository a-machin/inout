package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// edgeOf is the top edge of tab's pane as it's on screen.
func (h *harness) edgeOf(tab string) string {
	h.t.Helper()
	r := h.m.paneRect(tab)
	return ansi.Strip(ansi.Cut(h.view()[r.Y], r.X, r.X+r.W))
}

// buttonOf is a cell on the boxes of tab's button.
func (h *harness) buttonOf(tab string) (x, y int) {
	h.t.Helper()
	r := h.m.paneRect(tab)
	at := strings.Index(h.edgeOf(tab), unsplitBoxes)
	if at < 0 {
		h.t.Fatalf("no button on %q", h.edgeOf(tab))
	}
	return r.X + ansi.StringWidth(h.edgeOf(tab)[:at]), r.Y
}

func TestEveryPaneHasAButtonThatTakesItOut(t *testing.T) {
	for _, frames := range []string{"all", "focused"} {
		for _, tab := range []string{"a", "b"} {
			h := splitWindow(t)
			h.m.set.Frames = frames
			for _, id := range []string{"a", "b"} {
				if e := h.edgeOf(id); !strings.Contains(e, " ▯ ▯ unsplit ") {
					t.Fatalf("%s: %s's title is %q", frames, id, e)
				}
			}
			h.srv.take()
			was := h.before()
			x, y := h.buttonOf(tab)
			h.update(click(x, y))
			h.wantAsBefore("the button down", was)
			h.update(release(x, y))
			if len(h.m.splits) != 0 || !h.m.isTab(tab) {
				t.Fatalf("%s: a click on %s's left %v", frames, tab, h.m.splits)
			}
			h.srv.none(t, protocol.TypeClose)
			if want := map[string]string{"a": "b", "b": "a"}[tab]; h.m.focused != want {
				t.Errorf("%s: %s taken out, and the keys are with %s", frames, tab, h.m.focused)
			}
			if !strings.HasSuffix(h.m.notice, "is out of the split, and still open in the sessions list") {
				t.Errorf("%s: the notice is %q", frames, h.m.notice)
			}
			if v := h.plain(); strings.Contains(v, "▯") {
				t.Errorf("%s: with no split there's still a button:\n%s", frames, v)
			}
		}
	}
}

func TestTakingOneOfThreeOut(t *testing.T) {
	h := splitWindow(t)
	h.m.AddPane("c", "b", layout.SideDown)
	r := h.m.paneRect("b")
	x, y := r.X+r.W-3, r.Y
	if h.m.unsplitAt(x, y) != "b" {
		t.Fatalf("no button at %d,%d", x, y)
	}
	h.clicked(x, y)
	// c has grown to where b was, so the second of a double-click is on its button.
	if h.m.unsplitAt(x, y) != "c" {
		t.Fatalf("c's button isn't at %d,%d", x, y)
	}
	h.clicked(x, y)
	if len(h.m.splits) != 1 || !slices.Equal(h.m.splits[0].Tabs(), []string{"a", "c"}) || h.m.focused != "a" {
		t.Fatalf("splits %v, keys with %s", h.m.splits, h.m.focused)
	}
	h.m.clickedAt = h.m.clickedAt.Add(-doubleClick)
	h.clicked(h.buttonOf("c"))
	if len(h.m.splits) != 0 {
		t.Fatalf("splits %v", h.m.splits)
	}
}

func TestAPressOnTheButtonLetGoElsewhereDoesNothing(t *testing.T) {
	h := splitWindow(t)
	h.srv.take()
	was := h.before()
	x, y := h.buttonOf("b")
	ax, ay := h.buttonOf("a")
	list, _ := h.m.blockRect(BlockList)
	for _, to := range [][2]int{{x, y + 5}, {ax, ay}, {leftPane.X + 3, 20}, {list.X + 4, list.Y + 2}} {
		h.update(click(x, y))
		h.update(drag(to[0], to[1]))
		h.wantAsBefore("moved off it", was)
		h.update(release(to[0], to[1]))
		h.wantAsBefore("let go off it", was)
	}
	h.update(click(x, y))
	h.press("esc")
	h.update(release(x, y))
	h.wantAsBefore("esc", was)
}

// The cell beside the button is the title's, which drags.
func TestADragFromBesideTheButton(t *testing.T) {
	h := splitWindow(t)
	x, y := h.buttonOf("b")
	h.update(click(x-2, y))
	h.update(drag(leftPane.X+2, 20))
	h.update(release(leftPane.X+2, 20))
	if got := h.m.splits[0].Tabs(); !slices.Equal(got, []string{"b", "a"}) {
		t.Fatalf("panes %v", got)
	}
}

func TestTheButtonSaysWhatItDoesUnderThePointer(t *testing.T) {
	for _, tab := range []string{"a", "b"} {
		h := splitWindow(t)
		x, y := h.buttonOf(tab)
		was := h.edgeOf(tab)
		h.point(x, y)
		if e := h.edgeOf(tab); !strings.HasSuffix(e[:len(e)-len("╮")], " Take out of the split ▯ ▯ ") || ansi.StringWidth(e) != h.m.paneRect(tab).W {
			t.Errorf("%s: the title is %q", tab, e)
		}
		if got := h.lit(); !strings.Contains(got, "Take out of the split ▯ ▯") {
			t.Errorf("%s: lit %q", tab, got)
		}
		if h.point(x+1, y) {
			t.Errorf("%s: a move along the button reached the window", tab)
		}
		h.point(x, y+4)
		if e := h.edgeOf(tab); e != was {
			t.Errorf("%s: with the pointer gone the title is %q, was %q", tab, e, was)
		}
	}
}

func TestTheButtonInANarrowPane(t *testing.T) {
	long := strings.Repeat("a long title ", 8)
	h := splitWindow(t)
	h.update(windowSize(153, 50)) // the panel shares 84 cells
	rename := func(tabs []protocol.TabInfo) {
		for i := range tabs {
			tabs[i].Name = long
		}
	}
	tabs := slices.Clone(threeTabs)
	rename(tabs)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	for _, id := range []string{"a", "b"} {
		w := h.m.paneRect(id).W
		if w < 42 || w > 44 {
			t.Fatalf("the pane is %d wide", w)
		}
		e := h.edgeOf(id)
		if !strings.Contains(e, "… ") || !strings.HasSuffix(e, " ▯ ▯ ╮") || strings.Contains(e, "unsplit") {
			t.Errorf("%s: %q", id, e)
		}
		x, y := h.buttonOf(id)
		h.point(x, y)
		if e := h.edgeOf(id); !strings.Contains(e, " a l") || !strings.HasSuffix(e, " Take out of the split ▯ ▯ ╮") || ansi.StringWidth(e) != w {
			t.Errorf("%s with the pointer on it: %q", id, e)
		}
		h.point(x, y+4)
	}
	change(h, h.m.allTabs, "b", func(t *protocol.TabInfo) { t.State, t.Stopped = "error", "usage limit" })
	if e := h.edgeOf("b"); !strings.Contains(e, " · stopped: usage limit ") || !strings.HasSuffix(e, " ▯ ▯ ╮") {
		t.Errorf("stopped: %q", e)
	}
	h.clicked(h.buttonOf("b"))
	if len(h.m.splits) != 0 {
		t.Fatal("a click on it did nothing")
	}
}

// How far back a pane is scrolled stays, and the word goes before it.
func TestTheButtonBesideAPaneScrolledBack(t *testing.T) {
	h := splitWindow(t)
	h.m.parked = map[string]*scrollback{"b": {tab: "b", top: h.m.screens["b"].top() - 3}}
	if e := h.edgeOf("b"); !strings.Contains(e, " 3 lines back  ▯ ▯ unsplit ") {
		t.Errorf("%q", e)
	}
}

func TestTheButtonOfAPaneThatFillsThePanel(t *testing.T) {
	h := splitWindow(t)
	h.m.AddPane("c", "b", layout.SideDown)
	h.m.fillPanel()
	if e := h.edgeOf("a"); h.m.paneRect("a") != wholePanel || !strings.Contains(e, "2 panes hidden") || !strings.Contains(e, "▯ ▯ unsplit") {
		t.Fatalf("filled: %q", e)
	}
	h.clicked(h.buttonOf("a"))
	if len(h.m.panes()) != 2 || h.m.splitWith("a") >= 0 || !slices.Contains([]string{"b", "c"}, h.m.focused) {
		t.Fatalf("panes %v, keys with %s", h.m.panes(), h.m.focused)
	}
}

// Every other click on a pane is ignored then, but this one would look broken.
func TestTheButtonWhileArranging(t *testing.T) {
	h := splitWindow(t)
	h.press("ctrl+b", "Z")
	x, y := h.buttonOf("b")
	h.point(x, y)
	if got := h.lit(); !strings.Contains(got, unsplitSays) {
		t.Errorf("lit %q", got)
	}
	h.clicked(x, y)
	if h.m.mode != modeArrange || len(h.m.splits) != 0 {
		t.Fatalf("mode %d, splits %v", h.m.mode, h.m.splits)
	}
}

func TestNoButtonUnderSomethingElse(t *testing.T) {
	h := splitWindow(t)
	x, y := h.buttonOf("b")
	h.m.mode = modeRename // which waits for its own keys
	if h.m.unsplitAt(x, y) != "" {
		t.Fatal("there's a button during a rename")
	}
	h = splitWindow(t)
	x, y = h.buttonOf("b")
	h.m.mode, h.m.confirm = modeConfirm, &confirmation{title: "Close?"}
	h.clicked(x, y)
	if len(h.m.splits) != 1 {
		t.Fatal("it took a pane out under a question")
	}
	h = splitWindow(t)
	x, y = h.buttonOf("b")
	h.update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight})
	h.update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseRight})
	if len(h.m.splits) != 1 {
		t.Fatal("a right click took a pane out")
	}
}

func TestAPaneDraggedOntoAColumnComesOut(t *testing.T) {
	h := splitWindow(t)
	list, _ := h.m.blockRect(BlockList)
	projects, _ := h.m.blockRect(BlockProjects)
	session, _ := h.m.blockRect(BlockSession)
	for _, at := range [][2]int{{list.X + 4, list.Y + 2}, {session.X + 4, session.Y + 1}, {projects.X + 4, projects.Y + 1}} {
		for _, tab := range []string{"a", "b"} {
			h := splitWindow(t)
			r := h.m.paneRect(tab)
			h.update(click(r.X+4, r.Y))
			h.update(drag(r.X+4, r.Y+5))
			h.update(drag(at[0], at[1]))
			if v := h.plain(); !strings.Contains(v, unsplitSays) || !strings.Contains(v, "out of the split · esc cancels") {
				t.Fatalf("nothing says what letting go does:\n%s", v)
			}
			if c := h.m.canvas.CellAt(at[0], at[1]); c.Style.Bg == nil || !colourIs(c.Style.Bg, h.m.theme.Open) {
				t.Error("the column isn't lit")
			}
			h.update(release(at[0], at[1]))
			if len(h.m.splits) != 0 || h.m.focused == tab {
				t.Fatalf("%s: splits %v, keys with %s", tab, h.m.splits, h.m.focused)
			}
		}
	}
	// esc, the bottom bar and Everything leave it where it was.
	h.srv.take()
	was := h.before()
	everything, _ := h.m.blockRect(BlockEverything)
	for _, at := range [][2]int{{10, h.m.shellLayout().Bar.Y}, {everything.X + 4, everything.Y + 1}} {
		h.update(click(rightPane.X+4, 0))
		h.update(drag(at[0], at[1]))
		h.update(release(at[0], at[1]))
		h.wantAsBefore("let go elsewhere", was)
	}
	h.update(click(rightPane.X+4, 0))
	h.update(drag(list.X+4, list.Y+2))
	h.press("esc")
	h.update(release(list.X+4, list.Y+2))
	h.wantAsBefore("esc", was)
}

// While something is dragged, or another button is held, letting go on this one
// doesn't take its pane out, so it doesn't say so.
func TestNoButtonLightsDuringADrag(t *testing.T) {
	h := splitWindow(t)
	x, y := h.buttonOf("b")
	ax, ay := h.buttonOf("a")
	r := h.m.paneRect("b")
	says := func(when string, want bool) {
		t.Helper()
		if got := strings.Contains(h.edgeOf("a")+h.edgeOf("b"), unsplitSays); got != want {
			t.Errorf("%s: says it is %v:\n%s\n%s", when, got, h.edgeOf("a"), h.edgeOf("b"))
		}
	}
	h.update(click(r.X+4, r.Y))
	h.update(drag(r.X+4, r.Y+5))
	h.update(drag(x, y))
	says("a title dragged back", false)
	h.press("esc")
	h.update(release(x, y))
	h.dragTab("c", x, y)
	says("a row dragged there", false)
	h.press("esc")
	h.update(release(x, y))
	h.update(click(x, y))
	h.update(drag(ax, ay))
	says("another's button held", false)
	h.update(drag(x, y))
	says("back on its own", true)
	h.update(release(x, y))
	if len(h.m.splits) != 0 {
		t.Fatal("let go back on it, and nothing happened")
	}
}

func TestTheButtonInOtherModes(t *testing.T) {
	h := splitWindow(t)
	x, y := h.buttonOf("a")
	h.press("ctrl+b", "[")
	h.clicked(x, y)
	if h.m.mode != modeTab || len(h.m.splits) != 0 {
		t.Fatalf("in copy mode: mode %d, splits %v", h.m.mode, h.m.splits)
	}
	h = splitWindow(t)
	h.press("ctrl+b")
	h.clicked(x, y)
	if h.m.mode != modeTab || len(h.m.splits) != 0 {
		t.Fatalf("after the prefix: mode %d, splits %v", h.m.mode, h.m.splits)
	}
}

func TestTheButtonWithoutRoomForTheSplit(t *testing.T) {
	h := splitWindow(t)
	h.update(windowSize(120, 40))
	if h.m.panes() != nil || !strings.Contains(h.edgeOf("a"), "1 pane hidden") {
		t.Fatalf("panes %v: %q", h.m.panes(), h.edgeOf("a"))
	}
	h.clicked(h.buttonOf("a"))
	if len(h.m.splits) != 0 || h.m.focused != "b" {
		t.Fatalf("splits %v, keys with %s", h.m.splits, h.m.focused)
	}
}

func TestTheButtonBesideASideViewsName(t *testing.T) {
	h := splitWithView(t)
	r := h.m.paneRect("a")
	for x := r.X; x < r.X+r.W; x++ {
		if h.m.onSideMark(x, r.Y) && h.m.unsplitAt(x, r.Y) != "" {
			t.Fatalf("cell %d is both: %q", x, h.edgeOf("a"))
		}
	}
	h.clicked(h.buttonOf("a"))
	if len(h.m.splits) != 0 || h.m.shell.focus == BlockSide {
		t.Fatalf("splits %v, focus %v", h.m.splits, h.m.shell.focus)
	}
}

func TestTheButtonFromTheStrip(t *testing.T) {
	h := dockWindow(t)
	h.update(windowSize(200, 50))
	h.m.AddPane("a2", "a1", layout.SideRight)
	h.press("ctrl+shift+j")
	if !h.m.dock.in {
		t.Fatal("not in the strip")
	}
	h.clicked(h.buttonOf("a1"))
	if h.m.dock.in || h.m.focused != "a2" || len(h.m.splits) != 0 {
		t.Fatalf("in the strip %v, keys with %s, splits %v", h.m.dock.in, h.m.focused, h.m.splits)
	}
}

func TestAPressOnTheButtonThatNeverEnds(t *testing.T) {
	h := splitWindow(t)
	x, y := h.buttonOf("b")
	h.update(click(x, y))
	h.update(tea.MouseMotionMsg{X: x, Y: y}) // back with no button down
	if h.m.shell.list.held != nil || len(h.m.splits) != 1 {
		t.Fatalf("held %+v, splits %v", h.m.shell.list.held, h.m.splits)
	}
	h.m.AddPane("c", "b", layout.SideDown)
	x, y = h.buttonOf("b")
	h.update(click(x, y))
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{threeTabs[0], threeTabs[2]}})
	h.update(release(x, y)) // on c's now
	if h.m.splitWith("c") < 0 {
		t.Fatal("b closed, and c was taken out")
	}
}

// Column 2 slides out over the panel in a narrow window, and lights there too.
func TestAPaneDraggedOntoAColumnThatSlidOut(t *testing.T) {
	h := splitWindow(t)
	h.update(windowSize(110, 40))
	h.press("ctrl+shift+h")
	list, ok := h.m.blockRect(BlockList)
	if !ok || h.m.panes() == nil {
		t.Skip("no split beside a column that slides out at this width")
	}
	x, _ := h.buttonOf("b")
	h.update(click(x-3, h.m.paneRect("b").Y))
	h.update(drag(x-3, 20))
	h.update(drag(list.X+4, list.Y+2))
	if row := h.plain(); !strings.Contains(row, "  "+unsplitSays+"  ") {
		t.Fatalf("the column isn't lit:\n%s", row)
	}
	h.update(release(list.X+4, list.Y+2))
	if len(h.m.splits) != 0 {
		t.Fatal("it's still in the split")
	}
}

// The main harness's row is in column 1.
func TestTheNoticeNamesColumn2OnlyWhenTheTabIsThere(t *testing.T) {
	h := splitWindow(t)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append([]protocol.TabInfo{{ID: "h", Name: "harness", Kind: "claude", Role: "harness"}}, threeTabs...)})
	h.m.AddPane("h", "b", layout.SideDown)
	h.m.TakeOutPane("h")
	if !strings.HasSuffix(h.m.notice, "and still open") {
		t.Errorf("%q", h.m.notice)
	}
	h.press("ctrl+b", "z") // no columns
	h.m.TakeOutPane("b")
	if !strings.HasSuffix(h.m.notice, "and still open") {
		t.Errorf("zoomed: %q", h.m.notice)
	}
}

// Two narrow panes of one project are told apart by the session's name, so the
// repo goes first, then the project. A title that fits stays as it is.
func TestANarrowPaneKeepsItsSessionsName(t *testing.T) {
	h := splitWindow(t)
	h.m.allTabs = change(h, threeTabs, "a", func(t *protocol.TabInfo) {
		t.ProjectID, t.Repo, t.Name = "p", "books", "Sending big parcels"
	})
	h.m.allTabs = change(h, h.m.allTabs, "b", func(t *protocol.TabInfo) {
		t.ProjectID, t.Repo, t.Name = "p", "books", "Popover float"
	})
	projects := []protocol.ProjectInfo{{ID: "p", Name: "Winter reading"}}
	h.m.projects = projects
	for _, c := range []struct {
		w    int
		a, b string
	}{
		{200, "books › Winter reading › Sending big parcels", "books › Winter reading › Popover float"},
		{153, "╭ Sending big parcels ", " Winter reading › Popover float "},
	} {
		h.update(windowSize(c.w, 50))
		if a, b := h.edgeOf("a"), h.edgeOf("b"); !strings.Contains(a, c.a) || !strings.Contains(b, c.b) {
			t.Errorf("%d wide (%d, %d):\n%s\n%s", c.w, h.m.paneRect("a").W, h.m.paneRect("b").W, a, b)
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: change(h, h.m.allTabs, "a", func(t *protocol.TabInfo) {
		t.Side = &protocol.SideInfo{Title: "Plan", Rev: 1}
	}), Projects: projects, Project: "p"})
	if a := h.edgeOf("a"); !strings.Contains(a, "╭ Sending big parcels "+sideMark+"Plan") {
		t.Errorf("with a hidden side view: %s", a)
	}
}

// With no tab open there's no split, wherever the pointer is.
func TestNoButtonWithNothingOpen(t *testing.T) {
	h := splitWindow(t)
	h.server(protocol.Message{Type: protocol.TypeTabs}) // no tabs
	r := h.m.mainSplit().Term
	for _, at := range [][2]int{{2, 2}, {r.X + r.W/2, r.Y + r.H/2}, {r.X + r.W - 5, r.Y}} {
		h.point(at[0], at[1])
		v := h.plain()
		if !strings.Contains(v, "Nothing open") {
			t.Fatalf("something is open:\n%s", v)
		}
		if strings.Contains(v, unsplitSays) || strings.Contains(v, unsplitBoxes) {
			t.Errorf("the pointer at %v: a button with nothing open:\n%s", at, h.view()[r.Y])
		}
	}
}
