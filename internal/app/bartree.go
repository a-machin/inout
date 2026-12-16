package app

// This file is the bar as the tree of where A is: the tabs of the project
// the window is in, under a heading with the project's name, each nested
// under whoever started it, and the folds that hide the tabs under one.

import (
	"github.com/AaronMachin/inout/internal/barorder"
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
// first. Inside a project they are sectioned (see barorder.Section).
func barTabs(all []protocol.TabInfo, project string) []protocol.TabInfo {
	out, _ := barTabsOwn(all, project)
	return out
}

// barTabsOwn is barTabs and how many tabs lead it as the Project section
// (0 when there are no sections).
func barTabsOwn(all []protocol.TabInfo, project string) ([]protocol.TabInfo, int) {
	return barorder.Tabs(all, project)
}

// setBarTabs sets m.tabs to the tabs of project and m.barOwn to how many
// lead them as the Project section.
func (m *Model) setBarTabs(project string) {
	m.tabs, m.barOwn = barTabsOwn(m.allTabs, project)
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

// backLabel is the bar's first row inside a project, which shows the top
// level.
const backLabel = "‹ Back to top level"

// heading is the text of the bar's heading row: the name of the project
// the bar shows, or "Top level".
func (m *Model) heading() string { return m.projectName(m.barProject()) }

// projectName is project's name, or "Top level" for "".
func (m *Model) projectName(project string) string {
	if project == "" {
		return topLevelHeading
	}
	for _, p := range m.projects {
		if p.ID == project {
			return cleanLine(p.Name)
		}
	}
	return project
}

// headingRows is how many rows the heading takes at the top of the bar:
// inside a project the Back row and then the project's name.
func (m *Model) headingRows() int {
	switch {
	case !m.treeShown():
		return 0
	case m.backShown():
		return 2
	}
	return 1
}

// backShown reports whether the bar starts with the Back row: whenever it
// shows a project's tabs.
func (m *Model) backShown() bool { return m.treeShown() && m.barProject() != "" }

// barPick is the row selected in tab bar mode when it isn't a tab. The
// zero value means the selection is the tab barSel.
type barPick struct {
	back    bool   // the Back row
	project string // a project's row at the top level
}

// barOnTab reports whether the tab bar's selection is a tab, barSel.
func (m *Model) barOnTab() bool { return m.barPick == barPick{} }

// backPicked reports whether the bar highlights the Back row: it is the
// selection in tab bar mode.
func (m *Model) backPicked() bool { return m.mode == modeTabBar && m.barPick.back }

// barProject is the project whose tabs the bar shows: the one A is
// browsing while the tab bar is open, otherwise the window's.
func (m *Model) barProject() string {
	if m.browsing {
		return m.browse
	}
	return m.project
}

// browseTo shows project's tabs in the bar ("" the top level) without
// moving the window, the selection on its first row: the Back row inside
// a project, the harness (or whatever comes first) at the top level.
func (m *Model) browseTo(project string) {
	m.browsing, m.browse = true, project
	m.setBarTabs(project)
	m.barTop, m.barSel, m.barPick = 0, 0, barPick{}
	if m.backShown() {
		m.barPick.back = true
	} else if entries := m.barEntries(); len(entries) > 0 {
		m.pickRow(entries, 0)
	}
}

// endBrowse puts the bar back on the window's project, the selection on
// the focused tab (its first when the focused tab isn't in it).
func (m *Model) endBrowse() {
	m.browsing, m.browse = false, ""
	m.walkTo, m.walkGoing = "", false
	m.setBarTabs(m.project)
	m.barSel, m.barPick = m.shownTab(max(m.focusedIndex(), 0)), barPick{}
}

// barKept reports whether the window's mode leaves the tab bar's
// selection and browsing as they are: the tab bar, or something opened
// from it that goes back to it.
func (m *Model) barKept() bool {
	switch m.mode {
	case modeTabBar, modeFound, modeCommand:
		return true
	case modeConfirm, modeRename:
		return m.back == modeTabBar
	case modeProjectPicker:
		return m.picker != nil && m.picker.back == modeTabBar
	case modeOffer:
		return m.offer != nil && m.offer.asked
	}
	return false
}

// syncBrowse ends browsing, and a selection that isn't a tab, once the
// window has left the tab bar.
func (m *Model) syncBrowse() {
	if !m.barKept() && (m.browsing || !m.barOnTab()) {
		m.endBrowse()
	}
}

// browseGone reports whether the project being browsed has gone or been
// archived, leaving nothing to show.
func (m *Model) browseGone() bool {
	if !m.browsing || m.browse == "" {
		return false
	}
	return !slices.ContainsFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == m.browse && !p.Archived })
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
// while some tab has tabs under it or the bar has a project's row,
// otherwise none.
func (m *Model) foldRoom() int {
	if m.barProject() == "" && slices.ContainsFunc(m.projects, func(p protocol.ProjectInfo) bool { return !p.Archived }) {
		return foldCols // a project's row has its ▸ where a fold arrow goes
	}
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
	m.rememberState()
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

// barEntry is one thing the bar lists under its heading: a tab, or at
// the top level a project's row (tab -1).
type barEntry struct {
	tab     int    // the bar tab, -1 for a project's row
	project string // the project's id, on a project's row
}

// barEntries is what the bar lists under its heading, in order: the tabs
// it draws and, at the top level, a row for each project that isn't
// archived, after the harness and before the loose tabs.
func (m *Model) barEntries() []barEntry {
	shown := map[string]int{}
	for _, i := range m.shownList() {
		shown[m.tabs[i].ID] = i
	}
	rows := m.listedRows()
	out := make([]barEntry, 0, len(rows))
	for _, r := range rows {
		if r.Project != "" {
			out = append(out, barEntry{tab: -1, project: r.Project})
		} else if i, ok := shown[r.Tab]; ok {
			out = append(out, barEntry{tab: i})
		}
	}
	return out
}

// listedRows is the rows the old tab bar draws: the numbered rows of
// column 2 (barorder.Rows) are only the sessions, but the bar still lists
// the harness, the forum and the main agent, and at the top level a row for
// each project that isn't archived after the harness and before the first
// other tab at the top of the tree (at the end when there is none). Tabs
// under a fold count. The bar leaves the screen with the new shell, and
// this goes with it; a row the bar draws that column 2 doesn't number has
// no number.
func (m *Model) listedRows() []barorder.Row {
	tabs, _ := barorder.Tabs(m.allTabs, m.barProject())
	var rows, pending []barorder.Row
	if m.barProject() == "" {
		for _, id := range barorder.ProjectRows(m.projects) {
			pending = append(pending, barorder.Row{Project: id})
		}
	}
	for _, t := range tabs {
		if pending != nil && t.Depth == 0 && t.Role != "harness" {
			rows, pending = append(rows, pending...), nil
		}
		rows = append(rows, barorder.Row{Tab: t.ID})
	}
	return append(rows, pending...)
}

// numberedRows is the numbered rows of the list the bar shows, a row's number
// its place from 1 (see barorder.Rows).
func (m *Model) numberedRows() []barorder.Row {
	return barorder.Rows(m.allTabs, m.projects, m.barProject())
}

// projectOf is tab id's project, "" for the top level or a tab the window
// doesn't know.
func (m *Model) projectOf(id string) string {
	if i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ID == id }); i >= 0 {
		return m.allTabs[i].ProjectID
	}
	return ""
}

