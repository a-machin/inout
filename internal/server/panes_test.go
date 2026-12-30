package server

import (
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// showPanes shows on at 60x20 with the keys, and others as panes at 40x10.
func (c *testClient) showPanes(on string, others ...string) {
	c.t.Helper()
	shown := []protocol.ShownTab{{Tab: on, Cols: 60, Rows: 20}}
	for _, id := range others {
		shown = append(shown, protocol.ShownTab{Tab: id, Cols: 40, Rows: 10, Pane: true})
	}
	c.send(protocol.Message{Type: protocol.TypeShow, Shown: shown, Focused: on, Input: true})
	c.took()
}

func TestGotoAPaneKeepsItsSize(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	c.showPanes(ids["b1"], ids["a2"])
	window(srv).goTo(ids["a2"])
	c.focusedOn(ids["a2"])
	wantOn(t, srv, "after a goto to the other pane", ids["a2"], 40, 10, "ab-616")
}

func TestGotoOutsideThePanesTakesTheSizeOfTheOneWithTheKeys(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	c.showPanes(ids["b1"], ids["a2"])
	window(srv).goTo(ids["b2"])
	c.focusedOn(ids["b2"])
	wantOn(t, srv, "after a goto outside", ids["b2"], 60, 20, "ab-700")
}

// b2 is the next of its project, and where the window would go with no panes.
func TestClosingThePaneWithTheKeysGoesToTheNextPane(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.showPanes(ids["b1"], ids["a2"], ids["top"])
	ts.Close(ids["b1"])
	c.focusedOn(ids["a2"])
	eventually(t, 5*time.Second, "the window to be in the pane's project", func() bool { return window(srv).projectNow() == "ab-616" })
	wantOn(t, srv, "after its tab closed", ids["a2"], 40, 10, "ab-616")
}

// showFilled shows on at 60x20 with hidden panes behind it, each to be 40x10.
func (c *testClient) showFilled(on string, hidden ...string) {
	c.t.Helper()
	m := protocol.Message{Type: protocol.TypeShow, Shown: []protocol.ShownTab{{Tab: on, Cols: 60, Rows: 20}}, Focused: on, Input: true}
	for _, id := range hidden {
		m.HiddenPanes = append(m.HiddenPanes, protocol.ShownTab{Tab: id, Cols: 40, Rows: 10, Pane: true})
	}
	c.send(m)
	c.took()
}

// b2 is the next of its project, and where the window would go with no split.
func TestClosingThePaneThatFillsThePanelGoesToAnotherOfItsSplit(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.showFilled(ids["b1"], ids["top"], ids["a2"])
	ts.Close(ids["top"])
	eventually(t, 5*time.Second, "the first hidden pane to go", func() bool { return ts.Get(ids["top"]) == nil })
	ts.Close(ids["b1"])
	c.focusedOn(ids["a2"])
	eventually(t, 5*time.Second, "the window to be in the pane's project", func() bool { return window(srv).projectNow() == "ab-616" })
	wantOn(t, srv, "after its tab closed", ids["a2"], 40, 10, "ab-616")
}

// What it hid is that tab's: gone somewhere else, the next in the list is next.
func TestHiddenPanesAreOnlyForTheTabThatHidThem(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.showFilled(ids["main"], ids["top"])
	window(srv).goTo(ids["b1"])
	c.focusedOn(ids["b1"])
	ts.Close(ids["b1"])
	c.focusedOn(ids["b2"])
}

func TestClosingAPanePassesOverOneThatHasGone(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	c.showPanes(ids["b1"], ids["a2"], ids["top"])
	ts.Close(ids["a2"])
	eventually(t, 5*time.Second, "the first pane to go", func() bool { return ts.Get(ids["a2"]) == nil })
	ts.Close(ids["b1"])
	c.focusedOn(ids["top"])
}

// The same panes at the same sizes, with the keys in the other one.
func TestSwitchingPanesSendsNoFullScreen(t *testing.T) {
	_, _, ids, c := projectWindow(t)
	show := func(on, other string) {
		c.send(protocol.Message{Type: protocol.TypeShow, Focused: on, Input: true, Shown: []protocol.ShownTab{
			{Tab: on, Cols: 60, Rows: 20}, {Tab: other, Cols: 60, Rows: 20, Pane: true}}})
	}
	show(ids["b1"], ids["b2"])
	got := map[string]bool{}
	c.next("both screens", func(m protocol.Message) bool {
		if m.Type == protocol.TypeScreen && m.Rows == 20 {
			got[m.Tab] = true
		}
		return got[ids["b1"]] && got[ids["b2"]]
	})
	c.took()
	show(ids["b2"], ids["b1"])
	time.Sleep(100 * time.Millisecond) // answers go ahead of screens, which wait their turn
	c.send(protocol.Message{Type: protocol.TypeNotifications, ID: "after"})
	c.next("an answer", func(m protocol.Message) bool {
		if m.Type == protocol.TypeScreen && m.Full {
			t.Errorf("a full screen of %q came as the keys moved", m.Tab)
		}
		return m.Type == protocol.TypeNotifications && m.ID == "after"
	})
}

func TestPanesUnderAPageAreNotInView(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	show := func(hidden bool) {
		c.send(protocol.Message{Type: protocol.TypeShow, Focused: ids["harness"], Input: true, Shown: []protocol.ShownTab{
			{Tab: ids["b1"], Cols: 60, Rows: 20, Hidden: hidden}, {Tab: ids["harness"], Cols: 50, Rows: 15},
			{Tab: ids["a2"], Cols: 60, Rows: 20, Hidden: hidden, Pane: true}}})
		c.took()
	}
	for _, hidden := range []bool{false, true} {
		show(hidden)
		for tab, want := range map[string]bool{"b1": !hidden, "a2": !hidden, "harness": true} {
			if got := srv.shownInWindow(ids[tab]); got != want {
				t.Errorf("under a page %v: %s in view %v, want %v", hidden, tab, got, want)
			}
		}
	}
}

// The window sends no show as it goes to a project with no tabs.
func TestLeavingForAnEmptyProjectLeavesThePanes(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	c.showPanes(ids["b1"], ids["a2"])
	window(srv).leaveTab("empty")
	for _, id := range []string{"b1", "a2"} {
		if srv.shownInWindow(ids[id]) {
			t.Errorf("%s still counts as in view", id)
		}
	}
}

// The window went on to a tab outside its split, which closes before the window
// has said what it shows now: the next tab is that one's neighbour, not a pane.
func TestClosingATabAfterAGotoOutOfTheSplit(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.showPanes(ids["a2"], ids["top"])
	window(srv).goTo(ids["b2"])
	c.focusedOn(ids["b2"])
	ts.Close(ids["b2"])
	c.focusedOn(ids["b1"])
}

// A goto to a pane which closes at once: the one the user was on is still on screen.
func TestClosingAPaneJustAfterAGotoToIt(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.showPanes(ids["a2"], ids["b1"])
	window(srv).goTo(ids["b1"])
	c.focusedOn(ids["b1"])
	ts.Close(ids["b1"])
	c.focusedOn(ids["a2"])
}

// A float over the split closes, then the pane under it before the window has
// said what it shows: the next is the split's other pane, not a neighbour.
func TestClosingAPaneJustAfterTheFloatOverIt(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.send(protocol.Message{Type: protocol.TypeShow, Focused: ids["top"], Input: true, Shown: []protocol.ShownTab{
		{Tab: ids["b1"], Cols: 60, Rows: 20}, {Tab: ids["top"], Cols: 50, Rows: 15},
		{Tab: ids["a2"], Cols: 40, Rows: 10, Pane: true}}})
	c.took()
	ts.Close(ids["top"])
	c.focusedOn(ids["b1"])
	ts.Close(ids["b1"])
	c.focusedOn(ids["a2"])
	eventually(t, 5*time.Second, "the window to be in the pane's project", func() bool { return window(srv).projectNow() == "ab-616" })
	wantOn(t, srv, "after both closed", ids["a2"], 40, 10, "ab-616")
}

// The tab under a float closes, then the float, before the window has said what
// it shows: the next is the split's other pane.
func TestClosingAFloatJustAfterThePaneUnderIt(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.send(protocol.Message{Type: protocol.TypeShow, Focused: ids["top"], Input: true, Shown: []protocol.ShownTab{
		{Tab: ids["b1"], Cols: 60, Rows: 20}, {Tab: ids["top"], Cols: 50, Rows: 15},
		{Tab: ids["a2"], Cols: 40, Rows: 10, Pane: true}}})
	c.took()
	ts.Close(ids["b1"])
	eventually(t, 5*time.Second, "the tab under the float to go", func() bool { return ts.Get(ids["b1"]) == nil && !window(srv).shows(ids["b1"]) })
	ts.Close(ids["top"])
	c.focusedOn(ids["a2"])
	wantOn(t, srv, "after both closed", ids["a2"], 40, 10, "ab-616")
}
