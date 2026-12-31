package app

// This file is scrolling back in the panes of a split. The one with the keys
// is scrolled as any session is (m.scroll). Each of the others has a place of
// its own in m.parked, so what one prints, or the user types in it, moves nothing in
// the rest.

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// paneWheel is a wheel notch over tab's pane, which hasn't the keys: its
// program gets it when it asks for the wheel, else the pane scrolls.
func (m *Model) paneWheel(tab string, msg tea.MouseWheelMsg) {
	s := m.screens[tab]
	if s == nil || m.link != linkUp || (m.mode != modeTab && m.mode != modeCopy) {
		return
	}
	up := msg.Button == tea.MouseWheelUp
	if !up && msg.Button != tea.MouseWheelDown {
		return
	}
	r := m.paneRect(tab)
	w, h := m.inFrame(r)
	sb := m.parked[tab]
	if sb == nil && s.wantsWheel {
		x, y := max(msg.X-r.X-1-m.shrinkFor(w, h), 0), max(msg.Y-r.Y-1, 0)
		m.toProgram(tab, protocol.Message{Type: protocol.TypeWheel, Up: up, X: x, Y: y, Mod: int(msg.Mod)})
		return
	}
	if sb == nil {
		at := newScrollback(tab)
		at.on, at.top = true, s.top()
		at.w, at.h = m.programSize(w, h)
		sb = &at
	}
	if up {
		sb.top -= wheelstep.Lines()
	} else {
		sb.top += wheelstep.Lines()
	}
	m.park(sb)
}

// park has sb's pane stay where sb is, or on its live screen when that's as far
// back as sb is now.
func (m *Model) park(sb *scrollback) {
	s := m.screens[sb.tab]
	if s == nil || max(sb.top, s.dropped) >= s.top() {
		delete(m.parked, sb.tab)
		return
	}
	sb.top = max(sb.top, s.dropped)
	if m.parked == nil {
		m.parked = map[string]*scrollback{}
	}
	m.parked[sb.tab] = sb
	m.fetchFor(sb)
}

// parkedChanged is screenChanged for a pane without the keys.
func (m *Model) parkedChanged(tab string) {
	if sb := m.parked[tab]; sb != nil {
		m.park(sb)
	}
}

// takePlace has tab, which has just got the keys, stay where its pane was.
func (m *Model) takePlace(tab string) {
	sb := m.parked[tab]
	if sb == nil {
		return
	}
	delete(m.parked, tab)
	if w, h := m.programSize(m.termArea()); w == sb.w && h == sb.h {
		m.scroll = *sb
	}
}

// keepPlaces is the end of every Update. When the keys have gone from tab from
// to another pane, from stays on the lines the user was reading, place, whether a
// key, a click or the server moved them. A pane that's gone, has another size (its program draws again)
// or is the open float's tab too goes back to its live screen.
func (m *Model) keepPlaces(from string, place scrollback) {
	left := place.on && place.tab == from && from != m.focused
	if !left && len(m.parked) == 0 {
		return
	}
	panes := m.otherPanes()
	fits := func(sb *scrollback) bool {
		i := slices.IndexFunc(panes, func(p layout.Pane) bool { return p.Tab == sb.tab })
		if i < 0 || sb.tab == m.termID() {
			return false
		}
		w, h := m.programSize(m.inFrame(panes[i].Rect))
		return w == sb.w && h == sb.h
	}
	if left && fits(&place) {
		m.park(&place)
	}
	for tab, sb := range m.parked {
		if !fits(sb) {
			delete(m.parked, tab)
		}
	}
}

// paneBack is how far back tab's pane is scrolled, for the end of its title,
// "" on its live screen.
func (m *Model) paneBack(tab string) string {
	sb, s := m.parked[tab], m.screens[tab]
	if sb == nil || s == nil {
		return ""
	}
	return " " + linesBack(s.top()-sb.top) + " "
}

// focusDir is the way action a moves the focus, and whether it's one that does.
func focusDir(a keys.Action) (d dir, ok bool) {
	switch a {
	case keys.FocusLeft:
		return dirLeft, true
	case keys.FocusDown:
		return dirDown, true
	case keys.FocusUp:
		return dirUp, true
	case keys.FocusRight:
		return dirRight, true
	}
	return 0, false
}
