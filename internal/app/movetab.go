package app

// This file is moving a tab up or down among the tabs under the same parent
// (ctrl+alt+up and down).

import (
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// moveAmongSiblings moves tab at (of m.tabs) before the tab before it with the
// same parent, or after the one after it, with every tab under it; a tab
// with no such neighbour stays, and so does a fixed tab, saying so. The server orders tabs by one list across
// every project, so the place sent is the neighbour's in that.
func (m *Model) moveAmongSiblings(at int, later bool) {
	if at < 0 || at >= len(m.tabs) || m.staysPut(m.tabs[at].ID) {
		return
	}
	if m.grouped() && m.projectOf(m.tabs[at].ID) == m.viewed() {
		m.notice = "Sessions are grouped by stage, so InOut keeps their order"
		return
	}
	depth := m.tabs[at].Depth
	step := -1
	if later {
		step = 1
	}
	for j := at + step; j >= 0 && j < len(m.tabs); j += step {
		switch d := m.tabs[j].Depth; {
		case d < depth:
			return // past the parent: no sibling that way
		case d == depth:
			if m.dropsOnto(at, j) {
				m.moveOnto(m.tabs[at].ID, m.tabs[j].ID)
			}
			return
		}
	}
}

// pinned reports whether tab i keeps its place whatever its order: a
// project's forum, board, notes and main agent, and the harness and notes at
// the top level.
func (m *Model) pinned(i int) bool {
	t := m.tabs[i]
	return t.Kind == "forum" || t.Kind == "board" || t.Kind == "notes" || t.Key == "main" || m.project == "" && t.Role == "harness"
}

// parentOf is the tab that tab i is under, -1 at the root.
func (m *Model) parentOf(i int) int {
	for j := i - 1; j >= 0; j-- {
		if m.tabs[j].Depth < m.tabs[i].Depth {
			return j
		}
	}
	return -1
}

// dropsOnto reports whether tab from can take tab onto's place: they
// are different tabs under the same parent in the list and the same real
// parent (a session the main agent started isn't dropped among loose
// shells: the server would put it back), neither of them pinned. A move
// only changes the order, so any other place would not be where it lands.
func (m *Model) dropsOnto(from, onto int) bool {
	if from < 0 || onto < 0 || from >= len(m.tabs) || onto >= len(m.tabs) || from == onto {
		return false
	}
	return m.tabs[from].Depth == m.tabs[onto].Depth && m.parentOf(from) == m.parentOf(onto) &&
		m.tabs[from].Parent == m.tabs[onto].Parent && !m.pinned(from) && !m.pinned(onto)
}

// moveOnto asks the server to move tab id to where tab onto is.
func (m *Model) moveOnto(id, onto string) {
	if to := m.orderIndex(onto); to >= 0 {
		m.send(protocol.Message{Type: protocol.TypeMove, Tab: id, To: to})
	}
}

// orderIndex is tab id's place among every tab by Order, as the
// server's move counts places; -1 when there is no such tab.
func (m *Model) orderIndex(id string) int {
	byOrder := slices.Clone(m.allTabs)
	slices.SortStableFunc(byOrder, func(a, b protocol.TabInfo) int { return a.Order - b.Order })
	return slices.IndexFunc(byOrder, func(t protocol.TabInfo) bool { return t.ID == id })
}
