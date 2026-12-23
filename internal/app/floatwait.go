package app

// This file is a space or panel its plugin opens by itself, or the shell an
// agent goes to (floatshells.go), while A is typing,
// in InOut (typing) or in a float's program or a session within the last few
// seconds (midSentence). A float takes every key, so it waits until that's done, as
// plugins' pop-ups and inputs and the files Claude offers do in InOut. One A
// opens, by its key or from the palette, never waits, and one that waits
// leaves a float A goes to from the palette alone until that closes too. Nor
// does one open while the server has yet to take the window where A asked to
// go: it would be over the tab A is leaving.

import (
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// typing reports whether A is typing in InOut itself, not in a tab or a
// float's program: the palette, help, search, the move picker, a name in a
// row of column 1 or 2, or any other text box of InOut's. What nobody asked
// for waits until that's done, as it would take the keys and the text be
// lost. The question whether to archive a project counts, as its y or n is
// typed in its row. A row under a float has no keys, so it doesn't.
func (m *Model) typing() bool {
	switch m.mode {
	case modeRename, modePluginInput:
		return true
	case modeCopy:
		return m.copy != nil && m.copy.search != nil
	case modeThemes:
		return m.themesField() != nil
	case modeSettings:
		return m.settingsPage != nil && m.settingsPage.input != nil
	}
	switch m.shell.float.(type) {
	case paletteFloat, helpFloat, *movePicker:
		return true
	}
	switch {
	case m.searching() != nil:
		return true
	case m.shell.float != nil:
		return false
	case m.shell.focus == BlockProjects:
		return m.shell.projects.edit != nil
	case m.shell.focus == BlockList:
		return m.shell.list.renaming(m)
	}
	return false
}

// floatWaits keeps msg, the server asking for a plugin's space or panel or
// for a shell, for syncPluginFloat to open, last in line.
func (m *Model) floatWaits(msg protocol.Message) {
	m.dropWaiting(msg.Type, msg.Tab, msg.Name)
	if !m.typing() {
		m.pausedFor = m.shell.float // it takes this one's place, once A stops typing in it
	}
	m.pluginFloats = append(m.pluginFloats, msg)
}

// dropWaiting takes away the space on tab, or the panel called name, if it
// waits: its plugin has hidden it, or asks again.
func (m *Model) dropWaiting(kind, tab, name string) {
	m.pluginFloats = slices.DeleteFunc(m.pluginFloats, func(w protocol.Message) bool {
		return w.Type == kind && w.Tab == tab && w.Name == name
	})
}

// onTheWay reports whether A has asked for a project with no tabs, a new
// project, a new tab, a closed one again or a forum, board or notes, and the
// window isn't there yet. A new project that isn't made, or a closed tab,
// forum, board or notes that don't come, is given up on.
func (m *Model) onTheWay() bool {
	reopening := m.reopenAsked != "" && m.now().Sub(m.reopenAt) < awaitFor
	return m.madeComing() || m.picked || len(m.newAsks) > 0 || reopening || m.forumAsked != "" && !m.forumTaken && !m.forumLate()
}

// scopeComing reports whether one of the two floats waits for a tab A asked
// for in it: what they type, or typed, is for that one.
func (m *Model) scopeComing() bool {
	return slices.ContainsFunc(m.scopesUp(), func(f *scopeFloat) bool { return f.ask != "" || len(f.before) > 0 })
}

// syncPluginFloat opens the space or panel that waits, after every update,
// once nothing else is up, or only the float that was up as it asked, whose
// place it takes, and A has stopped typing. Of several the last asked for opens and
// the rest are let go, as each takes the last one's place when none waits. A
// space waits for the window to be on its tab. One that A has opened
// meanwhile, or that has gone with its tab or its plugin, waits no more.
func (m *Model) syncPluginFloat() {
	up := m.openSpaceFloat()
	m.pluginFloats = slices.DeleteFunc(m.pluginFloats, func(w protocol.Message) bool {
		if w.Type == protocol.TypePanel {
			_, there := m.panelInfo(w.Name)
			return !there || up != nil && up.panel == w.Name
		}
		if w.Type == protocol.TypeShell {
			scope := m.openScope()
			return tabIndex(m.openSpaceTabs(), w.Tab) < 0 || scope != nil && scope.on == w.Tab
		}
		if w.Type == protocol.TypeOpenSpace {
			return !m.isTab(w.Tab) || m.spaceTitle(w.Space) == "" || up != nil && up.space == w.Space && up.owner == w.Tab
		}
		i := tabIndex(m.floats, w.Tab)
		return i < 0 || up != nil && up.kind != spacePanel && up.owner == m.floats[i].FloatOf && up.space == spaceID(m.floats[i])
	})
	if len(m.pluginFloats) == 0 {
		m.pausedFor = nil
		return
	}
	if f := m.shell.float; f != nil && f != m.pausedFor || m.midSentence() || m.mode != modeTab || m.typing() || m.awaiting || m.onTheWay() || m.scopeComing() || m.link != linkUp {
		return
	}
	owner := m.spaceOwner()
	opens := func(w protocol.Message) bool {
		switch w.Type {
		case protocol.TypePanel:
			return true
		case protocol.TypeShell:
			return !m.midLine()
		case protocol.TypeOpenSpace:
			return m.looksAt(w.Tab)
		}
		return m.floats[tabIndex(m.floats, w.Tab)].FloatOf == owner
	}
	for _, w := range slices.Backward(m.pluginFloats) {
		if !opens(w) {
			continue
		}
		m.pluginFloats = slices.DeleteFunc(m.pluginFloats, opens)
		had := m.asking()
		switch w.Type {
		case protocol.TypePanel:
			m.openPanel(w.Name, "") // the server answers with its tab
		case protocol.TypeShell:
			m.toShell(w.Tab, false)
		case protocol.TypeOpenSpace:
			m.openSpaceOf(w.Tab, w.Space)
		default:
			m.showSpace(m.floats[tabIndex(m.floats, w.Tab)])
		}
		m.floatItself(w, had)
		return
	}
}
