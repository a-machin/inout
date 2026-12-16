package app

// This file is stepping: next and previous through every row of column 2, and
// with cmd through column 1's places. Each goes by the rows its column draws,
// top to bottom and round again, and leaves the keys in the block that has
// them. The numbers 1-9 are sessions only, and barorder.Rows' instead.

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/barorder"
)

// stop reports whether next and previous stop at row r: one that opens
// something in the terminal. Headings, the floating space's row and a harness
// with no tab are stepped over.
func (r listRow) stop() bool {
	return r.Selectable && r.Kind != lrHeading && r.Kind != lrText && (r.Kind != lrHarness || r.Tab != "")
}

// stops is the rows of column 2 next and previous go through, less
// what's folded.
func (b *listBlock) stops(m *Model) []listRow {
	return slices.DeleteFunc(b.rows(m), func(r listRow) bool {
		return !r.stop()
	})
}

// walk goes delta (1 or -1) rows through column 2, wrapping at the ends, from
// the row the window is on, or is waiting for (openRow). When that has gone
// (a flag clears as A gets there) it goes from its place, which the cursor
// has. From a tab that had no row in the list next goes to the first and
// previous to the last. An open float closes.
func (m *Model) walk(delta int) tea.Cmd {
	m.closeFloats()
	if m.shell.scope == ScopeProject && m.headedFor() != m.project {
		return nil // column 2 still lists the project A has left
	}
	b := m.shell.list
	stops := b.stops(m)
	if len(stops) == 0 {
		return nil
	}
	b.stopRename()
	rows := b.rows(m)
	b.sync(m, rows)
	at := openRow(m, stops)
	if at < 0 {
		at = 0 // how many stops there are over its place
		if b.gone {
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
	to := idOf(stops[(at+delta+len(stops))%len(stops)])
	b.put(rows, slices.IndexFunc(rows, func(r listRow) bool { return idOf(r) == to }))
	b.wheeled = false
	return b.land(m, rows)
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
	case m.goingTo(m.focused):
		return m.projectOf(m.focused)
	}
	return m.project
}

// walkPlaces goes delta (1 or -1) places through column 1, wrapping at the
// ends: Everything, the main harness, the top level, then each project that
// isn't folded away. From one that is, it goes on from its repo's heading. An
// open float closes, and so does search.
func (m *Model) walkPlaces(delta int) tea.Cmd {
	m.closeFloats()
	m.leaveSearch()
	b, rows := m.shell.projects, m.col1Shown()
	at := 0 // Everything, with rows[i] at i+1
	if m.shell.scope != ScopeEverything {
		at = m.placeRow(rows) + 1
	}
	// With no loose tabs the top level shows the main harness: one place.
	oneTop := m.topHarnessID() != "" && len(barorder.Rows(m.allTabs, m.projects, "")) == 0
	for {
		at = (at + delta + len(rows) + 1) % (len(rows) + 1)
		if at == 0 {
			return m.SelectEverything()
		}
		switch r := rows[at-1]; r.Kind {
		case col1Top:
			if oneTop {
				continue
			}
			fallthrough
		case col1Harness, col1Project:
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
	onHarness := project == "" && (m.harnessComing() || tab != "" && tab == m.topHarnessID())
	find := func(key string) int {
		return slices.IndexFunc(rows, func(r col1Row) bool { return r.key() == key })
	}
	if onHarness {
		return find(harnessRow)
	}
	if i := find(projectRow(project)); i >= 0 {
		return i
	}
	for _, p := range m.projects {
		if p.ID == project && p.Archived {
			return find(archivedRow)
		} else if p.ID == project {
			return find(repoRow(p.Repo))
		}
	}
	return -1
}
