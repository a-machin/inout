package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/side"
)

// sideText is a view with everything the window does to one: a heading,
// prose that wraps, and a diagram that's cut beside the session and whole
// over it.
const sideText = `## Sign-in

The browser asks the console for a session, and the console asks the provider.

` + "```" + `
┌─────────┐    ┌─────────┐    ┌──────────┐    ┌─────────┐
│ browser │───▶│ console │───▶│ provider │───▶│ account │
└─────────┘    └─────────┘    └──────────┘    └─────────┘
` + "```" + `

- The cookie is only for this site
- It ends after an hour
`

// sideAt is when the tests' views were opened.
var sideAt = time.Date(2026, 12, 16, 14, 2, 0, 0, time.Local)

// sideNames is the tab list, with the side view each tab has by tab id.
func (h *harness) sideNames(views map[string]protocol.SideInfo) {
	h.t.Helper()
	tabs := slices.Clone(lookTabs)
	for i := range tabs {
		if v, ok := views[tabs[i].ID]; ok {
			tabs[i].Side = &v
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
}

// sideCame is tab's view coming, without the list that names it.
func (h *harness) sideCame(tab, title, text string, rev int64) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeSide, Tab: tab,
		Side: &side.View{Title: title, Text: text, Format: side.Markdown, Rev: rev, At: sideAt}})
}

// sideOpens is an agent opening a view on tab a, the only one there is.
func (h *harness) sideOpens(title, text string, rev int64) {
	h.t.Helper()
	h.sideNames(map[string]protocol.SideInfo{"a": {Title: title, Rev: rev}})
	h.sideCame("a", title, text, rev)
}

func (h *harness) sideCloses() { h.t.Helper(); h.sideNames(nil) }

// showsSent is the shows sent since the last take.
func (h *harness) showsSent() []protocol.Message {
	return slices.DeleteFunc(h.srv.take(), func(m protocol.Message) bool { return m.Type != protocol.TypeShow })
}

// wantSize checks that the one show sent has tab at cols×rows.
func (h *harness) wantSize(after, tab string, cols, rows int) {
	h.t.Helper()
	got := h.showsSent()
	if len(got) != 1 || len(got[0].Shown) == 0 || got[0].Shown[0] != (protocol.ShownTab{Tab: tab, Cols: cols, Rows: rows}) {
		h.t.Fatalf("after %s the shows sent are %+v, want one of %s at %d×%d", after, got, tab, cols, rows)
	}
}

func (h *harness) wantNoShow(after string) {
	h.t.Helper()
	if got := h.showsSent(); len(got) != 0 {
		h.t.Fatalf("after %s a show was sent: %+v", after, got)
	}
}

// wantSide checks whether the view's text is on screen, and whether the
// session's is.
func (h *harness) wantSide(when, text string, drawn, session bool) {
	h.t.Helper()
	view := h.plain()
	if strings.Contains(view, text) != drawn {
		h.t.Fatalf("%s: %q on screen is %v, want %v:\n%s", when, text, !drawn, drawn, view)
	}
	if strings.Contains(view, "Top level › ") != session {
		h.t.Fatalf("%s: the session on screen is %v, want %v:\n%s", when, !session, session, view)
	}
}

// sideHarness is a 200×50 window on tab a, with what came before taken.
func sideHarness(t *testing.T) *harness {
	t.Helper()
	h := shellHarness(t)
	h.sideScreen(80)
	h.srv.take()
	return h
}

// sideScreen is tab a's screen, its text filling rows cols wide.
func (h *harness) sideScreen(cols int) {
	h.t.Helper()
	lines := map[int]string{0: "> draw me how sign-in works", 1: "⏺ I've put a flowchart beside this.", 3: strings.Repeat("=", cols)}
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: 48, Full: true, Lines: lines,
		Cursor: &protocol.Cursor{X: 2, Y: 5}, History: 100})
}

func TestSideOpensWhileTyping(t *testing.T) {
	h := sideHarness(t)
	h.press("a", "b")
	h.sideOpens("Plan", "# The plan", 1)
	h.press("c", "d")
	sent := h.srv.take()
	if got := typedTo(sent, "a"); got != "abcd" {
		t.Fatalf("the session got %q, want abcd", got)
	}
	wantFocus(t, h, BlockTerminal, "a view opening")
	var last protocol.Message
	for _, m := range sent {
		if m.Type == protocol.TypeShow {
			last = m
		}
	}
	if len(last.Shown) != 1 || last.Shown[0] != (protocol.ShownTab{Tab: "a", Cols: 80, Rows: 48}) || last.Covered {
		t.Fatalf("the show is %+v, want a at 80×48 and not covered", last)
	}
	h.wantSide("open", "The plan", true, true)
}

