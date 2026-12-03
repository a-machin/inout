package app

import (
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// This file is where the window uses the plugins' commands: which show here,
// which keys run them, and what running one does.

// rebuildKeymap resolves the settings' keys and adds the plugins' keys, so a
// change to either keeps the other.
func (m *Model) rebuildKeymap() {
	m.keymap = keys.Resolve(m.set).WithPlugins(m.pluginKeys)
}

// pluginsInfo takes the plugins message: the commands to list, and the keys
// in install order. A nil list means no plugins message yet; once one has
// come, the list is never nil.
func (m *Model) pluginsInfo(info *protocol.PluginsInfo) {
	m.plugins = protocol.PluginsInfo{}
	if info != nil {
		m.plugins = *info
	}
	pk := []keys.PluginKey{}
	for _, k := range m.plugins.Keys {
		c, ok := m.pluginCommand(k.Command)
		if !ok {
			continue
		}
		pk = append(pk, keys.PluginKey{Key: k.Key, Command: k.Command,
			Label: strings.TrimPrefix(c.Title, c.PluginName+": ")})
	}
	m.pluginKeys = pk
	m.rebuildKeymap()
}

// pluginCommand is the command with id.
func (m *Model) pluginCommand(id string) (protocol.PluginCommand, bool) {
	i := slices.IndexFunc(m.plugins.Commands, func(c protocol.PluginCommand) bool { return c.ID == id })
	if i < 0 {
		return protocol.PluginCommand{}, false
	}
	return m.plugins.Commands[i], true
}

// pluginKeyHolds reports whether command id may run from its key here: its
// own contexts and its key's both hold.
func (m *Model) pluginKeyHolds(id string) bool {
	c, ok := m.pluginCommand(id)
	if !ok || !m.holds(c.When) {
		return false
	}
	for _, k := range m.plugins.Keys {
		if k.Command == id && !m.holds(k.When) {
			return false
		}
	}
	return true
}

// holds reports whether every context holds, as this window knows it.
func (m *Model) holds(contexts []string) bool {
	var tab protocol.TabInfo
	if i := m.focusedIndex(); i >= 0 {
		tab = m.tabs[i]
	}
	for _, c := range contexts {
		var ok bool
		switch {
		case c == "tab.claude":
			ok = tab.State != ""
		case c == "tab.shell":
			ok = tab.Kind == "shell" && tab.State == ""
		case c == "tab.needs-you":
			ok = tab.State == "needs_you" || tab.Look != ""
		case c == "float":
			ok = m.floatShown
		case strings.HasPrefix(c, "panel."):
			id, state, found := strings.Cut(strings.TrimPrefix(c, "panel."), ".")
			switch state {
			case "open":
				ok = found && m.dockedPanel() == id && m.panelWidth() > 0
			case "focused":
				ok = found && m.dockedPanel() == id && m.panelWidth() > 0 && m.panelFocused
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// runPlugin runs command id: a panel's is shown or hidden here, any other is
// sent to the server, which tells the plugin. Nothing waits for the answer.
func (m *Model) runPlugin(id string) {
	c, ok := m.pluginCommand(id)
	if !ok {
		return
	}
	if c.Panel != "" {
		m.togglePanel(c.Panel)
		return
	}
	m.send(protocol.Message{Type: protocol.TypeCommand, Name: id, Tab: m.focused})
}

// pluginPaletteItems are the commands whose contexts hold, as palette rows.
func (m *Model) pluginPaletteItems(q string) []palItem {
	var out []palItem
	for _, c := range m.plugins.Commands {
		if !m.holds(c.When) {
			continue
		}
		s := fuzzy(q, c.Title)
		if s < 0 {
			continue
		}
		right := m.keymap.KeyFor(keys.Action(c.ID))
		if c.Stopped {
			right = "stopped"
		}
		out = append(out, palItem{section: sectionActions, tab: -1, action: keys.Action(c.ID), label: c.Title, right: right, score: s})
	}
	return out
}
