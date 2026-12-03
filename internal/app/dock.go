package app

// This file is the one thing a window docks down the right of the tab:
// help, or a plugin's panel. Which one is Model.dock. A panel is a tab the
// server runs for the plugin; the window shows it at the size inside its
// frame, and while it has the keys they go to it.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// dockHelp is Model.dock while help is docked.
const dockHelp = "help"

// panelTooNarrow is the strip's note when a panel can't be docked.
const panelTooNarrow = "Too narrow to dock a panel"

// noPanelDocked is the strip's note for focus-panel with nothing docked.
const noPanelDocked = "No panel is docked"

// dockedPanel is the id of the plugin panel docked here, or "".
func (m *Model) dockedPanel() string {
	if m.dock == dockHelp {
		return ""
	}
	return m.dock
}

// panelInfo is what the plugins message says of panel id.
func (m *Model) panelInfo(id string) (protocol.PluginPanel, bool) {
	i := slices.IndexFunc(m.panels, func(p protocol.PluginPanel) bool { return p.ID == id })
	if i < 0 {
		return protocol.PluginPanel{}, false
	}
	return m.panels[i], true
}

// panelWidth is the docked panel's width, help's or a plugin's: none when
// nothing is docked or the window is too narrow for it.
func (m *Model) panelWidth() int {
	switch m.dock {
	case "":
		return 0
	case dockHelp:
		if m.help == nil {
			return 0
		}
		return layout.PanelCols(m.w)
	}
	p, _ := m.panelInfo(m.dock)
	return layout.PluginPanelCols(m.w, p.Width)
}

// helpPanelShown reports whether help shows as a panel down the right.
func (m *Model) helpPanelShown() bool { return m.dock == dockHelp && m.panelWidth() > 0 }

// pluginPanelShown reports whether a plugin's panel shows down the right.
func (m *Model) pluginPanelShown() bool { return m.dockedPanel() != "" && m.panelWidth() > 0 }

// panelKeys reports whether keys go to the docked plugin panel's tab.
func (m *Model) panelKeys() bool { return m.pluginPanelShown() && m.panelFocused }

// panelTabID is the docked panel's tab: the one the tabs list holds for it,
// else the one the server last named, else "".
func (m *Model) panelTabID() string {
	id := m.dockedPanel()
	if id == "" {
		return ""
	}
	if p, ok := m.panelInfo(id); ok {
		if i := slices.IndexFunc(m.panelTabs, func(t protocol.TabInfo) bool { return t.PanelOf == p.Plugin+"/"+id }); i >= 0 {
			return m.panelTabs[i].ID
		}
	}
	return m.panelHint
}

// panelInner is the size inside the panel's frame.
func (m *Model) panelInner() (w, h int) {
	return max(m.panelWidth()-2, 1), max(m.bodyRows()-2, 1)
}

// sendPanel tells the server this window's state for panel id.
func (m *Model) sendPanel(id string, open, focus bool) {
	m.send(protocol.Message{Type: protocol.TypePanel, Name: id, Open: open, Focus: open && focus})
}

// leaveDock empties the dock: help is dropped, a panel is closed here and
// the server told. Callers go on to dock something else, so they send the
// show.
func (m *Model) leaveDock() {
	m.wantPanel = ""
	switch id := m.dockedPanel(); {
	case m.dock == dockHelp:
		m.help = nil
		if m.mode == modeHelp {
			m.mode = modeTab
		}
	case id != "":
		m.sendPanel(id, false, false)
	}
	m.dock, m.panelFocused, m.panelHint = "", false, ""
}

// togglePanel docks panel id with the keys, replacing what is docked, or
// closes it when it is docked already.
func (m *Model) togglePanel(id string) {
	if m.dock == id {
		m.leaveDock()
		m.dockChanged()
		return
	}
	p, _ := m.panelInfo(id)
	if layout.PluginPanelCols(m.w, p.Width) == 0 {
		m.notice = panelTooNarrow
		return
	}
	m.leaveDock()
	m.dock, m.panelFocused, m.panelHint = id, true, p.Tab
	m.waitForTab(id)
	m.sendPanel(id, true, true)
	m.dockChanged()
}

// waitForTab notes that this window asked the server to dock panel id, so
// the server's reply (the panel with its tab) is on its way. The note is
// cleared by the next panel message for it; a reply that comes after the
// window has closed the panel is refused, nothing else is.
func (m *Model) waitForTab(id string) {
	if m.panelWaiting == nil {
		m.panelWaiting = map[string]bool{}
	}
	m.panelWaiting[id] = true
}

// dockChanged follows a change of what is docked: it is remembered, and the
// tab is resized at once (a rail slide under way ends where it was going).
func (m *Model) dockChanged() {
	m.rememberDock()
	m.stopSlide()
	m.syncShow()
}

