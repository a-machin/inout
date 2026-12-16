package app

import "github.com/AaronMachin/inout/internal/protocol"

// openSpaceFromServer opens plugin space id over tab, which a program
// running in the tab asked for (the space-open call), as if A had asked
// here. It does nothing when the window isn't on that tab or no plugin has
// the space. A space that already shows stays: unlike the command's key,
// this never hides it. Another float goes, as only one is up at a time, but
// while A is typing or on the way somewhere the space waits for that to be
// done (pluginFloatWaits).
func (m *Model) openSpaceFromServer(tab, id string) {
	if tab == "" || m.Selection().Tab != tab || m.spaceTitle(id) == "" {
		return
	}
	if f := m.openSpaceFloat(); f != nil && f.space == id && (f.owner == tab || id == notesSpace) {
		return
	}
	if msg := (protocol.Message{Type: protocol.TypeOpenSpace, Tab: tab, Space: id}); m.pluginFloatWaits(msg) {
		m.floatWaits(msg)
		return
	}
	m.openSpaceFor(tab, id)
}
