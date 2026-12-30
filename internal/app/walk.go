package app

// This file is stepping: next and previous through every row of column 2, and
// with cmd through column 1's places. Each goes by the rows its column draws,
// top to bottom and round again, and leaves the keys in the block that has
// them. The numbers 1-9 are sessions only, and barorder.Rows' instead.

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

// stop reports whether next and previous stop at row r: one that opens
// something in the terminal. Headings, the global float's row and a harness
// with no tab are stepped over, as are a float's shell and a dev server's row,
// whose tab is with the sessions.
func (r listRow) stop() bool {
	return r.Selectable && !r.Float && r.Kind != lrHeading && r.Kind != lrText && r.Kind != lrRepoOffer && r.Kind != lrServer &&
		(r.Kind != lrHarness && r.Kind != lrRepoAgent || r.Tab != "")
}

// stops is the rows of column 2 next and previous go through, less
// what's folded.
func (b *listBlock) stops(m *Model) []listRow {
	return slices.DeleteFunc(slices.Clone(b.rows(m)), func(r listRow) bool {
		return !r.stop()
	})
}

// listStepped is a step onto a row of Everything's lists: its tab, its group,
// and the tabs of the stops before and after it as they were drawn then, the
// nearest first. Seeing a session can clear its flag and move its row to
// another group, and the next step goes on from where it was.
type listStepped struct {
	tab, group    string
	before, after []string
}

// steppedTo notes a step onto stops[i].
func (b *listBlock) steppedTo(stops []listRow, i int) {
	s := &listStepped{tab: stops[i].Tab, group: stops[i].Group}
	for _, r := range stops[i+1:] {
		s.after = append(s.after, r.Tab)
	}
	for _, r := range slices.Backward(stops[:i]) {
		s.before = append(s.before, r.Tab)
	}
	b.step = s
}

// stepMoved forgets the last step once another tab opens than the one it was
// to, or column 2 leaves Everything's lists. The open tab staying as it is
// forgets nothing: the main harness may still be on its way.
func (b *listBlock) stepMoved(prev, now Selection) {
	if b.step != nil && (now.Tab != b.step.tab && now.Tab != prev.Tab || now.Scope != ScopeEverything) {
		b.step = nil
	}
}

// fromStep is the place in stops to go to from the last step's row, which was
// at place at and has moved to another group since or gone (-1). ok is false
// when it's still there, or A came to the open tab or is going on another way.
func (b *listBlock) fromStep(m *Model, stops []listRow, at, delta int) (to int, ok bool) {
	s := b.step
	if s == nil || m.Selection().Tab != s.tab || at >= 0 && (stops[at].Tab != s.tab || stops[at].Group == s.group) {
		return 0, false
	}
	near, end := s.after, 0
	if delta < 0 {
		near, end = s.before, len(stops)-1
	}
	for _, tab := range near {
		if i := slices.IndexFunc(stops, func(r listRow) bool { return r.Tab == tab }); i >= 0 {
			return i, true
		}
	}
	if stops[end].Tab == s.tab {
		end = (end + delta + len(stops)) % len(stops) // its row moved to that end: on past it
	}
	return end, true
}

// walk goes delta (1 or -1) rows through column 2, wrapping at the ends, from
// the row the window is on, or is waiting for (openRow). When that has gone
// (a flag clears as A gets there) it goes from its place, which the cursor
// has, or in Everything's lists the last step (fromStep). From a tab that had
// no row in the list next goes to the first and previous to the last. An open
// float closes, the Changes page too.
func (m *Model) walk(delta int) tea.Cmd {
	page, onPage := m.pageShowing()
	m.closeFloats()
	if onPage && m.shell.scope != ScopeEverything {
		m.SelectEverything() // the global pages are rows of Everything's lists
	}
	if m.shell.scope == ScopeProject && m.headedFor() != m.viewed() {
		return nil // column 2 still lists the project A has left
	}
	b := m.shell.list
	stops := b.stops(m)
	if !onPage {
		// The global pages' rows are walked from one of them, not on the way
		// past: a step between sessions never opens a page.
		stops = slices.DeleteFunc(stops, func(r listRow) bool { return r.global() })
	}
	if len(stops) == 0 {
		return nil
	}
	b.bays.used = m.now() // the rows stay put while A goes through them
	b.stopRename()
	rows := b.rows(m)
	b.sync(m, rows)
	at := openRow(m, stops)
	if onPage {
		at = slices.IndexFunc(stops, func(r listRow) bool { return r.Kind == page })
	}
	next, ok := b.fromStep(m, stops, at, delta)
	if !ok {
		next = b.beside(rows, stops, at, delta)
	}
	b.put(rows, slices.IndexFunc(rows, func(r listRow) bool { return idOf(r) == idOf(stops[next]) }))
	b.wheeled = false
	var cmd tea.Cmd
	if r := stops[next]; r.global() {
		cmd = m.openPage(r.Kind)
	} else {
		cmd = b.land(m, rows)
	}
	if m.shell.scope == ScopeEverything {
		b.steppedTo(stops, next) // now that the selection has moved, which forgets the last one
	}
	return cmd
}

