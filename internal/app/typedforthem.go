package app

import (
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// This file keeps an enter from running a command that InOut has typed for the
// user at a shell's prompt before they've read it: a go's, or a saved one.
//
// The time a key is handled at doesn't say when it was pressed, as the window
// may have been stuck since. So once the command has been drawn, and no enter
// has come for longer than a held one takes to repeat, the window asks the
// terminal something. The answer comes in line with the keys. An enter after it
// was pressed after the command was there, and isn't one that's held.

const (
	// repeatWithin is the longest a Mac waits before a held key repeats, and a
	// little over. No terminal says that an enter is a repeat.
	repeatWithin = 2 * time.Second
	// readFor is how long a command is to have been drawn.
	readFor = 500 * time.Millisecond
	// typedWithin is longer than the server waits for a shell's prompt.
	typedWithin = 8 * time.Second

	enterMayBeHeld = "Enter did nothing, as it may be the one you were holding down. Read the command, wait two seconds, then press enter"
	notYetRead     = "That key did nothing, as this command has only just been typed for you. Read it first, then press enter"
	commandToCome  = "That key was left out, as a command is about to be typed there for you to read"
)

// typedForThem is a command typed, or about to be, in a shell of the user's.
type typedForThem struct {
	ask     string    // the message that asked for the shell
	since   time.Time // when the server said it would be, then that it was
	typed   bool
	tick    int  // the last readTick asked for
	waiting bool // it hasn't come
	ready   bool // the terminal has answered
	enters  int  // how many enters had come when it was asked
}

// readTick is time to ask the terminal about tab's command.
type readTick struct {
	tab  string
	tick int
}

// readAsk is a question for the terminal, once so many enters had come.
type readAsk struct {
	tab       string
	n, enters int
}

// readLate is a question that should have been answered by now.
type readLate struct{ n int }

// isEnter reports whether a key enters what's at a prompt.
func isEnter(code rune, mod uv.KeyMod) bool {
	return code == uv.KeyEnter || code == uv.KeyKpEnter || mod == uv.ModCtrl && (code == 'j' || code == 'm')
}

// mayBeHeld reports whether k is an enter that may be the last one, still down:
// it's soon after it, with no other key between.
func (m *Model) mayBeHeld(k string) bool {
	last := m.entered.at
	return k == "enter" && !last.IsZero() && m.now().Sub(last) < repeatWithin
}

// commandComing is the server about to type a command in tab.
func (m *Model) commandComing(ask, tab string) {
	if m.toRead == nil {
		m.toRead = map[string]*typedForThem{}
	}
	m.toRead[tab] = &typedForThem{ask: ask, since: m.now()}
}

// commandTyped is the server typing it.
func (m *Model) commandTyped(ask, tab string) {
	if c := m.toRead[tab]; c != nil {
		c.typed, c.since = true, m.now()
	}
	if ask != "" && ask == m.savedAsk {
		m.savedForm = nil // what was filled in isn't needed again
	}
}

// commandScreen is tab's screen having changed. The first change may be from
// before the command, so for a while each one starts the wait again.
func (m *Model) commandScreen(tab string) {
	if c := m.toRead[tab]; c != nil && c.typed && !c.ready && (!c.waiting || m.now().Sub(c.since) < repeatWithin) {
		m.askSoon(tab, c)
	}
}

// askSoon has the terminal asked about tab's command once it can have been read
// and no enter from before can still be held.
func (m *Model) askSoon(tab string, c *typedForThem) {
	c.tick++
	c.waiting, c.ready = true, false
	wait := max(readFor, m.enterAt.Add(repeatWithin).Sub(m.now()))
	tick := readTick{tab, c.tick}
	m.copyCmd = tea.Batch(m.copyCmd, tea.Tick(wait, func(time.Time) tea.Msg { return tick }))
}

// askTerminal asks the terminal, if the command is what the keys are in. When it
// isn't, a key pressed there later has it asked.
func (m *Model) askTerminal(t readTick) tea.Cmd {
	c := m.toRead[t.tab]
	if c == nil || c.tick != t.tick {
		return nil
	}
	c.waiting = false
	if m.termID() != t.tab || m.shell.float != nil && m.openTabFloat() == nil {
		return nil
	}
	if m.now().Sub(m.enterAt) < repeatWithin {
		m.askSoon(t.tab, c)
		return nil
	}
	m.readAsked++
	ask := readAsk{t.tab, m.readAsked, m.enters}
	m.readAsks = append(m.readAsks, ask)
	return tea.Batch(tea.Raw(ansi.RequestPrimaryDeviceAttributes),
		tea.Tick(repeatWithin, func(time.Time) tea.Msg { return readLate{ask.n} }))
}

// terminalAnswered is the terminal's answer to the oldest question.
func (m *Model) terminalAnswered() {
	if len(m.readAsks) == 0 {
		return
	}
	ask := m.readAsks[0]
	m.readAsks, m.termAnswers = m.readAsks[1:], true
	m.commandReady(ask)
}

func (m *Model) commandReady(ask readAsk) {
	if c := m.toRead[ask.tab]; c != nil {
		c.ready, c.enters = true, ask.enters
	}
}

// terminalLate is a question the terminal has had time to answer. One that has
// never answered any doesn't, so there the time has to do.
func (m *Model) terminalLate(l readLate) {
	if len(m.readAsks) == 0 || m.readAsks[0].n > l.n || m.termAnswers {
		return
	}
	for len(m.readAsks) > 0 && m.readAsks[0].n <= l.n {
		m.commandReady(m.readAsks[0])
		m.readAsks = m.readAsks[1:]
	}
}

// unreadCommand reports whether a key for tab, nil for a paste, does nothing, as
// a command there may not have been read when it was pressed.
func (m *Model) unreadCommand(tab string, key *protocol.Key) bool {
	c := m.toRead[tab]
	if c == nil {
		return false
	}
	if !c.typed && m.now().Sub(c.since) < typedWithin {
		m.notice = commandToCome
		return true
	}
	enter := key != nil && isEnter(key.Code, uv.KeyMod(key.Mod))
	if c.ready && (!enter || m.enters == c.enters+1) {
		if enter {
			delete(m.toRead, tab)
		}
		return false
	}
	m.notice = notYetRead
	if enter && m.enters > 1 {
		m.notice = enterMayBeHeld
	}
	if enter || !c.waiting {
		m.askSoon(tab, c)
	}
	return true
}

// commandsReconnected is a new server, which can't answer what the old one was
// asked. A command it was about to type may have been.
func (m *Model) commandsReconnected() {
	for _, c := range m.toRead {
		c.typed = true
	}
	if m.savedForm != nil {
		m.savedForm.failed = true // not known to have been typed, so it's there to try again
	}
	if f, ok := m.shell.float.(*saveForm); ok && f.asked != "" {
		f.asked, f.remove = "", false
		f.why = "InOut restarted before it said whether that was done. Look in the list, then try again if it wasn't"
		m.askCommands(f.project, protocol.Commands{})
	}
}
