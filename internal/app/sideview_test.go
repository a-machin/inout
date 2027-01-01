package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/side"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// sideText is a view with everything the window does to one: a heading,
// prose that wraps, and a diagram that's cut beside the session and whole
// over it.
const sideText = `## Sign-in

The browser asks the website for a session, and the website asks the provider.

` + "```" + `
┌─────────┐    ┌─────────┐    ┌──────────┐    ┌─────────┐
│ browser │───▶│ website │───▶│ provider │───▶│ account │
└─────────┘    └─────────┘    └──────────┘    └─────────┘
` + "```" + `

- The cookie is only for this site
- It ends after an hour
`

// sideWide is a code block of one line 200 wide, so it's cut at every width.
var sideWide = "```\n" + strings.Repeat("0123456789", 20) + "\n```\n\n"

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
	if len(last.Shown) != 1 || last.Shown[0] != (protocol.ShownTab{Tab: "a", Cols: 80, Rows: 47}) || last.Covered {
		t.Fatalf("the show is %+v, want a at 80×47 and not covered", last)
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
	h.wantSize("the list after it", "a", 80, 47)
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
	h.wantSize("the view closing", "a", 129, 47)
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
	h.wantSize("going to b", "b", 80, 47)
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
			h.wantSize("it ending", "a", 80, 47)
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
	h.wantSide("the same title in copy mode", "the second", true, true)
	h.sideOpens("Diagram", "the third", 3)
	h.wantSide("a new title in copy mode", "the third", true, true)
	h.wantNoShow("two replacements")
	if h.m.copy == nil || h.m.sideViewHidden("a") {
		t.Fatalf("the replacements ended copy mode, or it says one waits")
	}
	h.press("q")

	h.press("ctrl+x")
	h.srv.take()
	h.sideCloses()
	h.wantNoShow("a close held back")
	h.wantSide("a close held back", "the third", true, true)
	if h.m.copy == nil {
		t.Fatal("the view closing ended copy mode")
	}
	h.press("q")
	h.wantSize("copy mode ending", "a", 129, 47)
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
	h.wantSize("the resize", "a", 80, 47)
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
	h.wantSize("zooming out", "a", 81, 47)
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
	if !h.m.covered() || slices.Contains(h.m.looking(), "a") {
		t.Errorf("covered %v, looking at %v", h.m.covered(), h.m.looking())
	}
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
	wantFocus(t, h, BlockSide, "a key in the view")
	h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelDown})
	wantFocus(t, h, BlockTerminal, "the close")
	h.rests()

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
	h.press("a", "j", "enter", "R", "1", "ctrl+c", "ctrl+b", "ctrl+b")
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
	h.sideOpens("Plan", "the plan's text\n\n"+sideWide, 1)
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
	if st := h.m.sides["a"]; st.big || st.across != 3 {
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
	long := sideWide + strings.Repeat("a line\n\n", 100)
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
	if st := h.m.sides["a"]; st.top != 59-47 {
		t.Errorf("a shorter text is at row %d, want its last screen, %d", st.top, 59-47)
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
	h.wantSize("the view having closed meanwhile", "a", 129, 47)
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
	h.m.OpenFloat(&testTabFloat{tab: "b"})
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
	was := &st.lay.Lines[0]
	h.press("a", "b")
	h.plain()
	if &st.lay.Lines[0] != was {
		t.Error("typing in the session drew the view's text again")
	}
	h.resize(230, 50)
	h.plain()
	if &st.lay.Lines[0] == was {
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
		if head, mark := withSideMark("Top level › zsh", "How sign-in works", "", c.w); head+" "+mark != c.want {
			t.Errorf("%d wide it's %q %q, want %q", c.w, head, mark, c.want)
		}
	}
	if head, mark := withSideMark("zsh", "Plan", "^b v", 40); head != "zsh" || mark != "◫ Plan ^b v" {
		t.Errorf("with a key it's %q %q", head, mark)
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
		if h.m.sides["a"].big {
			t.Errorf("%+v: it's still bigger", c)
		}
		h.m.Focus(BlockSide)
		h.wantSide("in the view again", "the plan's text", true, c.w == 200)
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
			h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelDown})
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

// sideLines is n numbered lines, each drawn as it is.
func sideLines(n int) string {
	var b strings.Builder
	b.WriteString("```\n")
	for i := range n {
		b.WriteString("line " + strconv.Itoa(i) + "\n")
	}
	return b.String() + "```\n"
}

// inSide is a w×50 window with the keys in tab a's view, with what came
// before taken.
func inSide(t *testing.T, w int, text string) *harness {
	t.Helper()
	h := sideHarness(t)
	h.resize(w, 50)
	h.sideOpens("Plan", text, 1)
	h.press("ctrl+b", "v")
	wantFocus(t, h, BlockSide, "prefix v")
	h.srv.take()
	return h
}

// bar is the bottom bar's row.
func (h *harness) bar() string {
	rows := strings.Split(h.plain(), "\n")
	return rows[len(rows)-1]
}

func (h *harness) wantNotice(after, want string) {
	h.t.Helper()
	if h.m.notice != want {
		h.t.Fatalf("after %s the bottom bar says %q, want %q", after, h.m.notice, want)
	}
}

// Prefix v goes to the view from anywhere, and from it back to the session.
func TestSideKey(t *testing.T) {
	for _, w := range []int{200, 130, 100, 70} {
		for _, from := range []BlockID{BlockTerminal, BlockEverything, BlockProjects, BlockList, BlockSession} {
			h := sideHarness(t)
			h.resize(w, 50)
			h.sideOpens("Plan", "the plan's text", 1)
			if from != BlockTerminal && !h.m.focusable(from) {
				continue
			}
			h.m.Focus(from)
			h.press("ctrl+b", "v")
			wantFocus(t, h, BlockSide, "prefix v")
			h.wantSide("in the view", "the plan's text", true, w == 200)
			h.press("ctrl+b", "v")
			wantFocus(t, h, BlockTerminal, "prefix v in the view")
			h.wantSide("back", "the plan's text", w == 200, true)
		}
	}
}

func TestSideKeyWithNoView(t *testing.T) {
	const none, coming = "This session has no side view", "The side view is still on its way"
	h := sideHarness(t)
	h.press("ctrl+b", "v")
	h.wantNotice("prefix v", none)
	wantFocus(t, h, BlockTerminal, "prefix v with no view")
	h.press("ctrl+shift+left", "ctrl+b", "v")
	h.wantNotice("prefix v in column 2", none)
	wantFocus(t, h, BlockList, "prefix v with no view, in column 2")

	// Named by the tab list, with its text still to come.
	h.sideNames(map[string]protocol.SideInfo{"a": {Title: "Plan", Rev: 1}})
	h.press("ctrl+b", "v")
	h.wantNotice("prefix v", coming)
	wantFocus(t, h, BlockList, "prefix v before the text")
	x, y := at(t, h, "◫ Plan")
	h.clicked(x, y)
	h.wantNotice("a click on the title", coming)
	h.sideCame("a", "Plan", "the plan's text", 1)
	h.press("ctrl+b", "v")
	wantFocus(t, h, BlockSide, "prefix v after the text")

	// Another session's view isn't this one's.
	h.press("ctrl+b", "2", "ctrl+b", "v")
	h.wantNotice("prefix v on b", none)

	// A window with no room for a border has none for the view.
	h.press("ctrl+b", "1")
	h.resize(200, 2)
	h.press("ctrl+b", "v")
	h.wantNotice("prefix v in two rows", "The window is too small for the side view")
	wantFocus(t, h, BlockTerminal, "prefix v in two rows")
}

// A float closes and the view has the keys, as a focus key after the prefix
// closes one. With no view the float stays.
func TestSideKeyFromAFloatToday(t *testing.T) {
	h := sideHarness(t)
	h.m.OpenFloat(&testTabFloat{tab: "b", testFloat: testFloat{pass: map[string]bool{"ctrl+b": true}}})
	h.press("ctrl+b", "v")
	h.wantNotice("prefix v", "This session has no side view")
	if h.m.shell.float == nil {
		t.Fatal("the float closed with nowhere to go")
	}
	h.sideOpens("Plan", "the plan's text", 1)
	h.press("ctrl+b", "v")
	if h.m.shell.float != nil {
		t.Fatal("the float is still over the view")
	}
	wantFocus(t, h, BlockSide, "prefix v in a float")

	// From the view, with a float over it, it's the view that comes back.
	h.m.OpenFloat(&testTabFloat{tab: "b", testFloat: testFloat{pass: map[string]bool{"ctrl+b": true}}})
	h.press("ctrl+b", "v")
	wantFocus(t, h, BlockSide, "prefix v in a float over the view")
	if h.m.shell.float != nil {
		t.Fatal("the float is still over the view")
	}
}

// The session's title names the key while the view is hidden, as the settings
// have it, and nothing else in the window does.
func TestSideKeyInTheTitle(t *testing.T) {
	for _, c := range []struct {
		prefix string
		keys   map[string]string
		want   string
	}{
		{"ctrl+b", nil, "◫ Plan ^b v"},
		{"ctrl+a", nil, "◫ Plan ^a v"},
		{"ctrl+b", map[string]string{"side-view": "ctrl+shift+v"}, "◫ Plan ^⇧v"},
	} {
		s := testSettings(t)
		s.Prefix, s.Keys = c.prefix, c.keys
		h := start(t, s, 200, 50, lookTabs)
		h.sideOpens("Plan", "the plan's text", 1)
		if key := strings.TrimPrefix(c.want, "◫ Plan "); strings.Contains(h.plain(), key) {
			t.Errorf("%s shows beside a view that's on screen", key)
		}
		h.resize(130, 50)
		if _, y := at(t, h, c.want); y != 0 {
			t.Errorf("%q is on row %d", c.want, y)
		}
	}
}

// Every way back from the view leads to the session in one key, or to column 2
// when the view covers the session and there's a column 2.
func TestSideWaysBack(t *testing.T) {
	for _, c := range []struct {
		name      string
		w         int
		big, zoom bool
		left      BlockID // where ctrl+shift+h goes
	}{
		{"beside", 200, false, false, BlockTerminal},
		{"beside, bigger", 200, true, false, BlockList},
		{"no room", 130, false, false, BlockList},
		{"no room, bigger", 130, true, false, BlockList},
		{"on the rail", 100, false, false, BlockList},
		{"the terminal alone", 70, false, false, BlockList},
		{"zoomed", 200, false, true, BlockTerminal},
		{"zoomed, bigger", 200, true, true, BlockTerminal},
		{"zoomed, no room", 100, false, true, BlockTerminal},
	} {
		for _, k := range [][]string{{"esc"}, {"q"}, {"ctrl+b", "v"}, {"ctrl+shift+h"}, {"ctrl+b", "left"}} {
			t.Run(c.name+" "+strings.Join(k, " "), func(t *testing.T) {
				h := inSide(t, c.w, "the plan's text")
				h.m.sides["a"].big = c.big
				if c.zoom {
					h.press("ctrl+b", "z")
					wantFocus(t, h, BlockSide, "zooming")
				}
				h.press("j") // A has just typed in it
				h.press(k...)
				want := BlockTerminal
				if k[len(k)-1] == "ctrl+shift+h" || k[len(k)-1] == "left" {
					want = c.left
				}
				wantFocus(t, h, want, strings.Join(k, " "))
				if want != BlockTerminal {
					return
				}
				h.wantSide("back", "Top level › zsh", true, true)
				if h.m.sides["a"].big {
					t.Error("it's still bigger after going back")
				}
				h.srv.take()
				h.press("k")
				if got := typedTo(h.srv.take(), "a"); got != "k" {
					t.Errorf("the session got %q, want k", got)
				}
				// The next visit is beside the session again, with room for both.
				h.press("ctrl+b", "v")
				h.wantSide("in it again", "the plan's text", true, h.m.sideCanGrow())
			})
		}
	}
}

// A goes back as a close the agent asked for waits on the session being
// scrolled back: the view goes with A's own key, which stops nothing.
func TestSideBackAsItsCloseWaits(t *testing.T) {
	for _, k := range [][]string{{"esc"}, {"q"}, {"ctrl+shift+h"}, {"ctrl+b", "v"}} {
		h := inSide(t, 200, "the plan's text")
		h.press("j")
		h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelUp})
		h.sideCloses()
		wantFocus(t, h, BlockSide, "a close held back")
		h.press(k...)
		wantFocus(t, h, BlockTerminal, strings.Join(k, " "))
		h.srv.take()
		h.press("o", "k")
		if got := typedTo(h.srv.take(), "a"); got != "ok" {
			t.Errorf("after %v the session got %q, want ok (%q)", k, got, h.m.notice)
		}
	}
}

