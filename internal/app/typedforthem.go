package app

import (
	"slices"
	"strings"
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
//
// Any enter since makes the answer an old one, wherever it went, as it may be
// held too. commandsDue looks after each update whether to ask again, so
// nothing has to remember to.
//
// What goes says that it was read (Message.Read), and the server drops the rest,
// so a window it hasn't told of the command can't run it either.

const (
	// repeatWithin is the longest a Mac waits before a held key repeats, and a
	// little over. No terminal says that an enter is a repeat.
	repeatWithin = 2 * time.Second
	// readFor is how long a command is to have been drawn.
	readFor = 500 * time.Millisecond
	// typedWithin is longer than the server waits for a shell's prompt.
	typedWithin = 8 * time.Second
	// showsWithin is when a command that can't be found on the shell's screen is
	// taken to be there, as something may be drawn in the middle of it.
	showsWithin = 5 * time.Second
	// lookedFor is how much of the command's end is looked for, as the rest may
	// have gone off the top.
	lookedFor = 40

	enterMayBeHeld = "Enter did nothing, as it may be the one you were holding down. Read the command, wait two seconds, then press enter"
	notYetRead     = "That key did nothing, as this command has only just been typed for you. Read it first, then press enter"
	commandToCome  = "That key was left out, as a command is about to be typed there for you to read"
)

// typedForThem is a command typed, or about to be, in a shell of the user's.
type typedForThem struct {
	ask    string    // the message that asked for the shell
	since  time.Time // when the server said it would be, then that it was
	typed  bool
	text   string // its end, with no spaces
	before int    // how often that was on the screen already
	shows  bool   // it's on the screen now
	told   bool   // the server says when it's been entered
	read   bool   // the terminal has answered once, so it has been read

	// Where asking the terminal has got to. enters is how many enters had come
	// then: with another since, it has to be done again.
	waiting, asked, ready bool
	enters                int
	tick                  int // the last readTick asked for
}

// readTick is time to ask the terminal about tab's command.
type readTick struct {
	tab  string
	tick int
}

// showsTick is time to stop looking for a command on its shell's screen.
type showsTick struct{}

// readAsk is a question for the terminal. One it was late to answer is kept, as
// the answer may still come, and would be taken for the next one's.
type readAsk struct {
	tab     string
	n, tick int
	late    bool
}

// readLate is a question that should have been answered by now.
type readLate struct{ n int }

// isEnter reports whether a key enters what's at a prompt.
func isEnter(code rune, mod uv.KeyMod) bool {
	return protocol.Key{Code: code, Mod: int(mod)}.Enters()
}

// mayBeHeld reports whether k is an enter that may be the last one, still down:
// it's soon after it, with no other key between.
func (m *Model) mayBeHeld(k string) bool {
	last := m.entered.at
	return k == "enter" && !last.IsZero() && m.now().Sub(last) < repeatWithin
}

// commandComing is the server about to type a command in tab.
func (m *Model) commandComing(ask, tab string) {
	m.keepToRead(tab, &typedForThem{ask: ask, since: m.now()})
}

func (m *Model) keepToRead(tab string, c *typedForThem) {
	if m.toRead == nil {
		m.toRead = map[string]*typedForThem{}
	}
	m.toRead[tab] = c
	if !m.termAnswers {
		// Whether it answers is known by the time that matters: one that's stuck
		// then would look like one that never does.
		m.copyCmd = tea.Batch(m.copyCmd, m.question("", 0))
	}
}

// question is the question for the terminal, for tab's command.
func (m *Model) question(tab string, tick int) tea.Cmd {
	m.readAsked++
	n := m.readAsked
	m.readAsks = append(m.readAsks, readAsk{tab: tab, n: n, tick: tick})
	return tea.Batch(tea.Raw(ansi.RequestPrimaryDeviceAttributes),
		tea.Tick(repeatWithin, func(time.Time) tea.Msg { return readLate{n} }))
}

// commandTyped is the server typing it, or, with no ask, saying that one it
// typed before is still to be read: any window that goes to the tab is told.
func (m *Model) commandTyped(msg protocol.Message) {
	ask, tab, text := msg.ID, msg.Tab, msg.Text
	defer func() {
		if c := m.toRead[tab]; c != nil {
			c.told = msg.Read
		}
	}()
	c := m.toRead[tab]
	if ask == "" && c != nil && c.typed {
		return // known, and it may have been read by now
	}
	if c == nil && ask == "" {
		// What's there now may be it already, and with no text it isn't known.
		m.keepToRead(tab, &typedForThem{since: m.now(), typed: true, text: endOf(text), shows: text == ""})
		m.copyCmd = tea.Batch(m.copyCmd, tea.Tick(showsWithin, func(time.Time) tea.Msg { return showsTick{} }))
	} else if c != nil {
		c.typed, c.since, c.text = true, m.now(), endOf(text)
		c.before = m.timesShown(tab, c.text)
		m.copyCmd = tea.Batch(m.copyCmd, tea.Tick(showsWithin, func(time.Time) tea.Msg { return showsTick{} }))
	}
	if ask != "" && ask == m.savedAsk {
		m.savedForm = nil // what was filled in isn't needed again
	}
}

// endOf is what's looked for on the screen of a command.
func endOf(text string) string {
	s := withoutSpaces(text)
	return s[max(0, len(s)-lookedFor):]
}

func withoutSpaces(s string) string { return strings.Join(strings.Fields(s), "") }

// timesShown is how often text, with no spaces, is on tab's screen, where it may
// go over several lines.
func (m *Model) timesShown(tab, text string) int {
	s := m.screens[tab]
	if s == nil || text == "" {
		return 0
	}
	return strings.Count(withoutSpaces(ansi.Strip(strings.Join(s.lines, " "))), text)
}

// inView reports whether tab is what the keys are in, drawn and with nothing
// over it, in the window that's in front.
func (m *Model) inView(tab string) bool {
	s := m.screens[tab]
	return s != nil && !m.behind && len(s.lines) > 0 && !m.nothingOpen() && m.shellLayout().Over == 0 && m.termID() == tab && m.mode == modeTab && !m.placeShowing() && !m.paletteUp() && !m.helpUp() && !m.sideCovers() && !m.scrolledBack() &&
		(m.shell.float == nil || m.openTabFloat() != nil)
}

// fits reports whether this window draws all of tab's screen. It can be the size
// of another window that was typed in last, with the command below or beside
// what this one draws.
func (m *Model) fits(tab string) bool {
	s := m.screens[tab]
	i := slices.IndexFunc(m.sentShown, func(t protocol.ShownTab) bool { return t.Tab == tab })
	if s == nil || i < 0 {
		return true
	}
	size := m.sentShown[i]
	return len(s.lines) <= size.Rows && !slices.ContainsFunc(s.lines, func(l string) bool { return ansi.StringWidth(l) > size.Cols })
}

// commandsDue has the terminal asked about the command in view, unless it has
// been since the last enter.
func (m *Model) commandsDue() {
	if len(m.toRead) == 0 {
		return
	}
	tab := m.termID()
	c := m.toRead[tab]
	if c == nil || !c.typed || !m.inView(tab) || !m.fits(tab) || (c.waiting || c.asked || c.ready) && c.enters == m.enters {
		return
	}
	c.shows = c.shows || m.timesShown(tab, c.text) > c.before || m.now().Sub(c.since) >= showsWithin
	if !c.shows {
		return
	}
	c.tick++
	c.waiting, c.asked, c.ready, c.enters = true, false, false, m.enters
	tick := readTick{tab, c.tick}
	wait := max(readFor, m.enterAt.Add(repeatWithin).Sub(m.now()))
	m.copyCmd = tea.Batch(m.copyCmd, tea.Tick(wait, func(time.Time) tea.Msg { return tick }))
}

// askTerminal asks the terminal. When the command is no longer in view it isn't
// asked, and commandsDue starts again once it is.
func (m *Model) askTerminal(t readTick) tea.Cmd {
	c := m.toRead[t.tab]
	if c == nil || !c.waiting || c.tick != t.tick || c.enters != m.enters {
		return nil
	}
	c.waiting = false
	if !m.inView(t.tab) || !m.fits(t.tab) || m.now().Sub(m.enterAt) < repeatWithin {
		return nil
	}
	if m.termSilent {
		c.ready, c.read = true, true // the time has to do, and it's asked in case it answers again
	} else {
		c.asked = true
	}
	return m.question(t.tab, t.tick)
}

// terminalAnswered is the terminal's answer to the oldest question.
func (m *Model) terminalAnswered() {
	if len(m.readAsks) == 0 { // one that was given up on
		m.termAnswers, m.termSilent, m.lates = true, false, 0
		return
	}
	ask := m.readAsks[0]
	m.readAsks, m.termAnswers = m.readAsks[1:], true
	if ask.late {
		return
	}
	m.lates, m.termSilent = 0, false
	if c := m.toRead[ask.tab]; c != nil && c.asked && c.tick == ask.tick {
		c.asked, c.ready, c.read = false, true, true
	}
}

// terminalLate is a question the terminal has had time to answer. It's asked
// again, once. After that, or when it has never answered any, the terminal is
// taken not to, and the time since the last enter has to do. So an answer that's
// lost, or every one of them, never keeps the user from their shell for good.
func (m *Model) terminalLate(l readLate) {
	i := slices.IndexFunc(m.readAsks, func(a readAsk) bool { return a.n == l.n && !a.late })
	if i < 0 {
		return
	}
	ask := m.readAsks[i]
	m.readAsks[i].late = true
	m.lates++
	if m.lates > 1 || !m.termAnswers {
		m.termSilent = true
		m.readAsks = slices.DeleteFunc(m.readAsks, func(a readAsk) bool { return a.late })
	}
	if c := m.toRead[ask.tab]; c != nil && c.asked && c.tick == ask.tick {
		c.asked = false // so commandsDue asks again
		if m.termSilent {
			c.ready, c.read = true, true
		}
	}
}

// unreadCommand reports whether msg, a key or a paste for tab, does nothing, as a
// command there may not have been read when it was pressed. It marks one that
// goes for the server.
func (m *Model) unreadCommand(tab string, msg *protocol.Message) bool {
	c, key := m.toRead[tab], msg.Key
	if c == nil {
		return false
	}
	if key != nil && key.Interrupts() {
		msg.Read = c.read
		return false // it runs nothing, and keeps one that's still to come from being typed
	}
	if !c.typed && m.now().Sub(c.since) < typedWithin {
		m.notice = commandToCome
		return true
	}
	c.typed = true // the server never said
	if key != nil && key.Enters() {
		if c.ready && m.enters == c.enters+1 {
			msg.Read = true
			if !c.told {
				delete(m.toRead, tab)
			}
			return false
		}
		m.notice = enterMayBeHeld
		return !c.told || m.fits(tab) // as below
	}
	msg.Read = c.read
	if c.read || c.told && !m.fits(tab) {
		return false // unmarked, all it does is have the server give the tab this window's size
	}
	m.notice = notYetRead
	return true
}

// back is this window having the keys again. An enter may have been held as it
// got them, so it counts as one.
func (m *Model) back() {
	if m.behind {
		m.behind = false
		m.enters, m.enterAt = m.enters+1, m.now()
	}
}

// commandsReconnected is a new server, which can't answer what the old one was
// asked. A command it was about to type may have been.
func (m *Model) commandsReconnected() {
	for _, c := range m.toRead {
		if !c.typed {
			c.typed, c.shows = true, true // what it would be isn't known
		}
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
