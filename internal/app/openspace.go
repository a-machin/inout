package app

import "github.com/AaronMachin/inout/internal/protocol"

// openSpaceFromServer opens plugin space id over tab, which a program
// running in the tab asked for (the space-open call), as if A had asked
// here. It does nothing when the window isn't on that tab or no plugin has
// the space. A space that already shows stays: unlike the command's key,
// this never hides it. The window's own float (the move picker, say) goes,
// as only one is up at a time, but one A is typing in (the palette, help or
// search) keeps the keys, and the space waits for it to close.
func (m *Model) openSpaceFromServer(tab, id string) {
	if tab == "" || m.Selection().Tab != tab || m.spaceTitle(id) == "" {
		return
	}
	if f := m.openSpaceFloat(); f != nil && f.owner == tab && f.space == id {
		return
	}
	if m.holdsPopups() {
		m.floatWaits(protocol.Message{Type: protocol.TypeOpenSpace, Tab: tab, Space: id})
		return
	}
	m.openSpaceFor(tab, id)
}