func TestSideBigger(t *testing.T) {
	h := inSide(t, 200, "the plan's text")
	h.press("z")
	wantFocus(t, h, BlockSide, "z")
	h.wantSide("bigger", "the plan's text", true, false)
	got := h.showsSent()
	if len(got) != 1 || !got[0].Covered || got[0].Shown[0].Cols != 80 {
		t.Errorf("z sent %+v, want one show, covered, the session still 80 wide", got)
	}
	// It's this session's own, and a z isn't half of a za.
	h.press("z")
	h.wantSide("smaller", "the plan's text", true, true)
	h.press("z", "a")
	h.wantSide("z then a", "the plan's text", true, false)
	h.press("z")

	// With no room beside the session z would change nothing.
	for _, big := range []bool{false, true} {
		h := inSide(t, 130, "the plan's text")
		h.m.sides["a"].big = big
		h.press("z")
		h.wantNotice("z with no room", "")
		if h.m.sides["a"].big != big {
			t.Error("z changed the size for when there's room")
		}
		if b := h.bar(); strings.Contains(b, "bigger") || strings.Contains(b, "smaller") {
			t.Errorf("the bar offers z: %q", b)
		}
	}
}

func TestSideScrolls(t *testing.T) {
	text := sideLines(200) // 48 rows show
	page := tea.KeyPressMsg{Code: tea.KeyPgDown}
	for _, c := range []struct {
		keys []string
		top  int
	}{
		{[]string{"j"}, 1}, {[]string{"j", "down", "k"}, 1}, {[]string{"k"}, 0}, {[]string{"1", "2", "j"}, 12},
		{[]string{"9", "j", "3", "up"}, 6}, {[]string{"ctrl+d"}, 23}, {[]string{"2", "ctrl+d", "ctrl+u"}, 23},
		{[]string{"G"}, 153}, {[]string{"G", "g", "g"}, 0}, {[]string{"end"}, 153}, {[]string{"end", "home"}, 0},
		{[]string{"9", "9", "9", "j"}, 153}, {[]string{"G", "j"}, 153}, {[]string{"ctrl+n", "ctrl+n", "ctrl+p"}, 1},
		{[]string{"j", "9", "2", "2", "3", "3", "7", "2", "0", "3", "6", "8", "5", "4", "7", "7", "5", "8", "0", "7", "j"}, 153},
	} {
		h := inSide(t, 200, text)
		h.press(c.keys...)
		h.plain()
		if got := h.m.sides["a"].top; got != c.top {
			t.Errorf("%v scrolled to %d, want %d", c.keys, got, c.top)
		}
		wantFocus(t, h, BlockSide, "scrolling")
	}
	h := inSide(t, 200, text)
	h.update(page)
	if got := h.m.sides["a"].top; got != 23 {
		t.Errorf("pgdown scrolled to %d, want 23", got)
	}
	h.wantSide("scrolled", "line 23 ", true, true)
	h.wantSide("scrolled", "line 22 ", false, true)

	// A text that fits doesn't scroll.
	h = inSide(t, 200, "short")
	h.press("j", "G", "ctrl+d")
	if st := h.m.sides["a"]; st.top != 0 {
		t.Errorf("a short text is at row %d", st.top)
	}
	// Nor does a window a row or two high go wrong.
	h = inSide(t, 200, text)
	h.resize(200, 4)
	h.press("ctrl+d", "ctrl+d", "ctrl+u")
	h.plain()
	if got := h.m.sides["a"].top; got != 1 {
		t.Errorf("in 2 rows or fewer it's at row %d, want 1", got)
	}
}

