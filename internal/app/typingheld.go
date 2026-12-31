package app

// This file is what the user types while it has nowhere to go. While typing is
// stopped (typing.go) it's held and the bottom bar says how much, and after a pause
// it's sent if the program it was for has the keys again, and else dropped:
// never sent to another. While the link to the server is down it's held for the
// tab with the keys, like typing for a tab that's coming back (tabreturning.go).
// And a float with a line half typed in it stays up while an agent moves the
// window, however long the user stops to think.

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// stoppedKeys is what the user has typed while it has nowhere to go: for tab, the
// one they were typing in, "" when it can't be sent to any. The bottom bar only
// ever says how much there is, as it may be a password.
type stoppedKeys struct {
	tab   string
	msgs  []tea.Msg
	n     int // bytes, up to heldMax
	chars int // what's been typed, less what's been rubbed out
}

// add holds msg, a key or a paste.
func (s *stoppedKeys) add(msg tea.Msg) {
	s.n++
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if msg.String() == "backspace" {
			s.chars = max(s.chars-1, 0)
		}
		s.chars += utf8.RuneCountInString(msg.Text)
		s.n += len(msg.Text)
	case tea.PasteMsg:
		s.chars += utf8.RuneCountInString(msg.Content)
		s.n += len(msg.Content)
	}
	if s.n > heldMax {
		s.tab, s.msgs = "", nil // part of it is no use
		return
	}
	s.msgs = append(s.msgs, msg)
}

// count is how much is held, for the bottom bar, "" for nothing.
func (s *stoppedKeys) count() string { return characters(s.chars) }

// characters is n characters in words, "" for none.
func characters(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "1 character"
	}
	return strconv.Itoa(n) + " characters"
}

