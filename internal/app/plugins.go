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
			commands = append(commands, keys.PluginCommand{ID: c.ID, Label: pluginLabel(c), Plugin: c.Plugin})
		}
	}
	m.keymap = keys.Resolve(m.set).WithPlugins(m.pluginKeys, commands...)
}

// pluginsInfo takes the plugins message: the commands to list, and the keys
// in install order. A nil list means no plugins message yet; once one has
// come, the list is never nil.
func (m *Model) pluginsInfo(info *protocol.PluginsInfo) {
	selected := ""
	if p := m.settingsPage; p != nil {
		selected = m.settingsRows()[p.sel].key
	}
	m.plugins = protocol.PluginsInfo{}
	if info != nil {
		m.plugins = *info
	}
	m.settingsRowsChanged(selected)
	pk := []keys.PluginKey{}
	for _, k := range m.plugins.Keys {
		c, ok := m.pluginCommand(k.Command)
		if !ok {
			continue
		}
		pk = append(pk, keys.PluginKey{Key: k.Key, Command: k.Command,
			Label: pluginLabel(c), Short: k.Label})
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

// pluginLabel is c's title less "<plugin name>: ", as its keys show it.
func pluginLabel(c protocol.PluginCommand) string {
	return strings.TrimPrefix(c.Title, c.PluginName+": ")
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
// pressed, on tab: its own contexts and that key's entry's hold. entry is
// the key as the manifest writes it ("ctrl+shift+y", "prefix T", "bar p").
// Other keys of the command don't count. A key the settings moved has no
// entry, so only the command's contexts apply.
func (m *Model) pluginKeyHolds(tab protocol.TabInfo, id, entry string) bool {
	c, ok := m.pluginCommand(id)
	return ok && m.holdsOn(tab, c.Plugin, c.When) && m.keyEntryHolds(tab, c, entry)
}

// keyEntryHolds reports whether the contexts of command c's key entry
// named entry (as the manifest writes it) hold on tab; true when there is
// none.
func (m *Model) keyEntryHolds(tab protocol.TabInfo, c protocol.PluginCommand, entry string) bool {
	for _, k := range m.plugins.Keys {
		if k.Command == c.ID && k.Key == entry {
			return m.holdsOn(tab, c.Plugin, k.When)
		}
	}
	return true
}

// contextTab is the tab the tab contexts are about: the one highlighted in
// the tab bar while it has the keys, else the focused one. It is the zero
// tab when there is none, as while the bar highlights its Back row.
func (m *Model) contextTab() protocol.TabInfo {
	if m.mode != modeTabBar {
		tab, _ := m.focusedTab()
		return tab
	}
	i := m.barSelection()
	if i < 0 || i >= len(m.tabs) {
		return protocol.TabInfo{}
	}
	return m.tabs[i]
}

// holds reports whether every context holds for a command of plugin, as
// this window knows it, on the tab contexts are about.
func (m *Model) holds(plugin string, contexts []string) bool {
	return m.holdsOn(m.contextTab(), plugin, contexts)
}

// holdsOn is holds with the tab contexts are about given.
func (m *Model) holdsOn(tab protocol.TabInfo, plugin string, contexts []string) bool {
	for _, c := range contexts {
		var ok bool
		switch {
		case c == "tab.claude":
			ok = tab.State != ""
		case c == "tab.shell":
			ok = tab.Kind == "shell" && tab.State == ""
		case c == "tab.needs-you":
			ok = tab.State == "needs_you" || tab.Look != ""
		case c == "tab.mine":
			ok = plugin != "" && tab.OpenedBy == plugin
		case c == "float":
			// The floating space, or a plugin's own space tab. A panel has
			// its own context.
			f := m.openSpaceFloat()
			ok = m.openFloatSpace() != nil || f != nil && f.kind != spacePanel
		case strings.HasPrefix(c, "panel."):
			id, state, found := strings.Cut(strings.TrimPrefix(c, "panel."), ".")
			switch state {
			case "open", "focused": // a panel's float has every key while it's up
				f := m.openPanelFloat()
				ok = found && f != nil && f.panel == id
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// runPlugin runs command id: a panel's or space tab's is shown or hidden
// here, a list's dropped or taken down from the rows already here, a text
// box it opened closed, and any other is sent to the server, which tells
// the plugin. Nothing waits for the answer.
func (m *Model) runPlugin(id string) {
	c, ok := m.pluginCommand(id)
	if !ok {
		return
	}
	m.typedAway() // what it opens is what A asked for
	if c.Panel != "" {
		m.togglePanel(c.Panel)
		return
	}
	if c.Space != "" {
		m.spaceOver = nil // its own key or command: RunCommandOver's is done with
		m.toggleSpace(c.Space)
		return
	}
	if c.List != "" {
		m.togglePluginList(c)
		return
	}
	if m.closeInputOf(id) {
		return
	}
	m.sendCommand(id, m.focused)
}

// sendCommand sends command id, which A ran, for tab. The notes close first
// when it was run from them: what it asks A for would wait for that
// (typing), and A wants it now.
func (m *Model) sendCommand(id, tab string) {
	if f := m.openSpaceFloat(); f != nil && f.kind == spaceNotes {
		m.CloseFloat()
	}
	m.send(protocol.Message{Type: protocol.TypeCommand, Name: id, Tab: tab})
}

// runPluginOn runs command id for tab, from a key in the tab bar. A
// command that shows a panel, space tab or list does that as runPlugin
// does, for the window and its focused tab.
func (m *Model) runPluginOn(id, tab string) {
	c, ok := m.pluginCommand(id)
	if !ok {
		return
	}
	if c.Panel != "" || c.Space != "" || c.List != "" {
		m.runPlugin(id)
		return
	}
	m.sendCommand(id, tab)
}

// barPluginKey runs the plugin command key k has in the tab bar, for the
// highlighted tab when its contexts hold there, reporting whether k is
// such a key.
func (m *Model) barPluginKey(k string) bool {
	a, ok := m.keymap.Bar(k)
	if !ok {
		return false
	}
	if m.barSel >= 0 && m.barSel < len(m.tabs) {
		tab := m.tabs[m.barSel]
		if m.pluginKeyHolds(tab, string(a), "bar "+k) {
			m.runPluginOn(string(a), tab.ID)
		}
	}
	return true
}

// barPluginKeys is the plugins' tab bar keys that work on tab, as the tab's
// box lists them ("p keep this ask").
func (m *Model) barPluginKeys(tab protocol.TabInfo) []string {
	var out []string
	for _, c := range m.plugins.Commands {
		for _, k := range m.keymap.BarKeys(keys.Action(c.ID)) {
			if m.pluginKeyHolds(tab, c.ID, "bar "+k) {
				out = append(out, k+" "+m.keymap.BarLabel(keys.Action(c.ID), k))
			}
		}
	}
	return out
}

// selectionCommand is the command a plugin's copy mode key k sends the
// selection to, if k is one.
func (m *Model) selectionCommand(k string) (protocol.PluginCommand, bool) {
	for _, s := range m.plugins.Selections {
		if s.Key == k {
			return m.pluginCommand(s.Command)
		}
	}
	return protocol.PluginCommand{}, false
}

// selectionHints is the plugins' copy mode keys as the copy mode strip
// lists them: the selection's label, else the command's title in lower
// case as its own are.
func (m *Model) selectionHints() [][2]string {
	var out [][2]string
	for _, s := range m.plugins.Selections {
		if c, ok := m.pluginCommand(s.Command); ok && m.holds(c.Plugin, c.When) {
			label := s.Label
			if label == "" {
				label = strings.ToLower(pluginLabel(c))
			}
			out = append(out, [2]string{s.Key, label})
		}
	}
	return out
}

// isSelectionCommand reports whether a copy mode key sends command id the
// selection: such a command isn't in the palette, as it needs one.
func (m *Model) isSelectionCommand(id string) bool {
	return slices.ContainsFunc(m.plugins.Selections, func(s protocol.PluginSelection) bool { return s.Command == id })
}

// pluginPaletteItems are the commands whose contexts hold, as palette rows.
func (m *Model) pluginPaletteItems(q string) []palItem {
	var out []palItem
	for _, c := range m.plugins.Commands {
		if m.isSelectionCommand(c.ID) || !m.holds(c.Plugin, c.When) {
			continue
		}
		s := fuzzy(q, c.Title)
		if s < 0 {
			continue
		}
		right := ""
		for _, shown := range m.keymap.PluginKeys(keys.Action(c.ID)) {
			if m.keyEntryHolds(m.contextTab(), c, m.manifestKey(shown)) {
				right = shown // the first key whose own contexts hold here
				break
			}
		}
		if c.Stopped {
			right = "stopped"
		}
		out = append(out, palItem{kind: palAction, action: keys.Action(c.ID), label: c.Title, right: shortKey(right), score: s})
	}
	return out
}

// typedPaletteItems are the typed rows for query q: each command with a
// typed title whose contexts hold, as "✳ Ask Claude: “q”", once something
// is typed. The first has typedKey beside it.
func (m *Model) typedPaletteItems(q string) []palItem {
	if q == "" {
		return nil
	}
	var out []palItem
	for _, c := range m.plugins.Commands {
		if c.Typed == "" || m.isSelectionCommand(c.ID) || !m.holds(c.Plugin, c.When) {
			continue
		}
		right := ""
		if len(out) == 0 {
			right = typedKey
		}
		if c.Stopped {
			right = "stopped"
		}
		out = append(out, palItem{kind: palTyped, action: keys.Action(c.ID),
			label: c.Typed + ": “" + q + "”", right: shortKey(right), arg: q, score: -1})
	}
	return out
}

// runPluginTyped runs command id from its typed row, with text, what was
// typed in the palette, for the focused tab.
func (m *Model) runPluginTyped(id, text string) {
	if _, ok := m.pluginCommand(id); !ok {
		return
	}
	m.send(protocol.Message{Type: protocol.TypeCommand, Name: id, Tab: m.focused, Text: text})
}

// manifestKey turns a key as the palette shows it ("ctrl+b T") back into the
// manifest's form ("prefix T").
func (m *Model) manifestKey(shown string) string {
	if rest, ok := strings.CutPrefix(shown, m.keymap.Prefix()+" "); ok {
		return "prefix " + rest
	}
	return shown
}
