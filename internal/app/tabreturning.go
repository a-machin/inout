package app

// This file is the time after a server restart when a tab is listed and has
// no program yet. The server brings its tabs back one at a time, Claude's a
// second and a half apart, and drops a key for one it hasn't got to. So what A
// types for such a tab is held here until it's back. Over it a float holds
// that itself, and drops it once A leaves (float.go), and a project's notes
// are kept whatever happens (keepNote).

import (
	"maps"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/protocol"
)

// tabComingBack is in place of the session on screen until it's back.
const tabComingBack = "Bringing this tab back…"

// tabMoving is there instead for one whose program runs on, when it's slow to
// answer after a move to a new build.
const tabMoving = "Still moving this tab to the new InOut. It's running, and is back once it answers…"

// backSlow is how long bringing the tabs back takes before the bottom bar
// counts them.
const backSlow = time.Second

// countBack follows a new list of tabs, for backBar.
func (m *Model) countBack() {
	m.backLeft, m.backMoving = 0, 0
	for _, t := range m.allTabs {
		if t.Returning {
			m.backLeft++
			if t.Moving {
				m.backMoving++
			}
		}
	}
	switch {
	case m.backLeft == 0:
		m.backSince = time.Time{}
	case m.backSince.IsZero():
		m.backSince = m.now()
	}
}

// backBar is the bottom bar's count of the tabs that are back, "" when all are
// or it has only just begun.
func (m *Model) backBar() string {
	if m.backLeft == 0 || m.now().Sub(m.backSince) < backSlow {
		return ""
	}
	switch {
	case m.backMoving == 1 && m.backLeft == 1:
		return "1 tab still moving"
	case m.backMoving == m.backLeft:
		return strconv.Itoa(m.backMoving) + " tabs still moving"
	}
	return strconv.Itoa(len(m.allTabs)-m.backLeft) + " of " + strconv.Itoa(len(m.allTabs)) + " tabs back"
}

// comingText is what's in place of tab id, which comes back.
func (m *Model) comingText(id string) string {
	if t, _ := m.tabInfo(id); t.Moving {
		return tabMoving
	}
	return tabComingBack
}

// comesBack reports whether the server lists tab id and hasn't brought it back.
func (m *Model) comesBack(id string) bool {
	t, ok := m.tabInfo(id)
	if i := tabIndex(m.floats, id); !ok && i >= 0 {
		t = m.floats[i]
	}
	return t.Returning
}

// isReturning reports whether tab id can't be sent a key yet: it's still to be
// brought back, or may be, with a new server or its list still to come.
func (m *Model) isReturning(id string) bool {
	return (m.unlisted || m.link == linkReconnecting) && (m.isTab(id) || tabIndex(m.floats, id) >= 0) || m.comesBack(id)
}

// toTab sends msg, a key or a paste, to tab id, or holds it until the tab is
// back.
func (m *Model) toTab(id string, msg protocol.Message) {
	msg.Tab = id
	if !m.isReturning(id) {
		m.send(msg)
		return
	}
	if t, _ := m.tabInfo(id); t.Kind == protocol.TypeNotes {
		m.keepNote(t.ProjectID, "", msg)
		return
	}
	if m.link == linkUp && m.openTabFloat() != nil && m.termID() == id { // a new link drops what a float holds
		m.hold("The tab", msg)
		return
	}
	m.holdBack(msg)
}

// holdBack holds msg, a key or a paste, until its tab is back.
func (m *Model) holdBack(msg protocol.Message) {
	held := heldSize(msg)
	for _, h := range m.backHeld {
		held += heldSize(h)
	}
	if m.backOver[msg.Tab] || held > heldMax {
		m.notice = "The tab" + stillStarting
		m.backHeld = slices.DeleteFunc(m.backHeld, func(h protocol.Message) bool { return h.Tab == msg.Tab })
		if m.backOver == nil {
			m.backOver = map[string]bool{}
		}
		m.backOver[msg.Tab] = true // nor any more: part of it is no use
		return
	}
	m.backHeld = append(m.backHeld, msg)
}

// sendBackHeld follows a new list of tabs: one that's back gets what was held
// for it, and what was for one that has gone is dropped.
func (m *Model) sendBackHeld() {
	maps.DeleteFunc(m.backOver, func(id string, _ bool) bool { return !m.isReturning(id) })
	held := m.backHeld
	m.backHeld = nil // one that can't be sent after all is held again (send)
	for _, msg := range held {
		switch {
		case !m.listed(msg.Tab):
			m.notice = "That tab didn't come back, so what you typed for it was dropped"
		case m.isReturning(msg.Tab):
			m.backHeld = append(m.backHeld, msg)
		case msg.Key != nil && m.notForPane(msg.Tab, msg.Key.UV().String()):
		default:
			m.send(msg)
		}
	}
}

// backCount is how much is held for tab id until it's back, for the bottom
// bar, "" for nothing.
func (m *Model) backCount(id string) string {
	n := 0
	held := m.backHeld
	if id != "" && id == m.termID() {
		held = slices.Concat(held, m.floatHeld)
	}
	for _, msg := range held {
		switch {
		case msg.Tab != id:
		case msg.Key != nil && msg.Key.UV().String() == "backspace":
			n = max(n-1, 0)
		case msg.Key != nil:
			n += utf8.RuneCountInString(msg.Key.Text)
		default:
			n += utf8.RuneCountInString(msg.Text)
		}
	}
	return characters(n)
}
