package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/side"
)

// Where the panes go with a 200x50 window: the session panel is 131 wide from
// column 69, and 49 high.
var (
	wholePanel = layout.Rect{X: 69, Y: 0, W: 131, H: 49}
	leftPane   = layout.Rect{X: 69, Y: 0, W: 65, H: 49}
	rightPane  = layout.Rect{X: 134, Y: 0, W: 66, H: 49}
)

// paneScreen is a screen of tab whose every row is its id, over and over, far
// wider than any pane.
func paneScreen(tab string) protocol.Message {
	m := protocol.Message{Type: protocol.TypeScreen, Tab: tab, Rows: 47, Full: true, Lines: map[int]string{}, Cursor: &protocol.Cursor{X: 2, Y: 3}}
	for y := range 47 {
		m.Lines[y] = strings.Repeat(tab, 200)
	}
	return m
}

// splitWindow is a 200x50 window on a, with b in a pane to its right.
func splitWindow(t *testing.T) *harness {
	t.Helper()
	h := start(t, testSettings(t), 200, 50, threeTabs)
	for _, tab := range []string{"a", "b", "c"} {
		h.server(paneScreen(tab))
	}
	h.srv.take()
	if why := h.m.SplitBeside("b", "a", layout.SideRight); why != "" {
		t.Fatal(why)
	}
	return h
}

// inside is r's text on screen, without its border.
func (h *harness) inside(r layout.Rect) string {
	var out []string
	for _, l := range h.view()[r.Y+1 : r.Y+r.H-1] {
		out = append(out, ansi.Strip(ansi.Cut(l, r.X+1, r.X+r.W-1)))
	}
	return strings.Join(out, "\n")
}

// wantPanes checks that the panes on screen are want, and that each one's
// inside is its own tab's text and nothing else.
func (h *harness) wantPanes(when string, want ...layout.Pane) {
	h.t.Helper()
	if got := h.m.panes(); !slices.Equal(got, want) {
		h.t.Fatalf("%s: panes %v, want %v", when, got, want)
	}
	for _, p := range want {
		if got := strings.Trim(h.inside(p.Rect), p.Tab+"\n"); got != "" {
			h.t.Fatalf("%s: pane %s has more than its own screen: %q\n%s", when, p.Tab, got, h.plain())
		}
		for y, l := range h.view()[p.Y+1 : p.Y+p.H-1] {
			if left, right := ansi.Strip(ansi.Cut(l, p.X, p.X+1)), ansi.Strip(ansi.Cut(l, p.X+p.W-1, p.X+p.W)); left != "│" || right != "│" {
				h.t.Fatalf("%s: row %d of pane %s has sides %q and %q", when, y, p.Tab, left, right)
			}
		}
	}
	for y, l := range h.view() {
		if w := ansi.StringWidth(l); w > h.m.w {
			h.t.Fatalf("%s: row %d is %d wide", when, y, w)
		}
	}
}

// wantAlone checks that tab has the whole session panel.
func (h *harness) wantAlone(when, tab string) {
	h.t.Helper()
	if got := h.m.panes(); got != nil || h.m.focused != tab {
		h.t.Fatalf("%s: panes %v with %s focused, want %s alone", when, got, h.m.focused, tab)
	}
}

func (h *harness) wantShown(when, focused string, want ...protocol.ShownTab) {
	h.t.Helper()
	show := h.srv.last(h.t, protocol.TypeShow)
	if show.Focused != focused || !slices.Equal(show.Shown, want) {
		h.t.Fatalf("%s: shown %+v with %s focused, want %+v with %s", when, show.Shown, show.Focused, want, focused)
	}
}

