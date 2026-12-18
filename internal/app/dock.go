package app

// dockState is the plugin strip under the open session's terminal: tab is
// the panel tab it draws, and want the rows it asked for (dock/size).
type dockState struct {
	tab  string
	want int
}

// dockChatMin is the rows of chat the terminal always keeps beside a strip.
const dockChatMin = 4

// setDock gives the strip its tab and the rows it asks for.
func (m *Model) setDock(tab string, want int) { m.dock = dockState{tab: tab, want: want} }

// dockRows is how many rows the strip has: what it asked for, up to 70% of
// the session's box and never so many that less than dockChatMin rows of
// chat are left once the line between them is drawn. 0 for no strip, or no
// room for one.
func (m *Model) dockRows() int {
	if m.dock.tab == "" || m.dock.want <= 0 || !m.framed() {
		return 0
	}
	_, inner := m.inFrame(m.shellLayout().Term)
	most := min(inner*70/100, inner-1-dockChatMin)
	if most < 1 {
		return 0
	}
	return min(m.dock.want, most)
}

// dockTaken is the rows the strip takes from the session's box: its own and
// the line between it and the chat.
func (m *Model) dockTaken() int {
	if n := m.dockRows(); n > 0 {
		return n + 1
	}
	return 0
}
