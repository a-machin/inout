package app

// This file is A typing in the middle of something: when they last typed in
// what has the keys, a float or the terminal. What nobody asked for waits
// for that to be done (floatwait.go). And when what they type in goes away
// by itself, the rest of what they type would go to whatever is there next:
// it's ignored until they've paused, and the bottom bar says what happened.

import (
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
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
	tab bool // it was kept for a tab that's still to come (keepForTab)
}

// typingPause is how long A has to leave the keys alone, once what they
// typed in has gone by itself, before they work again.
const typingPause = time.Second

// cameFrom is where A asked for a new tab from: the session open then, with
// empty when its project had none open, the block with the keys, and when
// the new tab came. A floating shell has the one that showed before it.
type cameFrom struct {
	tab   string
	empty bool
	block BlockID
	at    time.Time
}

// stopTyping has what A types ignored until they've paused for typingPause.
// why is what happened, for the bottom bar.
func (m *Model) stopTyping(why string) {
	m.typedAway()
	m.stoppedAt, m.notice = m.now(), why
}

// opensAnew reports whether the key called name is one of InOut's own that
// opens something for A to type in: not typing, so it works while typing is
// stopped, and ends that.
func (m *Model) opensAnew(name string) bool {
	a, ok := m.keymap.Direct(name)
	if !ok {
		return false
	}
	switch a {
	case keys.NewTab, keys.NewClaudeTab, keys.ReopenTab, keys.Float, keys.Harness, keys.TopHarness, keys.Notes, keys.Palette:
		return true
	}
	return m.keymap.IsPlugin(a)
}

// typingStopped reports whether a key or paste that has just come is
// ignored. Each one is also one more A has typed without a pause.
func (m *Model) typingStopped() bool {
	if m.stoppedAt.IsZero() {
		return false
	}
	if now := m.now(); now.Sub(m.stoppedAt) < typingPause {
		m.stoppedAt = now
		return true
	}
	m.stoppedAt = time.Time{}
	return false
}

// endsProgram reports whether the key called name is how A ends a program:
// what goes away after it didn't go by itself. The server has the same rule
// (endsProgram in internal/server).
func endsProgram(name string) bool { return name == "enter" || name == "ctrl+d" }

// sentTo notes what A has sent that bears on how a tab ends: a key that may
// end its program, or the ask to close it. From then on it isn't a new tab
// to come back from, but one like any other.
func (m *Model) sentTo(msg protocol.Message) {
	switch {
	case msg.Type == protocol.TypeClose:
		if m.closing == nil {
			m.closing = map[string]bool{}
		}
		m.closing[msg.Tab] = true
		delete(m.newFrom, msg.Tab)
	case msg.Type == protocol.TypeKey && msg.Key != nil && endsProgram(msg.Key.UV().String()):
		delete(m.newFrom, msg.Tab)
	}
}

// openedFrom notes that new tab id, which A asked for, was asked for at
// from.
func (m *Model) openedFrom(id string, from cameFrom) {
	if m.newFrom == nil {
		m.newFrom = map[string]cameFrom{}
	}
	from.at = m.now()
	m.newFrom[id] = from
}

// keysAt is what has the keys at some moment, with what A last typed.
type keysAt struct {
	in     Float
	tab    string // "" for none, or one still being made
	typed  lastTyped
	notice string
	name   string // the session's, when it's in the terminal
}

func (m *Model) keysNow() keysAt {
	was := keysAt{in: m.shell.float, tab: m.termID(), typed: m.lastTyped, notice: m.notice}
	if t, ok := m.tabInfo(was.tab); ok && was.in == nil {
		was.name = sessionName(t)
	}
	if m.nothingOpenTerm() {
		was.tab = ""
	}
	return was
}