func TestSideSideways(t *testing.T) {
	// sideWide is 200 across, and the view 45 inside beside the session.
	for _, c := range []struct {
		keys   []string
		across int
	}{
		{[]string{"l"}, 4}, {[]string{"right", "l", "h"}, 4}, {[]string{"h"}, 0}, {[]string{"left"}, 0},
		{[]string{"3", "l"}, 12}, {[]string{"9", "9", "l"}, 155}, {[]string{"9", "9", "l", "h"}, 151},
	} {
		h := inSide(t, 200, sideWide)
		h.press(c.keys...)
		h.plain()
		if got := h.m.sides["a"].across; got != c.across {
			t.Errorf("%v went to %d across, want %d", c.keys, got, c.across)
		}
		wantFocus(t, h, BlockSide, "moving sideways")
	}
	h := inSide(t, 200, "prose that wraps "+strings.Repeat("word ", 50))
	h.press("l", "l")
	if got := h.m.sides["a"].across; got != 0 {
		t.Errorf("text that isn't cut went %d across", got)
	}
}

// A bigger window, or a refresh with less in it, brings the place back inside
// the text both ways, and the next key goes on from there.
func TestSideKeptInsideTheText(t *testing.T) {
	h := inSide(t, 200, sideWide+sideLines(200))
	h.press("G", "9", "9", "l")
	h.plain()
	st := h.m.sides["a"]
	top, across := st.top, st.across
	h.resize(260, 70)
	h.plain()
	if st.top != top-20 || st.across >= across {
		t.Errorf("in a bigger window it's at %d, %d, from %d, %d", st.top, st.across, top, across)
	}
	h.sideOpens("Plan", sideLines(80), 2)
	h.press("k")
	h.plain()
	if st := h.m.sides["a"]; st.top != 80-67-1 || st.across != 0 {
		t.Errorf("after a shorter refresh and k it's at %d, %d, want %d, 0", st.top, st.across, 80-67-1)
	}
}

// No printable key with the keys in the view sends anything but x's question,
// nor does one for another block's list do what it does there.
func TestSideKeysStay(t *testing.T) {
	for _, vim := range []bool{true, false} {
		for r := ' '; r <= '~'; r++ {
			s := testSettings(t)
			s.Vim = vim
			h := start(t, s, 200, 50, lookTabs)
			h.sideOpens("Plan", "the plan's text", 1)
			h.press("ctrl+shift+right")
			h.srv.take()
			k := string(r)
			if r == ' ' {
				k = "space"
			}
			h.press(k)
			for _, m := range h.srv.take() {
				if m.Type != protocol.TypeActive && m.Type != protocol.TypeShow {
					t.Errorf("%q (vim %v) sent %+v", k, vim, m)
				}
			}
			want, mode := BlockSide, modeTab
			switch k {
			case "q":
				want = BlockTerminal
			case "x":
				mode = modeConfirm
			}
			if h.m.FocusedBlock() != want || h.m.mode != mode || h.m.shell.float != nil || h.m.focused != "a" {
				t.Errorf("%q (vim %v) left the keys in %v, mode %v, on %s", k, vim, h.m.FocusedBlock(), h.m.mode, h.m.focused)
			}
		}
	}
	h := inSide(t, 200, "the plan's text")
	h.press("enter", "tab", "shift+tab", "backspace", "ctrl+c", "ctrl+w", "alt+b", "super+left")
	h.update(tea.PasteMsg{Content: "rm -rf"})
	if got := typedTo(h.srv.take(), "a"); got != "" {
		t.Errorf("the session got %q", got)
	}
	wantFocus(t, h, BlockSide, "keys with no meaning here")
}

func TestSideVimOff(t *testing.T) {
	s := testSettings(t)
	s.Vim = false
	h := start(t, s, 200, 50, lookTabs)
	h.sideOpens("Plan", sideWide+sideLines(200), 1)
	h.press("ctrl+b", "v")
	st := h.m.sides["a"]
	h.press("h", "j", "k", "l", "G", "3", "j")
	h.plain()
	if st.top != 0 || st.across != 0 {
		t.Errorf("letters moved it to %d, %d with vim off", st.top, st.across)
	}
	h.press("down", "down", "up", "right", "right", "left")
	h.plain()
	if st.top != 1 || st.across != 4 {
		t.Errorf("the arrows went to %d, %d, want 1, 4", st.top, st.across)
	}
	for _, want := range []string{"↑/↓ scroll", "← left", "→ right", "z bigger", "x close", "esc back"} {
		if b := h.bar(); !strings.Contains(b, want) {
			t.Errorf("the bar lacks %q: %q", want, b)
		}
	}
	h.press("z")
	if !st.big {
		t.Error("z did nothing")
	}
}

func TestSideCloseAsks(t *testing.T) {
	ask := func(t *testing.T) *harness {
		h := inSide(t, 200, "the plan's text")
		h.press("x")
		if h.m.mode != modeConfirm {
			t.Fatal("x didn't ask")
		}
		h.arm()
		return h
	}
	h := ask(t)
	at(t, h, `Close "Plan"?`)
	if got := boxText(h); got != "The agent can open it again.  y close   n / esc keep it" {
		t.Errorf("the question says %q", got)
	}
	h.srv.none(t, protocol.TypeSideClose)
	for _, no := range []string{"n", "esc"} {
		h := ask(t)
		h.press(no)
		h.srv.none(t, protocol.TypeSideClose)
		wantFocus(t, h, BlockSide, no)
		h.wantSide(no, "the plan's text", true, true)
		h.press("j")
		if got := typedTo(h.srv.take(), "a"); got != "" {
			t.Errorf("the session got %q after %s", got, no)
		}
	}
	h.press("y")
	if got := h.srv.last(t, protocol.TypeSideClose); got.Tab != "a" || got.Title != "Plan" {
		t.Errorf("y sent %+v", got)
	}
	h.srv.none(t, protocol.TypeClose)
	h.sideCloses()
	wantFocus(t, h, BlockTerminal, "closing it")
	h.srv.take()
	h.press("k")
	if got := typedTo(h.srv.take(), "a"); got != "k" {
		t.Errorf("after closing it the session got %q, want k", got)
	}

	// Gone by the time A answers, there's nothing to close.
	h = ask(t)
	h.sideCloses()
	h.rests()
	h.press("y")
	h.srv.none(t, protocol.TypeSideClose)
}

// The question is about the view A saw when they pressed x.
func TestSideReplacedWhileAsked(t *testing.T) {
	h := inSide(t, 200, "the plan's text")
	h.press("x")
	h.sideOpens("Diagram", "the diagram", 2)
	at(t, h, `Close "Plan"?`)
	h.arm()
	h.press("y")
	if got := h.srv.last(t, protocol.TypeSideClose); got.Tab != "a" || got.Title != "Plan" {
		t.Errorf("y sent %+v, want Plan", got)
	}
	h.wantSide("after y", "the diagram", true, true)
	wantFocus(t, h, BlockSide, "closing one that had been replaced")
}

// A long title is cut inside its quotes, at the width the window has now.
func TestSideCloseTitleFits(t *testing.T) {
	for _, title := range []string{strings.Repeat("sign-in ", 10), strings.Repeat("流れ", 40)} {
		for _, w := range []int{200, 130, 70, 40} {
			h := sideHarness(t)
			h.sideOpens(title, "text", 1)
			h.press("ctrl+b", "v", "x")
			h.resize(w, 30)
			box := h.m.confirmBox()
			top, _, _ := strings.Cut(ansi.Strip(box), "\n")
			tabW, _ := h.m.tabArea()
			if got := ansi.StringWidth(top); got > tabW {
				t.Errorf("at %d the box is %d wide, in %d", w, got, tabW)
			}
			if !strings.Contains(top, `Close "`) || !strings.Contains(top, `"? `) {
				t.Errorf("at %d the question is %q", w, top)
			}
		}
	}
}

// The close key after the prefix is the session's, in the view too.
func TestSidePrefixCloseIsTheSessions(t *testing.T) {
	h := sideHarness(t)
	h.press("ctrl+b", "2")
	h.sideNames(map[string]protocol.SideInfo{"b": {Title: "Plan", Rev: 1}})
	h.sideCame("b", "Plan", "b's plan", 1)
	h.press("ctrl+b", "v", "ctrl+b", "x")
	at(t, h, "Close stage 1 plan?")
	h.arm()
	h.press("y")
	if got := h.srv.last(t, protocol.TypeClose); got.Tab != "b" {
		t.Errorf("it closed %+v", got)
	}
	h.srv.none(t, protocol.TypeSideClose)
}

