package app

// This file is the gutter of relative line numbers down the left of the
// tab area. With "always" its width comes out of the tab's columns for
// good, so the program draws beside it. With "copy" it never resizes the
// program: history and copy mode's frozen screen keep their full width,
// and copy mode pans the view sideways to keep its cursor in sight.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
)

// gutterMinDigits is the fewest digits the gutter makes room for.
// gutterMinTab is the narrowest the tab may be left beside a gutter.
const gutterMinDigits, gutterMinTab = 3, 10

func (m *Model) gutterShown() bool {
	if m.termID() == "" {
		return false
	}
	switch m.set.LineNumbers {
	case "always":
		return true
	case "copy":
		// It doesn't come up for a mouse drag: the text under the pointer
		// would move. Copy mode has the scrollback on whoever started it.
		return m.scroll.on && !(m.copy != nil && m.copy.bare)
	}
	return false
}

// gutterWidth is the focused terminal's gutter's width with its space, or
// 0 when it doesn't show.
func (m *Model) gutterWidth() int {
	if !m.gutterShown() {
		return 0
	}
	return m.gutterFor(m.termArea())
}

// gutterFor is the width of a gutter beside a terminal w×h, or 0 when there
// isn't room. It is sized for the most lines a terminal holds (its history
// and its screen), so it doesn't change width as you scroll.
func (m *Model) gutterFor(w, h int) int {
	g := max(len(strconv.Itoa(max(m.set.Scrollback, 0)+h)), gutterMinDigits) + 1
	if w-g < gutterMinTab {
		return 0
	}
	return g
}

// shrink is the columns the gutter takes from the focused terminal's
// program: all of it with "always", none otherwise.
func (m *Model) shrink() int {
	if !m.gutterShown() {
		return 0
	}
	return m.shrinkFor(m.termArea())
}

// shrinkFor is the columns the gutter takes from a program drawn w×h.
func (m *Model) shrinkFor(w, h int) int {
	if m.set.LineNumbers != "always" {
		return 0
	}
	return m.gutterFor(w, h)
}

// syncGutter takes the gutter's width for drawing, and tells the server
// the tab's new width when, and only when, the columns the gutter takes
// from the program changed.
func (m *Model) syncGutter() {
	m.gutter = m.gutterWidth()
	if m.shrink() != m.sentShrink {
		if m.openTabFloat() == nil && m.panes() != nil {
			m.leaveCopy() // as the other panes do at a new size (keepPlaces)
			m.gutter = m.gutterWidth()
		}
		m.sendShow()
	}
}

// gutterRows draws the gutter for tabH rows: the cursor's row shows its
// line number counted from the oldest line the view can reach (see floor),
// every other row its distance from the cursor.
func (m *Model) gutterRows(tabH int) string {
	cursor := m.screenTop()
	if s := m.screens[m.termID()]; s != nil {
		cursor += s.cursor.Y
	}
	if m.copy != nil {
		cursor = m.copy.cur.row
	}
	return m.gutterLines(cursor, m.floor(), m.viewTop(), m.gutter, tabH, m.promptsOf(m.termID()))
}

// paneGutter is the gutter's width in a pane without the keys, w by h: as it
// would be with them.
func (m *Model) paneGutter(tab string, w, h int) int {
	if m.set.LineNumbers == "copy" && m.parked[tab] != nil {
		return m.gutterFor(w, h)
	}
	return m.shrinkFor(w, h)
}

// liveGutterRows draws a gutter width wide for a terminal without the keys: a
// pane, or the tab under the float.
func (m *Model) liveGutterRows(id string, width, rows int) string {
	s := m.screens[id]
	if s == nil {
		return ""
	}
	top := s.top()
	if sb := m.parked[id]; sb != nil {
		top = sb.top
	}
	return m.gutterLines(s.top()+s.cursor.Y, s.dropped, top, width, rows, m.promptsOf(id))
}

// gutterLines is rows gutter rows width wide, the first for line top. A
// line where one of A's prompts starts has › before its number.
func (m *Model) gutterLines(cursor, oldest, top, width, n int, prompts []int) string {
	distance := lipgloss.NewStyle().Foreground(m.theme.Muted)
	current := lipgloss.NewStyle().Foreground(m.theme.Focus)
	rows := make([]string, n)
	for y := range rows {
		line := top + y
		d, style := line-cursor, distance
		if d < 0 {
			d = -d
		}
		if d == 0 {
			d, style = line-oldest+1, current
		}
		text := strconv.Itoa(d)
		if slices.Contains(prompts, line) {
			text = "›" + text
		}
		cell := fmt.Sprintf("%*s ", width-1, text)
		if utf8.RuneCountInString(text) >= width {
			cell = text // a number that already fills the gutter gives up its space for the ›
		}
		rows[y] = style.Render(cell)
	}
	return strings.Join(rows, "\n")
}
