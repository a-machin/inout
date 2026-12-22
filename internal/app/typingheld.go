package app

// This file is what Ash types while it has nowhere to go. While typing is
// stopped (typing.go) it's held and shown in the bottom bar, and after a pause
// it's sent if the program it was for has the keys again, and else dropped:
// never sent to another. While the link to the server is down it's held for the
// tab with the keys, like typing for a tab that's coming back (tabreturning.go).
// And a float with a line half typed in it stays up while an agent moves the
// window, however long Ash stops to think.

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// stoppedKeys is what Ash has typed while typing is stopped: for tab, the one
// they were typing in, "" when it can't be sent to any.
type stoppedKeys struct {
	tab  string
	msgs []tea.Msg
	n    int    // bytes, up to heldMax
	text string // as the bottom bar shows it
}

// heldShown is how much of what's held the bottom bar shows: its end.
const heldShown = 40

// add holds msg, a key or a paste.
func (s *stoppedKeys) add(msg tea.Msg) {
	s.n++
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch k := msg.String(); {
		case msg.Text != "":
			s.text += msg.Text
			s.n += len(msg.Text)
		case k == "enter":
			s.text += "⏎"
		case k == "backspace":
			_, last := utf8.DecodeLastRuneInString(s.text)
			s.text = s.text[:len(s.text)-last]
		}
	case tea.PasteMsg:
		s.text += msg.Content
		s.n += len(msg.Content)
	}
	if s.n > heldMax {
		s.tab, s.msgs = "", nil // part of it is no use
		s.text = lastRunes(s.text, heldShown+1)
		return
	}
	s.msgs = append(s.msgs, msg)
}

// quoted is what's held as the bottom bar shows it, "" for nothing.
func (s *stoppedKeys) quoted() string {
	text := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(s.text))
	if text == "" {
		return ""
	}
	if last := lastRunes(text, heldShown); last != text {
		text = "…" + last
	}
	return `"` + text + `"`
}

// lastRunes is the last n runes of s.
func lastRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[len(r)-n:])
	}
	return s
}

// stopNotice is the bottom bar's text while typing is stopped: what to do,
// what's held, then what happened, which is what a narrow bar cuts.
func (m *Model) stopNotice() string {
	parts := []string{typeAgain}
	if held := m.stopped.quoted(); held != "" {
		parts = append(parts, "held: "+held)
	}
	if why := stoppedWhy(m.notice); why != "" {
		parts = append(parts, why)
	}
	return strings.Join(parts, " · ")
}

// stoppedWhy is notice, one that stopTyping made, without what to do.
func stoppedWhy(notice string) string {
	return strings.TrimSuffix(strings.TrimSuffix(notice, typeAgain), ". ")
}

// stopOverMsg is typingPause having passed since typing was stopped, or since
// a key that was held.
type stopOverMsg struct{}

// stopTick wakes the window when the pause may be over, nil with typing not
// stopped or with that on its way already.
func (m *Model) stopTick() tea.Cmd {
	if m.stoppedAt.IsZero() || m.stopTicking {
		return nil
	}
	m.stopTicking = true
	left := m.stoppedAt.Add(typingPause).Sub(m.now())
	return tea.Tick(max(left, 0)+time.Millisecond, func(time.Time) tea.Msg { return stopOverMsg{} })
}

// stopOver ends the wait once Ash has paused: what's held is sent if the
// program it's for has the keys again, and else dropped, saying so.
func (m *Model) stopOver() {
	m.stopTicking = false
	if m.stoppedAt.IsZero() || m.now().Sub(m.stoppedAt) < typingPause {
		return
	}
	held, says := m.stopped, strings.HasSuffix(m.notice, typeAgain)
	m.typeAnew()
	if len(held.msgs) > 0 && held.tab != "" && m.programKeys() == held.tab {
		for _, msg := range held.msgs {
			m.sendTyped(held.tab, msg)
		}
		m.nowTyping("")
		if says {
			m.notice = ""
		}
		return
	}
	if !says {
		return // the notice is about something else by now
	}
	m.notice = stoppedWhy(m.notice)
	if text := held.quoted(); text != "" {
		m.notice = strings.TrimSuffix("Not sent: "+text+". "+m.notice, ". ")
	}
}

// typeAnew has the keys work again, letting go of what's held.
func (m *Model) typeAnew() { m.stoppedAt, m.stopped = time.Time{}, stoppedKeys{} }

