package app

// This file is a space or panel its plugin opens by itself while A is typing
// in the palette, help or search. A float takes every key, so it waits until
// that closes, as plugins' pop-ups and inputs do (holdsPopups). One A opens,
// by its key or from the palette, never waits, and one that waits leaves a
// float A goes to from the palette alone until that closes too. Nor does one
// open while the server has yet to take the window where A asked to go: it
// would be over the tab A is leaving.

import (
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// floatWaits keeps msg, the server asking for a plugin's space or panel,
// for syncPluginFloat to open, last in line.
func (m *Model) floatWaits(msg protocol.Message) {
	m.dropWaiting(msg.Type, msg.Tab, msg.Name)
	m.pluginFloats = append(m.pluginFloats, msg)
}

// dropWaiting takes away the space on tab, or the panel called name, if it
// waits: its plugin has hidden it, or asks again.
func (m *Model) dropWaiting(kind, tab, name string) {
	m.pluginFloats = slices.DeleteFunc(m.pluginFloats, func(w protocol.Message) bool {
		return w.Type == kind && w.Tab == tab && w.Name == name
	})
}

// onTheWay reports whether A has asked for a project with no tabs, a new tab
// or a forum or board, and the window isn't there yet. A forum or board whose
// tab doesn't answer is given up on.
func (m *Model) onTheWay() bool {
	return m.picked || m.pendingNew > 0 || m.forumAsked != "" && m.now().Sub(m.forumAt) < awaitFor
}

// syncPluginFloat opens the space or panel that waits, after every update,
// once nothing else is up. Of several the last asked for opens and the rest
// are let go, as each takes the last one's place when none waits. A space
// waits for the window to be on its tab. One that A has opened meanwhile, or
// that has gone with its tab or its plugin, waits no more.
func (m *Model) syncPluginFloat() {
	up := m.openSpaceFloat()
	m.pluginFloats = slices.DeleteFunc(m.pluginFloats, func(w protocol.Message) bool {
		if w.Type == protocol.TypePanel {
			_, there := m.panelInfo(w.Name)
			return !there || up != nil && up.panel == w.Name
		}
		if w.Type == protocol.TypeOpenSpace {
			return !m.isTab(w.Tab) || m.spaceTitle(w.Space) == "" || up != nil && up.owner == w.Tab && up.space == w.Space
		}
		i := tabIndex(m.floats, w.Tab)
		return i < 0 || up != nil && up.kind != spacePanel && up.owner == m.floats[i].FloatOf && up.space == spaceID(m.floats[i])
	})
	if len(m.pluginFloats) == 0 || m.shell.float != nil || m.mode != modeTab || m.holdsPopups() || m.awaiting || m.onTheWay() || m.link != linkUp {
		return
	}
	owner := m.spaceOwner()
	opens := func(w protocol.Message) bool {
		switch w.Type {
		case protocol.TypePanel:
			return true
		case protocol.TypeOpenSpace:
			return w.Tab == m.Selection().Tab
		}
		return m.floats[tabIndex(m.floats, w.Tab)].FloatOf == owner
	}
	for _, w := range slices.Backward(m.pluginFloats) {
		if !opens(w) {
			continue
		}
		m.pluginFloats = slices.DeleteFunc(m.pluginFloats, opens)
		switch w.Type {
		case protocol.TypePanel:
			m.openPanel(w.Name, "") // the server answers with its tab
		case protocol.TypeOpenSpace:
			m.openSpaceFor(w.Tab, w.Space)
		default:
			m.showSpace(m.floats[tabIndex(m.floats, w.Tab)])
		}
		return
	}
}