func TestSideMouse(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("Plan", sideLines(200), 1)
	st := h.m.sides["a"]
	wheel := func(x int, b tea.MouseButton) { h.t.Helper(); h.update(tea.MouseWheelMsg{X: x, Y: 10, Button: b}) }

	// The wheel scrolls what's under it, and the keys stay.
	wheel(170, tea.MouseWheelDown)
	if st.top != wheelstep.Lines() || h.m.scroll.on {
		t.Errorf("over the view the wheel went to row %d, the session scrolled %v", st.top, h.m.scroll.on)
	}
	wheel(170, tea.MouseWheelUp)
	wheel(170, tea.MouseWheelUp)
	if st.top != 0 {
		t.Errorf("wheeled past the top it's at %d", st.top)
	}
	wantFocus(t, h, BlockTerminal, "the wheel over the view")
	h.clicked(170, 10)
	wantFocus(t, h, BlockSide, "a click on the view")
	wheel(80, tea.MouseWheelUp)
	if !h.m.scroll.on || st.top != 0 {
		t.Errorf("over the session the wheel scrolled it %v, the view to %d", h.m.scroll.on, st.top)
	}
	wantFocus(t, h, BlockSide, "the wheel over the session")
	wheel(80, tea.MouseWheelDown)

	// A click there is never the session's, nor is a drag: one stays with
	// where it began.
	h.tracking("a", true)
	h.srv.take()
	h.update(click(170, 10))
	h.update(drag(80, 10))
	h.update(release(80, 10))
	wantFocus(t, h, BlockSide, "a drag from the view to the session")
	if got := h.mouseSent(); len(got) != 0 || h.m.copy != nil {
		t.Errorf("a drag from the view sent the session %+v, selecting %v", got, h.m.copy != nil)
	}
	h.update(click(80, 10))
	h.update(drag(170, 10))
	h.update(release(170, 10))
	wantFocus(t, h, BlockTerminal, "a drag from the session to the view")
	if got := h.mouseSent(); len(got) != 3 {
		t.Errorf("a drag from the session sent it %+v, want a press, a move and a release", got)
	}
	h.tracking("a", false)
	h.update(click(80, 10))
	h.update(drag(170, 12))
	if h.m.copy == nil || !h.m.copy.dragging {
		t.Error("a selection dragged over the view ended")
	}
	h.update(release(170, 12))
	wantFocus(t, h, BlockTerminal, "a selection dragged over the view")
}

// The view's title in the session's own is a button, and the rest of that
// title isn't.
func TestSideMarkIsAButton(t *testing.T) {
	for _, title := range []string{"Plan", "◫ in ◫ a title", strings.Repeat("流れ", 40)} {
		h := sideHarness(t)
		h.resize(130, 50)
		h.sideOpens(title, "the plan's text", 1)
		from, y := at(t, h, " ◫ ")
		from++
		to, _ := at(t, h, "^b v")
		to += ansi.StringWidth("^b v") - 1
		for _, c := range []struct {
			x    int
			want BlockID
		}{{from - 1, BlockTerminal}, {from, BlockSide}, {to, BlockSide}, {to + 1, BlockTerminal}} {
			h.m.Focus(BlockList)
			h.update(nil)
			h.clicked(c.x, y)
			wantFocus(t, h, c.want, "a click at "+strconv.Itoa(c.x)+" on "+title)
			h.m.Focus(BlockTerminal)
			h.update(nil)
		}
		h.update(tea.MouseClickMsg{X: from, Y: y, Button: tea.MouseRight})
		wantFocus(t, h, BlockTerminal, "a right click on the mark")
	}
	// One that waits for A to be done shows at once.
	h := sideHarness(t)
	h.sideOpens("Plan", "the plan's text", 1)
	h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelUp})
	h.sideOpens("Diagram", "the diagram", 2)
	h.clicked(at(t, h, "◫ Diagram"))
	wantFocus(t, h, BlockSide, "a click on one that waits")
	h.wantSide("after it", "the diagram", true, true)
}

func TestSideHints(t *testing.T) {
	h := inSide(t, 200, "the plan's text")
	if b := strings.TrimSpace(h.bar()); !strings.HasPrefix(b, "j/k scroll · x close · z bigger · esc back") {
		t.Errorf("the bar is %q", b)
	}
	r := h.m.mainSplit().Side
	for _, l := range strings.Split(h.plain(), "\n")[r.Y : r.Y+r.H] {
		for _, hint := range []string{"scroll", "bigger", "close", "back", "^b"} {
			if strings.Contains(ansi.Cut(l, r.X, r.X+r.W), hint) {
				t.Errorf("the view says %q: %q", hint, l)
			}
		}
	}
	h.press("z")
	if !strings.Contains(h.bar(), "z smaller") {
		t.Errorf("bigger, the bar is %q", h.bar())
	}

	// All of it by the mouse alone, going back included.
	h = inSide(t, 200, sideWide)
	if !strings.Contains(h.bar(), "j/k scroll · x close · z bigger · h left · l right · esc back") {
		t.Errorf("with a line cut off the bar is %q", h.bar())
	}
	st := h.m.sides["a"]
	h.clickHint("l right")
	h.clickHint("l right")
	h.clickHint("h left")
	if st.across != 4 {
		t.Errorf("right, right and left went to %d, want 4", st.across)
	}
	h.clickHint("z bigger")
	h.wantSide("z clicked", "0123456789", true, false)
	h.clickHint("z smaller")
	h.wantSide("z clicked again", "0123456789", true, true)
	h.clickHint("x close")
	at(t, h, `Close "Plan"?`)
	h.arm()
	h.clicked(75, 2)
	wantFocus(t, h, BlockSide, "a click outside the question")
	h.m.clickedAt = h.m.clickedAt.Add(-doubleClick) // not a double click
	h.clickHint("esc back")
	wantFocus(t, h, BlockTerminal, "back clicked")
}

// clickHint clicks the bottom bar's button that reads text.
func (h *harness) clickHint(text string) {
	h.t.Helper()
	before, _, ok := strings.Cut(h.bar(), text)
	if !ok {
		h.t.Fatalf("the bar has no %q: %q", text, h.bar())
	}
	h.m.barChanged = time.Time{} // the last click was long enough ago (barPress)
	h.clicked(ansi.StringWidth(before), h.m.h-1)
}

// What goes to another session does from the view too, and the keys go with
// it. The other direct keys work as they do from a column. The one before the
// first session is the notes, so it takes two to the last.
func TestSideDirectKeys(t *testing.T) {
	for _, c := range []struct {
		keys []string
		tab  string
	}{
		{[]string{"ctrl+shift+n"}, "b"}, {[]string{"ctrl+shift+p", "ctrl+shift+p"}, "d"}, {[]string{"ctrl+b", "n"}, "b"}, {[]string{"ctrl+b", "3"}, "c"},
	} {
		for _, big := range []bool{false, true} {
			h := inSide(t, 200, "the plan's text")
			h.m.sides["a"].big = big
			h.press("j")
			h.press(c.keys...)
			if h.m.focused != c.tab {
				t.Fatalf("%v went to %q, want %q", c.keys, h.m.focused, c.tab)
			}
			wantFocus(t, h, BlockTerminal, strings.Join(c.keys, " "))
			h.srv.take()
			h.press("k")
			if got := typedTo(h.srv.take(), c.tab); got != "k" {
				t.Errorf("after %v it got %q, want k", c.keys, got)
			}
		}
	}
	h := inSide(t, 200, "the plan's text")
	h.press("ctrl+shift+b")
	wantFocus(t, h, BlockList, "column 2's key")
	h.press("ctrl+b", "v", "ctrl+alt+p")
	if !h.m.paletteUp() {
		t.Error("the palette's key did nothing in the view")
	}
	h.press("ctrl+alt+p")
	if h.m.paletteUp() {
		t.Fatal("the palette's key didn't close it")
	}
	wantFocus(t, h, BlockSide, "closing the palette")
	h.press("ctrl+t")
	h.srv.last(t, protocol.TypeNew)
}

