package app

// This file is a space or panel its plugin opens by itself while A is typing
// in the palette, help or search. A float takes every key, so it waits until
// that closes, as plugins' pop-ups and inputs do (holdsPopups). One A opens,
// by its key or from the palette, never waits, and one that waits leaves a
// float A goes to from the palette alone until that closes too.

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
		i := tabIndex(m.floats, w.Tab)
		return i < 0 || up != nil && up.kind != spacePanel && up.owner == m.floats[i].FloatOf && up.space == spaceID(m.floats[i])
	})
	if len(m.pluginFloats) == 0 || m.shell.float != nil || m.mode != modeTab || m.holdsPopups() || m.awaiting || m.link != linkUp {
		return
	}
	owner := m.spaceOwner()
	opens := func(w protocol.Message) bool {
		return w.Type == protocol.TypePanel || m.floats[tabIndex(m.floats, w.Tab)].FloatOf == owner
	}
	for _, w := range slices.Backward(m.pluginFloats) {
		if !opens(w) {
			continue
		}
		m.pluginFloats = slices.DeleteFunc(m.pluginFloats, opens)
		if w.Type == protocol.TypePanel {
			m.openPanel(w.Name, "") // the server answers with its tab
		} else {
			m.showSpace(m.floats[tabIndex(m.floats, w.Tab)])
		}
		return
	}
}
