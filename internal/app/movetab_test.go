package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// shape parses "id:depth" words into tabs; forum, board, notes and main
// are the project's forum, board, notes and main agent.
func shape(s string) []protocol.TabInfo {
	var tabs []protocol.TabInfo
	for _, w := range strings.Fields(s) {
		id, d, _ := strings.Cut(w, ":")
		var depth int
		fmt.Sscan(d, &depth)
		t := protocol.TabInfo{ID: id, Depth: depth}
		switch id {
		case "forum", "board", "notes":
			t.Kind = id
		case "main":
			t.Key = "main"
		}
		tabs = append(tabs, t)
	}
	return tabs
}

// The forum, the board, the notes and the main agent keep their places.
func TestForumBoardAndMainArePinned(t *testing.T) {
	m := &Model{project: "p"}
	for _, tb := range shape("forum:0 board:0 notes:0 main:0 a:1 zsh:0") {
		tb.ProjectID = "p"
		m.allTabs = append(m.allTabs, tb)
	}
	m.tabs = tabsOf(m.allTabs, "p")
	var pinned []string
	for i, tb := range m.tabs {
		if m.pinned(i) {
			pinned = append(pinned, tb.ID)
		}
	}
	if got := strings.Join(pinned, " "); got != "forum board notes main" {
		t.Errorf("pinned %q, want forum, board, notes and main", got)
	}
}

// A tab takes the place only of one its own session started too.
func TestMoveNotAcrossRealParent(t *testing.T) {
	h := plannedWindow(t, "main", 0)
	idx := func(id string) int { return tabIndex(h.m.tabs, id) }
	if h.m.dropsOnto(idx("1b1"), idx("zsh")) {
		t.Error("1B1 moves to zsh, across a real parent")
	}
	if !h.m.dropsOnto(idx("zsh"), idx("ask")) {
		t.Error("zsh doesn't move to ask")
	}
	if !h.m.dropsOnto(idx("1b1"), idx("2a1")) {
		t.Error("1B1 doesn't move to 2A1, its sibling")
	}
}

// ctrl+alt+up and down move the open tab past its neighbour under the same
// parent, which the server places by every tab's order, across projects. The
// forum, the main agent and the harness keep their places.
func TestMoveTabKeysStayAmongSiblings(t *testing.T) {
	forum := protocol.TabInfo{ID: "forum", Name: "Forum", Kind: "forum", ProjectID: "sd-616", Parent: "main", Order: 8}
	tabs := slices.Concat(treeTabs[:2], []protocol.TabInfo{forum}, treeTabs[2:])
	for _, c := range []struct {
		project, on, key string
		to               int // where the move goes, -1 for none
	}{
		{"sd-616", "1c1", "ctrl+alt+up", 3}, // 1B1's place
		{"sd-616", "1c1", "ctrl+alt+down", -1},
		{"sd-616", "1b1", "ctrl+alt+down", 5},
		{"sd-616", "sh", "ctrl+alt+up", -1}, // under 1B1, with no sibling
		{"sd-616", "sh", "ctrl+alt+down", -1},
		{"sd-616", "forum", "ctrl+alt+down", -1},
		{"", "loose", "ctrl+alt+up", -1}, // the harness is first
	} {
		h := treeWindow(t, Options{}, c.project, c.on, tabs)
		h.srv.take()
		h.press(c.key)
		if c.to < 0 {
			h.srv.none(t, protocol.TypeMove)
			continue
		}
		if mv := h.srv.last(t, protocol.TypeMove); mv.Tab != c.on || mv.To != c.to {
			t.Errorf("%s on %s sent %+v, want it to %d", c.key, c.on, mv, c.to)
		}
	}
}
