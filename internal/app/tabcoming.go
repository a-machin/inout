package app

// This file is the time between A asking for a tab (a new one, a closed one
// again, a new project, a forum) and the window being on it. What they type
// then is for that tab: it's kept here and sent once the tab is there, and
// dropped if it never comes. It's never the session's or the row's they
// asked from.

import (
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// askNewTab asks the server for a new tab, which takes the window and the
// keys when it comes.
func (m *Model) askNewTab(msg protocol.Message) {
	m.newSeq++
	m.pendingNew++
	msg.Type, msg.ID = protocol.TypeNew, "new-"+strconv.Itoa(m.newSeq)
	m.send(msg)
	m.keysToTab()
}

// keysToTab has the keys go to the tab just asked for. In search they stay
// there, as A is still looking.
func (m *Model) keysToTab() {
	m.tabLeft = false
	if !m.typing() {
		m.Focus(BlockTerminal)
	}
}

// askReopen asks the server to open closed tab id again, "" for the last
// closed, and go to it.
func (m *Model) askReopen(id string) {
	m.askSeq++
	m.reopenAsked, m.reopenAt = "reopen-"+strconv.Itoa(m.askSeq), m.now()
	m.send(protocol.Message{Type: protocol.TypeReopen, ID: m.reopenAsked, Tab: id})
	m.keysToTab()
}

// tabComing reports whether A has asked for a tab that isn't here yet. A
// forum or board counts only with the keys in the terminal, as moving along
// column 2 asks for them too.
func (m *Model) tabComing() bool {
	if m.pendingNew > 0 || m.madeComing() {
		return true
	}
	if m.reopenAsked != "" && m.now().Sub(m.reopenAt) < awaitFor {
		return true
	}
	return m.shell.focus == BlockTerminal && m.forumAsked != "" && m.now().Sub(m.forumAt) < awaitFor
}

// madeComing reports whether a project A has just named is still being made.
func (m *Model) madeComing() bool {
	made := m.shell.projects.made
	return made != nil && m.now().Sub(made.at) <= madeWait
}

// forTab reports whether A is waiting on the tab they asked for: not when
// they're typing in InOut, or have gone to a column, another session or
// another project since.
func (m *Model) forTab() bool {
	if !m.tabComing() || m.typing() || m.tabLeft {
		return false
	}
	f := m.shell.focus
	return f == BlockTerminal || m.madeComing() && f == m.shell.projects.made.from
}

// keepForTab keeps msg, a key or a paste, for the tab that's coming, and
// reports whether it did. With a project being made, n first names another.
func (m *Model) keepForTab(msg tea.Msg) bool {
	if !m.forTab() {
		return false
	}
	if k, ok := msg.(tea.KeyPressMsg); ok && m.shell.focus != BlockTerminal && len(m.tabTyped) == 0 {
		if a, ok := m.keymap.List(k.String()); ok && a == keys.NewProject {
			return false
		}
	}
	n := 1
	if p, ok := msg.(tea.PasteMsg); ok {
		n += len(p.Content)
	}
	if m.tabTypedBytes+n > heldMax {
		m.notice = "The tab is still starting, so typing past 4 KB was dropped"
		return true
	}
	m.tabTyped = append(m.tabTyped, msg)
	m.tabTypedBytes += n
	return true
}

// tabCame is the tab A asked for being the one open now, or its float being
// on its way up: after this message what they typed goes to it.
func (m *Model) tabCame() { m.tabHere = true }

// syncTabTyped follows every message: once nothing is coming any more, what
// was typed for the tab is sent to it, or dropped when it never came.
func (m *Model) syncTabTyped() {
	if m.tabComing() {
		return
	}
	typed, here := m.tabTyped, m.tabHere
	m.tabTyped, m.tabTypedBytes, m.tabHere = nil, 0, false
	if !here {
		return
	}
	for _, msg := range typed {
		switch msg := msg.(type) {
		case tea.KeyPressMsg:
			m.sendKey(msg)
		case tea.PasteMsg:
			m.toTerm(protocol.Message{Type: protocol.TypePaste, Text: msg.Content})
		}
	}
}

// aboutOpenTab reports whether action a is about the session that's open.
func aboutOpenTab(a keys.Action) bool {
	switch a {
	case keys.CloseTab, keys.RenameTab, keys.ReloadTab, keys.MoveTab, keys.MoveTabEarlier, keys.MoveTabLater, keys.CopyMode:
		return true
	}
	return false
}
