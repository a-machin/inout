package app

import "github.com/AaronMachin/inout/internal/protocol"

// looksAt reports whether tab is the one in the main area, or the one showing
// in the project's or the global float over it.
func (m *Model) looksAt(tab string) bool {
	f := m.openScope()
	return tab != "" && (tab == m.Selection().Tab || f != nil && f.tab == tab)
}

// openSpaceFromServer opens plugin space id over tab, which a program
// running in the tab asked for (the space-open call), as if A had asked
// here. It does nothing when the window isn't on that tab, on its way
// there or to go back there from a search, or when no plugin has
// the space. A space that already shows stays: unlike the command's key,
// this never hides it. Another float goes, as only one is up at a time, but
// while A is typing or on the way somewhere the space waits for that to be
// done (pluginFloatWaits).
func (m *Model) openSpaceFromServer(tab, id string) {
	if !m.looksAt(tab) && (tab == "" || tab != m.searchFrom() && !(tab == m.focused && m.goingTo(tab))) || m.spaceTitle(id) == "" {
		return
	}
	scope, inScope := m.spaceScope(id)
	if f := m.openScope(); inScope && f != nil && f.scope == scope && f.on == id {
		return
	}
	if f := m.openSpaceFloat(); f != nil && f.space == id && f.owner == tab {
		return
	}
	msg, had := protocol.Message{Type: protocol.TypeOpenSpace, Tab: tab, Space: id}, m.asking()
	if m.pluginFloatWaits(msg) {
		m.floatWaits(msg)
		return
	}
	if inScope {
		m.OpenScope(scope, id)
	} else {
		m.openSpaceOf(tab, id)
	}
	m.floatItself(msg, had)
}