// stopNotice is the bottom bar's text while typing is stopped: what to do,
// how much is held, then what happened, which is what a narrow bar cuts.
func (m *Model) stopNotice() string {
	parts := []string{typeAgain}
	if held := m.stopped.count(); held != "" {
		parts = append(parts, held+" held")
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

// stopOver ends the wait once the user has paused: what's held is sent if the
// program it's for has the keys again, and else dropped, saying so.
func (m *Model) stopOver() {
	m.stopTicking = false
	if m.stoppedAt.IsZero() || m.now().Sub(m.stoppedAt) < typingPause {
		return
	}
	if m.sendStopped() {
		return
	}
	if strings.HasSuffix(m.notice, typeAgain) {
		m.notice = stoppedWhy(m.notice)
	}
	m.lose(m.stopped.chars)
	m.typeAnew()
}

// sendStopped sends what's held to the program it's for and has the keys work
// again, if that program has them now, and reports whether it did.
func (m *Model) sendStopped() bool {
	held := m.stopped
	if len(held.msgs) == 0 || held.tab == "" || m.programKeys() != held.tab {
		return false
	}
	m.typeAnew()
	for _, msg := range held.msgs {
		m.sendTyped(held.tab, msg)
		m.drafts(msg)
	}
	m.nowTyping("")
	if strings.HasSuffix(m.notice, typeAgain) {
		m.notice = ""
	}
	return true
}

// lose counts n characters that were held as going nowhere, for sayLost.
func (m *Model) lose(n int) { m.lost += n }

// sayLost has the bottom bar say how many characters have just been lost, before
// what it says already and with those it says were lost before. It comes at the
// end of an update, as what loses them often goes on to say why.
func (m *Model) sayLost() {
	if m.lost == 0 {
		return
	}
	says := func(n int) string { return characters(n) + " not sent" }
	n := m.lost
	if was := says(m.lostSaid); m.lostSaid > 0 && strings.HasPrefix(m.notice, was) {
		n += m.lostSaid
		m.notice = strings.TrimPrefix(strings.TrimPrefix(m.notice, was), ". ")
	}
	m.lost, m.lostSaid = 0, n
	m.notice = strings.TrimSuffix(says(n)+". "+m.notice, ". ")
}

// typedChars is how many characters msgs, keys and pastes, come to, less what's
// been rubbed out.
func typedChars(msgs ...tea.Msg) int {
	var held stoppedKeys
	for _, msg := range msgs {
		held.add(msg)
	}
	return held.chars
}

// heldChars is how many characters msgs, keys and pastes, come to, less what's
// been rubbed out.
func heldChars(msgs []protocol.Message) int {
	var held stoppedKeys
	for _, msg := range msgs {
		if msg.Key != nil {
			held.add(tea.KeyPressMsg(msg.Key.UV()))
		} else {
			held.add(tea.PasteMsg{Content: msg.Text})
		}
	}
	return held.chars
}

// dropStopped is typeAnew for one of InOut's own keys or a click, which the
// bottom bar follows with how much is dropped.
func (m *Model) dropStopped() {
	if n := m.stopped.chars; n > 0 {
		m.notice = ""
		m.lose(n)
	}
	m.typeAnew()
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

// notForPane reports whether k, a key that was held for tab id, is a pane key
// that its program isn't to have: the tab is in a split now, wherever the key
// was pressed, and it isn't for the tab's float.
func (m *Model) notForPane(id, k string) bool {
	return m.paneKey(k) && m.splitWith(id) >= 0 && (m.openTabFloat() == nil || m.termID() != id)
}

// sendTyped sends msg, a key or a paste that was held, to tab id.
func (m *Model) sendTyped(id string, msg tea.Msg) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if m.notForPane(id, msg.String()) {
			return
		}
		m.sendKeyTo(id, msg)
	case tea.PasteMsg:
		m.toProgram(id, protocol.Message{Type: protocol.TypePaste, Text: msg.Content})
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
			if a, _ := m.keymap.AfterPrefix(k.String()); a == keys.Rewind {
				m.stopForPast(cantRewind)
			}
			return
		}
		if m.mode == modeCard {
			if k.String() == "esc" {
				m.mode, m.cardAt = modeTab, "" // or what's typed next would work the card
			}
			return
		}
		if m.mode == modeArrange {
			if k.String() == "esc" || k.String() == "enter" {
				m.mode = modeTab // or what's typed next would arrange
			}
			return
		}
		if m.mode == modeGrab {
			if k.String() == "esc" || k.String() == "q" {
				m.leaveGrab()
			}
			return // a letter for something on screen, never the program's
		}
		if m.mode == modeCopyMenu {
			if k.String() == "esc" || k.String() == "q" {
				m.closeCopyMenu()
			}
			return // as a letter of prefix h
		}
		if m.copy != nil && m.copy.past != nil {
			switch k := k.String(); {
			case (k == "esc" || k == "q") && m.copy.past.reading:
				m.copy.stepOn()
			case k == "esc":
				m.leaveCopy()
			}
			return // a step through what's past, never the program's
		}
		if k.String() == m.keymap.Prefix() && m.mode == modeTab {
			m.mode, m.popupShown, m.pastPrefix = modePrefix, true, m.past == pastOn // it may be a while
			return
		}
		if a, ok := m.direct(k.String()); ok {
			if a == keys.Rewind {
				m.stopForPast(cantRewind)
			}
			return
		}
		if f := m.openScope(); f != nil && f.onNotes() && k.String() == "esc" {
			return // it closes them, so it isn't theirs
		}
	}
	if m.typingStopped(msg) {
		return
	}
	id := m.programKeys()
	if f := m.openTabFloat(); m.forTab() || f != nil && f.Tab() == "" {
		m.lose(typedChars(msg)) // for a tab the old server was to make
		return
	}
	if id == "" || tabIndex(m.panelTabs, id) >= 0 || !m.listed(id) {
		return
	}
	key := ""
	if k, ok := msg.(tea.KeyPressMsg); ok {
		key = k.String()
	}
	m.nowTyping(key)
	m.drafts(msg)
	m.sendTyped(id, msg)
}

