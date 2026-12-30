package app

import (
	"log"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// This file is where the window uses the plugins' commands: which show here,
// which keys run them, and what running one does.

// rebuildKeymap resolves the settings' keys and adds the plugins' keys, so a
// change to either keeps the other.
func (m *Model) rebuildKeymap() {
	u := m.keySetup()
	m.keymap = keys.Resolve(u.Settings).WithPlugins(u.Plugins, u.Commands...)
}

// keySetup is what the keymap is made from.
func (m *Model) keySetup() keys.Setup {
	var commands []keys.PluginCommand
	if m.pluginKeys != nil {
		for _, c := range m.plugins.Commands {
			commands = append(commands, keys.PluginCommand{ID: c.ID, Label: pluginLabel(c), Plugin: c.Plugin})
		}
	}
	return keys.Setup{Settings: m.set, Plugins: m.pluginKeys, Commands: commands}
}

// pluginsInfo takes the plugins message: the commands to list, and the keys
// in install order. A nil list means no plugins message yet; once one has
// come, the list is never nil.
func (m *Model) pluginsInfo(info *protocol.PluginsInfo) {
	shown := m.shownPluginTabs()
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
			Label: pluginLabel(c), Group: menuGroup(c, k.Group), Short: k.Label})
	}
	m.pluginKeys = pk
	m.reloadKeysSetting()
	m.rebuildKeymap()
	m.saySettingsProblems()
	if m.placeShowing() {
		m.pageWrong()
		m.placeTook()
	}
	m.pluginListsChanged()
	m.pluginTabsGone(shown)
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
	file, was := m.settingsFile, m.set
	var now settings.File
	var s settings.Settings
	m.later(fileWork{apart: true, do: func() (err error) {
		now = settings.Read(file)
		s, err = now.Settings(was)
		return err
	}, then: func(m *Model, err error) tea.Cmd {
		if err != nil {
			log.Printf("app: reading the keys setting again: %v", err)
			return nil
		}
		m.set.Keys, m.setOnDisk.Keys = s.Keys, s.Keys
		if !m.worker.changeWaits() {
			m.files.settings = now // which has the lines the keys are on
		}
		m.filesTaken = false // the rest of it is still to be taken
		m.rebuildKeymap()
		if m.help != nil {
			m.help.lines = nil
		}
		m.saySettingsProblems()
		if m.placeShowing() {
			m.settingsRead()
		}
		return nil
	}})
}

// menuGroup is the group of the prefix menu a key of command c shows in: the
// one its manifest names, if it's one of the menu's, else Session for a
// built-in and Plugins for anyone else's.
func menuGroup(c protocol.PluginCommand, named string) keys.Group {
	switch g := keys.Group(named); g {
	case keys.GroupGlobal, keys.GroupProject, keys.GroupSession, keys.GroupView:
		return g
	}
	if c.Builtin {
		return keys.GroupSession
	}
	return keys.GroupPlugins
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
// the key as the manifest writes it ("ctrl+shift+y", "prefix T").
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

// contextTab is the tab the tab contexts are about: the focused one, the
// zero tab when there is none.
func (m *Model) contextTab() protocol.TabInfo {
	tab, _ := m.focusedTab()
	return tab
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
			ok = tab.State != "" && hasClaude(tab)
		case c == "tab.shell":
			ok = tab.Kind == "shell" && tab.State == ""
		case c == "tab.needs-you":
			ok = tab.NeedsAttention()
		case c == "tab.mine":
			ok = plugin != "" && tab.OpenedBy == plugin
		case c == "float":
			// A shell or pin in one of the two floats, or a plugin's own space
			// tab. A panel has its own context.
			f, scope := m.openSpaceFloat(), m.openScope()
			ok = scope != nil && scope.onShell(m) || f != nil && f.kind != spacePanel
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
		if p, ok := m.dockPanel(); ok && p.ID == c.Panel {
			m.stepToStrip(c)
			return
		}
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

// sendCommand sends command id, which A ran, for tab.
func (m *Model) sendCommand(id, tab string) {
	m.asksForJump()
	m.send(protocol.Message{Type: protocol.TypeCommand, Name: id, Tab: tab})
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

// selectionHints is the plugins' copy mode keys as the bottom bar lists them
// in copy mode: the selection's label, else the command's title in lower
// case as its own are.
func (m *Model) selectionHints() []Hint {
	var out []Hint
	for _, s := range m.plugins.Selections {
		if c, ok := m.pluginCommand(s.Command); ok && m.holds(c.Plugin, c.When) {
			label := s.Label
			if label == "" {
				label = strings.ToLower(pluginLabel(c))
			}
			out = append(out, Hint{Key: shortKey(s.Key), Label: label, Press: s.Key})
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
		for _, was := range keys.Action(c.ID).OldLabels() {
			s = max(s, fuzzy(q, was))
		}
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
	msg := protocol.Message{Type: protocol.TypeCommand, Name: id, Tab: m.focused, Text: text}
	if id == askCommand {
		m.sendForAsk(msg)
		return
	}
	m.asksForJump()
	m.send(msg)
}

// manifestKey turns a key as the palette shows it ("ctrl+b T") back into the
// manifest's form ("prefix T").
func (m *Model) manifestKey(shown string) string {
	if rest, ok := strings.CutPrefix(shown, m.keymap.Prefix()+" "); ok {
		return "prefix " + rest
	}
	return shown
}
