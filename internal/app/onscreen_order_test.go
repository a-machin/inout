package app

import (
	"slices"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A closed tab is back, but A has gone to another session since asking for it:
// the window stays there, waits for nothing, and never says it didn't open.
func TestGoingElsewhereAsAClosedTabReopens(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.askReopen("")
	ask := h.srv.last(t, protocol.TypeReopen).ID
	h.m.SelectTab("a2")
	moves := h.m.moves
	r := protocol.TabInfo{ID: "r", Name: "back", Kind: "shell", ProjectID: "pa"}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(listTabs), r), Projects: listProjects, Project: "pa", Asked: moves})
	h.server(protocol.Message{Type: protocol.TypeNew, ID: ask, Tab: "r"})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "r", Focused: "r", Asked: moves})
	if h.m.focused != "a2" || h.m.onTheWay() {
		t.Errorf("on %q, still on the way somewhere: %v", h.m.focused, h.m.onTheWay())
	}
	later := h.m.now().Add(awaitFor + time.Second)
	h.m.now = func() time.Time { return later }
	h.update(tabLateMsg{})
	if h.m.notice == reopenedLate {
		t.Errorf("the bar says %q", h.m.notice)
	}
}
