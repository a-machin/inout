package app

// This file is what a window docks down the right of the tab (help) and a
// plugin's panels, which open as floats. A panel is a tab the server runs
// for the plugin; its float is a spaceFloat of kind spacePanel, and the
// window tells the server when it opens and closes (sendPanel).

import (
	"slices"
	"time"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// dockHelp is Model.dock while help is docked.
const dockHelp = "help"

// panelInfo is what the plugins message says of panel id.
func (m *Model) panelInfo(id string) (protocol.PluginPanel, bool) {
	i := slices.IndexFunc(m.panels, func(p protocol.PluginPanel) bool { return p.ID == id })
	if i < 0 {
		return protocol.PluginPanel{}, false
	}
	return m.panels[i], true
}

// panelWidth is the docked help's width: none, as nothing docks in the
// redesign (help is its pop-up). The docking code stays until 3J deletes
// it.
func (m *Model) panelWidth() int { return 0 }

// helpPanelShown reports whether help shows as a panel down the right.
func (m *Model) helpPanelShown() bool { return m.dock == dockHelp && m.panelWidth() > 0 }

// sendPanel tells the server this window's state for panel id.
func (m *Model) sendPanel(id string, open, focus bool) {
	m.send(protocol.Message{Type: protocol.TypePanel, Name: id, Open: open, Focus: open && focus})
}

// leaveDock empties the dock: help is dropped. Callers go on to dock
// something else, so they send the show.
func (m *Model) leaveDock() {
	if m.dock == dockHelp {
		m.help = nil
		if m.mode == modeHelp {
			m.mode = modeTab
		}
	}
	m.dock = ""
}

// dockChanged follows a change of what is docked: it is remembered, and the
// tab is resized at once (a rail slide under way ends where it was going).
func (m *Model) dockChanged() {
	m.rememberDock()
	m.stopSlide()
	m.syncShow()
}

// openPanelFloat is the open float when it's a plugin's panel, else nil.
func (m *Model) openPanelFloat() *spaceFloat {
	if f := m.openSpaceFloat(); f != nil && f.kind == spacePanel {
		return f
	}
	return nil
}

// panelTabFor is the tab the tabs list holds for a shared panel p, "" for
// none yet. A per-window panel's PanelOf ends "@<window>" and the window
// doesn't know its own name, so its tab is only the one the server's panel
// message names; another window's is never taken.
func (m *Model) panelTabFor(p protocol.PluginPanel) string {
	i := slices.IndexFunc(m.panelTabs, func(t protocol.TabInfo) bool { return t.PanelOf == p.Plugin+"/"+p.ID })
	if i < 0 {
		return ""
	}
	return m.panelTabs[i].ID
}

// panelTitle is panel p's title, its id when it has none.
func panelTitle(p protocol.PluginPanel) string {
	if t := cleanLine(p.Title); t != "" {
		return t
	}
	return p.ID
}

// panelCommand is the command that opens panel id and its key as the bottom
// bar writes keys, "" for none.
func (m *Model) panelCommand(id string) (cmd, key string) {
	i := slices.IndexFunc(m.plugins.Commands, func(c protocol.PluginCommand) bool { return c.Panel == id })
	if i < 0 {
		return "", ""
	}
	cmd = m.plugins.Commands[i].ID
	return cmd, shortPrefixKey(m.keymap.KeyFor(keys.Action(cmd)))
}

// togglePanel runs a plugin's command that opens panel id: it closes when
// it's the open float, and otherwise opens, over any other float.
func (m *Model) togglePanel(id string) {
	if f := m.openPanelFloat(); f != nil && f.panel == id {
		m.CloseFloat()
		return
	}
	m.openPanel(id, "")
}

// openPanel opens panel id's float at once, before its tab exists unless
// the list or tab (the server's word for it) has it. The server is told
// before the show that names the panel's tab, as it works out which tab the
// panel was opened over from the one the window shows now. It's nil, with a
// notice, when the terminal area is too small.
func (m *Model) openPanel(id, tab string) *spaceFloat {
	p, ok := m.panelInfo(id)
	if !ok {
		return nil
	}
	if t := m.panelTabFor(p); t != "" {
		tab = t
	}
	f := newPanelFloat(m, p, tab)
	if !f.fits(m) {
		m.notice = floatTooSmall
		m.sendPanel(id, false, false) // the server may have asked for it
		return nil
	}
	m.sendPanel(id, true, true)
	m.OpenFloat(f)
	return f
}

// panelFromServer is a panel message from the server. Open with Focus opens
// the panel's float (closing any other), or leaves it if it's up, and the
// window answers with its state. Open without Focus is a plugin giving the
// keys back (panel/focus with focused false): an open panel closes, and one
// that's shut stays shut, as a float would take A's keys mid-typing, so
// only the bottom bar says so. Not Open closes it.
func (m *Model) panelFromServer(msg protocol.Message) {
	id := msg.Name
	up := m.openPanelFloat()
	if up != nil && up.panel != id {
		up = nil
	}
	switch {
	case !msg.Open:
		if up != nil {
			m.CloseFloat()
		}
	case !msg.Focus:
		if up != nil {
			m.CloseFloat()
			return
		}
		if p, ok := m.panelInfo(id); ok {
			m.notice = panelTitle(p) + " wants to show its panel."
			if _, key := m.panelCommand(id); key != "" {
				m.notice += " " + key + " opens it."
			}
		}
	case up != nil:
		if msg.Tab != "" {
			up.tab = msg.Tab
		}
		up.escAt = time.Time{} // opened again: an esc before this no longer closes it
		m.syncShow()
		m.sendHeld()
		m.sendPanel(id, true, true)
	default:
		m.openPanel(id, msg.Tab)
	}
}

// pluginsArrived takes the panels the plugins add. An open panel float no
// plugin has any more closes; after a reconnect the new server is told the
// panel is open here.
func (m *Model) pluginsArrived(info *protocol.PluginsInfo) {
	m.panels = nil
	if info != nil {
		m.panels = slices.Clone(info.Panels)
	}
	if f := m.openPanelFloat(); f != nil {
		if _, ok := m.panelInfo(f.panel); !ok {
			m.CloseFloat() // Closed sends nothing for a panel no plugin has
		} else if m.redock {
			m.sendPanel(f.panel, true, true)
		}
	}
	m.redock = false
	m.syncShow()
}

// largePanels are the panels that open large rather than medium, by
// "<plugin>/<panel>". The decisions plugin opens its old pane as this
// panel (p on the overlay or the board).
var largePanels = map[string]bool{"decisions/decisions": true}

// panelFloatRect is where a plugin's panel goes in the terminal area term.
func panelFloatRect(term Rect, plugin, panel string) Rect {
	if largePanels[plugin+"/"+panel] {
		return FloatLarge(term)
	}
	return FloatMedium(term)
}