// setPanelFocus gives the docked panel the keys, or takes them back, and
// tells the server.
func (m *Model) setPanelFocus(focus bool) {
	if m.panelFocused == focus {
		return
	}
	m.panelFocused = focus
	if id := m.dockedPanel(); id != "" {
		m.sendPanel(id, true, focus)
	}
}

// focusPanel is the focus-panel action: the keys move between the tab and
// the docked panel (help or a plugin's).
func (m *Model) focusPanel() {
	switch {
	case m.pluginPanelShown():
		m.setPanelFocus(!m.panelFocused)
	case m.helpPanelShown():
		m.openHelp()
	default:
		m.notice = noPanelDocked
	}
}

// panelFromServer docks, undocks or focuses a panel as the server says. A
// panel message the window acts on is answered with the window's state.
func (m *Model) panelFromServer(msg protocol.Message) {
	id := msg.Name
	waiting := m.panelWaiting[id]
	delete(m.panelWaiting, id)
	if !msg.Open {
		if m.dock == id {
			m.leaveDock() // tells the server it is closed here
			m.dockChanged()
		} else if m.wantPanel == id {
			m.wantPanel = ""
			m.rememberDock()
		}
		return
	}
	if waiting && m.dock != id {
		// The reply to a dock this window has closed since: it stays closed.
		m.sendPanel(id, false, false)
		return
	}
	if msg.Tab != "" {
		m.panelHint = msg.Tab
	}
	if m.dock != id {
		tab := m.panelHint
		m.leaveDock()
		m.dock, m.panelHint = id, tab
	}
	m.panelFocused = msg.Focus
	m.dockChanged()
	if !m.pluginPanelShown() {
		m.panelFocused = false // too narrow: the keys stay with the tab
	}
	m.sendPanel(id, true, m.panelFocused)
}

// pluginsArrived takes the panels the plugins add. A panel docked when the
// window last ran is docked again, unfocused, once it is named; one no
// plugin has any more is forgotten. After a reconnect the new server is
// told the panel is still docked here.
func (m *Model) pluginsArrived(info *protocol.PluginsInfo) {
	m.panels = nil
	if info != nil {
		m.panels = slices.Clone(info.Panels)
	}
	if id := m.wantPanel; id != "" {
		m.wantPanel = ""
		p, ok := m.panelInfo(id)
		switch {
		case !ok:
			m.rememberDock()
		case m.dock == "":
			m.dock, m.panelHint = id, p.Tab
			m.waitForTab(id)
			m.sendPanel(id, true, false)
			m.dockChanged()
		}
	}
	if m.redock {
		m.redock = false
		id := m.dockedPanel()
		if _, ok := m.panelInfo(id); ok && id != "" {
			m.sendPanel(id, true, m.panelFocused)
		} else if id != "" {
			m.dock, m.panelFocused, m.panelHint = "", false, ""
			m.dockChanged()
		}
	}
	m.syncShow()
}

// panelBox is the docked plugin panel: a frame titled with its title, in the
// accent colour while the keys go to it and the border colour while they go
// to the tab, with the panel's tab inside.
func (m *Model) panelBox() string {
	id := m.dockedPanel()
	p, _ := m.panelInfo(id)
	title := p.Title
	if title == "" {
		title = id
	}
	w, h := m.panelInner()
	t := m.theme
	colour := t.Border
	footer := ""
	if m.panelFocused {
		colour = t.Accent
	} else if pk := m.keymap.Prefix(); pk != "" {
		footer = " " + shortKey(pk) + " tab to use "
	}
	edge := lipgloss.NewStyle().Foreground(colour)
	e := t.Edge
	line := func(left, label, right, fill string) string {
		label = ansi.Truncate(label, w, "")
		return edge.Render(left) + edge.Bold(true).Render(label) +
			edge.Render(strings.Repeat(fill, w-ansi.StringWidth(label))+right)
	}
	rows := []string{line(e.TopLeft, " "+strings.ReplaceAll(strings.TrimSpace(title), "\n", " ")+" ", e.TopRight, e.Top)}
	var lines []string
	if s := m.screens[m.panelTabID()]; s != nil {
		lines = s.lines
	}
	for y := range h {
		row := ""
		if y < len(lines) {
			row = lines[y]
		}
		rows = append(rows, edge.Render(e.Left)+cut(row, w)+edge.Render(e.Right))
	}
	rows = append(rows, line(e.BottomLeft, footer, e.BottomRight, e.Bottom))
	return strings.Join(rows, "\n")
}

// panelCursor is where the focused panel's program has its cursor.
func (m *Model) panelCursor() *tea.Cursor {
	s := m.screens[m.panelTabID()]
	w, h := m.panelInner()
	if s == nil || s.cursor.Hidden || s.cursor.X >= w || s.cursor.Y >= h {
		return nil
	}
	return tea.NewCursor(m.w-m.panelWidth()+1+s.cursor.X, 1+s.cursor.Y)
}
