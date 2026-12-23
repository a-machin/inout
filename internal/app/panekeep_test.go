package app

import (
	"maps"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// keepSplit is a1 and another Claude in panes, over a strip that always has a
// line to show.
func keepSplit(t *testing.T, side layout.Side) (*harness, string) {
	t.Helper()
	h := keepWindow(t)
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	other := h.otherTab("a1")
	if why := h.m.SplitBeside(other, "a1", side); why != "" {
		t.Fatal(why)
	}
	h.srv.take()
	return h, other
}

// lineOf is the strip's program drawing its line for tab.
func lineOf(tab string) protocol.Message {
	return protocol.Message{Type: protocol.TypeScreen, Tab: "dt", Rows: 1, Full: true,
		Lines: map[int]string{0: "\x1b]8;;inout://strip/" + tab + "\x1b\\N\x1b]8;;\x1b\\one pending"}}
}

// No pane changes size as the keys move between panes, whatever the plugin says
// of each, or as the strip's program or the server is started again.
func TestPanesKeepTheirSizeOverAKeptStrip(t *testing.T) {
	for _, side := range []layout.Side{layout.SideRight, layout.SideDown} {
		h, other := keepSplit(t, side)
		sizes := func() map[string][2]int {
			got := h.shownSizes()
			delete(got, "dt")
			return got
		}
		was := sizes()
		if len(was) != 2 {
			t.Fatalf("shown %v", was)
		}
		same := func(when string) {
			t.Helper()
			if got := sizes(); !maps.Equal(got, was) || h.m.dockRows() != 1 {
				t.Fatalf("%s: %v over a strip of %d rows, want %v over 1", when, got, h.m.dockRows(), was)
			}
			for _, m := range h.srv.take() {
				for _, s := range m.Shown {
					if size, pane := was[s.Tab]; pane && size != [2]int{s.Cols, s.Rows} || s.Tab == "" {
						t.Fatalf("%s: the server was told %+v", when, s)
					}
				}
			}
		}
		says := func(tab string, rows int) {
			h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: rows, Keep: rows > 0, Focused: tab})
		}
		h.m.SelectTab(other)
		same("in the other pane, before the plugin answers")
		says(other, 4)
		same("once it answers")
		h.m.SelectTab("a1")
		same("back in the first")
		h.m.SelectTab(other)
		says(other, 0)
		same("with nothing for that session")
		h.m.SelectTab("a1")
		says("a1", 6)
		same("and back")

		gone := protocol.Message{Type: protocol.TypePanel, Name: "strip", Exited: true}
		back := protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt"}
		for range dockRestarts {
			h.server(gone)
			same("as its program restarts")
			h.m.SelectTab(other)
			same("moving while it restarts")
			h.m.SelectTab("a1")
			h.server(back)
			same("once it's back")
		}
		h.server(gone)
		same("given up on")
		if !strings.Contains(h.plain(), "Decisions stopped.") {
			t.Fatal("it doesn't say it stopped")
		}
		h.m.SelectTab(other)
		h.press("ctrl+shift+d")
		same("started again")
		h.server(back)
		same("and back again")

		h.update(serverGoneMsg{h.m.gen})
		srv := newFake()
		h.update(reconnectedMsg{srv})
		h.srv = srv
		same("with a new server")
	}
}

// A strip that comes and goes with its decisions holds its box in a split too
// while its program is started again.
func TestPanesKeepTheirSizeAsAPlainStripRestarts(t *testing.T) {
	h, other := stripSplit(t, layout.SideDown)
	was := h.shownSizes()
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Exited: true})
	got := h.shownSizes()
	if got["a1"] != was["a1"] || got[other] != was[other] || len(got) != 2 {
		t.Fatalf("shown %v as it restarts, was %v", got, was)
	}
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt"})
	if got := h.shownSizes(); !maps.Equal(got, was) {
		t.Fatalf("shown %v once it's back, was %v", got, was)
	}
}

// Stepping in just after the keys came to a pane, before the plugin has said
// anything of it, gives the strip the keys once it can take them.
func TestSteppingIntoAStripThatHasntAnsweredInASplit(t *testing.T) {
	for name, step := range map[string]func(*harness){
		"down":          func(h *harness) { h.press("ctrl+shift+j") },
		"its key":       func(h *harness) { h.press("ctrl+shift+d") },
		"a click on it": func(h *harness) { r, _ := h.m.dockArea(); h.clicked(r.X+2, r.Y) },
	} {
		h, other := keepSplit(t, layout.SideRight)
		h.m.SelectTab(other)
		h.srv.take()
		step(h)
		if h.m.dockKeys() {
			t.Fatalf("%s: it has the keys before it can take them", name)
		}
		if c := h.srv.last(t, protocol.TypeCommand); c.Name != "decisions.session" || h.m.focused != other {
			t.Fatalf("%s: sent %+v, on %s", name, c, h.m.focused)
		}
		h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focus: true, Keep: true, Focused: other})
		h.server(lineOf(other))
		if !h.m.dockKeys() {
			t.Fatalf("%s: it never got the keys", name)
		}
	}
}

// In a window with room for two panes but not the strip's box too, none is
// added while the box is there: with its program running, and given up on.
func TestNoPaneTakesAKeptStripsRoom(t *testing.T) {
	h := keepWindow(t)
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50 - h.m.shellLayout().Term.H + 2*layout.PaneMinH + 2})
	for i := range dockRestarts + 2 {
		if why := h.m.SplitBeside(h.otherTab("a1"), "a1", layout.SideDown); why != noPaneRoom {
			t.Fatalf("after %d exits it said %q", i, why)
		}
		h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Exited: true})
	}
	if !h.m.dock.stopped {
		t.Fatal("it wasn't given up on")
	}
}

// Prefix i from a column asks for the strip too, before the plugin has said
// anything of the session, with a split and without.
func TestDecisionsKeyFromAColumnBeforeTheStripAnswers(t *testing.T) {
	for _, split := range []bool{false, true} {
		h, other := keepSplit(t, layout.SideRight)
		if !split {
			h.m.LeaveSplit(other)
		}
		h.m.SelectTab(other)
		h.m.Focus(BlockList)
		h.srv.take()
		h.press("ctrl+b", "i")
		if c := h.srv.last(t, protocol.TypeCommand); c.Name != "decisions.session" || strings.Contains(h.plain(), "No decisions for this session") {
			t.Fatalf("split %v: sent %+v", split, c)
		}
		h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focus: true, Keep: true, Focused: other})
		h.server(lineOf(other))
		if !h.m.dockKeys() {
			t.Fatalf("split %v: it never got the keys", split)
		}
	}
}
