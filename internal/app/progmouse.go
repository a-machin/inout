package app

// This file is the mouse for a program that tracks it: a press on its live
// screen goes to it rather than starting a selection, and so do the motion
// and the release after it, wherever the pointer goes.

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
