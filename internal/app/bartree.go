package app

// This file is the bar as the tree of where A is: the tabs of the project
// the window is in, under a heading with the project's name, each nested
// under whoever started it, and the folds that hide the tabs under one.

import (
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// foldOpen and foldShut are the arrows before a tab with tabs under it in
// the full bar: open, or folded with them hidden. foldCols is the room the
// arrow and the space after it take, kept by every tab while any has one.
const (
	foldOpen = "▾"
	foldShut = "▸"
	foldCols = 2
)

// depthCols is how far the bar indents a tab for each level under its
// project's root.
const depthCols = 2

// topLevelHeading is the heading over the bar's tabs at the top level.
const topLevelHeading = "Top level"

// barTabs is the tabs of project ("" the top level) out of all, in the
// order they came, with a forum tab pinned first at the root.
func barTabs(all []protocol.TabInfo, project string) []protocol.TabInfo {
	var out []protocol.TabInfo
	forum := -1
	for _, t := range all {
		if t.ProjectID != project {
			continue
		}
		if t.Kind == "forum" && forum < 0 {
			forum = len(out)
			t.Depth = 0
		}
		out = append(out, t)
	}
	if forum > 0 {
		f := out[forum]
		out = slices.Insert(slices.Delete(out, forum, forum+1), 0, f)
	}
	return out
}

// treeShown reports whether the bar draws the tree's heading: once there
// is a project, the harness or a tab in a role. A window with none of
// those has the plain bar it always had.
func (m *Model) treeShown() bool {
	if len(m.projects) > 0 || m.project != "" {
		return true
	}
	return slices.ContainsFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.Role != "" })
}

// heading is the text of the bar's heading row: the project's name, or
// "Top level".
func (m *Model) heading() string {
	if m.project == "" {
		return topLevelHeading
	}
	for _, p := range m.projects {
		if p.ID == m.project {
			return cleanLine(p.Name)
		}
	}
	return m.project
}

// headingRows is how many rows the heading takes at the top of the bar.
func (m *Model) headingRows() int {
	if m.treeShown() {
		return 1
	}
	return 0
}

// hasChildren reports whether bar tab i has tabs under it: the tree comes
// in order, so they are the tabs after it that are deeper.
func (m *Model) hasChildren(i int) bool {
	return i >= 0 && i+1 < len(m.tabs) && m.tabs[i+1].Depth > m.tabs[i].Depth
}

// foldRoom is the columns the fold arrows take in the full bar: foldCols
// while some tab has tabs under it, otherwise none.
func (m *Model) foldRoom() int {
	for i := range m.tabs {
		if m.hasChildren(i) {
			return foldCols
		}
	}
	return 0
}

// foldArrow is the arrow before bar tab i, "" for a tab with nothing under it.
func (m *Model) foldArrow(i int) string {
	switch {
	case !m.hasChildren(i):
		return ""
	case m.folded[m.tabs[i].ID]:
		return foldShut
	}
	return foldOpen
}

// barShown is which bar tabs the bar draws: those not under a folded tab.
func (m *Model) barShown() []bool {
	out := make([]bool, len(m.tabs))
	hideBelow := -1 // the depth of the folded tab whose tabs are being hidden
	for i, t := range m.tabs {
		if hideBelow >= 0 && t.Depth > hideBelow {
			continue
		}
		hideBelow = -1
		out[i] = true
		if m.folded[t.ID] && m.hasChildren(i) {
			hideBelow = t.Depth
		}
	}
	return out
}

// shownList is the bar tabs the bar draws, in order.
func (m *Model) shownList() []int {
	var out []int
	for i, ok := range m.barShown() {
		if ok {
			out = append(out, i)
		}
	}
	return out
}

// shownTab is bar tab i if the bar draws it, otherwise the nearest tab
// above it in the tree that it does (the folded one it is under). -1 stays.
func (m *Model) shownTab(i int) int {
	if i < 0 || i >= len(m.tabs) {
		return i
	}
	shown := m.barShown()
	depth := m.tabs[i].Depth
	for j := i; j >= 0; j-- {
		if m.tabs[j].Depth <= depth {
			if shown[j] {
				return j
			}
			depth = m.tabs[j].Depth - 1
		}
	}
	return i
}

// setFold folds bar tab i (its tabs hidden) or unfolds it, when it has
// tabs under it, and remembers the window's folds.
func (m *Model) setFold(i int, fold bool) {
	if !m.hasChildren(i) || m.folded[m.tabs[i].ID] == fold {
		return
	}
	if fold {
		m.folded[m.tabs[i].ID] = true
	} else {
		delete(m.folded, m.tabs[i].ID)
	}
	m.barSel = m.shownTab(m.barSel)
	m.rememberDock()
}

// foldedIDs is the folded tabs that are still there, by id in bar order,
// for app.json.
func (m *Model) foldedIDs() []string {
	var out []string
	for _, t := range m.allTabs {
		if m.folded[t.ID] {
			out = append(out, t.ID)
		}
	}
	return out
}

// barStep moves the tab bar's selection count tabs down (up when
// negative) through the tabs the bar draws, stopping at the ends.
func (m *Model) barStep(count int) {
	list := m.shownList()
	if len(list) == 0 {
		m.barSel = 0
		return
	}
	at := slices.Index(list, m.shownTab(m.barSel))
	at = max(min(max(at, 0)+count, len(list)-1), 0)
	m.barSel = list[at]
}

// moveAmongSiblings moves bar tab at before the tab before it with the
// same parent, or after the one after it, with every tab under it; a tab
// with no such neighbour stays. The server orders tabs by one list across
// every project, so the place sent is the neighbour's in that.
func (m *Model) moveAmongSiblings(at int, later bool) {
	if at < 0 || at >= len(m.tabs) {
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
			m.moveOnto(m.tabs[at].ID, m.tabs[j].ID)
			return
		}
	}
}

// moveOnto asks the server to move tab id to where tab onto is, as
// dropping it there does.
func (m *Model) moveOnto(id, onto string) {
	if to := m.orderIndex(onto); to >= 0 {
		m.send(protocol.Message{Type: protocol.TypeMove, Tab: id, To: to})
	}
}

// orderIndex is tab id's place among every tab in a bar by Order, as the
// server's move counts places; -1 when there is no such tab.
func (m *Model) orderIndex(id string) int {
	byOrder := slices.Clone(m.allTabs)
	slices.SortStableFunc(byOrder, func(a, b protocol.TabInfo) int { return a.Order - b.Order })
	return slices.IndexFunc(byOrder, func(t protocol.TabInfo) bool { return t.ID == id })
}