// beside is the place in stops delta from at, or from the cursor's when the
// open tab has no row (at -1) and the one the cursor was on has gone.
func (b *listBlock) beside(rows, stops []listRow, at, delta int) int {
	if at < 0 {
		at = 0                                                        // how many stops there are over its place
		if b.gone || b.cursor < len(rows) && rows[b.cursor].isBay() { // it's folded under that stage
			for i, r := range rows {
				if r.stop() && (i < b.cursor || i == b.cursor && b.above) {
					at++
				}
			}
		}
		if delta > 0 {
			at-- // next is the one after those
		}
	}
	return (at + delta + len(stops)) % len(stops)
}

// headedFor is the project the window is going to when the server hasn't
// listed it yet, "" for the main harness, else the one it's in.
func (m *Model) headedFor() string {
	project, _, coming := m.fixedComing()
	switch {
	case coming:
		return project
	case m.picked:
		return m.pickedTo
	case m.viewing() != "":
		return m.viewing()
	case m.goingTo(m.focused):
		return m.projectOf(m.focused)
	}
	return m.project
}

// walkPlaces goes delta (1 or -1) places through column 1, wrapping at the
// ends: Everything, the main harness, the top level, then each project that
// isn't folded away. From one that is, it goes on from its repo's heading. An
// open float closes, and so does search. With the columns hidden the bottom bar
// says when it's Everything.
func (m *Model) walkPlaces(delta int) tea.Cmd {
	m.closeFloats()
	m.leaveSearch()
	b, rows := m.shell.projects, m.col1Shown()
	at := 0 // Everything, with rows[i] at i+1
	if m.shell.scope != ScopeEverything {
		at = m.placeRow(rows) + 1
		// Back from a project folded away, the heading over it is next.
		if to := m.headedFor(); delta < 0 && at > 0 && rows[at-1].Kind == col1Repo && rows[at-1].Project != to {
			at++
		}
	}
	for {
		at = (at + delta + len(rows) + 1) % (len(rows) + 1)
		if at == 0 {
			cmd := m.SelectEverything()
			if sh := m.shellLayout(); !sh.Columns() && sh.Over == 0 {
				m.notice = "All projects" // the rail has no mark for it
			}
			return cmd
		}
		if r := rows[at-1]; r.Kind == col1Harness || r.Kind == col1Top || r.isProject() {
			b.lost = false
			b.list.find(cursorRows(rows), r.key())
			return b.land(m, rows)
		}
	}
}

// placeRow is the row of column 1 the window is on or going to, or the
// heading it's folded under, -1 for none.
func (m *Model) placeRow(rows []col1Row) int {
	project, tab := m.headedFor(), m.Selection().Tab
	_, which, coming := m.fixedComing()
	onHarness := project == "" && (which == "harness" || !coming && tab != "" && tab == m.topHarnessID())
	find := func(key string) int {
		return slices.IndexFunc(rows, func(r col1Row) bool { return r.key() == key })
	}
	if onHarness {
		return find(harnessRow)
	}
	if i := find(m.rowOf(project)); i >= 0 {
		return i
	}
	for _, p := range m.projects {
		if p.ID == project && p.Archived {
			return find(archivedRow)
		} else if p.ID == project {
			return find(repoRow(repoOf(p)))
		}
	}
	return -1
}
