package app

// This file is a key that answers a box nobody pressed anything for: a command's
// question, a file Claude offers or a plugin's pop-up. The user may not have seen
// it yet, so the key may be the start of a word meant for what's under it. It
// counts once no other has followed it.

import (
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// wordPause is how long a key waits for the rest of a word. Somebody typing one
// leaves much less between two keys.
const wordPause = 600 * time.Millisecond

// heldAnswer is a key that waits, "" for none, with the box it was given to and
// what it does there.
type heldAnswer struct {
	key, box string
	seq      int
	do       func() tea.Cmd
}

// answerOverMsg is wordPause having passed since the answer called seq.
type answerOverMsg struct{ seq int }

// boxID is the box showing that opened by itself, "" for none.
func (m *Model) boxID() string {
	switch {
	case m.mode == modeOffer:
		return "offer " + m.offer.id
	case m.mode == modePluginPopup:
		return "pop-up " + m.pluginPop.id
	case m.mode == modeConfirm && m.confirm.asked != "":
		return "ask " + m.confirm.asked + m.confirm.stuckTab + m.confirm.stuck
	}
	return ""
}

// answerWith has key k do what it does in the box showing, once it's sure that it
// isn't the start of a word: at once for a click.
func (m *Model) answerWith(k string, do func() tea.Cmd) tea.Cmd {
	m.answering.key = ""
	if m.clicking {
		return do()
	}
	m.answering = heldAnswer{k, m.boxID(), m.answering.seq + 1, do}
	seq := m.answering.seq
	return tea.Tick(wordPause, func(time.Time) tea.Msg { return answerOverMsg{seq} })
}

// answerOver is the wait called seq having ended.
func (m *Model) answerOver(seq int) tea.Cmd {
	a := m.answering
	if a.key == "" || a.seq != seq {
		return nil
	}
	m.answering.key = ""
	if m.boxID() != a.box {
		return nil
	}
	return a.do()
}

// wordGoesOn reports whether key k follows one that waits to answer the box: they're
// a word, and neither is for it. Esc and the prefix start none, and only end the wait.
func (m *Model) wordGoesOn(k string) bool {
	a := m.answering
	m.answering.key = ""
	if a.key == "" || m.boxID() != a.box || k == "esc" || k == m.keymap.Prefix() {
		return false
	}
	m.notForBox()
	return true
}

// notForBox has the box showing take no key for a while, as something was typed
// or pasted that wasn't for it.
func (m *Model) notForBox() {
	m.answering.key = ""
	switch m.mode {
	case modeOffer:
		m.offer.shown = m.now()
	case modePluginPopup:
		m.pluginPop.typed = m.now()
	case modeConfirm:
		m.askTyped()
	}
}

// oneLetter reports whether key k types a character.
func oneLetter(k string) bool { return k == "space" || utf8.RuneCountInString(k) == 1 }

// answerFaded reports whether the box showing has been given another answer than
// key, which looks faded.
func (m *Model) answerFaded(key string) bool {
	a := m.answering
	return a.key != "" && a.key != key && a.box == m.boxID()
}