func TestSideCloseLooks(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("How sign-in works", sideText, 1)
	h.press("ctrl+b", "v", "x")
	golden(t, h, "side-close-200x50")
}

// scrolledSide is inSide with the session 12 lines back, by the wheel, and
// A's prompts above and below the rows that show.
func scrolledSide(t *testing.T, text string) (h *harness, top int) {
	t.Helper()
	h = inSide(t, 200, text)
	h.m.allTabs[0].Prompts = []int{20, 80, 95}
	for range 4 {
		h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelUp})
	}
	if !h.m.scrolledBack() || h.m.scroll.top != 88 {
		t.Fatalf("the session is at %d, scrolled back %v", h.m.scroll.top, h.m.scrolledBack())
	}
	wantFocus(t, h, BlockSide, "the wheel over the session")
	h.srv.take()
	return h, h.m.scroll.top
}

// No key in the view moves a session A has scrolled back to read beside it,
// [ and ] for its prompts included, and nor do the ones that go back to it.
func TestSideKeysKeepTheSessionsPlace(t *testing.T) {
	for _, keys := range [][]string{
		{"["}, {"]"}, {"j"}, {"k"}, {"G"}, {"g", "g"}, {"3", "l"}, {"ctrl+d"}, {"z"}, {"z", "z"}, {"a"}, {"enter"},
		{"ctrl+b", "!"}, {"ctrl+b", "ctrl+b"},
		{"esc"}, {"q"}, {"ctrl+b", "v"}, {"ctrl+shift+h"}, {"z", "ctrl+shift+h"},
	} {
		h, top := scrolledSide(t, sideWide+sideLines(200))
		h.press(keys...)
		if !h.m.scrolledBack() || h.m.scroll.top != top {
			t.Errorf("%v took the session from %d to %d, scrolled back %v", keys, top, h.m.scroll.top, h.m.scrolledBack())
		}
		if got := typedTo(h.srv.take(), "a"); got != "" {
			t.Errorf("%v sent the session %q", keys, got)
		}
	}
	// The answer to x's question doesn't either, when it's no.
	h, top := scrolledSide(t, "the plan's text")
	h.press("x")
	h.arm()
	h.press("n")
	if h.m.scroll.top != top {
		t.Errorf("x then n took the session to %d", h.m.scroll.top)
	}
	// Back in the session its own keys are as they were.
	h.press("esc", "]")
	if h.m.scroll.top != 95 {
		t.Errorf("] in the session went to %d, want 95", h.m.scroll.top)
	}
	h.press("o")
	if h.m.scrolledBack() || typedTo(h.srv.take(), "a") != "o" {
		t.Error("a key in the session didn't return it to its live screen")
	}
}

// Going to the view leaves a scrolled-back session where it was, however A goes
// there, and so does coming back. With no view the keys do what they did.
func TestSideGoingKeepsTheSessionsPlace(t *testing.T) {
	mark := func(h *harness) { x, y := at(h.t, h, "◫"); h.clicked(x, y) }
	for _, c := range []struct {
		name  string
		w     int
		there func(h *harness)
	}{
		{"prefix v", 200, func(h *harness) { h.press("ctrl+b", "v") }},
		{"the direct key", 200, func(h *harness) { h.press("ctrl+alt+v") }},
		{"move right", 200, func(h *harness) { h.press("ctrl+shift+l") }},
		{"move right, arrow", 200, func(h *harness) { h.press("ctrl+shift+right") }},
		{"prefix right", 200, func(h *harness) { h.press("ctrl+b", "right") }},
		{"a click", 200, func(h *harness) { h.clicked(190, 10) }},
		{"prefix v, no room", 100, func(h *harness) { h.press("ctrl+b", "v") }},
		{"a click on the mark", 100, mark},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := testSettings(t)
			s.Keys = map[string]string{"side-view": "ctrl+alt+v"}
			h := start(t, s, c.w, 50, lookTabs)
			h.sideScreen(80)
			h.sideOpens("Plan", "the plan's text", 1)
			for range 4 {
				h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelUp})
			}
			top := h.m.scroll.top
			if !h.m.scrolledBack() {
				t.Fatal("not scrolled back")
			}
			c.there(h)
			wantFocus(t, h, BlockSide, c.name)
			if !h.m.scrolledBack() || h.m.scroll.top != top {
				t.Fatalf("the session went from %d to %d, scrolled back %v", top, h.m.scroll.top, h.m.scrolledBack())
			}
			if got := topEdge(h); c.w == 200 && !strings.HasSuffix(got, " 12 lines back ╮") {
				t.Errorf("the session's title is %q", got)
			}
			h.press("esc")
			if !h.m.scrolledBack() || h.m.scroll.top != top {
				t.Error("coming back moved the session")
			}
			// With no view they return to the live screen, as any key does.
			h.sideCloses()
			if c.name == "a click" || c.name == "a click on the mark" {
				return
			}
			for range 4 {
				h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelUp})
			}
			h.press("a")
			for range 4 {
				h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelUp})
			}
			if !h.m.scrolledBack() || h.m.sideInfo("a") != nil || h.m.openSide() != nil {
				t.Fatal("it isn't scrolled back with no view")
			}
			c.there(h)
			if h.m.scrolledBack() {
				t.Error("with no view it stayed scrolled back")
			}
		})
	}
}

// The bar has the view's buttons while the session is scrolled back, and they
// work.
func TestSideHintsWhileTheSessionIsBack(t *testing.T) {
	h, top := scrolledSide(t, "the plan's text")
	if b := h.bar(); !strings.HasPrefix(b, "j/k scroll · x close · z bigger · esc back") || strings.Contains(b, "any key") {
		t.Errorf("the bar is %q", b)
	}
	h.clickHint("esc back")
	wantFocus(t, h, BlockTerminal, "back clicked")
	if !h.m.scrolledBack() || h.m.scroll.top != top {
		t.Error("the back button moved the session")
	}
	if b := h.bar(); !strings.Contains(b, "12 lines back · [ ] your prompts · any other key goes back down") {
		t.Errorf("in the session the bar is %q", b)
	}
}

// The agent closing the view waits while the session is scrolled back, however
// much A types in the view. One in its place doesn't, as the session keeps its
// size, nor does A closing it.
func TestSideChangesWhileTheSessionIsBack(t *testing.T) {
	h, top := scrolledSide(t, "the plan's text")
	h.sideOpens("Diagram", "the diagram", 2)
	h.wantSide("a new view", "the diagram", true, true)
	h.wantNoShow("a new view")
	h.sideCloses()
	h.press("j")
	h.wantSide("the agent closing it", "the diagram", true, true)
	h.wantNoShow("the agent closing it")
	wantFocus(t, h, BlockSide, "the agent closing it")
	if h.m.scroll.top != top {
		t.Error("the session moved")
	}

	h, _ = scrolledSide(t, "the plan's text")
	h.press("x")
	h.arm()
	h.press("y")
	h.sideCloses()
	h.wantSide("A closing it", "the plan's text", false, true)
	wantFocus(t, h, BlockTerminal, "A closing it")
	h.wantSize("A closing it", "a", 129, 47)

	// A saying yes once the agent has closed it has nothing to wait for either.
	h, _ = scrolledSide(t, "the plan's text")
	h.press("x")
	h.sideCloses()
	h.wantSide("the agent closing it first", "the plan's text", true, true)
	h.arm()
	h.press("y")
	h.wantSide("yes to one that has closed", "the plan's text", false, true)
	h.srv.none(t, protocol.TypeSideClose)
	h.press("o")
	if got := typedTo(h.srv.take(), "a"); got != "o" {
		t.Errorf("after A closed it the session got %q (%q)", got, h.m.notice)
	}

	// Closed and opened again, it's in place of what's drawn.
	h, top = scrolledSide(t, "the plan's text")
	h.sideCloses()
	h.sideOpens("Plan", "the plan again", 2)
	h.wantSide("closed and opened", "the plan again", true, true)
	h.wantNoShow("closed and opened")
	if h.m.scroll.top != top {
		t.Error("the session moved")
	}
}

