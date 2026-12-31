package server

import (
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/protocol"
)

// This file keeps an enter in any window from running a command that was typed
// for the user in a shell (typeAtPrompt) and that they haven't read there. Only
// a window can tell a new enter from one that's held, so it marks the enter
// (typedforthem.go in internal/app) and one without the mark is dropped here.

const unreadEnter = "Enter did nothing, as this command was typed for you and hasn't been read here yet. Read it, wait two seconds, then press enter"

// setToRead keeps whether tab id has a command to read, and what it is.
func (ts *Tabs) setToRead(id string, on bool, command string) {
	ts.mu.Lock()
	e := ts.tabs[id]
	changed := e != nil && e.tab.Record.ToRead != on
	if e != nil {
		e.tab.Record.ToRead, e.tab.toRead = on, command
	}
	ts.mu.Unlock()
	if changed {
		ts.markDirty()
	}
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

// tellToRead tells the window of a command in tab id that's still to be read, so
// that it can say when an enter comes after that.
func (c *client) tellToRead(id string) {
	if command, ok := c.srv.tabs.commandToRead(id); ok {
		c.send(protocol.Message{Type: protocol.TypeTyped, Tab: id, Text: command})
	}
}

// unread reports whether k, a key of the window's in tab id, is an enter that
// does nothing, and says so. The one that runs the command, or the ctrl+c that
// clears it, ends that for every window.
func (c *client) unread(id string, k protocol.Key) bool {
	clears := k.Code == 'c' && uv.KeyMod(k.Mod)&^(uv.ModCapsLock|uv.ModNumLock) == uv.ModCtrl
	if !k.Enters() && !clears {
		return false
	}
	if _, ok := c.srv.tabs.commandToRead(id); !ok {
		return false
	}
	c.mu.Lock()
	marks := c.marksRead
	c.mu.Unlock()
	if k.Enters() && !k.Read && marks {
		c.send(protocol.Message{Type: protocol.TypeInfo, Tab: id, Text: unreadEnter})
		c.tellToRead(id)
		return true
	}
	c.srv.tabs.setToRead(id, false, "")
	return false
}
