package app

// This file is the mouse for a program that tracks it: a press on its live
// screen goes to it rather than starting a selection, and so do the motion
// and the release after it, wherever the pointer goes. One that asked for all
// movement gets the pointer's with no button held too, whether or not it has
// the keys, for what it lights up under it.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// progPress is a press a program got, from the press until its release.
type progPress struct {
	tab   string
	area  Rect                // the terminal's cells in the window, as last shown
	last  protocol.MouseEvent // what the program was last sent
	letGo bool                // let go while the server was away: the release is still to send
}

// progArea is where the focused terminal's program draws in the window.
func (m *Model) progArea() Rect {
	w, _ := m.termArea()
	x, y := m.termOrigin()
	return Rect{X: x + m.gutter, Y: y, W: w - m.gutter, H: m.termShownRows()}
}

// pressProgram gives press c to the focused terminal's program, when it
// tracks the mouse, and reports whether it did. Shift keeps the press for
// selecting, and so does a view that isn't the program's live screen
// (scrolled back, copy mode), as the wheel stays the window's there.
func (m *Model) pressProgram(c tea.MouseClickMsg) bool {
	id := m.termID()
	s := m.screens[id]
	if s == nil || !s.wantsMouse || m.mode != modeTab || m.offLive() || c.Mod.Contains(tea.ModShift) {
		return false
	}
	area := m.progArea()
	if !within(area, c.X, c.Y) {
		return false
	}
	m.progPress = &progPress{tab: id, area: area, last: protocol.MouseEvent{Button: int(c.Button)}}
	m.sendProgMouse(protocol.MousePress, c.Mouse())
	return true
}

// progPressTo gives motion or the release to the program that got the
// press. Motion that stays on the same cell is left out, and so is the
// release of a button whose press a later one ended.
func (m *Model) progPressTo(msg tea.MouseMsg) {
	p, e := m.progPress, msg.Mouse()
	if m.termID() == p.tab {
		p.area = m.progArea() // the window may have changed size since
	}
	if _, ok := msg.(tea.MouseReleaseMsg); ok {
		if p.ends(e) {
			m.sendProgMouse(protocol.MouseRelease, e)
			m.progPress = nil
		}
		return
	}
	if x, y := p.cell(e); x != p.last.X || y != p.last.Y {
		m.sendProgMouse(protocol.MouseMotion, e)
	}
}

// ends reports whether release e is the press's own: its button's, or one
// that doesn't say which.
func (p *progPress) ends(e tea.Mouse) bool {
	return e.Button == tea.MouseNone || int(e.Button) == p.last.Button
}

// cell is the program's cell under e, the nearest one when e is outside.
func (p *progPress) cell(e tea.Mouse) (x, y int) {
	return max(min(e.X-p.area.X, p.area.W-1), 0), max(min(e.Y-p.area.Y, p.area.H-1), 0)
}

// sendProgMouse sends the press's program what the mouse did at e.
func (m *Model) sendProgMouse(kind string, e tea.Mouse) {
	p := m.progPress
	p.last.X, p.last.Y = p.cell(e)
	p.last.Kind, p.last.Mod = kind, int(e.Mod)
	ev := p.last
	if kind == protocol.MousePress && m.isPluginProgram(p.tab) {
		m.asksForJump()
	}
	m.send(protocol.Message{Type: protocol.TypeMouse, Tab: p.tab, Mouse: &ev})
}

// progPressWhileDown notes a release that comes while the server is away,
// to send once it is back.
func (m *Model) progPressWhileDown(msg tea.MouseMsg) {
	p := m.progPress
	if _, ok := msg.(tea.MouseReleaseMsg); ok && p != nil && p.ends(msg.Mouse()) {
		p.last.X, p.last.Y = p.cell(msg.Mouse())
		p.letGo = true
	}
}

// endProgPress sends the release of a press whose own may never come, at
// the last cell, so its program isn't left with a button held. While the
// server is away it waits for it to be back.
func (m *Model) endProgPress() {
	p := m.progPress
	if p == nil {
		return
	}
	if m.link != linkUp {
		p.letGo = true
		return
	}
	p.last.Kind = protocol.MouseRelease
	m.send(protocol.Message{Type: protocol.TypeMouse, Tab: p.tab, Mouse: &p.last})
	m.progPress = nil
}

// overProgram is the program the pointer is over that wants its moves: what
// it was last told, and the size it was drawn at.
type overProgram struct {
	tab        string
	x, y, w, h int
}

// programUnder is the program drawn at window cell x, y that asked for all
// movement, nil for none: one covered there, or off its live screen, has none.
func (m *Model) programUnder(x, y int) *overProgram {
	if m.link != linkUp || m.popupMode() || m.overPrefixMenu(x, y) {
		return nil
	}
	for _, o := range m.shell.overlays {
		if within(m.overlayRect(o), x, y) {
			return nil
		}
	}
	id, area := m.termID(), m.progArea()
	if m.shell.float != nil {
		if m.openTabFloat() == nil {
			return nil // a page of the window's own
		}
	} else if at, _, _ := m.BlockAt(x, y); at != BlockTerminal || m.sideCovers() {
		return nil
	}
	if m.shell.float == nil && m.dockAt(x, y) {
		id = m.dock.tab
		area, _ = m.dockArea()
		if m.dockLines() == nil {
			return nil
		}
	} else if m.offLive() {
		return nil
	}
	s := m.screens[id]
	if s == nil || !s.wantsMotion || !within(area, x, y) {
		return nil
	}
	return &overProgram{tab: id, x: x - area.X, y: y - area.Y, w: area.W, h: area.H}
}

// dockAt reports whether window cell x, y is on the strip under the session.
func (m *Model) dockAt(x, y int) bool {
	area, ok := m.dockArea()
	return ok && within(area, x, y)
}

// moveProgram tells the program under the pointer that it's now at e, once a
// cell, and the one it has left that it's gone.
func (m *Model) moveProgram(e tea.MouseMotionMsg) {
	was, is := m.overProg, m.programUnder(e.X, e.Y)
	if was != nil && (is == nil || is.tab != was.tab) {
		m.leaveProgram()
		was = nil
	}
	if is == nil || was != nil && *was == *is {
		return
	}
	m.overProg = is
	m.send(protocol.Message{Type: protocol.TypeMouse, Tab: is.tab, Mouse: &protocol.MouseEvent{Kind: protocol.MouseMotion, X: is.x, Y: is.y, Mod: int(e.Mod)}})
}

// leaveProgram tells the program the pointer was over that it has gone: a move
// to the cell past its last column and row.
func (m *Model) leaveProgram() {
	p := m.overProg
	m.overProg = nil
	if p != nil && m.link == linkUp {
		m.send(protocol.Message{Type: protocol.TypeMouse, Tab: p.tab, Mouse: &protocol.MouseEvent{Kind: protocol.MouseMotion, X: p.w, Y: p.h}})
	}
}