func TestTwoPanesShowAtTheirOwnSizes(t *testing.T) {
	h := splitWindow(t)
	h.wantShown("a split", "a", protocol.ShownTab{Tab: "a", Cols: 63, Rows: 47}, protocol.ShownTab{Tab: "b", Cols: 64, Rows: 47, Pane: true})
	h.wantPanes("a split", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
	h.m.SelectTab("b")
	h.wantShown("on b", "b", protocol.ShownTab{Tab: "b", Cols: 64, Rows: 47}, protocol.ShownTab{Tab: "a", Cols: 63, Rows: 47, Pane: true})
	h.wantPanes("on b", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
}

// Only one frame says the keys go to its program, and has the blue border.
func TestThePaneWithTheKeysLooksLikeIt(t *testing.T) {
	h := splitWindow(t)
	for on, r := range map[string]layout.Rect{"a": leftPane, "b": rightPane} {
		h.m.SelectTab(on)
		top := h.view()[0]
		mine, all := ansi.Strip(ansi.Cut(top, r.X, r.X+r.W)), ansi.Strip(top)
		if !strings.Contains(mine, termFocusNote) || strings.Count(all, termFocusNote) != 1 {
			t.Errorf("on %s the top edge is %q", on, all)
		}
		if !strings.Contains(all, "zsh") || !strings.Contains(all, "claude") {
			t.Errorf("on %s a pane has lost its title: %q", on, all)
		}
	}
}

func TestThreePanesTheOtherTwoInTheOrderTheyTakeTheKeys(t *testing.T) {
	h := splitWindow(t)
	h.m.SplitBeside("c", "b", layout.SideDown)
	for on, want := range map[string]string{"a": "a+b+c:a", "b": "b+c+a:b", "c": "c+b+a:c"} {
		h.m.SelectTab(on)
		h.m.sendShow()
		if got := showsIn(h.srv.take()); got[len(got)-1] != want {
			t.Errorf("on %s the show is %q, want %q", on, got, want)
		}
	}
}

func TestNoRoomForAPane(t *testing.T) {
	h := splitWindow(t)
	was := h.m.panes()
	if why := h.m.SplitBeside("c", "a", layout.SideRight); why != "" {
		t.Fatalf("three panes of 42 fit in 131: %s", why)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(threeTabs[:3:3], protocol.TabInfo{ID: "d", Name: "tests", Kind: "shell", Order: 3})})
	was, h.m.notice = h.m.panes(), ""
	h.srv.take()
	if why := h.m.SplitBeside("d", "a", layout.SideRight); why != noPaneRoom {
		t.Fatalf("a fourth pane: %q", why)
	}
	if got := h.m.panes(); !slices.Equal(got, was) {
		t.Fatalf("a pane that was refused moved the others: %v, were %v", got, was)
	}
	h.srv.none(t, protocol.TypeShow)
}

func TestATabIsInOneSplit(t *testing.T) {
	h := splitWindow(t)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(threeTabs[:3:3], protocol.TabInfo{ID: "d", Name: "tests", Kind: "shell", Order: 3})})
	h.server(paneScreen("d"))
	if why := h.m.SplitBeside("b", "c", layout.SideLeft); why != "" {
		t.Fatal(why)
	}
	h.wantAlone("with b gone to another split", "a")
	h.m.SelectTab("c")
	h.wantPanes("in the other split", layout.Pane{Tab: "b", Rect: leftPane}, layout.Pane{Tab: "c", Rect: rightPane})
	// To the other side of the one it's in.
	h.m.SplitBeside("b", "c", layout.SideRight)
	h.wantPanes("moved over", layout.Pane{Tab: "c", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
	if len(h.m.splits) != 1 {
		t.Fatalf("splits %+v", h.m.splits)
	}
	// Two at once.
	h.m.SplitBeside("d", "a", layout.SideRight)
	h.m.SelectTab("d")
	h.wantPanes("a second split", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "d", Rect: rightPane})
}

