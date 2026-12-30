package notesview

// This file is selecting with the mouse. A drag selects and letting go copies,
// as in any other tab. Backspace and delete take the selected text out; typing
// leaves it, as a drag is how the user copies and there's nothing here to undo with.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// pos is a place in a note: before character col of line row.
type pos struct{ row, col int }

func (p pos) before(q pos) bool { return p.row < q.row || p.row == q.row && p.col < q.col }

// spot is what's drawn at a place on the screen: the character between two
// positions, which are the same past the end of a line.
type spot struct{ from, to pos }

// selection is a press and where it has been dragged to.
type selection struct {
	x, y     int  // the press on the screen
	on       bool // it has been dragged, so there's something selected
	held     bool // the button is still down
	from, to spot
	endLine  int // the note's endLine at the press
}

type (
	// copiedMsg is text having been copied, or not.
	copiedMsg struct {
		lines int
		err   error
	}
	// edgeMsg is time to scroll again, with the pointer held past an edge.
	edgeMsg struct{}
)

// edgeEvery is how often a row is scrolled then.
const edgeEvery = 50 * time.Millisecond

// spotAt is what's drawn at column x of row row of the notes, counted from
// their first, or the end of the notes under them.
func (m *Model) spotAt(x, row int) spot {
	n := m.tabs[m.cur]
	w := max(m.w, 1)
	for i := range n.lines {
		gs := layout(n.lines[i], w)
		count := n.rowsOf(i, gs, w)
		if row >= count {
			row -= count
			continue
		}
		col := charAt(gs, row, x)
		to := col
		for _, g := range gs {
			// A wide character that didn't fit leaves the end of a row blank.
			if g.from == col && g.row == row && (x < g.x+g.w || row < lastRow(gs)) {
				to = g.to
			}
		}
		return spot{pos{i, col}, pos{i, to}}
	}
	last := len(n.lines) - 1
	end := pos{last, len(n.lines[last])}
	return spot{end, end}
}

// drag takes the selection to x, y. Past the top or the bottom row it
// scrolls for as long as the pointer is there.
func (m *Model) drag(x, y int) tea.Cmd {
	n := m.tabs[m.cur]
	s := n.sel
	if s == nil || !s.held || !s.on && x == s.x && y == s.y {
		return nil
	}
	s.on = true
	m.edgeX, m.edge = x, 0
	switch {
	case y < 1:
		m.edge = -1
	case y > m.bodyRows():
		m.edge = 1
	}
	m.extend(x, n.top+max(1, min(y, m.bodyRows()))-1)
	if m.edge == 0 || m.edging {
		return nil
	}
	m.edging = true
	return edgeTick()
}

func edgeTick() tea.Cmd { return tea.Tick(edgeEvery, func(time.Time) tea.Msg { return edgeMsg{} }) }

// extend takes the selection to column x of row row of the notes, and the
// cursor with it.
func (m *Model) extend(x, row int) {
	n := m.tabs[m.cur]
	s := n.sel
	s.to = m.spotAt(x, row)
	at := s.to.to
	if s.to.from.before(s.from.from) {
		at = s.to.from
	}
	n.row, n.col = at.row, at.col
	n.away = true // the pointer says what's shown, not the cursor
}

// scrollEdge scrolls a row while the pointer is held past an edge.
func (m *Model) scrollEdge() tea.Cmd {
	n := m.tabs[m.cur]
	if m.edge == 0 || n.sel == nil || !n.sel.held {
		m.edging = false
		return nil
	}
	was := n.top
	n.top += m.edge
	m.follow()
	row := n.top
	if m.edge > 0 {
		row += m.bodyRows() - 1
	}
	m.extend(m.edgeX, row)
	if n.top == was {
		m.edging = false // there's no more
		return nil
	}
	return edgeTick()
}

// letGo ends the drag, and copies what it selected.
func (m *Model) letGo() tea.Cmd {
	m.edge = 0
	s := m.tabs[m.cur].sel
	if s == nil || !s.held {
		return nil
	}
	s.held = false
	if !s.on {
		m.tabs[m.cur].sel = nil // a click
	}
	return m.copySelected()
}

// copySelected copies the selected text, if there is any. It's away from the
// editor's own work, as the clipboard's tool can take a while.
func (m *Model) copySelected() tea.Cmd {
	n := m.tabs[m.cur]
	from, to, ok := n.selected()
	if !ok {
		return nil
	}
	var parts []string
	for i := from.row; i <= to.row; i++ {
		start, end := 0, len(n.lines[i])
		if i == from.row {
			start = from.col
		}
		if i == to.row {
			end = to.col
		}
		parts = append(parts, string(n.lines[i][start:end]))
	}
	copyText := m.copy
	return func() tea.Msg {
		return copiedMsg{len(parts), copyText(strings.Join(parts, "\n"))}
	}
}

// copied has the footer say what came of copying.
func (m *Model) copied(msg copiedMsg) {
	switch {
	case msg.err != nil:
		m.notice = "couldn't copy: " + msg.err.Error()
	case msg.lines == 1:
		m.notice = "copied 1 line"
	default:
		m.notice = fmt.Sprintf("copied %d lines", msg.lines)
	}
}

// selected is where n's selected text starts and ends, not ok with none.
func (n *note) selected() (from, to pos, ok bool) {
	if n.sel == nil || !n.sel.on {
		return pos{}, pos{}, false
	}
	from, to = n.sel.from.from, n.sel.to.to
	if n.sel.to.from.before(from) {
		from, to = n.sel.to.from, n.sel.from.to
	}
	if last := len(n.lines) - 1; n.under && to.row == last {
		to = pos{last - 1, len(n.lines[last-1])} // that line isn't in the notes
	}
	return from, to, from.before(to)
}

// cutSelected takes the selected text out, and reports whether there was any.
func (n *note) cutSelected() bool {
	from, to, ok := n.selected()
	n.sel = nil
	if !ok {
		return false
	}
	n.lines[from.row] = slices.Concat(n.lines[from.row][:from.col], n.lines[to.row][to.col:])
	n.lines = slices.Delete(n.lines, from.row+1, to.row+1)
	n.crlf = slices.Delete(n.crlf, from.row, to.row)
	n.row, n.col = from.row, from.col
	return true
}

// rowText is row k of line i, laid out as gs, with what's selected of it
// reversed. The break after a line that's selected shows as a space.
func (n *note) rowText(i, k int, gs []glyph, w int) string {
	from, to, ok := n.selected()
	var out strings.Builder
	on, x := false, 0
	mark := func(now bool) {
		if now && !on {
			out.WriteString("\x1b[7m")
		} else if on && !now {
			out.WriteString("\x1b[27m")
		}
		on = now
	}
	for _, g := range gs {
		if g.row != k {
			continue
		}
		at := pos{i, g.from}
		mark(ok && !at.before(from) && at.before(to))
		out.WriteString(g.text)
		x = g.x + g.w
	}
	if ok && k == lastRow(gs) && x < w && i >= from.row && i < to.row {
		mark(true)
		out.WriteString(" ")
	}
	mark(false)
	return out.String()
}
