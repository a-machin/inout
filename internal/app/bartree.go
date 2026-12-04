package app

// This file is the bar as the tree of where A is: the tabs of the project
// the window is in, under a heading with the project's name, each nested
// under whoever started it, and the folds that hide the tabs under one.

import (
	"maps"
	"slices"
	"strconv"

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
// order they came: the server's tree order, with a project's forum pinned
// first.
func barTabs(all []protocol.TabInfo, project string) []protocol.TabInfo {
	var out []protocol.TabInfo
	for _, t := range all {
		if t.ProjectID == project {
			out = append(out, t)
		}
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

// treeHasChildren reports whether row i of a tree has rows under it. A
// tree is its rows' depths in order, so they are the rows after it that
// are deeper. The bar and the home page both draw their trees from this.
func treeHasChildren(depths []int, i int) bool {
	return i >= 0 && i+1 < len(depths) && depths[i+1] > depths[i]
}

// treeShownRows is which rows of a tree show: those not under a row that
// folded says is folded.
func treeShownRows(depths []int, folded func(i int) bool) []bool {
	out := make([]bool, len(depths))
	hideBelow := -1 // the depth of the folded row whose rows are being hidden
	for i, d := range depths {
		if hideBelow >= 0 && d > hideBelow {
			continue
		}
		hideBelow = -1
		out[i] = true
		if folded(i) && treeHasChildren(depths, i) {
			hideBelow = d
		}
	}
	return out
}

// barDepths is the bar's tree: its tabs' depths in order.
func (m *Model) barDepths() []int {
	out := make([]int, len(m.tabs))
	for i, t := range m.tabs {
		out[i] = t.Depth
	}
	return out
}

// hasChildren reports whether bar tab i has tabs under it.
func (m *Model) hasChildren(i int) bool { return treeHasChildren(m.barDepths(), i) }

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
	return treeShownRows(m.barDepths(), func(i int) bool { return m.folded[m.tabs[i].ID] })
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
	return treeShownAt(m.barDepths(), m.barShown(), i)
}

// treeShownAt is row i of a tree if shown says it shows, otherwise the
// nearest row above it in the tree that does; i when none does.
func treeShownAt(depths []int, shown []bool, i int) int {
	depth := depths[i]
	for j := i; j >= 0; j-- {
		if depths[j] <= depth {
			if shown[j] {
				return j
			}
			depth = depths[j] - 1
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
// for app.json. Until the server has listed some tabs it is every fold
// the window has, so an early save keeps what was saved.
func (m *Model) foldedIDs() []string {
	if len(m.allTabs) == 0 {
		out := slices.Collect(maps.Keys(m.folded))
		slices.Sort(out)
		return out
	}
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
			if m.dropsOnto(at, j) {
				m.moveOnto(m.tabs[at].ID, m.tabs[j].ID)
			}
			return
		}
	}
}

// pinned reports whether bar tab i keeps its place whatever its order: a
// project's forum and main agent, and the harness at the top level.
func (m *Model) pinned(i int) bool {
	t := m.tabs[i]
	return t.Kind == "forum" || t.Key == "main" || m.project == "" && t.Role == "harness"
}

// parentOf is the bar tab that bar tab i is under, -1 at the root.
func (m *Model) parentOf(i int) int {
	for j := i - 1; j >= 0; j-- {
		if m.tabs[j].Depth < m.tabs[i].Depth {
			return j
		}
	}
	return -1
}

// dropsOnto reports whether bar tab from can take tab onto's place: they
// are different tabs under the same parent, neither of them pinned. A move
// only changes the order, so any other place would not be where it lands.
func (m *Model) dropsOnto(from, onto int) bool {
	if from < 0 || onto < 0 || from >= len(m.tabs) || onto >= len(m.tabs) || from == onto {
		return false
	}
	return m.tabs[from].Depth == m.tabs[onto].Depth && m.parentOf(from) == m.parentOf(onto) &&
		!m.pinned(from) && !m.pinned(onto)
}

// revealTab unfolds every tab bar tab with id is under, so the bar draws
// it, and remembers the folds when that changed any.
func (m *Model) revealTab(id string) {
	i := m.tabIndex(id)
	if i < 0 {
		return
	}
	changed := false
	for p := m.parentOf(i); p >= 0; p = m.parentOf(p) {
		if m.folded[m.tabs[p].ID] {
			delete(m.folded, m.tabs[p].ID)
			changed = true
		}
	}
	if changed {
		m.rememberDock()
	}
}

// drawnDepth is how far the full bar indents bar tab i: its depth, less
// when the bar is too narrow for its name to keep minIndentNameRoom cells.
func (m *Model) drawnDepth(i int) int {
	textW := m.barWidth() - 2 - edgeCols
	numW := len(strconv.Itoa(len(m.tabs)))
	room := textW - (numW + 2) - max(m.foldRoom(), 1) - 3 - minIndentNameRoom // 3: an icon and its space
	return max(min(m.tabs[i].Depth, room/depthCols), 0)
}

// minIndentNameRoom is the least room a name keeps before the bar indents
// it less than its depth.
const minIndentNameRoom = 8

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