// A's yes is about the view they asked to close. One that came in its place is
// the agent's, so when that goes it waits for the session, and stops what A is
// typing.
func TestSideCloseIsOnlyForTheOneAsked(t *testing.T) {
	yes := func(h *harness) { h.arm(); h.press("y") }
	for name, steps := range map[string]func(h *harness){
		"a new title before yes": func(h *harness) {
			h.press("x")
			h.sideOpens("Diagram", "the one left", 2)
			yes(h)
		},
		"a new title after yes": func(h *harness) {
			h.press("x")
			yes(h)
			h.sideOpens("Diagram", "the one left", 2)
		},
		"a new title listed after yes, its text later": func(h *harness) {
			h.press("x")
			yes(h)
			h.sideNames(map[string]protocol.SideInfo{"a": {Title: "Diagram", Rev: 2}})
			h.sideCame("a", "Diagram", "the one left", 2)
		},
		// The server sends the newest list only, so the close may never show.
		"the same title opened again, in one list": func(h *harness) {
			h.press("x")
			yes(h)
			h.sideOpens("Plan", "the one left", 2)
		},
	} {
		h, top := scrolledSide(t, "the plan's text")
		steps(h)
		h.wantSide(name, "the one left", true, true)
		h.press("j", "j")
		h.sideCloses()
		wantFocus(t, h, BlockSide, name+", then closed by the agent")
		if !h.m.scroll.on || h.m.scroll.top != top {
			t.Errorf("%s: the session lost its place", name)
		}
		// The session live again, the view goes.
		for range 4 {
			h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelDown})
		}
		wantFocus(t, h, BlockTerminal, name+", live again")

		// And the same with the session live all along.
		h = inSide(t, 200, "the plan's text")
		steps(h)
		h.press("j", "j")
		h.sideCloses()
		wantFocus(t, h, BlockTerminal, name+", closed by the agent")
		h.srv.take()
		h.press("j", "j")
		if got := typedTo(h.srv.take(), "a"); got != "" {
			t.Errorf("%s: the session got %q", name, got)
		}
	}

	// Once A's close has gone through, the same title again is a new view.
	h := inSide(t, 200, "the plan's text")
	h.press("x")
	yes(h)
	h.sideCloses()
	wantFocus(t, h, BlockTerminal, "A closing it")
	h.sideOpens("Plan", "the one left", 2)
	h.press("ctrl+b", "v", "j", "j")
	h.sideCloses()
	h.srv.take()
	h.press("j", "j")
	if got := typedTo(h.srv.take(), "a"); got != "" {
		t.Errorf("the same title after A's close: the session got %q", got)
	}
}

// The list can name the next view before its text comes. A's yes is still about
// the one they saw, so when the agent closes the next one, what A is typing
// stops and none of it reaches the session.
func TestSideCloseIsNotForTheOneListed(t *testing.T) {
	h := inSide(t, 200, "the plan's text")
	h.press("x")
	h.sideNames(map[string]protocol.SideInfo{"a": {Title: "Diagram", Rev: 2}})
	h.arm()
	h.press("y")
	h.sideCame("a", "Diagram", "the diagram", 2)
	h.wantSide("its text came", "the diagram", true, true)
	h.press("j", "j")
	h.sideCloses()
	wantFocus(t, h, BlockTerminal, "the agent closing it")
	h.srv.take()
	h.press("j", "j")
	if got := typedTo(h.srv.take(), "a"); got != "" {
		t.Errorf("the session got %q", got)
	}
}

// The agent refreshes the view as A says yes to closing it, and the server
// closes what it had by then. With the session scrolled back that waits, and
// the bar says so, once.
func TestSideCloseThatWaitsForCopyMode(t *testing.T) {
	const want = "The side view closes once you leave copy mode"
	h := inSide(t, 200, "the plan's text")
	h.press("x")
	h.arm()
	h.press("y")
	h.sideOpens("Plan", "the plan again", 2)
	h.m.Focus(BlockTerminal)
	h.press("ctrl+x")
	h.sideCloses()
	h.wantNotice("the close", want)
	if b := h.bar(); !strings.Contains(b, want) {
		t.Errorf("the bar is %q", b)
	}
	h.resize(90, 50)
	h.m.startCopy()
	h.m.notice = want
	if b := h.bar(); !strings.Contains(b, want) {
		t.Errorf("90 columns wide the bar is %q", b)
	}
	h.press("q")
	h.wantSide("out of copy mode", "the plan again", false, true)
}

func TestSideCloseThatWaitsSaysSo(t *testing.T) {
	const want = "The side view closes once you scroll back down"
	h, _ := scrolledSide(t, "the plan's text")
	h.press("x")
	h.arm()
	h.press("y")
	h.sideOpens("Plan", "the plan again", 2)
	h.wantNotice("the refresh", "")
	h.sideCloses()
	h.wantSide("closed", "the plan again", true, true)
	h.wantNotice("the close", want)
	if b := h.bar(); !strings.Contains(b, want) {
		t.Errorf("the bar is %q", b)
	}
	h.press("j")
	h.wantNotice("a key", "")
	for range 4 {
		h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelDown})
	}
	h.wantSide("live again", "the plan again", false, true)

	// The agent closing one A hasn't asked about says nothing, as before.
	h, _ = scrolledSide(t, "the plan's text")
	h.sideCloses()
	h.wantNotice("the agent's close", "")
	h, _ = scrolledSide(t, "the plan's text")
	h.press("x")
	h.arm()
	h.press("y")
	h.sideOpens("Diagram", "the diagram", 2)
	h.sideCloses()
	h.wantNotice("the agent closing another", "")
}

// topEdge is the top border of the session's box.
func topEdge(h *harness) string {
	r := h.m.mainSplit().Term
	return ansi.Cut(strings.Split(h.plain(), "\n")[r.Y], r.X, r.X+r.W)
}

// The session's title says it's scrolled back while the keys are elsewhere,
// as the bottom bar, which says it otherwise, has that place's hints.
func TestSessionTitleSaysItsScrolledBack(t *testing.T) {
	h, _ := scrolledSide(t, "the plan's text")
	if got := topEdge(h); !strings.HasSuffix(got, " 12 lines back ╮") {
		t.Errorf("in the view the title is %q", got)
	}
	h.update(tea.MouseWheelMsg{X: 80, Y: 10, Button: tea.MouseWheelDown})
	if got := topEdge(h); !strings.HasSuffix(got, " 9 lines back ╮") {
		t.Errorf("less far back the title is %q", got)
	}
	h.press("esc")
	if got := topEdge(h); !strings.HasSuffix(got, " "+termFocusNote+" ╮") || strings.Contains(got, "back") {
		t.Errorf("in the session the title is %q", got)
	}
	h.m.Focus(BlockList)
	if got := topEdge(h); !strings.HasSuffix(got, " 9 lines back ╮") {
		t.Errorf("in column 2 the title is %q", got)
	}
	h.m.Focus(BlockTerminal)
	h.press("o")
	h.m.Focus(BlockSide)
	if got := topEdge(h); strings.Contains(got, "back") {
		t.Errorf("live, the title is %q", got)
	}
	h.wantSide("live", "the plan's text", true, true)

	// With a hidden view named there too, the titles give way to it.
	for _, w := range []int{122, 60, 40} {
		h := sideHarness(t)
		h.sideOpens("The whole plan for the side view", "the plan's text", 1)
		h.resize(w, 50)
		h.update(tea.MouseWheelMsg{X: w - 10, Y: 10, Button: tea.MouseWheelUp})
		h.m.Focus(BlockList)
		h.update(nil)
		got := topEdge(h)
		if h.m.shellLayout().Over != 0 {
			got = strings.Split(ansi.Strip(h.m.frame()), "\n")[0]
		}
		if !strings.HasSuffix(got, " 3 lines back ╮") || !strings.Contains(got, "◫") || !strings.Contains(got, "^b v") {
			t.Errorf("%d wide, the title is %q", w, got)
		}
	}
	// A view over the session leaves nothing to say it about, in column 2 too.
	h, _ = scrolledSide(t, "the plan's text")
	h.press("z")
	h.m.Focus(BlockList)
	h.update(nil)
	h.wantSide("column 2, the session covered", "the plan's text", true, false)
	if !h.m.scrolledBack() || strings.Contains(h.plain(), "lines back") {
		t.Errorf("with the session covered the window says it's scrolled back:\n%s", h.plain())
	}
	// The mark is still the button where it's drawn.
	h = sideHarness(t)
	h.sideOpens("The whole plan for the side view", "the plan's text", 1)
	h.resize(122, 50)
	h.update(tea.MouseWheelMsg{X: 100, Y: 10, Button: tea.MouseWheelUp})
	h.m.Focus(BlockList)
	x, y := at(t, h, "^b v")
	h.clicked(x+3, y)
	wantFocus(t, h, BlockSide, "a click on the end of the mark")
}

