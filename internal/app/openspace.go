package app

import (
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// openSpaceFromServer opens plugin space id over tab, which a program
// running in the tab asked for (the space-open call), as if A had asked
// here. It does nothing when the window isn't on that tab or no plugin has
// the space. A space that already shows stays: unlike the command's key,
// this never hides it.
func (m *Model) openSpaceFromServer(tab, id string) {
	if m.focused == "" || m.focused != tab || m.spaceTitle(id) == "" {
		return
	}
	if i := m.popoverAsk(); m.floatShown && i >= 0 && m.spaceAsks[i].space == id {
		return
	}
	if shown := m.shownFloat(); shown != "" {
		if i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool { return t.ID == shown }); i >= 0 && spaceID(m.floats[i]) == id {
			return
		}
	}
	m.newSpaceTab("", id)
}