// reconnectNotice is what the bottom bar says while the window connects to the
// server again, with how much has been typed meanwhile.
func (m *Model) reconnectNotice() string {
	const says = "Reconnecting…"
	id := m.termID()
	if m.backOver[id] {
		return says + " · too much typed to keep, so none is sent"
	}
	if n := m.stopped.count(); n != "" {
		return says + " · " + n + " held"
	}
	if n := m.backCount(id); n != "" {
		return says + " · " + n + " kept, sent when back"
	}
	return says
}

// draftIn is a tab of one of the two floats, by name.
type draftIn struct {
	scope       FloatScope
	project, on string
}

// draft is a line half typed: how many characters, in which tab, and for the
// notes, which are saved as they close, in which opening of the float.
type draft struct {
	n   int
	tab string
	in  *scopeFloat
}

func (f *scopeFloat) draftIn() draftIn { return draftIn{f.scope, f.project, f.on} }

// drafts follows msg, a key or a paste typed into the open float. In a harness
// or a shell there's a line half typed from the first of its text until it's
// sent, rubbed out or let go of, or its tab is another. In the notes enter is a
// new line, so there is until it's rubbed out or they close. Letters in the forum, the board and a plugin's tab are
// commands, and one to a Claude that has asked something answers it.
func (m *Model) drafts(msg tea.Msg) {
	f := m.openScope()
	if f == nil || f.page(m) != nil || f.noClaude(m) && !f.onNotes() {
		return
	}
	n := m.halfLine(f)
	switch msg := msg.(type) {
	case tea.PasteMsg:
		n += utf8.RuneCountInString(msg.Content)
	case tea.KeyPressMsg:
		t, _ := m.tabInfo(f.tab)
		switch k := msg.String(); {
		case !f.onNotes() && (endsProgram(k) || k == "ctrl+c" || k == "ctrl+u"):
			n = 0
		case k == "backspace":
			n = max(n-1, 0)
		case msg.Text != "" && (t.State != "needs_you" || t.InChat):
			n += utf8.RuneCountInString(msg.Text)
		}
	}
	if n == 0 {
		delete(m.halfTyped, f.draftIn())
		return
	}
	if m.halfTyped == nil {
		m.halfTyped = map[draftIn]draft{}
	}
	d := draft{n: n, tab: f.tab}
	if f.onNotes() {
		d.in = f
	}
	m.halfTyped[f.draftIn()] = d
}

// midLine reports whether the open float has a line half typed in it.
func (m *Model) midLine() bool {
	f := m.openScope()
	return f != nil && m.halfLine(f) > 0
}

// halfLine is how many characters are half typed in float f. A tab that was
// still to be made as they were typed is the one that came.
func (m *Model) halfLine(f *scopeFloat) int {
	d := m.halfTyped[f.draftIn()]
	if d.tab != "" && d.tab != f.tab || d.in != nil && d.in != f {
		return 0
	}
	return d.n
}

// keepFloatHeld follows the link dropping: what the open float holds for a tab
// that was still to come back is held for that tab, before what's typed next.
// One still to be made isn't coming.
func (m *Model) keepFloatHeld() {
	held, id := m.floatHeld, m.termID()
	m.dropHeld()
	if len(held) == 0 {
		return
	}
	if m.openTabFloat() == nil || !m.listed(id) || tabIndex(m.panelTabs, id) >= 0 {
		m.notice = "What you typed for the float was dropped, as InOut's server restarted"
		return
	}
	for _, msg := range held {
		msg.Tab = id
		m.holdBack(msg)
	}
}

// openedItself follows something that nobody pressed a key for taking the keys:
// for offerArm, as on a pop-up, a key isn't for it when the user was typing before.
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

// boxWaits reports whether a pop-up or input of plugin's waits for the user to stop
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

func (m *Model) asking() askedBy {
	by := askedBy{enter: m.enterAsks()}
	if m.midTyping() { // else it's long after the last key there
		by.plugin = m.keysOf()
	}
	return by
}
