package app

// This file is what the lists dropped from the top centre of the tab area
// share (the tab history and the plugin lists): how many rows show,
// moving through them, their keys, clicks, and the box they are drawn in.
// Each list keeps its own rows and says what Enter does with one.

import (
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
)

// dropList is where a dropped list is: the selected row, the first row in
// view, its moves, and whether the prefix was just pressed (so the next key
// may be the one that closes it). side, when set, takes ←/→ (h/l with vim
// on) count times, as the settings page does to change a value; shown, when
// set, is how many rows show, for a list that keeps rows for more below.
type dropList struct {
	sel, top int
	nav      *keys.Nav
	prefixed bool
	side     func(right bool, count int)
	shown    func() int
}

func newDropList(vim bool) dropList { return dropList{nav: keys.NewNav(vim)} }

// dropShown is how many of n rows show at once: at most about half the
// window's height, less the box's two edges.
func (m *Model) dropShown(n int) int {
	_, tabH := m.tabArea()
	return max(min(n, m.h/2-2, tabH-2), 1)
}

// clamp keeps the selection on one of n rows and in view, shown at a time.
func (l *dropList) clamp(n, shown int) {
	l.sel = max(min(l.sel, n-1), 0)
	l.top = max(min(l.top, l.sel), l.sel-shown+1)
	l.top = max(min(l.top, n-shown), 0)
}

// dropKey is key k for list l of n rows: the prefix then the toggle action
// runs closeList, as does Esc; Enter runs accept with the selected row; the
// moves move. The caller clamps afterwards, if the list is still open.
func (m *Model) dropKey(l *dropList, k string, n int, toggle keys.Action, accept func(i int), closeList func()) {
	if l.prefixed {
		l.prefixed = false
		if a, ok := m.keymap.AfterPrefix(k); ok && a == toggle {
			closeList()
		}
		return
	}
	if k == m.keymap.Prefix() {
		l.prefixed = true
		return
	}
	move, count, ok := l.nav.Feed(k)
	if !ok {
		return
	}
	count = max(count, 1)
	shown := m.dropShown(n)
	if l.shown != nil {
		shown = l.shown()
	}
	page := max(shown/2, 1)
	switch move {
	case keys.Up:
		l.sel -= count
	case keys.Down:
		l.sel += count
	case keys.HalfPageUp:
		l.sel -= page
	case keys.HalfPageDown:
		l.sel += page
	case keys.Top:
		l.sel = 0
	case keys.Bottom:
		l.sel = n - 1
	case keys.Left, keys.Right:
		if l.side != nil {
			l.side(move == keys.Right, count)
		}
	case keys.Accept:
		accept(l.sel)
	case keys.Cancel:
		closeList()
	}
}

// dropClick is a click at x, y on list l of n rows drawn as box at bx, by:
// a row runs accept with it, and anywhere outside the box runs closeList.
func (m *Model) dropClick(l *dropList, box string, bx, by, x, y, n int, accept func(i int), closeList func()) {
	w, h := lipgloss.Width(box), lipgloss.Height(box)
	if box == "" || x < bx || x >= bx+w || y < by || y >= by+h {
		closeList()
		return
	}
	if j := y - by - 1; j >= 0 && j < min(m.dropShown(n), n-l.top) && x > bx && x < bx+w-1 {
		l.sel = l.top + j
		accept(l.sel)
	}
}

// dropInner is the width a dropped list's rows are drawn to, and false
// when the tab area has no room for one.
func (m *Model) dropInner() (int, bool) {
	tabW, tabH := m.tabArea()
	limit := min(toastWidth, tabW-toastMargin)
	if limit < 12 || tabH < 3 {
		return 0, false
	}
	return limit - 4, true // the edges, and a space inside each
}

// dropMoves is how the bottom bar names the moves.
func (m *Model) dropMoves() string {
	if m.set.Vim {
		return "j/k"
	}
	return "↑/↓"
}

// dropHints are the bottom bar's buttons while a dropped list of n rows
// shows: enter, doing what do says, then more, the list's own keys. With no
// rows only esc does anything.
func (m *Model) dropHints(do string, n int, more ...Hint) []Hint {
	var out []Hint
	if n > 0 {
		out = append(out, Hint{Key: "⏎", Label: do, Press: "enter"})
		out = append(append(out, more...), Hint{Key: m.dropMoves(), Label: "move"})
	}
	return append(out, Hint{Key: "esc", Label: "close", Press: "esc"})
}

// dropBox draws a dropped list's rows (already drawn to inner) in a raised
// box with title, and says where its top left goes: the top centre of the
// tab area, as a toast. Its keys are in the bottom bar (dropHints).
func (m *Model) dropBox(title string, inner int, rows []string) (box string, x, y int) {
	return m.dropBoxFoot(title, "", inner, rows)
}

// dropBoxFoot is dropBox with foot, when not "", on its bottom edge.
func (m *Model) dropBoxFoot(title, foot string, inner int, rows []string) (box string, x, y int) {
	tabW, _ := m.tabArea()
	ox, oy := m.tabOrigin()
	box = m.raisedBox(ansi.Truncate(title, inner, ""), foot, rows)
	w := lipgloss.Width(box)
	return box, ox + max((tabW-w)/2, 0), oy
}
