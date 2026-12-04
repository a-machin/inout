package app

// This file is the notification centre: the list of past toasts and notes
// from every tab, dropped from the top centre of the tab area over the tab
// (nothing is dimmed, and any toast showing stays) to go back to one and
// jump to its tab.

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// notesKept is how many entries the window keeps; the server keeps the same.
const notesKept = 500

// notifyList is the notification list while it shows.
type notifyList struct {
	sel, top int
	nav      *keys.Nav
	seen     int64 // entries after this (unix ms) are new
	prefixed bool  // the prefix was pressed, so the next key may be N
}

// notesTitle is the box's top edge.
const notesTitle = " Notifications"

// notesAsk is the id of the request for the history.
const notesAsk = "notifications"

// openNotifications drops the list, asking the server for the history. What
// the window has heard since it started shows until the reply comes.
func (m *Model) openNotifications() {
	m.notes = &notifyList{nav: keys.NewNav(m.set.Vim), seen: m.notesSeen}
	m.mode, m.popupShown = modeNotifications, false
	m.send(protocol.Message{Type: protocol.TypeNotifications, ID: notesAsk})
}

// closeNotifications takes the list down; what it showed counts as seen.
func (m *Model) closeNotifications() {
	m.notes = nil
	m.mode = modeTab
	m.notesSeen = m.now().UnixMilli()
	m.rememberDock() // keeps the time for every window
}

// notesHistory takes the server's reply, the whole history newest first.
func (m *Model) notesHistory(msg protocol.Message) {
	list := msg.Notifications
	if len(list) > notesKept {
		list = list[:notesKept]
	}
	// Entries heard after the server made the reply stay in front of it.
	var newer []protocol.Notification
	for _, n := range m.notesAll {
		if len(list) > 0 && n.At > list[0].At {
			newer = append(newer, n)
		}
	}
	m.notesAll = append(newer, list...)
	m.notesClamp()
}

// notified takes one new entry from the server. One already held (the reply
// and the push can cross) isn't added twice.
func (m *Model) notified(msg protocol.Message) {
	for _, n := range msg.Notifications {
		if n.Kind == "" {
			continue
		}
		dup := false
		for _, have := range m.notesAll[:min(len(m.notesAll), 20)] {
			dup = dup || have == n
		}
		if dup {
			continue
		}
		m.notesAll = append([]protocol.Notification{n}, m.notesAll[:min(len(m.notesAll), notesKept-1)]...)
		if l := m.notes; l != nil && l.sel > 0 {
			l.sel++ // stays on the entry it was on
		}
	}
	m.notesClamp()
}

// notesClamp keeps the selection on a row and in view.
func (m *Model) notesClamp() {
	l := m.notes
	if l == nil {
		return
	}
	l.sel = max(min(l.sel, len(m.notesAll)-1), 0)
	rows := m.notesRows()
	l.top = max(min(l.top, l.sel), l.sel-rows+1)
	l.top = max(min(l.top, len(m.notesAll)-rows), 0)
}

// notesRows is how many entries show at once: at most about half the
// window's height, less the box's two edges.
func (m *Model) notesRows() int {
	_, tabH := m.tabArea()
	return max(min(len(m.notesAll), m.h/2-2, tabH-2), 1)
}

// notesUnseen is how many entries arrived since the list was last closed.
func (m *Model) notesUnseen() int {
	n := 0
	for _, e := range m.notesAll {
		if e.At > m.notes.seen {
			n++
		}
	}
	return n
}

// notifyKey is a key while the list shows.
func (m *Model) notifyKey(k string) tea.Cmd {
	l := m.notes
	if l.prefixed {
		l.prefixed = false
		if a, ok := m.keymap.AfterPrefix(k); ok && a == keys.Notifications {
			m.closeNotifications()
		}
		return nil
	}
	if k == m.keymap.Prefix() {
		l.prefixed = true
		return nil
	}
	move, count, ok := l.nav.Feed(k)
	if !ok {
		return nil
	}
	count = max(count, 1)
	page := max(m.notesRows()/2, 1)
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
		l.sel = len(m.notesAll) - 1
	case keys.Accept:
		m.notesGo(l.sel)
	case keys.Cancel:
		m.closeNotifications()
	}
	m.notesClamp()
	return nil
}

// notesGo goes to entry i's tab and closes the list. A tab that has gone
// says so in the strip and the list stays.
func (m *Model) notesGo(i int) {
	if i < 0 || i >= len(m.notesAll) {
		return
	}
	n := m.notesAll[i]
	switch {
	case n.Tab == "":
		m.notice = "That one isn't about a tab."
	case !m.isTab(n.Tab):
		m.notice = "That tab has closed."
	default:
		m.closeNotifications()
		m.focusAsInput(n.Tab)
	}
}