func TestSplitBesideRefusesATabThatIsnt(t *testing.T) {
	h := splitWindow(t)
	for _, c := range [][2]string{{"z", "a"}, {"c", "z"}, {"a", "a"}, {"", "a"}, {"c", ""}} {
		if why := h.m.SplitBeside(c[0], c[1], layout.SideRight); why == "" {
			t.Errorf("%q went beside %q", c[0], c[1])
		}
	}
	h.wantPanes("after all that", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
}

func TestOutsideTheSplitAndBack(t *testing.T) {
	h := splitWindow(t)
	h.m.SelectTab("c")
	h.wantAlone("outside", "c")
	h.wantShown("outside", "c", protocol.ShownTab{Tab: "c", Cols: 129, Rows: 47})
	h.m.SelectTab("b")
	h.wantPanes("back on b", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
	h.wantShown("back on b", "b", protocol.ShownTab{Tab: "b", Cols: 64, Rows: 47}, protocol.ShownTab{Tab: "a", Cols: 63, Rows: 47, Pane: true})
	// The server taking the window to a tab of it is the same.
	h.m.SelectTab("c")
	land(h, "a")
	if h.m.focused != "a" || len(h.m.panes()) != 2 {
		t.Fatalf("a goto to a: on %s with panes %v", h.m.focused, h.m.panes())
	}
}

func TestAPaneCloses(t *testing.T) {
	three := func(t *testing.T, on string) *harness {
		h := splitWindow(t)
		h.m.SplitBeside("c", "b", layout.SideDown)
		h.m.SelectTab(on)
		return h
	}
	left := func(h *harness, ids ...string) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: slices.DeleteFunc(slices.Clone(threeTabs), func(t protocol.TabInfo) bool { return !slices.Contains(ids, t.ID) })})
	}
	t.Run("without the keys", func(t *testing.T) {
		h := three(t, "a")
		left(h, "a", "c")
		h.wantPanes("b closed", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "c", Rect: rightPane})
		h.wantShown("b closed", "a", protocol.ShownTab{Tab: "a", Cols: 63, Rows: 47}, protocol.ShownTab{Tab: "c", Cols: 64, Rows: 47, Pane: true})
	})
	t.Run("with the keys", func(t *testing.T) {
		h := three(t, "c")
		left(h, "a", "b")
		if h.m.focused != "b" {
			t.Fatalf("the keys went to %s, want the nearest pane, b", h.m.focused)
		}
		h.wantPanes("c closed", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
	})
	// c is the next tab after b, and a is the pane beside it.
	t.Run("to a pane, not the next tab", func(t *testing.T) {
		h := splitWindow(t)
		h.m.SelectTab("b")
		left(h, "a", "c")
		h.wantAlone("b closed", "a")
	})
	t.Run("two at once", func(t *testing.T) {
		h := three(t, "b")
		left(h, "a")
		h.wantAlone("b and c closed", "a")
		h.wantShown("b and c closed", "a", protocol.ShownTab{Tab: "a", Cols: 129, Rows: 47})
		if len(h.m.splits) != 0 {
			t.Fatalf("a split of one is left: %+v", h.m.splits)
		}
	})
}

func TestTooNarrowForTheSplit(t *testing.T) {
	h := splitWindow(t)
	h.m.SelectTab("b")
	h.update(tea.WindowSizeMsg{Width: 120, Height: 50}) // 82 for the panel
	h.wantAlone("in 120 columns", "b")
	if show := h.srv.last(t, protocol.TypeShow); len(show.Shown) != 1 || show.Shown[0].Tab != "b" {
		t.Fatalf("shown %+v", show.Shown)
	}
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	h.wantPanes("wide again", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
}

func TestLeaveSplit(t *testing.T) {
	h := splitWindow(t)
	h.m.LeaveSplit("a")
	h.wantAlone("a taken out", "a")
	h.wantShown("a taken out", "a", protocol.ShownTab{Tab: "a", Cols: 129, Rows: 47})
	h.m.LeaveSplit("a") // in none
	h.m.SelectTab("b")
	h.wantAlone("the one that's left", "b")
}

func TestLeavingASplitDrawsAsBefore(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, threeTabs)
	h.server(paneScreen("a"))
	was, shown := h.m.View().Content, h.m.sentShown
	h.m.SplitBeside("b", "a", layout.SideRight)
	if h.m.View().Content == was {
		t.Fatal("the split isn't drawn")
	}
	h.m.LeaveSplit("b")
	h.update(nil)
	if h.m.View().Content != was || !slices.Equal(h.m.sentShown, shown) {
		t.Fatalf("not as it was before the split: shown %+v, was %+v", h.m.sentShown, shown)
	}
}

