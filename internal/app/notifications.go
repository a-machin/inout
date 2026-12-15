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
	dropList
	seen int64 // entries after this (unix ms) are new
}

// notesTitle is the box's top edge.
const notesTitle = " Notifications"

// notesAsk is the id of the request for the history.
const notesAsk = "notifications"

// openNotifications drops the list, asking the server for the history. What
// the window has heard since it started shows until the reply comes.
func (m *Model) openNotifications() {
	m.notes = &notifyList{dropList: newDropList(m.set.Vim), seen: m.notesSeen}
	m.mode, m.popupShown = modeNotifications, false
	m.send(protocol.Message{Type: protocol.TypeNotifications, ID: notesAsk})
}

// closeNotifications takes the list down; what it showed counts as seen.
func (m *Model) closeNotifications() {
	m.notes = nil
	m.mode = modeTab
	m.notesSeen = m.now().UnixMilli()
	m.rememberState() // keeps the time for every window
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
	if l := m.notes; l != nil {
		l.clamp(len(m.notesAll), m.notesRows())
	}
}

// notesRows is how many entries show at once.
func (m *Model) notesRows() int { return m.dropShown(len(m.notesAll)) }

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
	m.dropKey(&m.notes.dropList, k, len(m.notesAll), keys.Notifications, m.notesGo, m.closeNotifications)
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
		m.leaveSearch()
		m.focusAsInput(n.Tab)
	}
}

// notifyClick is a click while the list shows: a row goes to its tab, and
// anywhere outside the box closes the list.
func (m *Model) notifyClick(x, y int) {
	box, bx, by := m.notesBox()
	m.dropClick(&m.notes.dropList, box, bx, by, x, y, len(m.notesAll), m.notesGo, m.closeNotifications)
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
	inner, ok := m.dropInner()
	if !ok {
		return "", 0, 0
	}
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
	return m.dropBox(title, " enter go to tab   "+m.dropMoves()+" move   esc close ", " enter go   esc close ", inner, rows)
}
