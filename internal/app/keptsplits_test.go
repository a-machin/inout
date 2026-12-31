package app

import (
	"reflect"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// keptWindow is a 200x50 window on a, with b and c open too, on a server that
// keeps splits and has these.
func keptWindow(t *testing.T, had ...layout.Panes) *harness {
	t.Helper()
	h := start(t, testSettings(t), 200, 50, threeTabs)
	h.srv.splits = true
	for _, tab := range []string{"a", "b", "c"} {
		h.server(paneScreen(tab))
	}
	h.splits(0, had...)
	h.srv.take()
	return h
}

// splits is the server sending the splits, having taken asked changes.
func (h *harness) splits(asked int, all ...layout.Panes) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeSplits, Splits: all, Asked: asked})
}

// sentSplits is the splits messages sent since the last take.
func (h *harness) sentSplits() []protocol.Message {
	var out []protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeSplits {
			out = append(out, m)
		}
	}
	return out
}

func (h *harness) wantSplits(when string, want ...layout.Panes) {
	h.t.Helper()
	if !reflect.DeepEqual(h.m.splits, want) {
		h.t.Fatalf("%s: splits %+v, want %+v", when, h.m.splits, want)
	}
}

func beside(a, b string) layout.Panes { return layout.OnePane(a).Beside(a, b, layout.SideRight) }

// Each change is sent once, and an answer from before the latest is skipped, so
// a key held down never makes a split jump back.
func TestChangesToASplitAreSent(t *testing.T) {
	h := keptWindow(t)
	h.m.SplitBeside("b", "a", layout.SideRight)
	first := h.m.splits
	h.m.SplitBeside("c", "b", layout.SideDown)
	second := h.m.splits
	sent := h.sentSplits()
	if len(sent) != 2 || sent[0].Asked != 1 || sent[1].Asked != 2 || !reflect.DeepEqual(sent[0].Splits, first) || !reflect.DeepEqual(sent[1].Splits, second) {
		t.Fatalf("sent %+v", sent)
	}
	h.splits(1, first...)
	h.wantSplits("an answer to the first change", second...)
	h.splits(2, second...)
	h.wantSplits("an answer to the second", second...)
	h.m.LeaveSplit("c")
	if sent := h.sentSplits(); len(sent) != 1 || sent[0].Asked != 3 || !reflect.DeepEqual(sent[0].Splits, []layout.Panes{beside("a", "b")}) {
		t.Fatalf("taking one out sent %+v", sent)
	}
	h.m.LeaveSplit("c")
	if sent := h.sentSplits(); len(sent) != 0 {
		t.Fatalf("a tab in no split sent %+v", sent)
	}
}

// A drop is kept like any other change, and trying places on the way isn't.
func TestADropIsSentOnce(t *testing.T) {
	h := keptWindow(t)
	h.view()
	x, y := wholePanel.X+wholePanel.W-5, wholePanel.Y+wholePanel.H/2
	h.dragTab("b", wholePanel.X+5, y)
	h.view()
	h.update(drag(x, y))
	h.view()
	if sent := h.sentSplits(); len(sent) != 0 {
		t.Fatalf("sent %+v before the drop", sent)
	}
	h.update(release(x, y))
	if sent := h.sentSplits(); len(sent) != 1 || sent[0].Asked != 1 || !reflect.DeepEqual(sent[0].Splits, []layout.Panes{beside("a", "b")}) {
		t.Fatalf("a drop sent %+v", sent)
	}
	h.splits(1, beside("a", "b"))
	h.wantSplits("answered", beside("a", "b"))
}

func TestASplitFromAnotherWindowShows(t *testing.T) {
	h := keptWindow(t)
	h.splits(0, beside("a", "b"))
	h.wantPanes("made elsewhere", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
	if shown := h.srv.last(t, protocol.TypeShow).Shown; len(shown) != 2 || shown[1].Tab != "b" {
		t.Fatalf("the show has %+v", shown)
	}
	h.srv.take()
	h.splits(0)
	h.wantAlone("taken apart elsewhere", "a")
	if sent := h.sentSplits(); len(sent) != 0 {
		t.Fatalf("sent %+v back", sent)
	}
}

// A new window has the splits before its first list, so its first show has the
// panes and nothing is sized twice.
func TestANewWindowOpensOnItsSplit(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, nil)
	h.srv.splits = true
	h.srv.take()
	h.splits(0, beside("a", "b"))
	h.srv.none(t, protocol.TypeShow)
	coming := []protocol.TabInfo{threeTabs[0], threeTabs[1], threeTabs[2]}
	for i := range coming {
		coming[i].Returning = true
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: coming})
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeShow && len(m.Shown) != 2 {
			t.Errorf("a show has %+v", m.Shown)
		}
		if m.Type == protocol.TypeSplits {
			t.Errorf("sent %+v", m.Splits)
		}
	}
	if panes := h.m.panes(); len(panes) != 2 {
		t.Fatalf("panes %+v", panes)
	}
}

// A tab missing from the list leaves the split on screen, but the window tells
// the server nothing, which knows whether it has really gone.
func TestATabMissingFromTheListSendsNothing(t *testing.T) {
	h := keptWindow(t, beside("a", "b"))
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{threeTabs[0], threeTabs[2]}})
	h.wantSplits("without b")
	if sent := h.sentSplits(); len(sent) != 0 {
		t.Fatalf("sent %+v", sent)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs})
	h.splits(0, beside("a", "b"))
	h.wantSplits("told again", beside("a", "b"))
}

