package app

// This file is the list block, column 2's top: the project the window is
// in, the top level's loose tabs, or Everything's lists. Its rows are
// built in listrows.go and drawn in listdraw.go; here are the cursor, the
// keys and the mouse.

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// listBlock is column 2's list.
type listBlock struct {
	emptyBlock
	cursor int             // the row the cursor is on, an index into rows; always a Selectable one
	on     rowID           // what that row stands for, to find it again when rows come and go
	listed string          // what column 2 listed when the cursor was put there (listing)
	top    int             // the first row drawn
	away   bool            // the wheel scrolled the cursor out of sight
	folded map[string]bool // the folded headings, by foldKey
}

func newListBlock() *listBlock { return &listBlock{} }

// Title names what column 2 lists: Everything's lists while Everything is
// picked, else the window's project, or the top level.
func (*listBlock) Title(m *Model) (left, right string) {
	switch {
	case m.shell.scope == ScopeEverything:
		return "EVERYTHING", "⏎ open"
	case m.project == "":
		return "TOP LEVEL", "⏎ open"
	}
	return "PROJECT", "⏎ open"
}

// Rows is 0: the list takes what the Session block leaves.
func (*listBlock) Rows(m *Model, w, avail int) int { return 0 }

// tabInfo is tab id, and whether the window knows it.
func (m *Model) tabInfo(id string) (protocol.TabInfo, bool) {
	for _, t := range m.allTabs {
		if t.ID == id {
			return t, true
		}
	}
	return protocol.TabInfo{}, false
}

// forumTab is the window's project's forum tab, "" when it has none open.
func (m *Model) forumTab() string {
	if m.project == "" {
		return ""
	}
	for _, t := range m.allTabs {
		if t.ProjectID == m.project && t.Kind == "forum" {
			return t.ID
		}
	}
	return ""
}

// rowID is what a row stands for, whatever its place in the list.
type rowID struct {
	kind listRowKind
	id   string
}

// idOf is row r's identity: a session's tab, a heading's group. The
// project's Harness, Forum and Board rows are one of a kind and are there
// before their tabs are, so they go by kind alone; Everything's harness
// rows (which have a group) go by tab.
func idOf(r listRow) rowID {
	switch {
	case r.Kind == lrSession || r.Kind == lrHarness && r.Group != "":
		return rowID{r.Kind, r.Tab}
	case r.Kind == lrHeading:
		return rowID{r.Kind, r.Group}
	}
	return rowID{kind: r.Kind}
}

// put puts the cursor on row i. The list scrolls to it when it's drawn.
func (b *listBlock) put(rows []listRow, i int) {
	if i < 0 || i >= len(rows) {
		b.cursor, b.on = 0, rowID{}
		return
	}
	if id := idOf(rows[i]); id != b.on {
		b.on, b.away = id, false
	}
	b.cursor = i
}

// row is the row the cursor is on, and whether there is one: a list with
// nothing to select has none.
func (b *listBlock) row(rows []listRow) (listRow, bool) {
	if b.cursor < 0 || b.cursor >= len(rows) || !rows[b.cursor].Selectable {
		return listRow{}, false
	}
	return rows[b.cursor], true
}

// nearest is the Selectable row nearest place i, the one below when two
// are as near, or -1 when there is none.
func nearest(rows []listRow, i int) int {
	i = max(min(i, len(rows)-1), 0)
	for d := range len(rows) {
		for _, at := range []int{i + d, i - d} {
			if at >= 0 && at < len(rows) && rows[at].Selectable {
				return at
			}
		}
	}
	return -1
}

// openRow is the place of the open session's row (the forum's and the
// board's too), -1 for none.
func openRow(m *Model, rows []listRow) int {
	open := m.Selection().Tab
	if open == "" {
		return -1
	}
	return slices.IndexFunc(rows, func(r listRow) bool { return r.Selectable && r.Tab == open })
}

// home puts the cursor on the open session's row, else the first session,
// else ✳ Harness, else the first row it can be on.
func (b *listBlock) home(m *Model, rows []listRow) {
	i := openRow(m, rows)
	for _, kind := range []listRowKind{lrSession, lrHarness} {
		if i < 0 {
			i = slices.IndexFunc(rows, func(r listRow) bool { return r.Kind == kind })
		}
	}
	if i < 0 {
		i = nearest(rows, 0)
	}
	b.put(rows, i)
}