// The list that names a view and its text come in either order, and it
// shows once both are there.
func TestSideEitherOrder(t *testing.T) {
	h := sideHarness(t)
	h.sideCame("a", "Plan", "first text", 1)
	h.wantNoShow("the text alone")
	h.wantSide("the text alone", "first text", false, true)
	h.sideNames(map[string]protocol.SideInfo{"a": {Title: "Plan", Rev: 1}})
	h.wantSize("the list after it", "a", 80, 48)
	h.wantSide("both", "first text", true, true)

	// A replacement: the old one shows until both have come.
	h.sideNames(map[string]protocol.SideInfo{"a": {Title: "Plan", Rev: 2}})
	h.wantSide("a newer list", "first text", true, true)
	if h.m.sideViewHidden("a") {
		t.Error("the view counts as hidden while its newer text is on its way")
	}
	h.sideCame("a", "Plan", "second text", 2)
	h.wantSide("a newer list and text", "second text", true, true)
	h.sideCame("a", "Plan", "third text", 3)
	h.wantSide("a newer text", "second text", true, true)
	h.sideNames(map[string]protocol.SideInfo{"a": {Title: "Plan", Rev: 3}})
	h.wantSide("a newer text and list", "third text", true, true)
	h.wantNoShow("the same view refreshed")

	// Text that came for a view that then closed never shows.
	h.sideCloses()
	h.wantSize("the view closing", "a", 129, 48)
	h.wantSide("closed", "third text", false, true)
	if len(h.m.sides) != 0 {
		t.Errorf("a closed view is still kept: %+v", h.m.sides)
	}
}

// What comes for a tab that isn't open waits until A goes there, and for
// one that has gone, or was never there, isn't kept.
func TestSideForAnotherTab(t *testing.T) {
	h := sideHarness(t)
	h.sideNames(map[string]protocol.SideInfo{"b": {Title: "Plan", Rev: 1}})
	h.sideCame("b", "Plan", "b's plan", 1)
	h.sideCame("nowhere", "Ghost", "boo", 1)
	h.wantNoShow("another tab's view")
	h.wantSide("on a", "b's plan", false, true)
	if h.m.sideViewHidden("a") || !h.m.sideViewHidden("b") {
		t.Error("b has a view that isn't on screen, and a has none")
	}
	h.press("ctrl+b", "2")
	h.wantSize("going to b", "b", 80, 48)
	h.wantSide("on b", "b's plan", true, true)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: lookTabs[:1]})
	if len(h.m.sides) != 0 {
		t.Errorf("views kept for tabs that have gone: %+v", h.m.sides)
	}
}

// Scrolled back, in copy mode or dragging a selection, a view that opens
// waits: nothing is resized and the selection stays.
func TestSideWaitsForCopyMode(t *testing.T) {
	for _, c := range []struct {
		name       string
		begin, end func(h *harness)
		still      func(m *Model) bool
	}{
		{"copy mode", func(h *harness) { h.press("ctrl+x", "v", "k") }, func(h *harness) { h.press("q") },
			func(m *Model) bool { return m.copy != nil && m.copy.sel == selChars }},
		{"scrolled back", func(h *harness) { h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelUp}) },
			func(h *harness) { h.press("a") }, func(m *Model) bool { return m.scroll.on }},
		{"mid-drag", func(h *harness) { h.update(click(80, 2)); h.update(drag(90, 3)) },
			func(h *harness) { h.update(release(90, 3)) },
			func(m *Model) bool { return m.copy != nil && m.copy.dragging && m.copy.sel == selChars }},
		{"a press the program has", func(h *harness) { h.tracking("a", true); h.update(click(80, 2)) },
			func(h *harness) { h.update(release(80, 2)) }, func(m *Model) bool { return m.progPress != nil }},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := sideHarness(t)
			c.begin(h)
			if !c.still(h.m) {
				t.Fatal("it didn't begin")
			}
			h.srv.take()
			h.sideOpens("Plan", "the plan's text", 1)
			h.wantNoShow("the view opening")
			if !c.still(h.m) {
				t.Fatal("the view opening ended it")
			}
			h.wantSide("held back", "the plan's text", false, true)
			h.wantSide("held back", "◫ Plan", true, true)
			if !h.m.sideViewHidden("a") {
				t.Error("held back, the view isn't hidden")
			}
			c.end(h)
			h.wantSize("it ending", "a", 80, 48)
			h.wantSide("after", "the plan's text", true, true)
			h.wantSide("after", "from the agent, 14:02", true, true)
			if h.m.sideViewHidden("a") {
				t.Error("the view is beside the session and hidden")
			}
		})
	}
}