// A view made bigger is that size while A is in it, or in a column it can
// still be seen from. Back in the session it's beside it again.
func TestSideBiggerUntilABack(t *testing.T) {
	for name, back := range map[string]func(h *harness){
		"esc": func(h *harness) { h.press("esc") }, "prefix v": func(h *harness) { h.press("ctrl+b", "v") },
		"the button":      func(h *harness) { h.clickHint("esc back") },
		"another session": func(h *harness) { h.press("ctrl+b", "2", "ctrl+b", "1") },
	} {
		h := inSide(t, 200, "the plan's text")
		h.press("z")
		h.press("ctrl+shift+h")
		wantFocus(t, h, BlockList, "left of a view that's bigger")
		h.wantSide("from column 2", "the plan's text", true, false)
		h.press("ctrl+shift+l")
		wantFocus(t, h, BlockSide, "right of column 2")
		h.wantSide("back from column 2", "the plan's text", true, false)
		back(h)
		wantFocus(t, h, BlockTerminal, name)
		h.wantSide(name, "the plan's text", true, true)
		h.clicked(170, 10)
		wantFocus(t, h, BlockSide, "a click on it after "+name)
		h.wantSide("clicked after "+name, "the plan's text", true, true)
		h.clicked(80, 10)
		wantFocus(t, h, BlockTerminal, "a click on the session")
		h.sideOpens("Diagram", "the diagram", 2)
		h.clicked(170, 10)
		h.wantSide("a new one clicked after "+name, "the diagram", true, true)
	}
}

// The way back by mouse is whole on the bar at every width, however wide the
// text is.
func TestSideBackButtonAtEveryWidth(t *testing.T) {
	for _, w := range []int{40, 122, 130, 200} {
		h := sideHarness(t)
		h.resize(w, 50)
		h.update(tea.MouseWheelMsg{X: w - 20, Y: 10, Button: tea.MouseWheelUp}) // so it's hidden at 200 too
		h.sideOpens("Plan", sideWide, 1)
		h.clicked(at(t, h, "◫"))
		wantFocus(t, h, BlockSide, "a click on the mark at "+strconv.Itoa(w))
		h.wantSide("shown", "0123456789", true, w == 200)
		h.clickHint("esc back")
		wantFocus(t, h, BlockTerminal, "back clicked at "+strconv.Itoa(w))
		h.wantSide("back", "Top level › zsh", true, true)
	}
}

// mouseSeen is the view's block, noting what the mouse did in it.
type mouseSeen struct {
	sideBlock
	kinds *[]BlockMouseKind
}

func (b mouseSeen) Mouse(m *Model, e BlockMouse) tea.Cmd {
	*b.kinds = append(*b.kinds, e.Kind)
	return nil
}

// Over the session, the view has all of a press and what follows it, whether
// or not the session's program would take the mouse at the same cells.
func TestSideMouseOverTheSession(t *testing.T) {
	for _, w := range []int{200, 130} {
		for _, tracks := range []bool{true, false} {
			h := inSide(t, w, "the plan's text")
			h.m.sides["a"].big = true
			h.tracking("a", tracks)
			h.srv.take()
			var kinds []BlockMouseKind
			h.m.shell.stand = map[BlockID]Block{BlockSide: mouseSeen{kinds: &kinds}}
			for _, steps := range [][]tea.Msg{
				{click(100, 10), release(100, 10)},
				{click(100, 10), drag(105, 12), release(105, 12)},
				{click(100, 10), drag(20, 12), release(20, 12)}, // out over a column
			} {
				kinds = nil
				for _, msg := range steps {
					h.update(msg)
					if h.m.copy != nil || h.m.progPress != nil {
						t.Errorf("at %d, tracking %v, %T went to the session under it", w, tracks, msg)
					}
				}
				want := []BlockMouseKind{MousePress, MouseMotion, MouseRelease}
				if len(steps) == 2 {
					want = []BlockMouseKind{MousePress, MouseRelease}
				}
				if !slices.Equal(kinds, want) {
					t.Errorf("at %d, tracking %v, the view saw %v, want %v", w, tracks, kinds, want)
				}
			}
			if got := h.mouseSent(); len(got) != 0 {
				t.Errorf("at %d, tracking %v, the session got %+v", w, tracks, got)
			}
			wantFocus(t, h, BlockSide, "the mouse in the view")
		}
	}
}

// sessionOnScreen is the rows in the session's box, without colours. The box's
// title is left out, as it says where the keys go.
func sessionOnScreen(h *harness) string {
	r := h.m.mainSplit().Term
	var rows []string
	for _, l := range strings.Split(h.plain(), "\n")[r.Y+1 : r.Y+r.H-1] {
		rows = append(rows, ansi.Cut(l, r.X, r.X+r.W))
	}
	return strings.Join(rows, "\n")
}

// The mouse in the view leaves a scrolled-back session where it is, as the
// keys do, whichever had the keys before. So do the view's buttons.
func TestSideMouseKeepsTheSessionsPlace(t *testing.T) {
	for name, do := range map[string]func(h *harness){
		"a click":         func(h *harness) { h.clicked(170, 10) },
		"a right click":   func(h *harness) { h.update(tea.MouseClickMsg{X: 170, Y: 10, Button: tea.MouseRight}) },
		"a click on top":  func(h *harness) { h.clicked(170, h.m.mainSplit().Side.Y) },
		"a click, prefix": func(h *harness) { h.press("ctrl+b"); h.clicked(170, 10); h.clicked(170, 10) }, // the first only closes the menu
		"a drag": func(h *harness) {
			h.update(click(170, 10))
			h.update(drag(175, 14))
			h.update(release(175, 14))
		},
		"a drag out over the session": func(h *harness) {
			h.update(click(170, 10))
			h.update(drag(80, 14))
			h.update(release(80, 14))
		},
		"the wheel": func(h *harness) {
			h.update(tea.MouseWheelMsg{X: 170, Y: 10, Button: tea.MouseWheelDown})
			h.clicked(170, 10)
		},
		"its buttons": func(h *harness) {
			h.clicked(170, 10)
			h.clickHint("j/k scroll")
			h.clickHint("l right")
			h.clickHint("h left")
			h.clickHint("z bigger")
			h.clicked(100, 10) // over the session now
			h.clickHint("z smaller")
		},
	} {
		for _, from := range []BlockID{BlockSide, BlockTerminal, BlockList} {
			h, top := scrolledSide(t, sideWide+sideLines(200))
			h.m.Focus(from)
			h.update(nil)
			h.srv.take()
			before, size := sessionOnScreen(h), h.m.sentShown[0]
			do(h)
			when := name + " from " + strconv.Itoa(int(from))
			wantFocus(t, h, BlockSide, when)
			if h.m.mode != modeTab {
				t.Errorf("%s: the mode is %v", when, h.m.mode)
			}
			if !h.m.scrolledBack() || h.m.scroll.top != top {
				t.Errorf("%s took the session from %d to %d, scrolled back %v", when, top, h.m.scroll.top, h.m.scrolledBack())
			}
			if got := sessionOnScreen(h); got != before {
				t.Errorf("%s moved the session's rows:\n%s\nwant:\n%s", when, got, before)
			}
			if name != "its buttons" {
				h.wantNoShow(when)
				continue
			}
			// Bigger, then smaller, says the session is covered, then not, at
			// the size it has.
			shows := h.showsSent()
			if len(shows) != 2 || !shows[0].Covered || shows[1].Covered {
				t.Fatalf("%s sent the shows %+v", when, shows)
			}
			for _, s := range shows {
				if !slices.Equal(s.Shown, h.m.sentShown) || s.Shown[0].Cols != size.Cols || s.Shown[0].Rows != size.Rows {
					t.Errorf("%s changed the session's size: %+v", when, s.Shown)
				}
			}
		}
	}
	// Anywhere else a click goes to the live screen, as it did.
	for name, x := range map[string]int{"column 2": 35, "the session": 80} {
		h, _ := scrolledSide(t, "the plan's text")
		h.clicked(x, 10)
		if h.m.scrolledBack() {
			t.Errorf("a click in %s left the session scrolled back", name)
		}
	}
}