// keysGone follows a message from the server, was being where the keys were
// before it: A's typing stops when that has gone by itself, or the server has
// taken the window off it, and the keys would now go somewhere else. It
// doesn't when A ended it.
func (m *Model) keysGone(was keysAt) {
	if !m.stoppedAt.IsZero() {
		return
	}
	up := was.in != nil && slices.Contains(append([]Float{m.shell.float}, m.shell.under...), was.in)
	say := func(why string) {
		if m.notice != "" && m.notice != was.notice {
			why = m.notice // what took it away has said already
		}
		m.stopTyping(why)
	}
	typing := !was.typed.at.IsZero() && !was.typed.tab && was.typed.in == was.in && m.now().Sub(was.typed.at) < typingFor
	if was.tab == "" {
		if f, is := was.in.(TabFloat); is && !up && m.shell.float == nil && f.Tab() == "" {
			say(m.called(was.in) + " didn't open")
		}
		return
	}
	if !m.listed(was.tab) {
		from, isNew := m.newFrom[was.tab]
		closed := m.closing[was.tab]
		maps.DeleteFunc(m.closing, func(id string, _ bool) bool { return !m.listed(id) })
		isNew = isNew && m.now().Sub(from.at) < typingFor
		if s, is := was.in.(*spaceFloat); closed || is && s.kind == spaceNotes && up {
			return // A closed it, or it's the notes, which open again and have what's typed
		}
		if !isNew && (!typing || endsProgram(was.typed.key)) {
			return
		}
		switch {
		case isNew:
			say(newTabEnded)
			if was.in == nil && m.shell.float == nil && m.shell.focus == BlockTerminal && !m.typing() {
				m.Focus(from.block)
			}
		case was.in != nil:
			say(m.called(was.in) + " closed: its program ended")
		default:
			say(was.name + " has ended")
		}
		return
	}
	if was.in == nil && m.shell.float == nil && m.focused != was.tab && typing && !endsProgram(was.typed.key) {
		t, _ := m.tabInfo(m.focused)
		say("The window went to " + sessionName(t))
	}
}

// listed reports whether tab id is among those the server lists, of any
// kind.
func (m *Model) listed(id string) bool {
	return m.isTab(id) || tabIndex(m.floats, id) >= 0 || tabIndex(m.panelTabs, id) >= 0
}

// called is float f at the start of a notice.
func (m *Model) called(f Float) string {
	name := f.Name()
	switch f := f.(type) {
	case *harnessFloat:
		name = theHarness
	case *floatSpace:
		name = theFloatSpace
	case *spaceFloat:
		name = f.called()
	}
	r, n := utf8.DecodeRuneInString(name)
	return string(unicode.ToUpper(r)) + name[n:]
}

// nowTyping notes that A has typed key, "" for a paste, in what has the keys.
func (m *Model) nowTyping(key string) {
	m.lastTyped = lastTyped{in: m.shell.float, key: key, at: m.now()}
}

// typedAway ends A typing: they've done something else.
func (m *Model) typedAway() { m.lastTyped = lastTyped{} }

// midTyping reports whether A has typed in the open float, or in the
// terminal with none, within typingFor.
func (m *Model) midTyping() bool {
	l := m.lastTyped
	return !l.at.IsZero() && l.in == m.shell.float && m.now().Sub(l.at) < typingFor
}

// midSentence reports whether a plugin's float would take the rest of what A
// is typing, in the open float or in the session with none. Enter as the last
// key in a session isn't that: what comes next may be what it started.
func (m *Model) midSentence() bool {
	return m.midTyping() && (m.shell.float != nil || m.lastTyped.key != "enter")
}

// clickEndsTyping is a press at msg: one inside the open float goes with
// typing in it, and any other is A doing something else.
func (m *Model) clickEndsTyping(msg tea.MouseClickMsg) {
	m.stoppedAt = time.Time{} // A has seen what's there
	if f := m.shell.float; f == nil || !within(m.slotRect(f), msg.X, msg.Y) {
		m.typedAway()
	}
}

// typingOverMsg is typingFor having passed since a plugin's float began to
// wait for A to stop typing.
type typingOverMsg struct{}

// typingTick wakes the window when A may have stopped typing in what a
// plugin's float waits for, nil with none waiting or with that on its way already.
func (m *Model) typingTick() tea.Cmd {
	if m.typingTicking || len(m.pluginFloats) == 0 || !m.midSentence() {
		return nil
	}
	m.typingTicking = true
	return tea.Tick(m.lastTyped.at.Add(typingFor).Sub(m.now())+time.Millisecond, func(time.Time) tea.Msg { return typingOverMsg{} })
}

// pluginFloatWaits reports whether the space or panel msg, which a plugin
// opens by itself, is to wait: A is typing in InOut, in the float that's open
// or in the session with none, or is on the way somewhere. From a plugin's own float its keys are
// commands, so one it opens for them doesn't wait for the typing.
func (m *Model) pluginFloatWaits(msg protocol.Message) bool {
	if m.typing() || m.awaiting || m.onTheWay() {
		return true
	}
	return m.midSentence() && (m.pluginUp() == "" || m.pluginUp() != m.pluginAsking(msg))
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
