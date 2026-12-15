package app

// This file is A typing in the middle of something: when they last typed in
// what has the keys, a float or the terminal. What nobody asked for waits
// for that to be done (floatwait.go).

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// typingFor is how long after a key or a paste A still counts as typing
// where it went.
const typingFor = 5 * time.Second

// lastTyped is A's last key or paste when it was typing: not one of InOut's
// own keys, nor a click, after which there's none.
type lastTyped struct {
	in  Float  // the float it was typed in, nil for none
	key string // the key's name, "" for a paste
	at  time.Time
}

// nowTyping notes that A has typed key, "" for a paste, in what has the keys.
func (m *Model) nowTyping(key string) { m.lastTyped = lastTyped{m.shell.float, key, m.now()} }

// typedAway ends A typing: they've done something else.
func (m *Model) typedAway() { m.lastTyped = lastTyped{} }

// midTyping reports whether A has typed in the open float, or in the
// terminal with none, within typingFor.
func (m *Model) midTyping() bool {
	l := m.lastTyped
	return !l.at.IsZero() && l.in == m.shell.float && m.now().Sub(l.at) < typingFor
}

// clickEndsTyping is a press at msg: one inside the open float goes with
// typing in it, and any other is A doing something else.
func (m *Model) clickEndsTyping(msg tea.MouseClickMsg) {
	if f := m.shell.float; f == nil || !within(m.slotRect(f), msg.X, msg.Y) {
		m.typedAway()
	}
}

// typingOverMsg is typingFor having passed since a plugin's float began to
// wait for A to stop typing.
type typingOverMsg struct{}

// typingTick wakes the window when A may have stopped typing in the float a
// plugin's waits for, nil with none waiting or with that on its way already.
func (m *Model) typingTick() tea.Cmd {
	if m.typingTicking || len(m.pluginFloats) == 0 || m.shell.float == nil || !m.midTyping() {
		return nil
	}
	m.typingTicking = true
	return tea.Tick(m.lastTyped.at.Add(typingFor).Sub(m.now())+time.Millisecond, func(time.Time) tea.Msg { return typingOverMsg{} })
}

// pluginFloatWaits reports whether the space or panel msg, which a plugin
// opens by itself, is to wait: A is typing in InOut or in the float that's
// open, or is on the way somewhere. From a plugin's own float its keys are
// commands, so one it opens for them doesn't wait for the typing.
func (m *Model) pluginFloatWaits(msg protocol.Message) bool {
	if m.typing() || m.awaiting || m.onTheWay() {
		return true
	}
	return m.shell.float != nil && m.midTyping() && (m.pluginUp() == "" || m.pluginUp() != m.pluginAsking(msg))
}

// pluginUp is the plugin whose float is open, "" for none.
func (m *Model) pluginUp() string {
	f := m.openSpaceFloat()
	if f == nil {
		return ""
	}
	if f.kind == spacePanel {
		p, _ := m.panelInfo(f.panel)
		return p.Plugin
	}
	return m.spacePlugin(f.tab)
}

// pluginAsking is the plugin that asks for its space or panel with msg.
func (m *Model) pluginAsking(msg protocol.Message) string {
	if msg.Type == protocol.TypePanel {
		p, _ := m.panelInfo(msg.Name)
		return p.Plugin
	}
	return m.spacePlugin(msg.Tab)
}

// spacePlugin is the plugin that space tab id is of, "" for any other.
func (m *Model) spacePlugin(id string) string {
	i := tabIndex(m.floats, id)
	if i < 0 {
		return ""
	}
	plugin, _, _ := strings.Cut(m.floats[i].Space, "/")
	return plugin
}