func TestSideReplacedAndClosedWhileHeldBack(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("Plan", "the first", 1)
	h.press("ctrl+x")
	h.srv.take()
	h.sideOpens("Plan", "the second", 2)
	h.sideOpens("Diagram", "the third", 3)
	h.wantSide("two held back", "the first", true, true)
	h.wantSide("two held back", "◫ Diagram", true, true)
	h.press("q")
	h.wantSide("after", "the third", true, true)
	h.wantSide("after", "the first", false, true)

	h.press("ctrl+x")
	h.srv.take()
	h.sideCloses()
	h.wantNoShow("a close held back")
	h.wantSide("a close held back", "the third", true, true)
	if h.m.copy == nil {
		t.Fatal("the view closing ended copy mode")
	}
	h.press("q")
	h.wantSize("copy mode ending", "a", 129, 48)
	h.wantSide("closed", "the third", false, true)

	// Opened and closed before A is done: nothing ever shows.
	h.press("ctrl+x")
	h.sideOpens("Plan", "the fourth", 4)
	h.sideCloses()
	h.srv.take()
	h.press("q")
	h.wantNoShow("a view that came and went")
	if len(h.m.sides) != 0 {
		t.Errorf("still kept: %+v", h.m.sides)
	}
}

// A window resized during copy mode is A's own doing: the view is there at
// once, and the session is sized once.
func TestSideResizeEndsTheWait(t *testing.T) {
	h := sideHarness(t)
	h.press("ctrl+x")
	h.sideOpens("Plan", "the plan's text", 1)
	h.srv.take()
	h.resize(210, 50)
	h.wantSize("the resize", "a", 80, 48)
	h.wantSide("resized", "the plan's text", true, true)

	// So is zooming, from a session that's scrolled back.
	h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelUp})
	h.sideCloses()
	h.srv.take()
	h.press("ctrl+b", "z")
	h.wantSize("zooming", "a", 208, 47)
}

func TestSideNoRoom(t *testing.T) {
	h := sideHarness(t)
	h.resize(130, 50)
	h.srv.take()
	h.sideOpens("Plan", "the plan's text", 1)
	h.wantNoShow("a view with no room")
	h.wantSide("at 130", "the plan's text", false, true)
	if !h.m.sideViewHidden("a") {
		t.Error("the view isn't hidden")
	}
	if _, y := at(t, h, "Top level › zsh ◫ Plan"); y != 0 {
		t.Errorf("the mark is on row %d", y)
	}
	// Zoomed there's room again.
	h.press("ctrl+b", "z")
	h.wantSize("zooming", "a", 80, 47)
	h.wantSide("zoomed", "the plan's text", true, true)
	h.press("ctrl+b", "z")
	h.wantSize("zooming out", "a", 81, 48)
	h.wantSide("zoomed out", "the plan's text", false, true)
}

func TestSideCovers(t *testing.T) {
	for _, w := range []int{130, 100, 70} {
		h := sideHarness(t)
		h.resize(w, 50)
		h.sideOpens("Plan", "the plan's text", 1)
		size := h.m.sentShown[0]
		h.srv.take()
		h.m.Focus(BlockSide)
		h.update(nil)
		got := h.showsSent()
		if len(got) != 1 || !got[0].Covered || got[0].Shown[0] != size {
			t.Fatalf("at %d the shows are %+v, want one, covered, at %+v", w, got, size)
		}
		h.wantSide("covering", "the plan's text", true, false)
		if h.m.View().Cursor != nil {
			t.Error("the session's cursor shows through the view")
		}
		h.m.Focus(BlockTerminal)
		h.update(nil)
		got = h.showsSent()
		if len(got) != 1 || got[0].Covered || got[0].Shown[0] != size {
			t.Fatalf("at %d, back in the session, the shows are %+v", w, got)
		}
		h.wantSide("back in the session", "the plan's text", false, true)
		if h.m.View().Cursor == nil {
			t.Error("the session has no cursor")
		}
	}
}

