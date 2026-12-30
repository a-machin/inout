package app

// This file is taking a pane out of its split with the mouse: the button at the
// right end of its title, and its title dragged onto a column. The tab goes on
// as it was, only on its own.

import (
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The button is two boxes apart, not the × that closes things, as it closes
// nothing.
const (
	unsplitBoxes = "▯ ▯"
	unsplitLong  = " " + unsplitBoxes + " unsplit "
	unsplitShort = " " + unsplitBoxes + " "
	unsplitSays  = "Take out of the split"
	unsplitOn    = " " + unsplitSays + " " + unsplitBoxes + " " // under the pointer
)

// unsplitButton is the button of tab's pane on an edge w cells wide between its
// corners, "" with no split. The word goes before any of the title does.
func (m *Model) unsplitButton(tab string, w int) string {
	if m.splitWith(tab) < 0 || m.nothingOpen() || w < ansi.StringWidth(unsplitShort) {
		return ""
	}
	title, note := "", ""
	if tab == m.focused {
		head, mark := m.sideTitle(math.MaxInt32)
		title, note = strings.TrimSpace(head+" "+mark), m.hiddenPanes()
		if back := m.frameBack(); back != "" {
			note = " " + strings.TrimPrefix(note+" · "+back, " · ") + " "
		} else if note != "" {
			note = " " + note + " "
		}
	} else {
		title, _ = m.paneTitle(tab, math.MaxInt32)
		note = m.paneBack(tab)
	}
	if ansi.StringWidth(" "+title+" "+note+unsplitLong)+1 > w { // and a cell of edge
		return unsplitShort
	}
	return unsplitLong
}

// unsplitDrawn is the button as it's drawn now: with the pointer on it, it says
// what it does. With no tab open, tab is "", which is also no button pointed at.
func (m *Model) unsplitDrawn(tab string, w int) string {
	const least = 6 // of the title, and the spaces round it
	if tab != "" && m.hover.on && m.unsplitPointed(m.hover.x, m.hover.y) == tab && w >= ansi.StringWidth(unsplitOn)+least {
		return unsplitOn
	}
	return m.unsplitButton(tab, w)
}

// unsplitStyled is button in its colours.
func (m *Model) unsplitStyled(button string) string {
	colour := m.theme.Muted
	if button == unsplitOn {
		colour = m.theme.Text
	}
	return lipgloss.NewStyle().Foreground(colour).Render(button)
}

// unsplitAt is the tab whose button is at window cell x, y, "" for none. It
// goes by where the button is without the pointer on it, so the words that
// then show beside it don't move it.
func (m *Model) unsplitAt(x, y int) string {
	if len(m.splits) == 0 || m.link != linkUp || m.shell.float != nil || !m.takesPress() && m.mode != modeArrange ||
		!m.framed() || m.sideCovers() || m.coveredAt(x, y) {
		return ""
	}
	if id, _, _ := m.BlockAt(x, y); id != BlockTerminal && id != BlockNone {
		return "" // a column that has slid out over it
	}
	tab, r := m.paneAt(x, y), Rect{}
	if tab != "" {
		r = m.paneRect(tab)
	} else if m.panes() == nil {
		tab, r = m.focused, m.mainSplit().Term // it fills the panel
	}
	if tab == "" || y != r.Y {
		return ""
	}
	end := r.X + r.W - 1
	if x >= end || x < end-ansi.StringWidth(m.unsplitButton(tab, r.W-2)) {
		return ""
	}
	return tab
}

// unsplitPointed is the tab whose button the pointer lights at window cell x, y:
// while the mouse is held, only the one it was pressed on, as letting go on
// another does nothing.
func (m *Model) unsplitPointed(x, y int) string {
	tab, held := m.unsplitAt(x, y), m.shell.list.held
	if m.shell.drag != BlockNone && (held == nil || !held.unsplit || held.tab != tab) {
		return ""
	}
	return tab
}

// unsplitHover is what the pointer at window cell x, y lights of a button, as
// it's drawn with the pointer there.
func (m *Model) unsplitHover(x, y int) hoverSpot {
	tab := m.unsplitPointed(x, y)
	if tab == "" {
		return hoverSpot{}
	}
	r := m.paneRect(tab)
	if tab == m.focused {
		r = m.mainSplit().Term
	}
	was := m.hover
	defer func() { m.hover = was }()
	m.hover.on, m.hover.x, m.hover.y = true, x, y
	w := ansi.StringWidth(m.unsplitDrawn(tab, r.W-2))
	return rowSpot(r.X+r.W-1-w, y, w)
}

// holdUnsplit keeps press c when it's on a button, which is done as the button
// comes up, and reports whether it did.
func (m *Model) holdUnsplit(c tea.MouseClickMsg) bool {
	if c.Button != tea.MouseLeft {
		return false
	}
	tab := m.unsplitAt(c.X, c.Y)
	if tab == "" {
		return false
	}
	m.shell.list.held, m.shell.drag = &heldPress{click: c, paneTab: paneTab{tab: tab}, unsplit: true}, BlockTerminal
	return true
}

// unsplit takes tab out of its split for the mouse. The prefix is over then, as
// after a drop.
func (m *Model) unsplit(tab string) {
	if m.mode == modePrefix {
		m.mode, m.popupShown = modeTab, false
	}
	if tab == m.focused {
		m.dockLeave()
	}
	m.TakeOutPane(tab)
}

// unsplitDrop is the column a pane dragged by its title is over, which takes it
// out of its split when it's let go there, and whether it's over one.
func (m *Model) unsplitDrop() (Rect, bool) {
	held, x, y := m.shell.list.held, m.shell.dragX, m.shell.dragY
	if held == nil || !held.dragging || held.row != "" || m.splitWith(held.tab) < 0 || m.link != linkUp ||
		!m.takesPress() || m.shell.float != nil || m.coveredAt(x, y) {
		return Rect{}, false
	}
	switch id, _, _ := m.BlockAt(x, y); id {
	case BlockList, BlockSession:
		return m.shellLayout().Col2, true
	case BlockProjects:
		return m.blockRect(id)
	}
	return Rect{}, false
}
