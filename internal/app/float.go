package app

// This file is the focused terminal: the open float's tab when it shows one,
// else the tab open in the window. Keys, paste, copy mode, scrolling back
// and the gutter all work on it, and keys typed for a tab still being made
// are held here until it comes.

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// heldMax is the most bytes of keys and pastes held for a float being made.
const heldMax = 4 << 10

// tooSmallFor is the notice when the window can't fit a float, which name
// says ("the project float").
func tooSmallFor(name string) string { return "The window is too small for " + name }

// What the floats of InOut's own are called in a notice.
const (
	theProjectFloat = "the project float"
	theGlobalFloat  = "the global float"
)

// termID is the focused terminal: the open float's tab when it shows one,
// otherwise the focused tab. It is "" while the float's is still being made.
func (m *Model) termID() string {
	if f := m.openTabFloat(); f != nil {
		return f.Tab()
	}
	return m.focused
}

// termArea is the focused terminal's size in the window, gutter included.
func (m *Model) termArea() (w, h int) {
	if f := m.openTabFloat(); f != nil {
		in := f.Inner(m)
		return in.W, in.H
	}
	return m.sessionArea()
}

// termShownRows is how many of the focused terminal's rows show in the
// window, from its top: all of them, but for a popover only those its box
// has drawn, so the mouse and the cursor below the box aren't on it.
func (m *Model) termShownRows() int {
	_, h := m.termArea()
	if f := m.openTabFloat(); f != nil {
		r := m.slotRect(f)
		return max(min(h, r.Y+r.H-1-f.Inner(m).Y), 0) // above its bottom border
	}
	return h
}

// termOrigin is where the focused terminal's top left cell is in the window.
func (m *Model) termOrigin() (x, y int) {
	if f := m.openTabFloat(); f != nil {
		in := f.Inner(m)
		return in.X, in.Y
	}
	return m.sessionOrigin()
}

// hideFloatIfTooSmall closes a float, saying why in the bottom bar, when the
// window has shrunk below what its box needs.
func (m *Model) hideFloatIfTooSmall() {
	if f := m.openSpaceFloat(); f != nil && !f.fits(m) {
		m.CloseFloat()
		m.notice = tooSmallFor(f.called())
	}
	m.fitScopes()
}

// isTab reports whether id is a tab (not a float) the window knows.
func (m *Model) isTab(id string) bool {
	return tabIndex(m.allTabs, id) >= 0
}

// toTerm sends a key or paste to the focused terminal. While the float is
// being made it is held, up to heldMax bytes, and sent once the float comes.
// What's for a project's notes is kept whatever happens (keepNote).
func (m *Model) toTerm(msg protocol.Message) {
	if id := m.termID(); id != "" {
		m.toTab(id, msg)
		return
	}
	starting := "The float"
	switch f := m.openTabFloat().(type) {
	case nil:
		return
	case *scopeFloat:
		if why := f.missing(m); why != "" {
			m.notice = why // and never kept for a harness that comes later
			return
		}
		if f.onNotes() {
			m.keepNote(f.project, f.ask, msg)
			return
		}
		starting = "The tab"
		if f.coming == newShellTitle {
			starting = "The shell"
		}
	}
	m.hold(starting, msg)
}

// stillStarting is the end of the notice that nothing is held any more.
const stillStarting = " is still starting, and too much was typed to keep, so none is sent"

// heldSize is how much of heldMax msg, a key or a paste, takes.
func heldSize(msg protocol.Message) int {
	n := len(msg.Text) + 1
	if msg.Key != nil {
		n += len(msg.Key.Text)
	}
	return n
}

// hold holds msg for the open float, whose tab is called starting in the
// notice when there's no room for it.
func (m *Model) hold(starting string, msg protocol.Message) {
	n := heldSize(msg)
	if m.heldBytes+n > heldMax {
		m.notice = starting + stillStarting
		m.floatHeld, m.heldBytes = nil, heldMax // nor any more: part of it is no use
		return
	}
	m.floatHeld = append(m.floatHeld, msg)
	m.heldBytes += n
}

// sendHeld sends what was typed while the float was being made, or its tab
// brought back, in order, once it's there. Nothing is held once it has gone.
func (m *Model) sendHeld() {
	id := m.termID()
	if id == "" || m.isReturning(id) {
		return
	}
	for _, msg := range m.floatHeld {
		msg.Tab = id
		m.send(msg)
	}
	m.dropHeld()
}

// loseHeld is dropHeld for what will never be sent, which the bottom bar says.
func (m *Model) loseHeld() {
	n := heldChars(m.floatHeld)
	m.dropHeld()
	m.notSent(n)
}

func (m *Model) dropHeld() { m.floatHeld, m.heldBytes, m.openHeld = nil, 0, false }

// tabFloatMouse is the mouse at e in the open tab float: copy mode's
// drag-select in its terminal, as in the tab's.
func (m *Model) tabFloatMouse(e BlockMouse) {
	at := tea.Mouse{X: e.WinX, Y: e.WinY, Button: e.Button, Mod: e.Mod}
	switch e.Kind {
	case MousePress:
		m.termMouse(tea.MouseClickMsg(at))
	case MouseMotion:
		m.termMouse(tea.MouseMotionMsg(at))
	case MouseRelease:
		m.termMouse(tea.MouseReleaseMsg(at))
	}
}

// tabFloatCursor is the focused terminal's cursor from the top left of f,
// the open tab float: what its Cursor gives.
func (m *Model) tabFloatCursor(f TabFloat) (x, y int, ok bool) {
	x, y, ok = m.termCursor()
	r := m.slotRect(f)
	return x - r.X, y - r.Y, ok
}

// windowKey reports whether key k, with a tab float up, is the window's:
// the prefix, or a direct key that works here. A plugin's whose contexts
// don't hold is the program's, as it is in a tab.
func (m *Model) windowKey(k string) bool {
	if k == m.keymap.Prefix() {
		return true
	}
	a, ok := m.direct(k)
	return ok && (!m.keymap.IsPlugin(a) || m.pluginKeyHolds(m.contextTab(), string(a), k))
}

// cut cuts or pads a terminal row to exactly width cells, without the
// ellipsis fit adds, so the box hides what is under it.
func cut(row string, width int) string {
	row = ansi.Truncate(row, width, "")
	return row + "\x1b[m" + strings.Repeat(" ", max(width-ansi.StringWidth(row), 0))
}