// programKeys is the tab whose program gets what's typed now, "" for none:
// InOut has the keys, a list or a page does, or nothing's open. The strip isn't
// one, as it's another tab once the server is.
func (m *Model) programKeys() string {
	if m.mode != modeTab || m.searching() != nil || !m.terminalKeys() || m.dockKeys() || m.sideKeeps() || m.keysNowhere() || m.forTab() {
		return ""
	}
	if f := m.openScope(); f != nil && f.page(m) != nil {
		return ""
	}
	return m.termID()
}

// sendTyped sends msg, a key or a paste, to tab id.
func (m *Model) sendTyped(id string, msg tea.Msg) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		m.sendKeyTo(id, msg)
	case tea.PasteMsg:
		m.sendTo(id, protocol.Message{Type: protocol.TypePaste, Text: msg.Content})
	}
}

// typedOffline is a key or a paste while the window connects to the server
// again: what's for a tab's program is held for that tab (toTab), and sent once
// the new server has it. InOut's own keys do nothing, nor does the one after
// the prefix. A plugin's panel is another tab by then.
func (m *Model) typedOffline(msg tea.Msg) {
	if m.link != linkReconnecting {
		return
	}
	if k, ok := msg.(tea.KeyPressMsg); ok {
		if m.mode == modePrefix {
			m.mode, m.popupShown = modeTab, false
			return
		}
		if k.String() == m.keymap.Prefix() && m.mode == modeTab {
			m.mode = modePrefix
			return
		}
		if _, ok := m.keymap.Direct(k.String()); ok {
			return
		}
	}
	id := m.programKeys()
	if id == "" || !m.stoppedAt.IsZero() || tabIndex(m.panelTabs, id) >= 0 || !m.listed(id) {
		return
	}
	m.sendTyped(id, msg)
}

// halfTyped is the float with a line half typed in it, by the tab it's on.
type halfTyped struct {
	in *scopeFloat
	on string
}

// drafts follows key, "" for a paste, typed into the open float with text. In
// a harness or a shell there's a line half typed from the first of it until
// it's sent or let go of. In the notes enter is a new line, so there is until
// they close. Letters in the forum, the board and a plugin's tab are commands.
func (m *Model) drafts(key, text string) {
	f := m.openScope()
	if f == nil || f.page(m) != nil || f.noClaude(m) && !f.onNotes() {
		return
	}
	switch {
	case !f.onNotes() && (endsProgram(key) || key == "ctrl+c"):
		m.halfTyped = halfTyped{}
	case text != "":
		m.halfTyped = halfTyped{f, f.on}
	}
}

// midLine reports whether the open float has a line half typed in it.
func (m *Model) midLine() bool {
	f := m.openScope()
	return f != nil && m.halfTyped == halfTyped{f, f.on}
}

// openedItself follows something that nobody pressed a key for taking the keys:
// for offerArm, as on a pop-up, a key isn't for it when Ash was typing before.
// asked is that they did ask, with a key in something of the plugin's.
func (m *Model) openedItself(name string, asked bool) {
	if m.lastTyped.at.IsZero() || !m.stoppedAt.IsZero() || asked {
		return
	}
	m.stopTyping(name + " opened")
	m.stoppedAt = m.stoppedAt.Add(offerArm - typingPause)
	m.notice = stoppedWhy(m.notice)
}

// keysOf is the plugin whose strip or float has the keys, "" for none.
func (m *Model) keysOf() string {
	if p, ok := m.dockPanel(); ok && m.dockKeys() {
		return p.Plugin
	}
	if p := m.pluginUp(); p != "" {
		return p
	}
	return m.spacePlugin(m.focused)
}

// boxWaits reports whether a pop-up or input of plugin's waits for Ash to stop
// typing. One of the plugin whose strip or float has the keys was asked for by
// them.
func (m *Model) boxWaits(plugin string) bool {
	return m.typing() || m.midNote() || m.midSentence() && (plugin == "" || plugin != m.keysOf())
}

// floatItself is openedItself for the float that msg has just opened, by being
// what had the keys before it (askedBy).
func (m *Model) floatItself(msg protocol.Message, by askedBy) {
	if f := m.shell.float; f != nil && m.lastTyped.in != f {
		m.openedItself(m.called(f), by.enter || by.plugin != "" && by.plugin == m.pluginOpening(msg))
	}
}

// askedBy is what could have asked for a float before it opens: the plugin
// whose strip or float has the keys, and an enter in a forum or a board.
type askedBy struct {
	plugin string
	enter  bool
}

func (m *Model) asking() askedBy { return askedBy{m.keysOf(), m.enterAsks()} }