// sync finds the cursor's row again in rows, which may have moved or gone
// since: when it has gone the cursor goes to the nearest row at its place.
// When column 2 lists something else the cursor starts again at home, and
// without focus it follows the open session.
func (b *listBlock) sync(m *Model, rows []listRow) {
	if now := listing(m); now != b.listed {
		b.listed, b.top, b.away = now, 0, false
		b.home(m, rows)
		return
	}
	if m.shell.focus != BlockList {
		if i := openRow(m, rows); i >= 0 {
			b.put(rows, i)
			return
		}
	}
	if i := slices.IndexFunc(rows, func(r listRow) bool { return r.Selectable && idOf(r) == b.on }); i >= 0 {
		b.cursor = i // the same row: it stays scrolled out of sight if the wheel put it there
		return
	}
	b.put(rows, nearest(rows, b.cursor))
}

// move moves the cursor n Selectable rows (+ down), stopping at the ends,
// and reports whether it moved.
func (b *listBlock) move(rows []listRow, n int) bool {
	var stops []int
	at := 0
	for i, r := range rows {
		if r.Selectable {
			if i == b.cursor {
				at = len(stops)
			}
			stops = append(stops, i)
		}
	}
	if len(stops) == 0 {
		return false
	}
	was := b.cursor
	b.put(rows, stops[max(min(at+n, len(stops)-1), 0)])
	b.away = false
	return b.cursor != was
}

// Focused puts the cursor on the open session's row (see home).
func (b *listBlock) Focused(m *Model, from BlockID) {
	b.listed, b.away = listing(m), false
	b.home(m, b.rows(m))
}

// Do moves the cursor, opening the session or forum it lands on; enter on
// a session or the forum goes there and into the terminal, and on ✳
// Harness drops down this project's harness; a number opens that session.
// The rest (close, rename, move) act on the open session, which is the
// highlighted one, as from the terminal.
func (b *listBlock) Do(m *Model, a keys.Action, n int) (bool, tea.Cmd) {
	rows := b.rows(m)
	b.sync(m, rows)
	switch a {
	case keys.ListDown, keys.ListUp, keys.ListTop, keys.ListBottom:
		if !b.move(rows, listStep(a, n, len(rows))) {
			return false, nil // at the end: the shell moves focus on
		}
		return true, b.land(m, rows)
	case keys.ListOpen:
		r, ok := b.row(rows)
		switch {
		case !ok:
		case r.Kind == lrHarness:
			return true, m.do(keys.Harness)
		case r.Kind == lrForum:
			m.goToForum()
			m.Focus(BlockTerminal)
		case r.Kind == lrSession:
			cmd := m.SelectTab(r.Tab)
			m.Focus(BlockTerminal)
			return true, cmd
		}
		return true, nil
	}
	if num := a.TabNumber(); num > 0 && m.shell.scope == ScopeProject {
		i := slices.IndexFunc(rows, func(r listRow) bool { return r.Num == num })
		if i < 0 {
			return true, nil
		}
		b.put(rows, i)
		return true, m.SelectTab(rows[i].Tab)
	}
	return false, nil
}

// land opens the session the cursor landed on, or the forum when the
// project has its tab open; any other row opens nothing (j/k never opens a
// float).
func (b *listBlock) land(m *Model, rows []listRow) tea.Cmd {
	if r, ok := b.row(rows); ok && (r.Kind == lrSession || r.Kind == lrForum) {
		return m.SelectTab(r.Tab)
	}
	return nil
}

// Mouse opens the row clicked, as enter does.
func (b *listBlock) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	rows := b.rows(m)
	i := b.top + e.Y
	if e.Y < 0 || i >= len(rows) || !rows[i].Selectable {
		return nil
	}
	b.put(rows, i)
	_, cmd := b.Do(m, keys.ListOpen, 1)
	return cmd
}

// Wheel scrolls the list, the cursor staying where it is.
func (b *listBlock) Wheel(m *Model, delta int) {
	rows := b.rows(m)
	b.sync(m, rows)
	h, _ := b.height(m)
	b.top = max(min(b.top+delta, len(rows)-h), 0)
	b.away = b.cursor < b.top || b.cursor >= b.top+h
}