// A press in the view ends copy mode. The session stays on the lines A was
// reading, or is live again when those are its live screen.
func TestSidePressEndsCopyMode(t *testing.T) {
	h, top := scrolledSide(t, "the plan's text")
	h.press("esc")
	h.m.startCopy()
	h.update(nil)
	h.press("v", "k", "k")
	if h.m.mode != modeCopy || h.m.scroll.top != top {
		t.Fatalf("copy mode is %v, at %d", h.m.mode, h.m.scroll.top)
	}
	h.srv.take()
	h.clicked(170, 10)
	wantFocus(t, h, BlockSide, "a click from copy mode")
	if h.m.copy != nil || h.m.mode != modeTab {
		t.Error("copy mode is still on")
	}
	if !h.m.scrolledBack() || h.m.scroll.top != top {
		t.Errorf("the session went from %d to %d, scrolled back %v", top, h.m.scroll.top, h.m.scrolledBack())
	}
	h.wantNoShow("a click from copy mode")

	h = inSide(t, 200, "the plan's text")
	h.press("esc")
	h.m.startCopy()
	h.update(nil)
	h.srv.take()
	h.clicked(170, 10)
	wantFocus(t, h, BlockSide, "a click from copy mode on the live screen")
	if h.m.offLive() || h.m.mode != modeTab {
		t.Error("the session isn't live")
	}
	h.wantNoShow("a click from copy mode on the live screen")
	// So what the agent does shows again.
	h.sideOpens("Diagram", "the diagram", 2)
	h.wantSide("a new view", "the diagram", true, true)
}

// floatSide names a side view on tab id in listWindow's list and has its text
// come. With no title the list has none.
func floatSide(h *harness, id, title string) {
	h.t.Helper()
	tabs := slices.Clone(listTabs)
	if title != "" {
		tabs[tabIndex(tabs, id)].Side = &protocol.SideInfo{Title: title, Rev: 1}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pa"})
	if title != "" {
		h.sideCame(id, title, "the plan's text", 1)
	}
}

// With a harness in a float, prefix v goes to that harness in the main area
// with its view, never to the view of the session under the float.
func TestSideKeyFromAFloat(t *testing.T) {
	for _, wide := range []bool{true, false} {
		h := listWindow(t, "a1")
		if !wide {
			h.resize(120, 40)
		}
		h.press(`ctrl+\`)
		wantScope(t, h, "the project's key", ProjectFloat, "harness")

		floatSide(h, "a1", "Under it")
		h.press("ctrl+b", "v")
		h.wantNotice("prefix v with no view", "This harness has no side view")
		wantScope(t, h, "prefix v with no view", ProjectFloat, "harness")

		floatSide(h, "am", "Plan")
		h.srv.take()
		h.press("ctrl+b", "v")
		wantNone(t, h, "prefix v")
		if h.m.focused != "am" {
			t.Fatalf("the open tab is %q, want the harness", h.m.focused)
		}
		wantFocus(t, h, BlockSide, "prefix v")
		if got := h.plain(); !strings.Contains(got, "the plan's text") {
			t.Fatalf("the harness's view isn't drawn:\n%s", got)
		}
		h.press("j", "x")
		if got := typedTo(h.srv.take(), "am"); got != "" {
			t.Fatalf("the harness got %q, want nothing", got)
		}
	}
}

// A view that has been named but hasn't come leaves A on the harness in the
// main area, which says so.
func TestSideKeyFromAFloatBeforeTheText(t *testing.T) {
	h := listWindow(t, "a1")
	h.press(`ctrl+\`)
	tabs := slices.Clone(listTabs)
	tabs[tabIndex(tabs, "am")].Side = &protocol.SideInfo{Title: "Plan", Rev: 1}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pa"})
	h.press("ctrl+b", "v")
	h.wantNotice("prefix v before the text", "The side view is still on its way")
	wantNone(t, h, "prefix v before the text")
	wantFocus(t, h, BlockTerminal, "prefix v before the text")
}

// The float's title names its harness's view and the key to it, and the
// bottom bar has a button for it. Its other tabs and the session under it
// have no say.
func TestSideMarkOnAFloatsHarness(t *testing.T) {
	addPages(t, ProjectFloat, "one")
	h := listWindow(t, "a1")
	h.press(`ctrl+\`)
	floatSide(h, "a1", "Under it")
	if got := scopeTitle(h); strings.Contains(got, "◫") {
		t.Fatalf("the title has the mark for the session under it: %s", got)
	}
	floatSide(h, "am", "Plan")
	if got := scopeTitle(h); !strings.Contains(got, "Project harness ◫ Plan ^b v") {
		t.Fatalf("the title is %s", got)
	}
	var hint *Hint
	for _, x := range h.m.openScope().Hints(h.m) {
		if x.Action == keys.SideView {
			hint = &x
		}
	}
	if hint == nil || hint.Label != "side view" {
		t.Fatalf("the bottom bar has no button for the view: %+v", h.m.openScope().Hints(h.m))
	}
	floatSide(h, "am", strings.Repeat("long ", 60))
	if got := scopeTitle(h); !strings.Contains(got, "◫") || !strings.Contains(got, "^b v") {
		t.Fatalf("a long name pushed the mark or key out: %s", got)
	}
	h.m.OpenScope(ProjectFloat, "one")
	if got := scopeTitle(h); strings.Contains(got, "◫") {
		t.Fatalf("another tab of the float has the mark: %s", got)
	}
}

// A session whose side view isn't on screen has ◫ on its row, before its
// badges, which keep their colours.
func TestSideMarkOnTheRow(t *testing.T) {
	row := func(h *harness, name string) string {
		for _, r := range h.m.shell.list.rows(h.m) {
			if r.Kind == lrSession && strings.Contains(r.Left, name) {
				return r.Right
			}
		}
		t.Fatalf("no row %q", name)
		return ""
	}
	h := sideHarness(t)
	h.sideOpens("Plan", "the plan's text", 1)
	if got := row(h, "zsh"); strings.Contains(got, "◫") {
		t.Errorf("the view is on screen and its row says %q", got)
	}
	h.resize(130, 50)
	if got := row(h, "zsh"); !strings.HasPrefix(got, "◫") {
		t.Errorf("with no room for the view its row says %q", got)
	}
	h.resize(200, 50)
	h.press("ctrl+b", "2")
	if got := row(h, "zsh"); !strings.HasPrefix(got, "◫") {
		t.Errorf("from another session its row says %q", got)
	}
	if got := row(h, "stage 1 plan"); strings.Contains(got, "◫") {
		t.Errorf("a session with no view says %q", got)
	}
	for i := range h.m.allTabs {
		if h.m.allTabs[i].ID == "a" {
			h.m.allTabs[i].Decorations = []protocol.Decoration{{Slot: "tab.badge", Text: "◆2", Style: "accent"}}
		}
	}
	if got := row(h, "zsh"); !strings.HasPrefix(got, "◫ ◆2") {
		t.Errorf("with a badge its row says %q", got)
	}
	r := listRow{Kind: lrSession, Group: "sessions", Tab: "a", Right: "◫ ◆2"}
	badge := lipgloss.NewStyle().Foreground(h.m.decorationColour("accent")).Render("◆2")
	if got := h.m.listRight(r, lipgloss.NewStyle()); !strings.Contains(got, badge) {
		t.Errorf("the badge lost its colour: %q", got)
	}
}

// Column 2 has the fixed tabs in the order the project float does.
func TestFixedRowsInTheFloatsOrder(t *testing.T) {
	h := listWindow(t, "a1")
	var rows, float []string
	for _, r := range h.m.shell.list.rows(h.m) {
		if w := fixedRow(r.Kind); w != "" {
			rows = append(rows, w)
		}
	}
	for _, p := range permanentTabs[ProjectFloat] {
		float = append(float, p.Name)
	}
	if !slices.Equal(rows, float) {
		t.Errorf("column 2 has %v, the project float %v", rows, float)
	}
}