// tabNumber is tab id's number in its own project's list, as the bar
// shows it there (barorder.Number); 0 for a tab in no list.
func (m *Model) tabNumber(id string) int { return barorder.Number(m.allTabs, m.projects, id) }

// numCols is the width of the bar's highest number: numbers are
// right-aligned in it, so names line up.
func (m *Model) numCols() int { return len(strconv.Itoa(len(m.numberedRows()))) }

// barNumber is the number bar tab i, or project's row when project isn't
// "", has in the list the bar shows; 0 when it isn't there.
func (m *Model) barNumber(i int, project string) int {
	want := barorder.Row{Project: project}
	if project == "" {
		if i < 0 || i >= len(m.tabs) {
			return 0
		}
		want.Tab = m.tabs[i].ID
	}
	return slices.Index(m.numberedRows(), want) + 1
}

// entryAt is the place in barEntries of the row the tab bar's selection
// is on (the focused tab's outside it), -1 for the Back row or none.
func (m *Model) entryAt(entries []barEntry) int {
	if m.mode == modeTabBar && m.barPick.project != "" {
		return slices.IndexFunc(entries, func(e barEntry) bool { return e.project == m.barPick.project })
	}
	sel := m.shownTab(m.barSelection())
	if sel < 0 {
		return -1
	}
	return slices.IndexFunc(entries, func(e barEntry) bool { return e.project == "" && e.tab == sel })
}

