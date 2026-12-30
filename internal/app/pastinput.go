package app

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// What Ash presses for a past screen never reaches a program. Two places see to
// that, and no other has to think of it:
//
//   - forPast, which Update asks of every message before anything else does,
//     says whether it's for a past screen: one that's up, or that has just gone
//     or couldn't be shown.
//   - toProgram, the one way a key, a paste, a click or a turn of the wheel
//     goes to a program or is held for one, refuses what is.
//
// TestOnlyToProgramGivesAProgramInput keeps the second the only way.

// pastInput is what the message in hand is to rewinding.
type pastInput int

const (
	pastNo   pastInput = iota
	pastOn             // for the past screen that's up: rewinding takes it, and no program does
	pastOver           // for one that has gone, or never came: nothing takes it
)

// forPast says what msg, which has just come, is to rewinding.
func (m *Model) forPast(msg tea.Msg) pastInput {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseMsg:
	default:
		return pastNo
	}
	mouse, isMouse := msg.(tea.MouseMsg)
	if m.copy != nil && m.copy.past != nil {
		if isMouse && !within(m.progArea(), mouse.Mouse().X, mouse.Mouse().Y) {
			return pastNo // another pane's, a list's
		}
		return pastOn
	}
	if m.leavingStill(msg) || !m.stoppedAt.IsZero() && m.stopped.past && m.endedStill(msg) {
		return pastOver
	}
	return pastNo
}

// leavingStill reports whether msg is the end of what Ash left rewinding with:
// the same key held down or pressed twice, or the wheel running on.
func (m *Model) leavingStill(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		if m.now().Sub(m.leftPast.wheel) >= wheelOn {
			return false
		}
		m.leftPast.wheel = m.now()
		return true
	case tea.KeyPressMsg:
		left := m.leftPast
		if left.key == "" {
			return false
		}
		m.leftPast.key = ""
		within, key := enterHeld, msg.String()
		if left.held {
			within = heldOn
		}
		if _, direct := m.keymap.Direct(key); key != left.key || direct || key == m.keymap.Prefix() || m.now().Sub(left.at) >= within {
			return false
		}
		m.leftPast.key, m.leftPast.at, m.leftPast.held = key, m.now(), true
		return true
	}
	return false
}

// endedStill reports whether msg comes before Ash can have seen that rewinding
// ended by itself, or didn't start: until they pause, as typing does when it's
// stopped. InOut's own keys that open something still work, and so do clicks on
// its lists and pop-ups.
func (m *Model) endedStill(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return !m.opensAnew(msg.String()) && m.typingStopped(msg)
	case tea.PasteMsg:
		return m.typingStopped(msg)
	case tea.MouseWheelMsg, tea.MouseClickMsg:
		e, f := msg.(tea.MouseMsg).Mouse(), m.shell.float
		if m.mode != modeTab || m.overToast(e.X, e.Y) || !within(m.shellLayout().Term, e.X, e.Y) && (f == nil || !within(m.slotRect(f), e.X, e.Y)) {
			return false
		}
		if _, wheel := msg.(tea.MouseWheelMsg); wheel {
			m.stoppedAt = m.now() // it may run on
		}
		return true
	}
	return false
}

// toProgram gives tab id's program, "" for the focused terminal's, a key, a
// paste or what the mouse did, or holds it until it can. Nothing that's for a
// past screen goes: only the release of a button the program saw pressed, and
// that the pointer has left it, which nobody presses.
func (m *Model) toProgram(id string, msg protocol.Message) {
	if m.past != pastNo && !letsGo(msg.Mouse) {
		if msg.Mouse != nil && msg.Mouse.Kind == protocol.MousePress {
			m.progPress = nil // or its release would go
		}
		return
	}
	switch {
	case msg.Type != protocol.TypeKey && msg.Type != protocol.TypePaste:
		msg.Tab = id
		m.send(msg)
	case id == "":
		m.toTerm(msg)
	default:
		m.toTab(id, msg)
	}
}

func letsGo(e *protocol.MouseEvent) bool {
	return e != nil && (e.Kind == protocol.MouseRelease || e.Kind == protocol.MouseMotion && e.X < 0)
}

// rewindStarted follows Ash asking to rewind. When that did nothing, their
// typing stops and says why, was being the notice before: the arrows they press
// next would be a program's.
func (m *Model) rewindStarted(was string) {
	if m.copy != nil && m.copy.past != nil {
		return
	}
	why := cantRewind
	if m.notice != "" && m.notice != was {
		why = m.notice
	}
	m.stopForPast(why)
}

// rewindGone follows msg, which ended rewinding. When Ash didn't, their typing
// stops, and none of it is held for the program: up and enter were for the past
// screens, and in a shell they would run the last command again.
func (m *Model) rewindGone(was keysAt, msg tea.Msg) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		m.leftPast = leftPast{key: msg.String(), at: m.now(), wheel: m.now()}
		return
	case tea.MouseMsg, tea.BlurMsg: // a copy dragged out, and one cut short
		m.leftPast.wheel = m.now()
		return
	}
	why := "Rewinding stopped: the session has redrawn"
	if _, sized := msg.(tea.WindowSizeMsg); sized {
		why = "Rewinding stopped: the window changed size"
	}
	if m.notice != "" && m.notice != was.notice {
		why = m.notice
	}
	m.stopForPast(why)
}

// stopForPast stops Ash's typing, saying why, with nothing held for a program:
// what they press next is for a past screen.
func (m *Model) stopForPast(why string) {
	if m.stoppedAt.IsZero() {
		m.stopTyping(why)
	}
	m.stopped.tab, m.stopped.past = "", true
}

// leftPast is the key Ash left rewinding with.
type leftPast struct {
	key   string
	at    time.Time // when it was last pressed
	held  bool      // it has come again since
	wheel time.Time // when they left, or the wheel last ran on
}

const (
	// heldOn is the longest between two repeats of a key that's held down, once
	// the first has come (enterHeld is how long that takes).
	heldOn = 200 * time.Millisecond
	// wheelOn is the longest between two notches of a wheel running on.
	wheelOn = 200 * time.Millisecond
)