// reconnect is the window finding a new server.
func (h *harness) reconnect(keeps bool) {
	h.t.Helper()
	h.srv = newFake()
	h.srv.splits = keeps
	h.update(reconnectedMsg{h.srv})
}

func TestSplitsOverAReconnect(t *testing.T) {
	ab, ac := beside("a", "b"), beside("a", "c")
	t.Run("nothing changed: the server's stand", func(t *testing.T) {
		h := keptWindow(t, ab)
		h.reconnect(true)
		if sent := h.sentSplits(); len(sent) != 0 {
			t.Fatalf("sent %+v", sent)
		}
		h.splits(0, ac)
		h.wantSplits("the server's", ac)
	})
	t.Run("a change the old server never took is sent again", func(t *testing.T) {
		h := keptWindow(t, ab)
		h.m.LeaveSplit("b")
		h.reconnect(true)
		if sent := h.sentSplits(); len(sent) != 1 || sent[0].Asked != 1 || len(sent[0].Splits) != 0 {
			t.Fatalf("sent %+v", sent)
		}
		h.splits(0, ab)
		h.wantSplits("what it had before the change")
	})
	t.Run("one it took isn't", func(t *testing.T) {
		h := keptWindow(t, ab)
		h.m.LeaveSplit("b")
		h.splits(1)
		h.reconnect(true)
		if sent := h.sentSplits(); len(sent) != 0 {
			t.Fatalf("sent %+v", sent)
		}
	})
}

// An older server is sent nothing. What the user split meanwhile goes to the next
// that keeps splits, along with what that one had.
func TestSplitsWithAnOlderServer(t *testing.T) {
	four := append([]protocol.TabInfo{{ID: "d", Name: "d", Order: 9}, {ID: "e", Name: "e", Order: 10}}, threeTabs...)
	ab, de := beside("a", "b"), beside("d", "e")
	h := start(t, testSettings(t), 200, 50, four)
	h.m.SplitBeside("b", "a", layout.SideRight)
	if sent := h.sentSplits(); len(sent) != 0 {
		t.Fatalf("an older server was sent %+v", sent)
	}
	h.reconnect(true)
	if sent := h.sentSplits(); len(sent) != 0 {
		t.Fatalf("sent %+v before hearing what the server has", sent)
	}
	h.splits(0, beside("b", "c"), de)
	h.wantSplits("both", ab, de)
	if sent := h.sentSplits(); len(sent) != 1 || !reflect.DeepEqual(sent[0].Splits, []layout.Panes{ab, de}) {
		t.Fatalf("sent %+v", sent)
	}

	// One made before the new server has said what it has waits for that.
	h = start(t, testSettings(t), 200, 50, four)
	h.reconnect(true)
	h.m.SplitBeside("b", "a", layout.SideRight)
	if sent := h.sentSplits(); len(sent) != 0 {
		t.Fatalf("sent %+v before hearing what the server has", sent)
	}
	h.splits(0, de)
	h.wantSplits("both again", ab, de)
	if sent := h.sentSplits(); len(sent) != 1 || !reflect.DeepEqual(sent[0].Splits, []layout.Panes{ab, de}) {
		t.Fatalf("sent %+v", sent)
	}

	// A window with no split of its own takes the server's as they are.
	h = start(t, testSettings(t), 200, 50, four)
	h.reconnect(true)
	h.splits(0, de)
	h.wantSplits("the server's", de)
	if sent := h.sentSplits(); len(sent) != 0 {
		t.Fatalf("sent %+v", sent)
	}
}

func TestTabsInASplitAreMarkedInTheList(t *testing.T) {
	h := keyedWindow(t, nil, nil)
	if strings.Contains(h.plain(), splitMark) {
		t.Fatalf("a mark with no split")
	}
	id := func(key string) string {
		for _, tab := range h.m.allTabs {
			if tab.Key == key {
				return tab.ID
			}
		}
		t.Fatalf("no tab %s", key)
		return ""
	}
	h.splits(0, beside(id("1B1"), id("1C1")))
	for _, want := range []string{"1 ◧ 1B1 Working one", "2 ◧ 1C1 Needs me", "3 1A1 Sending"} {
		lineWith(t, columnText(h, 32, 37), want)
	}
	if row := drawnRow(t, h, "1B1", 14); strings.Contains(row, splitMark) {
		t.Errorf("no room for it, and the row is %q", row)
	}
}

// With no room for both marks the one for a split goes first.
func TestAStaleTabInASplitShortOfRoom(t *testing.T) {
	h := keyedWindow(t, nil, allStale)
	row := rowWith(t, colRows(h), "1B1")
	h.splits(0, beside(row.Tab, "nt"))
	// The right is "◌7m 41%", 7 cells, each mark 2, and the left keeps 12.
	for w, want := range map[int]string{24: " 1 ↻ ◧ 1B1", 23: " 1 ↻ ◧ 1B1", 22: " 1 ↻ 1B1", 21: " 1 ↻ 1B1", 20: " 1 1B1"} {
		if got := drawnRow(t, h, "1B1", w); !strings.HasPrefix(got, want) {
			t.Errorf("at %d cells: %q, want it to start %q", w, got, want)
		}
	}
	lineWith(t, columnText(h, 32, 37), "✎ ↻ ◧ Notes")
}
