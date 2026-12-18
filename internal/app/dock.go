package app

import (
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// dockState is the plugin strip under the open session's terminal: tab is
// the panel tab it draws, and want the rows it asked for (dock/size).
type dockState struct {
	panel string // the panel's id, once the window has asked for it
	tab   string
	want  int
	in    bool // A's keys go to the strip
}

// dockChatMin is the rows of chat the terminal always keeps beside a strip.
const dockChatMin = 4

// dockPanel is the plugin panel docked below the terminal, if one is installed.
func (m *Model) dockPanel() (protocol.PluginPanel, bool) {
	i := slices.IndexFunc(m.panels, func(p protocol.PluginPanel) bool { return p.Dock == "below" })
	if i < 0 {
		return protocol.PluginPanel{}, false
	}
	return m.panels[i], true
}

// dockArrived asks for the strip when the plugins arrive: a panel docked
// below isn't opened by a key but by the window, which says it's open here
// without the keys. The tab comes back in a panel message (dockFromServer).
func (m *Model) dockArrived() {
	p, ok := m.dockPanel()
	switch {
	case !ok:
		m.dock = dockState{}
	case m.dock.panel != p.ID:
		m.dock = dockState{panel: p.ID}
		m.sendPanel(p.ID, true, false)
	}
}

// dockPanelFromServer takes the server's word on the strip's panel: its tab
// once it has one, or that it has gone. It reports whether id is the strip.
func (m *Model) dockPanelFromServer(msg protocol.Message) bool {
	if p, ok := m.dockPanel(); !ok || p.ID != msg.Name {
		return false
	}
	if msg.Open && msg.Tab != "" {
		m.dock.tab = msg.Tab
	} else if !msg.Open {
		m.dock = dockState{panel: m.dock.panel}
	}
	m.syncShow()
	return true
}

// dockFromServer is what the strip asks of this window: its rows, or the keys
// handed back.
func (m *Model) dockFromServer(msg protocol.Message) {
	if msg.Name != m.dock.panel {
		return
	}
	if msg.Leave {
		m.dock.in = false
		return
	}
	m.dock.want = msg.Rows
	m.syncShow()
}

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