// notifyClick is a click while the list shows: a row goes to its tab, and
// anywhere outside the box closes the list.
func (m *Model) notifyClick(x, y int) {
	box, bx, by := m.notesBox()
	w, h := lipgloss.Width(box), lipgloss.Height(box)
	if box == "" || x < bx || x >= bx+w || y < by || y >= by+h {
		m.closeNotifications()
		return
	}
	if j := y - by - 1; j >= 0 && j < min(m.notesRows(), len(m.notesAll)-m.notes.top) && x > bx && x < bx+w-1 {
		m.notes.sel = m.notes.top + j
		m.notesGo(m.notes.sel)
	}
}

// noteWhen is when entry at happened, as the list says it: the time today,
// "yesterday", else the day and month.
func (m *Model) noteWhen(at int64) string {
	now := m.now()
	t := time.UnixMilli(at).In(now.Location())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch {
	case !t.Before(today):
		return t.Format("15:04")
	case !t.Before(today.AddDate(0, 0, -1)):
		return "yesterday"
	}
	return t.Format("02 Jan")
}

// noteWho is who entry n is from: the tab's emoji and name as they were, or
// the plugin's name when it isn't about a tab.
func (m *Model) noteWho(n protocol.Notification) string {
	who := cleanLine(n.Name)
	if who == "" {
		who = cleanLine(n.Plugin)
	}
	if n.Emoji != "" && m.set.TabIcons != "off" {
		if m.set.TabIcons == "symbols" {
			shape, _ := symbolFor(m.symbolSlots(), n.Tab, n.Emoji)
			who = shape + " " + who
		} else {
			who = n.Emoji + " " + who
		}
	}
	return who
}

// notifyText is what entry n says, the kind's word first where it has one.
func notifyText(n protocol.Notification) string {
	text := cleanLine(n.Text)
	switch n.Kind {
	case protocol.NotifyNeedsYou:
		return "needs you: " + text
	case protocol.NotifyDone:
		return "done: " + text
	case protocol.NotifyOffer:
		return "offered: " + text
	case protocol.NotifyStopped:
		return "stopped: " + text
	}
	return text
}

// notesWho is the widest the who column gets.
const notesWho = 22

// notesBox draws the list, and where its top left goes: the top centre of
// the tab area, as a toast, no wider than a toast or the screen. It is ""
// when the area has no room.
func (m *Model) notesBox() (box string, x, y int) {
	l := m.notes
	if l == nil {
		return "", 0, 0
	}
	t := m.theme
	tabW, tabH := m.tabArea()
	ox, oy := m.tabOrigin()
	limit := min(toastWidth, tabW-toastMargin)
	if limit < 12 || tabH < 3 {
		return "", 0, 0
	}
	inner := limit - 4 // the edges, and a space inside each
	base := lipgloss.NewStyle().Background(t.Raised)
	rowsN := m.notesRows()
	end := min(l.top+rowsN, len(m.notesAll))

	whoW := 0
	for _, n := range m.notesAll[l.top:end] {
		whoW = max(whoW, ansi.StringWidth(m.noteWho(n)))
	}
	whoW = min(whoW, notesWho)
	const whenW = 9
	var rows []string
	for i := l.top; i < end; i++ {
		n := m.notesAll[i]
		fg := t.Text
		if n.At <= l.seen {
			fg = t.Muted
		}
		bg := base
		if i == l.sel {
			bg = lipgloss.NewStyle().Background(t.Highlight)
		}
		st := bg.Foreground(fg)
		who := ansi.Truncate(m.noteWho(n), whoW, "…")
		who += strings.Repeat(" ", whoW-ansi.StringWidth(who))
		lead := m.noteWhen(n.At) + strings.Repeat(" ", max(whenW-ansi.StringWidth(m.noteWhen(n.At)), 0)) + "  "
		whoCell := st.Render(who + "  ")
		if shape, coloured := m.symbolColoured(n.Tab, n.Emoji, bg); shape != "" && strings.HasPrefix(who, shape) {
			whoCell = coloured + st.Render(strings.TrimPrefix(who, shape)+"  ")
		}
		row := st.Render(lead) + whoCell + st.Render(notifyText(n))
		rows = append(rows, fitStyled(ansi.Truncate(row, inner, "…"), inner, bg))
	}
	if len(rows) == 0 {
		rows = []string{fitStyled(base.Foreground(t.Muted).Render("Nothing yet"), inner, base)}
	}
	title := notesTitle
	if n := m.notesUnseen(); n > 0 {
		title += " · " + strconv.Itoa(n) + " new"
	}
	title += " "
	move := "↑/↓"
	if m.set.Vim {
		move = "j/k"
	}
	footer := " enter go to tab   " + move + " move   esc close "
	if ansi.StringWidth(footer) > inner {
		footer = " enter go   esc close "
	}
	title, footer = ansi.Truncate(title, inner, ""), ansi.Truncate(footer, inner, "")
	box = m.raisedBox(title, footer, rows)
	w := lipgloss.Width(box)
	return box, ox + max((tabW-w)/2, 0), oy
}