// Made bigger it covers the session at every width, and what's there under
// it keeps its size. Going back to the session shows the session.
func TestSideBig(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("Plan", "the plan's text", 1)
	h.m.Focus(BlockSide)
	h.update(nil)
	h.srv.take()
	h.m.sides["a"].big = true
	h.update(nil)
	got := h.showsSent()
	if len(got) != 1 || !got[0].Covered || got[0].Shown[0].Cols != 80 {
		t.Fatalf("bigger, the shows are %+v", got)
	}
	h.wantSide("bigger", "the plan's text", true, false)
	h.press("ctrl+shift+left")
	wantFocus(t, h, BlockList, "left of a view that covers the session")
	h.wantSide("from column 2", "the plan's text", true, false)
	h.press("ctrl+shift+right")
	wantFocus(t, h, BlockSide, "right of column 2, with the session covered")
	h.m.Focus(BlockTerminal)
	h.update(nil)
	h.wantSide("back in the session", "the plan's text", true, true)
}

func TestSideFocusMoves(t *testing.T) {
	h := sideHarness(t)
	h.press("ctrl+shift+right")
	wantFocus(t, h, BlockTerminal, "ctrl+shift+right with no view")
	h.sideOpens("Plan", "the plan's text", 1)
	for _, step := range []struct {
		key  string
		want BlockID
	}{
		{"ctrl+shift+right", BlockSide}, {"ctrl+shift+right", BlockSide}, {"ctrl+shift+left", BlockTerminal},
		{"ctrl+shift+left", BlockList}, {"ctrl+shift+right", BlockTerminal}, {"ctrl+shift+right", BlockSide},
	} {
		h.press(step.key)
		wantFocus(t, h, step.want, step.key)
	}
	// With no room it isn't right of the session, as A can't see it there.
	h.m.Focus(BlockTerminal)
	h.resize(130, 50)
	h.press("ctrl+shift+right")
	wantFocus(t, h, BlockTerminal, "ctrl+shift+right with no room")
	// On the rail, column 2 slides out over the view and goes back to it.
	h.resize(100, 50)
	h.m.Focus(BlockSide)
	h.update(nil)
	if h.m.shellLayout().Over != 0 {
		t.Fatal("the view slid a column out")
	}
	h.press("ctrl+shift+left")
	wantFocus(t, h, BlockList, "left of the view on the rail")
	h.press("ctrl+shift+right")
	wantFocus(t, h, BlockSide, "back from column 2")
}

func TestSideResize(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("Plan", "the plan's text", 1)
	h.press("ctrl+shift+right")
	for _, w := range []int{130, 100, 70, 130} {
		h.resize(w, 50)
		wantFocus(t, h, BlockSide, "a narrower window")
		h.wantSide("narrow", "the plan's text", true, false)
	}
	h.resize(200, 50)
	wantFocus(t, h, BlockSide, "a wider window")
	h.wantSide("back at 200", "the plan's text", true, true)
}

// A window only a few rows tall draws what it can, and one with no room for
// a border has no view, so nothing is typed where A can't see.
func TestSideShortWindow(t *testing.T) {
	for _, w := range []int{200, 130, 90, 60, 5, 2, 1} {
		for rows := 1; rows <= 5; rows++ {
			h := sideHarness(t)
			h.sideOpens("Plan", strings.Repeat("the plan's text\n\n", 50), 1)
			h.press("ctrl+shift+right")
			h.resize(w, rows)
			if got := len(h.view()); got != rows {
				t.Errorf("%d×%d drew %d rows", w, rows, got)
			}
			if !h.m.framed() {
				wantFocus(t, h, BlockTerminal, "a window with no room for a border")
			}
			h.sideOpens("Other", "other", 2)
			h.sideCloses()
			h.view()
			wantFocus(t, h, BlockTerminal, "the view closing")
		}
	}
}

