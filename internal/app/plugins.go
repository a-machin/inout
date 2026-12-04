package app

import (
	"log"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// This file is where the window uses the plugins' commands: which show here,
// which keys run them, and what running one does.

// rebuildKeymap resolves the settings' keys and adds the plugins' keys, so a
// change to either keeps the other.
func (m *Model) rebuildKeymap() {
	var commands []keys.PluginCommand
	if m.pluginKeys != nil {
		for _, c := range m.plugins.Commands {
			commands = append(commands, keys.PluginCommand{ID: c.ID, Label: strings.TrimPrefix(c.Title, c.PluginName+": "), Plugin: c.Plugin})
		}
	}
	m.keymap = keys.Resolve(m.set).WithPlugins(m.pluginKeys, commands...)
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
	m.reloadKeysSetting()
	m.rebuildKeymap()
	m.pluginListsChanged()
}

// reloadKeysSetting reads the keys setting from settings.json again, as
// inout plugin install saves the key it asked for there before telling the
// server, whose plugins message comes next. Only the keys are taken: the rest
// of the window's settings stay as they were. A file that won't read leaves
// the keys as they were.
func (m *Model) reloadKeysSetting() {
	if m.settingsFile == "" {
		return
	}
	s, err := settings.Load(m.settingsFile)
	if err != nil {
		log.Printf("app: reading the keys setting again: %v", err)
		return
	}
	m.set.Keys = s.Keys
}

// pluginCommand is the command with id.
func (m *Model) pluginCommand(id string) (protocol.PluginCommand, bool) {
	i := slices.IndexFunc(m.plugins.Commands, func(c protocol.PluginCommand) bool { return c.ID == id })
	if i < 0 {
		return protocol.PluginCommand{}, false
	}
	return m.plugins.Commands[i], true
}

// pluginKeyHolds reports whether command id may run from the key just
// pressed: its own contexts and that key's entry's hold. pressed is the key
// as typed, afterPrefix says it came after the prefix. Other keys of the
// command don't count. A key the settings moved has no entry, so only the
// command's contexts apply.
func (m *Model) pluginKeyHolds(id, pressed string, afterPrefix bool) bool {
	c, ok := m.pluginCommand(id)
	if !ok || !m.holds(c.When) {
		return false
	}
	entry := pressed
	if afterPrefix {
		entry = "prefix " + pressed
	}
	return m.keyEntryHolds(id, entry)
}

// keyEntryHolds reports whether the contexts of command id's key entry
// named entry (as the manifest writes it) hold; true when there is none.
func (m *Model) keyEntryHolds(id, entry string) bool {
	for _, k := range m.plugins.Keys {
		if k.Command == id && k.Key == entry {
			return m.holds(k.When)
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

// runPlugin runs command id: a panel's or space tab's is shown or hidden
// here, a list's dropped or taken down from the rows already here, and any
// other is sent to the server, which tells the plugin. Nothing waits for
// the answer.
func (m *Model) runPlugin(id string) {
	c, ok := m.pluginCommand(id)
	if !ok {
		return
	}
	if c.Panel != "" {
		m.togglePanel(c.Panel)
		return
	}
	if c.Space != "" {
		m.toggleSpace(c.Space)
		return
	}
	if c.List != "" {
		m.togglePluginList(c)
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
		right := ""
		for _, shown := range m.keymap.PluginKeys(keys.Action(c.ID)) {
			if m.keyEntryHolds(c.ID, m.manifestKey(shown)) {
				right = shown // the first key whose own contexts hold here
				break
			}
		}
		if c.Stopped {
			right = "stopped"
		}
		out = append(out, palItem{section: sectionActions, tab: -1, action: keys.Action(c.ID), label: c.Title, right: right, score: s})
	}
	return out
}

// manifestKey turns a key as the palette shows it ("ctrl+b T") back into the
// manifest's form ("prefix T").
func (m *Model) manifestKey(shown string) string {
	if rest, ok := strings.CutPrefix(shown, m.keymap.Prefix()+" "); ok {
		return "prefix " + rest
	}
	return shown
}
