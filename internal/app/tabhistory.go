package app

// This file is the tab history: the tabs that closed recently, newest
// first, dropped from the top centre of the tab area as the notification
// list is, to reopen one. Ctrl+shift+t reopens the newest without it.

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// closedAsk is the id of the request for the closed tabs.
const closedAsk = "closed-tabs"

// openTabHistory drops the list, asking the server for the closed tabs.
// What the window last heard shows until the reply comes.
func (m *Model) openTabHistory() {
	l := newDropList(m.set.Vim)
	m.tabHist = &l
	m.mode, m.popupShown = modeTabHistory, false
	m.send(protocol.Message{Type: protocol.TypeClosedTabs, ID: closedAsk})
}

// closeTabHistory takes the list down.
func (m *Model) closeTabHistory() {
	m.tabHist = nil
	if m.mode == modeTabHistory {
		m.mode = modeTab
	}
}

// closedTabs takes the server's list of closed tabs: the reply to the
// window's ask, or the list sent to every window when it changes. An open
// list keeps its highlight on the same closed tab (a tab closing elsewhere
// puts a row above it), or at the same place when that tab has gone.
func (m *Model) closedTabs(msg protocol.Message) {
	if l := m.tabHist; l != nil && l.sel >= 0 && l.sel < len(m.closed) {
		on := m.closed[l.sel].ID
		if i := slices.IndexFunc(msg.Closed, func(c protocol.ClosedTab) bool { return c.ID == on }); i >= 0 {
			l.sel = i
		}
	}
	m.closed = msg.Closed
	m.tabHistoryClamp()
}

// tabHistoryClamp keeps the selection on a row and in view.
func (m *Model) tabHistoryClamp() {
	if l := m.tabHist; l != nil {
		l.clamp(len(m.closed), m.dropShown(len(m.closed)))
	}
}

// tabHistoryKey is a key while the list shows.
func (m *Model) tabHistoryKey(k string) {
	m.dropKey(m.tabHist, k, len(m.closed), keys.TabHistory, m.reopenClosed, m.closeTabHistory)
	m.tabHistoryClamp()
}

// tabHistoryClick is a click while the list shows: a row reopens its tab,
// and anywhere outside the box closes the list.
func (m *Model) tabHistoryClick(x, y int) {
	box, bx, by := m.tabHistoryBox()
	m.dropClick(m.tabHist, box, bx, by, x, y, len(m.closed), m.reopenClosed, m.closeTabHistory)
}

// reopenClosed asks the server to reopen closed tab i, by the id it had
// (the list may have moved on by the time the ask arrives), and closes
// the list. The server moves the window to it.
func (m *Model) reopenClosed(i int) {
	if i < 0 || i >= len(m.closed) {
		return
	}
	m.closeTabHistory()
	m.send(protocol.Message{Type: protocol.TypeReopen, Tab: m.closed[i].ID})
}

// tabHistoryBox draws the list, and where its top left goes: the top
// centre of the tab area, as the notification list. Each row has when the
// tab closed, its emoji and name, and its folder. It is "" when the area
// has no room.
func (m *Model) tabHistoryBox() (box string, x, y int) {
	l := m.tabHist
	if l == nil {
		return "", 0, 0
	}
	t := m.theme
	inner, ok := m.dropInner()
	if !ok {
		return "", 0, 0
	}
	base := lipgloss.NewStyle().Background(t.Raised)
	end := min(l.top+m.dropShown(len(m.closed)), len(m.closed))
	who := func(c protocol.ClosedTab) protocol.Notification {
		return protocol.Notification{Tab: c.ID, Name: c.Name, Emoji: c.Emoji}
	}
	whoW := 0
	for _, c := range m.closed[l.top:end] {
		whoW = max(whoW, ansi.StringWidth(m.noteWho(who(c))))
	}
	whoW = min(whoW, notesWho)
	const whenW = 9
	var rows []string
	for i := l.top; i < end; i++ {
		c := m.closed[i]
		bg := base
		if i == l.sel {
			bg = lipgloss.NewStyle().Background(t.Highlight)
		}
		st := bg.Foreground(t.Text)
		name := ansi.Truncate(m.noteWho(who(c)), whoW, "…")
		name += strings.Repeat(" ", whoW-ansi.StringWidth(name))
		when := m.noteWhen(c.At)
		lead := when + strings.Repeat(" ", max(whenW-ansi.StringWidth(when), 0)) + "  "
		nameCell := st.Render(name + "  ")
		if shape, coloured := m.symbolColoured(c.ID, c.Emoji, bg); shape != "" && strings.HasPrefix(name, shape) {
			nameCell = coloured + st.Render(strings.TrimPrefix(name, shape)+"  ")
		}
		room := max(inner-whenW-2-whoW-2, 1)
		row := bg.Foreground(t.Muted).Render(lead) + nameCell + bg.Foreground(t.Muted).Render(folder(c.Cwd, m.home, room))
		rows = append(rows, fitStyled(ansi.Truncate(row, inner, "…"), inner, bg))
	}
	if len(rows) == 0 {
		rows = []string{fitStyled(base.Foreground(t.Muted).Render("No closed tabs"), inner, base)}
	}
	return m.dropBox(" Tab history ", " enter reopen   "+m.dropMoves()+" move   esc close ", " enter reopen   esc close ", inner, rows)
}