func TestSideGoesWhileFocused(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("Plan", "the plan's text", 1)
	h.press("ctrl+shift+right")
	h.sideCloses()
	wantFocus(t, h, BlockTerminal, "the view closing")
	h.srv.take()
	h.press("a")
	if got := typedTo(h.srv.take(), "a"); got != "a" {
		t.Errorf("the session got %q", got)
	}

	// With the session scrolled back under the mouse, it stays with the keys
	// until that ends.
	h.sideOpens("Plan", "the plan's text", 2)
	h.press("ctrl+shift+right")
	h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelUp})
	h.sideCloses()
	wantFocus(t, h, BlockSide, "a close held back")
	h.srv.take()
	h.press("j")
	if got := typedTo(h.srv.take(), "a"); got != "" {
		t.Errorf("the session got %q, typed in the view", got)
	}
	wantFocus(t, h, BlockTerminal, "the close")

	// Under a float, the keys go to the session as the float closes.
	h.sideOpens("Plan", "the plan's text", 3)
	h.press("ctrl+shift+right", "ctrl+alt+p")
	h.sideCloses()
	h.press("esc")
	wantFocus(t, h, BlockTerminal, "the palette closing")
}

// Nothing typed or pasted in the view reaches the session.
func TestSideKeepsKeysFromTheSession(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("Plan", "the plan's text", 1)
	h.press("ctrl+shift+right")
	h.srv.take()
	h.press("a", "x", "j", "enter", "esc", "R", "1", "ctrl+c", "ctrl+b", "ctrl+b")
	h.update(tea.PasteMsg{Content: "rm -rf"})
	h.press("ctrl+b")
	h.update(tea.PasteMsg{Content: "rm -rf"})
	for _, m := range h.srv.take() {
		if m.Type != protocol.TypeActive {
			t.Errorf("sent %+v", m)
		}
	}
	// Nor with the keys in column 2, while the session can't be seen.
	h.m.sides["a"].big = true
	h.press("ctrl+shift+left")
	h.srv.take()
	h.update(tea.PasteMsg{Content: "rm -rf"})
	h.press("ctrl+b", "ctrl+b")
	if got := h.srv.take(); len(got) != 0 {
		t.Errorf("sent %+v to a session that's covered", got)
	}
}

func TestSideMouseHits(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("Plan", "the plan's text", 1)
	for _, c := range []struct {
		x  int
		id BlockID
		ix int
	}{{70, BlockTerminal, 0}, {150, BlockTerminal, 80}, {151, BlockSide, -1}, {152, BlockSide, 0}, {199, BlockSide, 47}} {
		if id, ix, _ := h.m.BlockAt(c.x, 5); id != c.id || ix != c.ix {
			t.Errorf("at %d it's %v %d, want %v %d", c.x, id, ix, c.id, c.ix)
		}
	}
	h.srv.take()
	h.update(tea.MouseWheelMsg{X: 170, Y: 10, Button: tea.MouseWheelUp})
	if h.m.scroll.on {
		t.Error("the wheel over the view scrolled the session")
	}
	h.clicked(170, 10)
	wantFocus(t, h, BlockSide, "a click on the view")
	if h.m.copy != nil {
		t.Error("a click on the view started a selection in the session")
	}
	h.m.sides["a"].big = true
	if id, _, _ := h.m.BlockAt(100, 5); id != BlockSide {
		t.Errorf("with the session covered a click there is on %v", id)
	}
	h.update(tea.MouseWheelMsg{X: 20, Y: 49, Button: tea.MouseWheelUp})
	if h.m.scroll.on {
		t.Error("the wheel on the bottom bar scrolled a session that's covered")
	}
}

func TestSideOtherSession(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("Plan", "the plan's text", 1)
	h.press("ctrl+shift+right")
	h.m.sides["a"].big = true
	h.m.sides["a"].across = 3
	h.update(nil)
	h.srv.take()
	h.press("ctrl+b", "2")
	wantFocus(t, h, BlockTerminal, "going to another session")
	h.wantSide("on b", "the plan's text", false, true)
	if s := h.showsSent(); len(s) == 0 || s[len(s)-1].Covered || s[len(s)-1].Shown[0].Cols != 129 {
		t.Errorf("going to b sent %+v", s)
	}
	h.press("ctrl+b", "1")
	wantFocus(t, h, BlockTerminal, "coming back")
	h.wantSide("back on a", "from the agent, 14:02", true, true)
	if st := h.m.sides["a"]; !st.big || st.across != 3 {
		t.Errorf("the view's own state went: %+v", st)
	}
	// From a session with a view to another with one.
	h.sideNames(map[string]protocol.SideInfo{"a": {Title: "Plan", Rev: 1}, "b": {Title: "Other", Rev: 2}})
	h.sideCame("b", "Other", "b's text", 2)
	h.press("ctrl+shift+right")
	h.press("ctrl+b", "2")
	wantFocus(t, h, BlockTerminal, "going to another session with a view")
	h.wantSide("on b", "b's text", true, true)
}

