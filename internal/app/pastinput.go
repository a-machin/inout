package app

import (
	"cmp"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// What the user presses for a past screen never reaches a program. Two places see to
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
	pastOn             // for a past screen that's up, or InOut itself: InOut takes it, and no program does
	pastOver           // for one that has gone, or never came: nothing takes it
)

// forPast says what msg, which has just come, is to rewinding.
func (m *Model) forPast(msg tea.Msg) pastInput {
	m.pastMouse, m.leftWith, m.termThen = pastMouse{}, leftWith{}, m.termID()
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseMsg:
	default:
		return pastNo
	}
	mouse, isMouse := msg.(tea.MouseMsg)
	if m.copy != nil && m.copy.past != nil {
		if isMouse {
			e := mouse.Mouse()
			m.pastMouse = pastMouse{tab: m.termID(), bar: within(m.shellLayout().Bar, e.X, e.Y)}
			if !within(m.progArea(), e.X, e.Y) && !within(m.shellLayout().Bar, e.X, e.Y) {
				return pastNo // another pane's, a list's
			}
		}
		return pastOn
	}
	if m.leavingStill(msg) {
		return pastOver
	}
	if _, paste := msg.(tea.PasteMsg); m.mode == modePrefix && m.pastPrefix && (paste || isMouse && m.overSessions(mouse.Mouse().X, mouse.Mouse().Y)) {
		return pastOn // the prefix has left rewinding, and nothing shows it yet
	}
	return m.endedStill(msg)
}

// leavingStill reports whether msg is the end of what the user left rewinding with:
// the same key held down or pressed again, or the wheel running on. A key goes
// on being that one until it hasn't come for enterHeld, however often it does.
func (m *Model) leavingStill(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		if m.now().Sub(m.leftPast.out) >= typingPause || !m.waitedForPast(msg.X, msg.Y) {
			return false
		}
		m.leftPast.out = m.now() // or a double click's second could answer it
		return true
	case tea.MouseWheelMsg:
		if m.now().Sub(m.leftPast.wheel) >= wheelOn || !m.overSessions(msg.X, msg.Y) {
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
		key := msg.String()
		if _, direct := m.keymap.Direct(key); key != left.key || direct || key == m.keymap.Prefix() || m.now().Sub(left.at) >= enterHeld {
			return false
		}
		if m.now().Sub(left.at) > heldOn {
			m.notice = "Pause before pressing " + shortKey(key) + " again" // pressed, not held: say why nothing comes of it
		}
		m.leftPast.key, m.leftPast.at = key, m.now()
		return true
	}
	return false
}

// waitedForPast reports whether window cell x, y is on what may have waited for
// rewinding to end, and so has just opened under the pointer: a command's
// question, or a float with a program in it, whose buttons the bar has. Both
// take a click at once at any other time.
func (m *Model) waitedForPast(x, y int) bool {
	if m.mode == modeConfirm {
		return m.confirm.asked != ""
	}
	f := m.shell.float
	return f != nil && m.openTabFloat() != nil && m.termID() != m.leftPast.tab && (within(m.slotRect(f), x, y) || within(m.shellLayout().Bar, x, y))
}

// endedStill says what msg is just after rewinding ended by itself, or didn't
// start, before the user can have seen that: until they pause, as typing does when
// it's stopped. All of it goes nowhere, except what is plainly for InOut: its
// own keys that open something, which end the wait, and a click or the wheel on
// its lists, which start it again as anything else does, as they may have been
// for the past screen too. No program gets those either.
func (m *Model) endedStill(msg tea.Msg) pastInput {
	if m.pastEnded.IsZero() {
		return pastNo
	}
	if m.now().Sub(m.pastEnded) >= typingPause {
		m.pastEnded = time.Time{}
		return pastNo
	}
	if _, mouse := msg.(tea.MouseMsg); !mouse && m.pastSent.opened(m) {
		m.typeAnew()
		m.pastEnded = time.Time{}
		return pastNo
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if msg.String() == "esc" && m.heldEdge() != nil {
			return pastOn // for the drag, which is what ended it
		}
		if a, direct := m.keymap.Direct(msg.String()); m.opensAnew(msg.String()) && !(direct && m.keymap.IsPlugin(a)) {
			m.pastEnded = time.Time{}
			return pastOn
		}
	case tea.PasteMsg:
	case tea.MouseWheelMsg:
		if !m.overSessions(msg.X, msg.Y) {
			m.pastEnded = m.now()
			return pastOn
		}
	case tea.MouseClickMsg:
		// The bar's buttons were rewinding's a moment ago, and a pop-up may have
		// waited for rewinding to end: a click isn't an answer to it yet.
		bar := m.mode == modeTab && within(m.shellLayout().Bar, msg.X, msg.Y)
		if !bar && !m.popupMode() && !m.overSessions(msg.X, msg.Y) {
			m.pastEnded = m.now()
			return pastOn
		}
	default:
		return pastOn // the pointer moving, or a button let go
	}
	if m.stoppedAt.IsZero() {
		m.stopTyping("Rewinding stopped") // a click let typing on
	}
	m.stoppedAt, m.stopped.tab, m.pastEnded = m.now(), "", m.now()
	return pastOver
}