// The float's tab is in the show once, at the float's size, and the panes stay
// drawn round it.
func TestFloatOverPanes(t *testing.T) {
	h := splitWindow(t)
	openFloat(t, h)
	shown, focused := h.m.shown()
	if len(shown) != 3 || shown[0].Tab != "a" || shown[1].Tab != focused || shown[2] != (protocol.ShownTab{Tab: "b", Cols: 64, Rows: 47, Pane: true}) {
		t.Fatalf("shown %+v with %s focused", shown, focused)
	}
	if first := h.view()[1]; !strings.Contains(ansi.Strip(ansi.Cut(first, 134, 200)), "bbb") || !strings.Contains(ansi.Strip(ansi.Cut(first, 69, 134)), "aaa") {
		t.Fatalf("the panes aren't drawn under the float: %q", ansi.Strip(first))
	}
}

// A tab that's a pane and in the open float too is in the show once, at the
// float's size, or its program would be sized for a pane it isn't typed in.
func TestAFloatOnATabThatsAPane(t *testing.T) {
	h := listWindow(t, "a1")
	if why := h.m.SplitBeside("fa", "a1", layout.SideRight); why != "" {
		t.Fatal(why)
	}
	h.press(`ctrl+\`)
	h.press(fixedKeys["forum"]...)
	shown, focused := h.m.shown()
	in := h.m.openTabFloat().Inner(h.m)
	if focused != "fa" || len(shown) != 2 || shown[0].Tab != "a1" || shown[1] != (protocol.ShownTab{Tab: "fa", Cols: in.W, Rows: in.H}) {
		t.Fatalf("shown %+v with %s focused, want a1 and then fa at %dx%d", shown, focused, in.W, in.H)
	}
}

func TestNothingOpenShowsNoPanes(t *testing.T) {
	h := spaceWindow(t, "b1")
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	if why := h.m.SplitBeside("a2", "b1", layout.SideRight); why != "" {
		t.Fatal(why)
	}
	h.srv.take()
	moveTo(h, "pc")
	wantShows(t, h, "going to pc") // the server knows, as with no split
	if !h.m.nothingOpen() || h.m.panes() != nil {
		t.Fatalf("nothing open %v, panes %v", h.m.nothingOpen(), h.m.panes())
	}
	if shown, _ := h.m.shown(); len(shown) != 0 {
		t.Fatalf("shown %+v", shown)
	}
	if !strings.Contains(h.plain(), "Nothing open") {
		t.Fatal("the panel doesn't say nothing is open")
	}
}

func TestStripOnlyInThePaneWithTheKeys(t *testing.T) {
	h := dockWindow(t)
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	other := h.otherTab("a1")
	if why := h.m.SplitBeside(other, "a1", layout.SideRight); why != "" {
		t.Fatal(why)
	}
	r, _ := h.m.dockArea()
	if in := h.m.paneRect("a1"); r.X != in.X+1 || r.W != in.W-2 || r.Y+r.H != in.Y+in.H-1 {
		t.Fatalf("the strip is at %v, want it at the bottom of %v", r, in)
	}
	shown, _ := h.m.shown()
	if len(shown) != 3 || shown[0].Rows != 45 || shown[1] != (protocol.ShownTab{Tab: "dt", Cols: r.W, Rows: 1}) || shown[2].Tab != other || shown[2].Rows != 47 {
		t.Fatalf("shown %+v, want the strip after a1 and %s at its full height", shown, other)
	}
	h.m.SelectTab(other)
	if h.m.dockRows() != 0 {
		t.Fatal("a1's strip shows in another pane")
	}
}

// otherTab is a tab the window has that isn't id.
func (h *harness) otherTab(id string) string {
	h.t.Helper()
	i := slices.IndexFunc(h.m.allTabs, func(t protocol.TabInfo) bool { return t.ID != id })
	if i < 0 {
		h.t.Fatal("there's one tab")
	}
	return h.m.allTabs[i].ID
}

// A session's side view never takes room beside it in a split. Going to it
// covers the panel, and leaving it shows the panes again.
func TestSideViewCoversASplit(t *testing.T) {
	h := splitWindow(t)
	tabs := slices.Clone(threeTabs)
	tabs[0].Side = &protocol.SideInfo{Title: "Plan", Rev: 1}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	h.server(protocol.Message{Type: protocol.TypeSide, Tab: "a", Side: &side.View{Title: "Plan", Text: "the whole plan", Format: side.Markdown, Rev: 1, At: sideAt}})
	h.wantPanes("with a view", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
	if !strings.Contains(ansi.Strip(h.view()[0]), "Plan") {
		t.Fatalf("a's title doesn't say it has a view: %q", ansi.Strip(h.view()[0]))
	}
	h.m.goToSide()
	h.update(nil)
	if r := h.m.mainSplit().Side; r != wholePanel {
		t.Fatalf("the view is at %v, want the whole panel", r)
	}
	if v := h.plain(); !strings.Contains(v, "the whole plan") || strings.Contains(v, "bbbbbb") {
		t.Fatalf("the view doesn't cover the panes:\n%s", v)
	}
	if show := h.srv.last(t, protocol.TypeShow); !show.Covered {
		t.Fatalf("show %+v, want it covered", show)
	}
	h.m.Focus(BlockTerminal)
	h.wantPanes("back from it", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
}

// Another window has the tab at its own size: a pane pads what's missing, and
// cuts what's over (paneScreen is wider than any pane).
func TestTabShownAtAnotherSize(t *testing.T) {
	h := splitWindow(t)
	for _, tab := range []string{"a", "b"} {
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: tab, Rows: 60, Full: true, Lines: map[int]string{0: tab + " is small", 59: "past the bottom"}})
	}
	for tab, r := range map[string]layout.Rect{"a": leftPane, "b": rightPane} {
		if got := strings.TrimSpace(h.inside(r)); got != tab+" is small" {
			t.Errorf("pane %s has %q", tab, got)
		}
	}
	bottom := ansi.Strip(h.view()[48])
	if strings.Contains(bottom, "past the bottom") {
		t.Errorf("a longer screen is over the bottom edge: %q", bottom)
	}
}

// With line numbers on, each pane has its own.
func TestLineNumbersInEachPane(t *testing.T) {
	s := testSettings(t)
	s.LineNumbers = "always"
	h := start(t, s, 200, 50, threeTabs)
	for _, tab := range []string{"a", "b"} {
		h.server(paneScreen(tab))
	}
	h.m.SplitBeside("b", "a", layout.SideRight)
	h.update(nil)
	shown, _ := h.m.shown()
	g := h.m.gutter
	if g == 0 || shown[0].Cols != 63-g || shown[1].Cols != 64-g {
		t.Fatalf("a gutter of %d and shown %+v", g, shown)
	}
	for tab, r := range map[string]layout.Rect{"a": leftPane, "b": rightPane} {
		row := strings.Split(h.inside(r), "\n")[3] // the cursor's
		if !strings.HasPrefix(strings.TrimSpace(row), "4 ") || !strings.HasSuffix(row, tab) {
			t.Errorf("pane %s's cursor row is %q", tab, row)
		}
	}
}