func TestSideScrollKept(t *testing.T) {
	h := sideHarness(t)
	long := strings.Repeat("a line\n\n", 100)
	h.sideOpens("Plan", long, 1)
	h.plain()
	st := h.m.sides["a"]
	st.top, st.across = 40, 2
	h.sideOpens("Plan", long+"more", 2)
	h.plain()
	if st := h.m.sides["a"]; st.top != 40 || st.across != 2 {
		t.Errorf("the same title went to row %d, %d across, want 40, 2", st.top, st.across)
	}
	h.sideOpens("Plan", strings.Repeat("a line\n\n", 30), 3)
	h.plain()
	if st := h.m.sides["a"]; st.top != 59-48 {
		t.Errorf("a shorter text is at row %d, want its last screen, %d", st.top, 59-48)
	}
	h.sideOpens("Diagram", long, 4)
	if st := h.m.sides["a"]; st.top != 0 || st.across != 0 {
		t.Errorf("a new title starts at row %d, %d across", st.top, st.across)
	}
}

// After a reconnect everything is sent again, and nothing moves.
func TestSideReconnect(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("Plan", "the plan's text", 1)
	h.press("ctrl+shift+right")
	h.update(reconnectedMsg{h.srv})
	h.srv.take()
	h.sideOpens("Plan", "the plan's text", 1)
	wantFocus(t, h, BlockSide, "connecting again")
	h.wantSide("connected again", "the plan's text", true, true)
	h.wantNoShow("the same view coming again")
	// Closed while the server was away.
	h.update(reconnectedMsg{h.srv})
	h.srv.take()
	h.sideCloses()
	wantFocus(t, h, BlockTerminal, "the view having closed meanwhile")
	h.wantSize("the view having closed meanwhile", "a", 129, 48)
}

// The covered session under a float: the float's tab is what A looks at.
func TestSideCoveredUnderAFloat(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("Plan", "the plan's text", 1)
	h.press("ctrl+shift+right")
	h.m.sides["a"].big = true
	h.update(nil)
	h.srv.take()
	h.press("ctrl+alt+p")
	h.wantNoShow("the palette over the view")
	h.press("esc")
	h.m.OpenFloat(&harnessFloat{tab: "b"})
	h.update(nil)
	got := h.showsSent()
	if len(got) == 0 || got[len(got)-1].Covered || got[len(got)-1].Focused != "b" {
		t.Fatalf("a float's tab over the view sent %+v", got)
	}
	if strings.Contains(h.plain(), "draw me how") {
		t.Error("the covered session shows round the float")
	}
}

// Copy mode is the session's, so a view that covers it makes way.
func TestSideCopyModeShowsTheSession(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("Plan", "the plan's text", 1)
	h.press("ctrl+shift+right")
	h.m.sides["a"].big = true
	h.press("ctrl+x")
	if h.m.copy == nil {
		t.Fatal("no copy mode")
	}
	h.wantSide("in copy mode", "the plan's text", true, true)
}

// The text is drawn once for a width and a view, not on every frame.
func TestSideDrawnOnce(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("Plan", strings.Repeat("a line\n\n", 1000), 1)
	h.plain()
	st := h.m.sides["a"]
	was := &st.lines[0]
	h.press("a", "b")
	h.plain()
	if &st.lines[0] != was {
		t.Error("typing in the session drew the view's text again")
	}
	h.resize(230, 50)
	h.plain()
	if &st.lines[0] == was {
		t.Error("a new width didn't draw it again")
	}
}

// A screen the program drew before the view opened is wider than the
// session is now: it stays inside its border.
func TestSideOldWideScreen(t *testing.T) {
	h := shellHarness(t)
	h.sideScreen(129)
	h.sideOpens("Plan", "the plan's text", 1)
	row := strings.Split(h.plain(), "\n")[4]
	if got := ansi.Cut(row, 148, 153); got != "==││ " {
		t.Errorf("where the session meets the view it's %q", got)
	}
}