// projectPicked reports whether the bar highlights project's row: it is
// the selection in tab bar mode.
func (m *Model) projectPicked(project string) bool {
	return m.mode == modeTabBar && project != "" && m.barPick.project == project
}

// projectWaiting is, of tabs, those in project id ("" the top level):
// how many wait on A (their Claude needs A, or they flagged A), how many
// there are, and whether any flagged A.
func projectWaiting(tabs []protocol.TabInfo, id string) (waiting, count int, look bool) {
	for _, t := range tabs {
		if t.ProjectID != id {
			continue
		}
		count++
		if tabWaiting(t) {
			waiting++
		}
		look = look || t.Look != ""
	}
	return waiting, count, look
}

// tabWaiting reports whether tab t needs A or flagged A.
func tabWaiting(t protocol.TabInfo) bool {
	return t.State == "needs_you" || t.Look != ""
}

// pickGone drops a selection the bar no longer draws: the Back row once
// the bar shows the top level, or a project's row that went.
func (m *Model) pickGone() {
	p := m.barPick
	switch {
	case p.back && !m.backShown():
	case p.project != "" && !slices.ContainsFunc(m.barEntries(), func(e barEntry) bool { return e.project == p.project }):
	default:
		return
	}
	m.barPick = barPick{}
}

// barStep moves the tab bar's selection count rows down (up when
// negative) through the rows it can select, stopping at the ends: the Back
// row when it shows, then what the bar lists, tabs and projects' rows.
func (m *Model) barStep(count int) {
	entries := m.barEntries()
	first := 0 // the first entry's place among the rows
	if m.backShown() {
		first = 1
	}
	if first+len(entries) == 0 {
		m.barSel, m.barPick = 0, barPick{}
		return
	}
	at := 0 // the Back row
	switch {
	case m.barPick.project != "":
		at = first + max(slices.IndexFunc(entries, func(e barEntry) bool { return e.project == m.barPick.project }), 0)
	case !m.barPick.back:
		sel := m.shownTab(m.barSel)
		at = first + max(slices.IndexFunc(entries, func(e barEntry) bool { return e.project == "" && e.tab == sel }), 0)
	}
	at = max(min(at+count, first+len(entries)-1), 0)
	m.pickRow(entries, at-first)
}

// pickRow makes row at of entries the tab bar's selection, the Back row
// when at is below 0.
func (m *Model) pickRow(entries []barEntry, at int) {
	switch {
	case at < 0:
		m.barPick = barPick{back: true}
	case entries[at].project != "":
		m.barPick = barPick{project: entries[at].project}
	default:
		m.barSel, m.barPick = entries[at].tab, barPick{}
	}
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
// project's forum, board and main agent, and the harness at the top level.
func (m *Model) pinned(i int) bool {
	t := m.tabs[i]
	return t.Kind == "forum" || t.Kind == "board" || t.Key == "main" || m.barProject() == "" && t.Role == "harness"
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
// are different tabs under the same parent in the bar and the same real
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

// revealTab unfolds every tab tab id is under in its own project's list,
// so the bar draws it there (whichever project the bar shows now), and
// remembers the folds when that changed any.
func (m *Model) revealTab(id string) {
	project := m.projectOf(id)
	changed := false
	for at := m.allTabIndex(id); at >= 0; {
		parent := m.allTabs[at].Parent
		at = m.allTabIndex(parent)
		if at < 0 || m.allTabs[at].ProjectID != project {
			break
		}
		if m.folded[parent] {
			delete(m.folded, parent)
			changed = true
		}
	}
	if changed {
		m.rememberState()
	}
}

// drawnDepth is how far the full bar indents bar tab i: its depth, less
// when the bar is too narrow for its name to keep minIndentNameRoom cells.
func (m *Model) drawnDepth(i int) int {
	textW := m.barWidth() - 2 - edgeCols
	numW := m.numCols()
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
