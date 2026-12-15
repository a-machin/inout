package app

import (
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// openSpaceFromServer opens plugin space id over tab, which a program
// running in the tab asked for (the space-open call), as if A had asked
// here. It does nothing when the window isn't on that tab or no plugin has
// the space. A space that already shows stays: unlike the command's key,
// this never hides it. The window's own float (the move picker, say) goes
// first, as only one is up at a time, and the space has the keys.
func (m *Model) openSpaceFromServer(tab, id string) {
	if m.focused == "" || m.focused != tab || m.spaceTitle(id) == "" {
		return
	}
	m.closeFloats()
	if m.focused != tab {
		return // the float was opened over another tab, and went back to it
	}
	defer m.focusBox()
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
