package app

// This file is rowList, the plain list the column blocks draw until their
// workstreams replace it (1C, 1D): rows with a number, a name and a short
// state at the right, and a cursor of the block's own. A block builds its
// rows from the model each time it needs them, so the cursor is kept by
// the row's key as well as its place: rows come and go as tabs do, and the
// cursor stays on the same row when it can.

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// row is one row of a plain list.
type row struct {
	key     string // what the row stands for, unique in its list ("t:<tab id>", "p:<project id>", "harness")
	text    string
	num     int    // its number, 0 for none
	state   string // the short state or key at its right ("●", "◌", "^⇧s")
	heading bool   // a heading (SESSIONS, WAITING): drawn muted, never numbered
}

// rowList is a block's cursor over its rows and how far they're scrolled.
type rowList struct {
	cur int    // the cursor's place
	key string // the key of the row the cursor is on
	top int    // the first row shown
	// seen is the cursor's place when the list last scrolled to keep it
	// in sight, and h how many rows were shown then, so the list scrolls
	// to it only when it moves (or the list's height changes), and the
	// wheel can scroll it out of sight.
	seen, h int
}

// sync puts the cursor back on its row in rows, which may have moved or
// gone since the cursor was put there. When it has gone, the cursor goes
// to the row keyed fallback if there is one, else stays at its place
// (the last row if the list got shorter).
func (l *rowList) sync(rows []row, fallback string) {
	if l.find(rows, l.key) {
		return
	}
	if fallback != "" && l.find(rows, fallback) {
		return
	}
	l.at(rows, l.cur)
}

// find puts the cursor on the row keyed key, reporting whether there is one.
func (l *rowList) find(rows []row, key string) bool {
	if key == "" {
		return false
	}
	for i, r := range rows {
		if r.key == key {
			l.cur, l.key = i, key
			return true
		}
	}
	return false
}

// at puts the cursor on row i, kept inside the list.
func (l *rowList) at(rows []row, i int) {
	if len(rows) == 0 {
		l.cur, l.key = 0, ""
		return
	}
	l.cur = max(min(i, len(rows)-1), 0)
	l.key = rows[l.cur].key
}

// move moves the cursor n rows (+ down), stopping at the ends, and reports
// whether it moved: false at the end it was moving towards.
func (l *rowList) move(rows []row, n int) bool {
	was := l.cur
	l.at(rows, l.cur+n)
	return l.cur != was
}

// row is the row the cursor is on, and whether there is one.
func (l *rowList) row(rows []row) (row, bool) {
	if l.cur < 0 || l.cur >= len(rows) {
		return row{}, false
	}
	return rows[l.cur], true
}

// view draws rows w×h: a number column as wide as the widest number, the
// name, and the state right-aligned. The row keyed current (the project
// or the session the screen is on) is marked with › at the left; the
// cursor's row has the selected background, but only while the block has
// focus. The list scrolls to keep the cursor in sight when it has moved
// or the list's height has changed.
func (l *rowList) view(m *Model, rows []row, w, h int, focused bool, current string) string {
	if h <= 0 || w <= 0 {
		return ""
	}
	if l.cur != l.seen || h != l.h {
		if l.cur < l.top {
			l.top = l.cur
		}
		if l.cur >= l.top+h {
			l.top = l.cur - h + 1
		}
		l.seen = l.cur
	}
	l.top = max(min(l.top, len(rows)-h), 0)
	l.h = h
	numW := 0
	for _, r := range rows {
		if r.num > 0 {
			numW = max(numW, len(strconv.Itoa(r.num)))
		}
	}
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	accent := lipgloss.NewStyle().Foreground(m.theme.Accent)
	var out []string
	for i := l.top; i < len(rows) && i < l.top+h; i++ {
		r := rows[i]
		mark := " "
		if r.key == current && current != "" {
			mark = accent.Render("›")
		}
		left := mark
		if r.heading {
			left += muted.Render(r.text)
		} else {
			if numW > 0 {
				num := strings.Repeat(" ", numW)
				if r.num > 0 {
					num = strings.Repeat(" ", numW-len(strconv.Itoa(r.num))) + strconv.Itoa(r.num)
				}
				left += muted.Render(num) + " "
			}
			left += r.text
		}
		right := ""
		if r.state != "" {
			right = muted.Render(r.state) + " "
		}
		rw := ansi.StringWidth(right)
		line := fit(left, max(w-rw, 0)) + right
		if ansi.StringWidth(line) > w {
			line = fit(left, w)
		}
		if focused && i == l.cur {
			line = lipgloss.NewStyle().Background(m.theme.Selected).Render(ansi.Strip(line))
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// wheel scrolls the list delta rows (+ down) without moving the cursor,
// kept between the top and the last row shown at the bottom.
func (l *rowList) wheel(rows []row, delta int) {
	l.top = max(min(l.top+delta, len(rows)-l.h), 0)
}

// rowAt is the place of the row drawn y rows down the list, and whether
// a row is drawn there.
func (l *rowList) rowAt(rows []row, y int) (int, bool) {
	i := l.top + y
	return i, y >= 0 && i < len(rows)
}

// click puts the cursor on the row drawn y rows down the list and reports
// whether there's a row there to open. Only a left press counts.
func (l *rowList) click(rows []row, e BlockMouse, y int) bool {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return false
	}
	i, ok := l.rowAt(rows, y)
	if ok {
		l.at(rows, i)
	}
	return ok
}

// tabState is the short state at the right of tab t's row: ● needs you,
// ◌ working, ✓ done, nothing for a tab with no Claude doing anything.
func tabState(t protocol.TabInfo) string {
	switch {
	case t.State == "needs_you" || t.NeedsYou != "":
		return "●"
	case t.State == "working":
		return "◌"
	case t.State == "done":
		return "✓"
	}
	return ""
}