func TestSideRow(t *testing.T) {
	for _, c := range []struct {
		line      string
		across, w int
		want      string
	}{
		{"abcdef", 0, 6, "abcdef"},
		{"abcdef", 0, 4, "abc…"},
		{"abcdef", 2, 4, "cdef"},
		{"abcdef", 2, 3, "cd…"},
		{"abcdef", 6, 4, ""},
		{"日本語abc", 2, 9, "本語abc"},
		{"日本語abc", 1, 9, " 本語abc"}, // half a character is a space, so what follows keeps its column
	} {
		if got := ansi.Strip(sideRow(c.line, c.across, c.w)); got != c.want {
			t.Errorf("%q from %d, %d wide, is %q, want %q", c.line, c.across, c.w, got, c.want)
		}
	}
}

// The mark stays when the titles are too long for the edge: the view's is
// cut first, then the session's.
func TestSideTitleCut(t *testing.T) {
	for _, c := range []struct {
		w    int
		want string
	}{
		{40, "Top level › zsh ◫ How sign-in works"},
		{30, "Top level › zsh ◫ How sign-in…"},
		{20, "Top lev… ◫ How sign…"},
	} {
		if got := withSideMark("Top level › zsh", "How sign-in works", "", c.w); got != c.want {
			t.Errorf("%d wide it's %q, want %q", c.w, got, c.want)
		}
	}
	if got := withSideMark("zsh", "Plan", "^b v", 40); got != "zsh ◫ Plan ^b v" {
		t.Errorf("with a key it's %q", got)
	}
}

func TestSideLooks(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("How sign-in works", sideText, 1)
	golden(t, h, "side-200x50")
	h.press("ctrl+shift+right")
	h.m.sides["a"].big = true
	golden(t, h, "side-big-200x50")
	h.m.sides["a"].big = false
	h.press("ctrl+shift+left")
	h.resize(130, 40)
	golden(t, h, "side-hidden-130x40")
	h.resize(90, 30)
	h.m.Focus(BlockSide)
	golden(t, h, "side-shown-90x30")
}

// The server taking the window back to a session shows the session, not the
// view A had over it when they left: an agent's goto_tab never hides it. A
// view made bigger still is, once A goes to it.
func TestSideBackOnTheSession(t *testing.T) {
	for _, c := range []struct {
		w           int
		big, column bool
	}{
		{130, false, false}, {130, false, true}, {130, true, false}, {130, true, true},
		{200, true, false}, {200, true, true},
	} {
		h := sideHarness(t)
		h.resize(c.w, 50)
		h.sideOpens("Plan", "the plan's text", 1)
		h.m.Focus(BlockSide)
		h.m.sides["a"].big = c.big
		h.update(nil)
		h.wantSide("in the view", "the plan's text", true, false)
		h.press("ctrl+b", "2")
		want := BlockTerminal
		if c.column {
			h.press("ctrl+shift+left")
			want = BlockList
		}
		h.srv.take()
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Focused: "a", Rows: 48})
		wantFocus(t, h, want, "the server taking the window to a")
		h.wantSide("back on a", "Top level › zsh", true, true)
		for _, s := range h.showsSent() {
			if s.Covered {
				t.Errorf("%+v: the show says the session is covered: %+v", c, s)
			}
		}
		if h.m.sides["a"].big != c.big {
			t.Errorf("%+v: big is now %v", c, !c.big)
		}
		h.m.Focus(BlockSide)
		h.wantSide("in the view again", "the plan's text", true, false)
	}
}

// What A is typing in a view as it goes by itself never reaches the session
// that has the keys next, until they've paused.
func TestSideGoingStopsTyping(t *testing.T) {
	for _, c := range []struct {
		name   string
		goes   func(h *harness)
		to     string // the tab that has the keys then
		notice string
	}{
		{"the agent closes it", func(h *harness) { h.sideCloses() }, "a", "The side view closed. " + typeAgain},
		{"its session ends", func(h *harness) {
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: lookTabs[1:]})
		}, "b", "zsh ended. " + typeAgain},
		{"the server takes the window away", func(h *harness) {
			h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "b", Focused: "b", Rows: 48})
		}, "b", "The window went to stage 1 plan. " + typeAgain},
		{"a close that waited", func(h *harness) {
			h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelUp})
			h.sideCloses()
			wantFocus(h.t, h, BlockSide, "a close held back")
			h.press("j")
		}, "a", "The side view closed. " + typeAgain},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := sideHarness(t)
			h.sideOpens("Plan", "the plan's text", 1)
			h.press("ctrl+shift+right", "j")
			c.goes(h)
			wantFocus(t, h, BlockTerminal, c.name)
			if h.m.notice != c.notice {
				t.Errorf("the bottom bar says %q, want %q", h.m.notice, c.notice)
			}
			h.press("j")
			h.update(tea.PasteMsg{Content: "rm -rf"})
			if got := typedTo(h.srv.take(), c.to); got != "" {
				t.Fatalf("%s got %q", c.to, got)
			}
			h.rests()
			h.press("k")
			if got := typedTo(h.srv.take(), c.to); got != "k" {
				t.Errorf("after a pause %s got %q, want k", c.to, got)
			}
		})
	}
}

