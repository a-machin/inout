package server

import (
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/term"
)

// This file keeps every window from running a command that was typed for the user
// in a shell (typeAtPrompt) before they've read it there. Only a window can tell
// a new enter from one that's held, so it marks what it lets through
// (typedforthem.go in internal/app). The rest is dropped here: which keys enter a
// line is the shell's to say, so it's all of them.

const unreadKey = "That key did nothing, as this command was typed for you and hasn't been read in this window yet. Read it, wait two seconds, then press enter"

// unsaidEnters is how many enters, each from a user who had read the command, end
// the wait in a shell that was to say what it runs and hasn't: something since
// may have taken our hooks out.
const unsaidEnters = 3

// setToRead keeps whether tab id has a command to read, and what it is, and tells
// the windows when it no longer does.
func (s *Server) setToRead(id string, on bool, command string) {
	s.toRead.Lock() // so no window hears of a command after that it's over
	defer s.toRead.Unlock()
	if !s.tabs.setToRead(id, on, command) || on {
		return
	}
	for _, w := range s.windows() {
		if w.marks() {
			w.send(protocol.Message{Type: protocol.TypeTypedOver, Tab: id})
		}
	}
}

// setToRead reports whether that's a change.
func (ts *Tabs) setToRead(id string, on bool, command string) bool {
	ts.mu.Lock()
	e := ts.tabs[id]
	changed := e != nil && e.tab.Record.ToRead != on
	if e != nil {
		e.tab.Record.ToRead, e.tab.toRead, e.tab.toReadEnters = on, command, 0
	}
	ts.mu.Unlock()
	if changed {
		ts.markDirty()
	}
	return changed
}

// enteredUnsaid counts an enter in tab id that its shell hasn't said ran
// anything, and gives how many there have been.
func (ts *Tabs) enteredUnsaid(id string) int {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[id]
	if e == nil {
		return 0
	}
	e.tab.toReadEnters++
	return e.tab.toReadEnters
}

// commandToRead is the command tab id has to read. ok is false for none.
func (ts *Tabs) commandToRead(id string) (command string, ok bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e := ts.tabs[id]; e != nil && e.tab.Record.ToRead {
		return e.tab.toRead, true
	}
	return "", false
}

// tellToRead tells the window whether tab id, a shell, has a command that's still
// to be read, so that it can say which keys come after that, or forget one it
// was told of before.
func (c *client) tellToRead(id string) {
	if t := c.srv.tabs.Get(id); t == nil || t.Record.Kind != "shell" || !c.marks() {
		return
	}
	c.srv.toRead.Lock()
	defer c.srv.toRead.Unlock()
	if command, ok := c.srv.tabs.commandToRead(id); ok {
		c.send(protocol.Message{Type: protocol.TypeTyped, Read: true, Tab: id, Text: command})
	} else {
		c.send(protocol.Message{Type: protocol.TypeTypedOver, Tab: id})
	}
}

// marks reports whether the window marks what it lets through.
func (c *client) marks() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.marksRead
}

// unread reports whether m, a key or a paste of the window's in tab id, does
// nothing, and says so. ctrl+c always goes, as it runs nothing.
func (c *client) unread(id string, m protocol.Message, tm *term.Term) bool {
	if _, ok := c.srv.tabs.commandToRead(id); !ok {
		if m.Read { // it still waits for one, so it missed hearing that it's over
			c.send(protocol.Message{Type: protocol.TypeTypedOver, Tab: id})
		}
		return false
	}
	if !m.Read && c.marks() && !(m.Key != nil && m.Key.Interrupts()) {
		c.send(protocol.Message{Type: protocol.TypeInfo, Tab: id, Text: unreadKey})
		c.tellToRead(id)
		return true
	}
	// An enter can add a line, or pick from a menu, so a shell that says what it
	// runs is left to (commandRan).
	if m.Key != nil && tm.EntersLine(m.Key.UV()) && (!tm.MarksCommands() || c.srv.tabs.enteredUnsaid(id) >= unsaidEnters) {
		c.srv.setToRead(id, false, "")
	}
	return false
}
