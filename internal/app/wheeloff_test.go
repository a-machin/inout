package app

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// The wheel over the rail, column 1's foot or the bottom bar scrolls nothing:
// only over the terminal does it scroll the session.
func TestWheelOffTheTerminalLeavesTheSession(t *testing.T) {
	for _, c := range []struct {
		what string
		w    int
		x, y int
	}{
		{"the rail", 100, 0, 10},
		{"column 1's foot", 200, 2, 49},
		{"the bottom bar", 200, 100, 49},
	} {
		h := narrowWindow(t, c.w)
		h.m.screens["1a1"] = nil
		m := screenOf("1a1", 40, map[int]string{0: "vim"})
		m.WantsWheel = true
		h.server(m)
		h.srv.take()
		h.update(tea.MouseWheelMsg{X: c.x, Y: c.y, Button: tea.MouseWheelUp})
		if slices.ContainsFunc(h.srv.take(), func(m protocol.Message) bool { return m.Type == protocol.TypeWheel }) {
			t.Errorf("the wheel over %s went to the session", c.what)
		}
	}
}