// A leaving the view, or closing it, isn't it going by itself, and nor is it
// going while they aren't typing.
func TestSideLeftByAKeepsTyping(t *testing.T) {
	for _, c := range []struct {
		name, to string
		does     func(h *harness)
	}{
		{"the focus key", "a", func(h *harness) { h.press("ctrl+shift+left") }},
		{"another session", "b", func(h *harness) { h.press("ctrl+b", "2") }},
		{"a click on the session", "a", func(h *harness) { h.clicked(80, 10) }},
		{"closing it", "a", func(h *harness) {
			h.m.send(protocol.Message{Type: protocol.TypeSideClose, Tab: "a", Title: "Plan"})
			h.sideCloses()
		}},
		{"closing the session", "b", func(h *harness) {
			h.m.send(protocol.Message{Type: protocol.TypeClose, Tab: "a"})
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: lookTabs[1:]})
		}},
		{"the agent closing it long after", "a", func(h *harness) { h.stoppedTyping(); h.sideCloses() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := sideHarness(t)
			h.sideOpens("Plan", "the plan's text", 1)
			h.press("ctrl+shift+right", "j")
			c.does(h)
			wantFocus(t, h, BlockTerminal, c.name)
			h.srv.take()
			h.press("j")
			if got := typedTo(h.srv.take(), c.to); got != "j" {
				t.Errorf("%s got %q, want j", c.to, got)
			}
		})
	}
	// Asking to close one that has been replaced leaves the new one, and that
	// going later is by itself.
	h := sideHarness(t)
	h.sideOpens("Plan", "the plan's text", 1)
	h.press("ctrl+shift+right")
	h.m.send(protocol.Message{Type: protocol.TypeSideClose, Tab: "a", Title: "Plan"})
	h.sideOpens("Diagram", "the diagram", 2)
	h.press("j")
	h.sideCloses()
	h.srv.take()
	h.press("j")
	if got := typedTo(h.srv.take(), "a"); got != "" {
		t.Errorf("the session got %q", got)
	}
}

// The time stays on the view's edge, as it's how A knows the view is old:
// the title is cut for it, and it's only dropped for a title of under 10.
func TestSideEdge(t *testing.T) {
	for _, c := range []struct {
		title       string
		w           int
		left, right string
	}{
		{"How the sign-in flow works now", 60, "◫ How the sign-in flow works now", "from the agent, 14:02"},
		{"How the sign-in flow works now", 47, "◫ How the sign-in fl…", "from the agent, 14:02"},
		{"サインインの流れの説明", 47, "◫ サインインの流れの…", "from the agent, 14:02"},
		{"How the sign-in flow works now", 38, "◫ How the s…", "from the agent, 14:02"},
		{"How the sign-in flow works now", 37, "◫ How the sign-in flow wor…", "14:02"},
		{"How the sign-in flow works now", 22, "◫ How the s…", "14:02"},
		{"How the sign-in flow works now", 21, "◫ How the sign-in flow works now", ""},
		{"Plan", 21, "◫ Plan", "14:02"},
		{"Plan", 5, "◫ Plan", ""},
	} {
		left, right := sideEdge(c.title, "14:02", c.w)
		if left != c.left || right != c.right {
			t.Errorf("%q in %d: %q and %q, want %q and %q", c.title, c.w, left, right, c.left, c.right)
		}
	}
	for title, want := range map[string]string{
		"How the sign-in flow works now": "╭ ◫ How the sign-in fl… ─ from the agent, 14:02 ╮",
		"サインインの流れの説明":                    "╭ ◫ サインインの流れの… ─ from the agent, 14:02 ╮",
	} {
		h := sideHarness(t)
		h.sideOpens(title, "text", 1)
		row := strings.Split(h.plain(), "\n")[0]
		if got := ansi.Cut(row, 151, 200); got != want || ansi.StringWidth(got) != 49 {
			t.Errorf("49 wide the edge is %q, want %q", got, want)
		}
	}
}