// overSessions reports whether window cell x, y is on the sessions or a float,
// with nothing of InOut's over them.
func (m *Model) overSessions(x, y int) bool {
	f := m.shell.float
	return (m.mode == modeTab || m.mode == modePrefix) && !m.overToast(x, y) && (within(m.shellLayout().Term, x, y) || f != nil && within(m.slotRect(f), x, y))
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
	if (msg.Type == protocol.TypeKey || msg.Type == protocol.TypePaste) && m.unreadCommand(cmp.Or(id, m.termID()), &msg) {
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

// rewindStarted follows the user asking to rewind. When that did nothing, their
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

// replay does msg, which was kept from before, as Update does one that comes.
func (m *Model) replay(msg tea.Msg) tea.Cmd {
	if m.past = m.forPast(msg); m.past == pastOver {
		return nil
	}
	was, notice := m.copy != nil && m.copy.past != nil, m.notice
	cmd := m.update(msg)
	m.past = pastNo
	m.prefixDone(msg)
	if was && (m.copy == nil || m.copy.past == nil) {
		m.rewindGone(notice, msg)
	}
	return cmd
}

// rewindGone follows msg, which ended rewinding, notice being the one before.
// When the user didn't, their typing stops, and none of it is held for the program:
// up and enter were for the past screens, and in a shell they would run the
// last command again. The same goes for copying, which ends it when the next
// enter may still be for the past screen, and for any letter that does. What the
// mouse did is the user leaving only when it was on the bar's buttons or took the keys
// elsewhere: a click on the screen's edge or a pane let go ends it too, by
// changing the session's size.
func (m *Model) rewindGone(notice string, msg tea.Msg) {
	defer func() { m.leftPast.out, m.leftPast.tab = m.now(), m.termThen }()
	stop := func(why string) {
		if m.notice != "" && m.notice != notice {
			why = m.notice
		}
		m.stopForPast(why)
	}
	const redrawn = "Rewinding stopped: the session has redrawn"
	if m.leftWith.took {
		stop(backToNow)
		m.pastSent = pastSent{plugin: m.leftWith.sent, over: m.shell.float}
		return
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if msg.Text != "" {
			stop(backToNow)
			return
		}
		m.leftPast = leftPast{key: msg.String(), at: m.now(), wheel: m.now()}
	case tea.MouseMsg, tea.BlurMsg:
		if on := m.pastMouse; on.tab != "" && !on.bar && m.programKeys() == on.tab {
			m.stopForPast(redrawn)
			return
		}
		m.leftPast.wheel = m.now()
		m.barChanged = m.now() // a double click's second isn't for what the bar has now
	case tea.WindowSizeMsg:
		stop("Rewinding stopped: the window changed size")
	default:
		stop(redrawn)
	}
}

// backToNow is the bar's text when what the user did ended rewinding and nothing else
// says so.
const backToNow = "Back to now"

// prefixDone follows msg, when it's what came after the prefix from a past
// screen. Unless it moved the user to another session or gave the keys to InOut,
// typing stops: they may think the past screen is still up. A session and the
// strip under it are one place here.
func (m *Model) prefixDone(msg tea.Msg) {
	from := m.termThen
	if !m.pastPrefix || m.mode == modePrefix {
		return
	}
	m.pastPrefix = false
	k, isKey := msg.(tea.KeyPressMsg)
	_, isMouse := msg.(tea.MouseMsg)
	if m.keysTab() == "" || (isKey || isMouse) && m.termID() != from {
		return
	}
	m.stopForPast(cmp.Or(m.notice, backToNow))
	if a, ok := m.keymap.AfterPrefix(k.String()); isKey && ok {
		if c, ok := m.pluginCommand(string(a)); ok {
			m.pastSent = pastSent{plugin: c.Plugin, over: m.shell.float} // it may open something too
		}
	}
}

// stopForPast stops the user's typing, saying why, with nothing held for a program:
// what they press next is for a past screen.
func (m *Model) stopForPast(why string) {
	if m.stoppedAt.IsZero() {
		m.stopTyping(why)
	}
	m.stopped.tab, m.pastEnded, m.pastSent = "", m.now(), pastSent{}
}

// pastMouse is what the mouse message in hand came to with a past screen up.
type pastMouse struct {
	tab string // the one rewound, "" with none, or for any other message
	bar bool   // it was on the bottom bar
}

// leftWith is what the message in hand took from a past screen, which ends it.
type leftWith struct {
	took bool   // it copied, pinned or sent some of it
	sent string // the plugin it was sent to
}

// pastSent is the plugin that has just been sent some of a past screen, or whose
// key came after the prefix from one. It may open something for the user to type in.
// over is the float there was then.
type pastSent struct {
	plugin string
	over   Float
}

// opened reports whether it has. Where the keys are otherwise says nothing: they
// may have been elsewhere before, an agent may have moved the window, and
// another plugin's float may have been waiting to open.
func (s pastSent) opened(m *Model) bool {
	if m.mode == modePluginInput {
		return s.plugin != "" && m.plugInput.plugin == s.plugin
	}
	return s.plugin != "" && (m.shell.float != s.over && m.pluginUp() == s.plugin || m.typing())
}

// leftPast is the key the user left rewinding with.
type leftPast struct {
	key   string
	at    time.Time // when it was last pressed
	wheel time.Time // when they left, or the wheel last ran on
	out   time.Time // when rewinding ended, however it did
	tab   string    // the terminal there was then
}

const (
	// heldOn is the longest between two repeats of a key that's held down.
	heldOn = 200 * time.Millisecond
	// wheelOn is the longest between two notches of a wheel running on.
	wheelOn = 200 * time.Millisecond
)
