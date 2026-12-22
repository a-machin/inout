package app

import (
	"context"
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// tracking puts a screen on tab id whose program tracks the mouse, or not.
func (h *harness) tracking(id string, on bool) {
	h.t.Helper()
	m := screenOf(id, testTabH, map[int]string{0: "the board"})
	m.WantsMouse = on
	h.server(m)
}

// mouseWindow is a window on tab a, whose program tracks the mouse.
func mouseWindow(t *testing.T) *harness {
	t.Helper()
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.tracking("a", true)
	h.srv.take()
	return h
}

// mouseSent is the mouse messages sent since the last look.
func (h *harness) mouseSent() []protocol.Message {
	var out []protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeMouse {
			out = append(out, m)
		}
	}
	return out
}

func (h *harness) wantMouse(what, tab string, want ...protocol.MouseEvent) {
	h.t.Helper()
	got := h.mouseSent()
	var events []protocol.MouseEvent
	for _, m := range got {
		if m.Tab != tab {
			h.t.Fatalf("%s: went to tab %q, want %q", what, m.Tab, tab)
		}
		events = append(events, *m.Mouse)
	}
	if !reflect.DeepEqual(events, want) {
		h.t.Fatalf("%s: sent %+v, want %+v", what, events, want)
	}
}

func left(kind string, x, y int) protocol.MouseEvent {
	return protocol.MouseEvent{X: x, Y: y, Button: int(tea.MouseLeft), Kind: kind}
}

func TestPressMotionAndReleaseGoToATrackingProgram(t *testing.T) {
	h := mouseWindow(t)
	h.update(click(testTabX+2, testTabY+1))
	h.update(drag(testTabX+5, testTabY+3))
	h.update(drag(testTabX+5, testTabY+3)) // the same cell: nothing new to say
	h.update(release(testTabX+5, testTabY+3))
	h.wantMouse("a drag", "a", left("press", 2, 1), left("motion", 5, 3), left("release", 5, 3))
	if h.m.copy != nil || h.m.mode != modeTab {
		t.Fatal("the press also started copy mode")
	}
	// Once let go, the mouse is nobody's.
	h.update(drag(testTabX+6, testTabY+3))
	h.update(release(testTabX+6, testTabY+3))
	h.wantMouse("after the release", "a")

	// Any button, with its modifiers.
	h.update(tea.MouseClickMsg{X: testTabX, Y: testTabY, Button: tea.MouseRight, Mod: tea.ModCtrl})
	h.update(tea.MouseReleaseMsg{X: testTabX, Y: testTabY, Button: tea.MouseRight, Mod: tea.ModCtrl})
	e := protocol.MouseEvent{Button: int(tea.MouseRight), Mod: int(tea.ModCtrl), Kind: "press"}
	up := e
	up.Kind = "release"
	h.wantMouse("a ctrl+right click", "a", e, up)
}

func TestShiftPressSelectsOverATrackingProgram(t *testing.T) {
	h := mouseWindow(t)
	h.update(tea.MouseClickMsg{X: testTabX, Y: testTabY, Button: tea.MouseLeft, Mod: tea.ModShift})
	if h.m.copy == nil || !h.m.copy.dragging {
		t.Fatal("shift+press didn't start a selection")
	}
	// Letting go of shift, or the program's mode, changes nothing mid-drag.
	x := testTabX + h.m.gutter + 2 // the line numbers show while selecting
	h.update(drag(x, testTabY))
	h.update(release(x, testTabY))
	h.pump()
	h.wantCopied("the")
	h.wantMouse("a selection", "a")
}

func TestPressSelectsWhenTheProgramDoesntTrack(t *testing.T) {
	h := mouseWindow(t)
	h.tracking("a", false)
	h.update(click(testTabX, testTabY))
	if h.m.copy == nil || !h.m.copy.dragging {
		t.Fatal("a press didn't start a selection")
	}
	h.tracking("a", true)          // turned on mid-drag: the selection keeps its release
	x := testTabX + h.m.gutter + 2 // the line numbers show while selecting
	h.update(drag(x, testTabY))
	h.update(release(x, testTabY))
	h.pump()
	h.wantCopied("the")
	h.wantMouse("a selection", "a")
}

// Scrolled back or in copy mode the rows shown aren't the program's screen,
// so the press is the window's, as the wheel is.
func TestPressOffTheLiveScreenIsTheWindows(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	h.m.screens["a"].wantsMouse = true
	h.m.scrollBy(3)
	h.pump()
	h.update(click(testTabX+10, testTabY))
	if h.m.copy == nil || !h.m.copy.dragging {
		t.Fatal("a press while scrolled back didn't start a selection")
	}
	h.update(release(testTabX+10, testTabY))
	h.wantMouse("scrolled back", "a")
}

// The gesture is the program's until the release: outside the terminal the
// cell is the nearest one inside it.
func TestDragOutOfTheTerminalStaysTheProgramsAtItsEdge(t *testing.T) {
	h := mouseWindow(t)
	h.update(click(testTabX+2, testTabY+1))
	h.update(drag(0, 0))
	h.update(drag(119, testWinH-1))
	h.update(release(119, testWinH-1))
	h.wantMouse("a drag out", "a", left("press", 2, 1), left("motion", 0, 0),
		left("motion", testTabW-1, testTabH-1), left("release", testTabW-1, testTabH-1))
	// A press outside was never the program's.
	h.update(click(5, testWinH-1))
	h.update(release(5, testWinH-1))
	h.update(click(0, 3)) // the terminal's border
	h.update(release(0, 3))
	h.wantMouse("a press outside", "a")
}

// The release goes to the tab that got the press whatever has happened
// since: the mode off, another tab open, a pop-up over it.
func TestReleaseGoesWhereThePressWent(t *testing.T) {
	for _, c := range []struct {
		what  string
		after func(h *harness)
	}{
		{"tracking off", func(h *harness) { h.tracking("a", false) }},
		{"another tab open", func(h *harness) { h.m.setFocus("b"); h.m.syncShow(); h.tracking("b", true) }},
		{"the palette up", func(h *harness) { h.press("ctrl+shift+p") }},
	} {
		h := mouseWindow(t)
		h.update(click(testTabX+2, testTabY+1))
		c.after(h)
		h.update(drag(testTabX+3, testTabY+1))
		h.update(release(testTabX+3, testTabY+1))
		h.wantMouse(c.what, "a", left("press", 2, 1), left("motion", 3, 1), left("release", 3, 1))
	}
}

// A release that never comes (the window lost focus, or a new press comes
// first) is sent at the last cell, once.
func TestLostReleaseIsSent(t *testing.T) {
	h := mouseWindow(t)
	h.update(click(testTabX+2, testTabY+1))
	h.update(drag(testTabX+4, testTabY+1))
	h.update(tea.BlurMsg{})
	h.update(release(testTabX+9, testTabY+1))
	h.wantMouse("a blur", "a", left("press", 2, 1), left("motion", 4, 1), left("release", 4, 1))

	h.update(click(testTabX+2, testTabY+1))
	h.update(click(testTabX+7, testTabY+1))
	h.update(release(testTabX+7, testTabY+1))
	h.wantMouse("a second press", "a", left("press", 2, 1), left("release", 2, 1), left("press", 7, 1), left("release", 7, 1))
}

// With a second button pressed, the first is let go and the second owns
// the mouse until it is let go itself.
func TestSecondButtonTakesOver(t *testing.T) {
	h := mouseWindow(t)
	right := func(kind string, x int) protocol.MouseEvent {
		return protocol.MouseEvent{X: x, Y: 1, Button: int(tea.MouseRight), Kind: kind}
	}
	h.update(click(testTabX+2, testTabY+1))
	h.update(tea.MouseClickMsg{X: testTabX + 2, Y: testTabY + 1, Button: tea.MouseRight})
	h.update(release(testTabX+2, testTabY+1)) // the left button, already let go
	h.update(tea.MouseMotionMsg{X: testTabX + 3, Y: testTabY + 1, Button: tea.MouseRight})
	h.update(tea.MouseReleaseMsg{X: testTabX + 3, Y: testTabY + 1, Button: tea.MouseRight})
	h.wantMouse("two buttons", "a", left("press", 2, 1), left("release", 2, 1), right("press", 2), right("motion", 3), right("release", 3))
}

// Let go while the server is reloading, the release goes once it is back.
func TestReleaseWhileReconnectingIsSentAfter(t *testing.T) {
	h := mouseWindow(t)
	h.update(click(testTabX+2, testTabY+1))
	h.wantMouse("the press", "a", left("press", 2, 1))
	next := newFake()
	h.m.connect = func(context.Context) (Server, error) { return next, nil }
	cmd := h.update(serverGoneMsg{gen: h.m.gen})
	h.update(release(testTabX+4, testTabY+1))
	h.update(cmd())
	m := next.last(t, protocol.TypeMouse)
	if m.Tab != "a" || *m.Mouse != left("release", 4, 1) {
		t.Fatalf("after reconnecting sent %+v %+v", m, m.Mouse)
	}
}

// A click on the terminal takes the focus from a column block as it always
// did, and the program gets it too.
func TestClickOnATrackingProgramFocusesTheTerminal(t *testing.T) {
	h := listWindow(t, "a1")
	h.tracking("a1", true)
	h.clicked(40, 30)
	wantFocus(t, h, BlockList, "a click on the list")
	h.wantMouse("a click on the list", "a1")
	h.clicked(100, 20)
	wantFocus(t, h, BlockTerminal, "a click on the terminal")
	h.wantMouse("a click on the terminal", "a1", left("press", 30, 19), left("release", 30, 19))
}

// With a harness open over a tab, the press is the harness's, at
// the cell its program drew there, even when the tab under it tracks too. The
// line numbers, always on, aren't part of the program's screen.
func TestPressGoesToTheTerminalOnTop(t *testing.T) {
	for _, numbers := range []string{"off", "always"} {
		h := treeWindow(t, Options{}, "ab-616", "1b1", treeTabs)
		h.m.set.LineNumbers = numbers
		openHarness(t, h, "h", "ctrl+space")
		_, rows := h.m.termArea()
		for _, id := range []string{"1b1", "h"} {
			m := screenOf(id, rows, map[int]string{2: "    [quit " + id + "]"})
			m.WantsMouse = true
			h.server(m)
		}
		if shown := h.m.gutter > 0; shown != (numbers == "always") {
			t.Fatalf("line numbers %s: the gutter is %d wide", numbers, h.m.gutter)
		}
		h.srv.take()
		x, y := at(t, h, "[quit h]")
		h.clicked(x, y)
		h.wantMouse("line numbers "+numbers, "h", left("press", 4, 2), left("release", 4, 2))
	}
}

// Clicks and drags in a float that shows a tab are its program's, at the
// float's own cells, and the tab under it, which tracks the mouse too, gets
// none. Dragged past the float's edge it stays the program's, at the nearest
// cell. Shift+drag selects the float's text instead.
func TestPressInAFloatIsItsPrograms(t *testing.T) {
	for name, open := range map[string]func(h *harness) string{
		"harness":            func(h *harness) string { openHarness(t, h, "h", "ctrl+space"); return "h" },
		"a shell in a float": func(h *harness) string { toggled(t, h, ownShell("s1", "", "zsh", 20)); return "s1" },
		"two shells": func(h *harness) string {
			toggled(t, h, ownShell("s1", "", "zsh", 20), ownShell("s2", "", "lazygit", 21))
			return "s1"
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := listWindow(t, "a1")
			tab := open(h)
			area := h.m.progArea()
			for _, id := range []string{"a1", tab} {
				m := screenOf(id, area.H, map[int]string{2: "    [quit " + id + "]"})
				m.WantsMouse = true
				h.server(m)
			}
			h.srv.take()
			x, y := at(t, h, "[quit "+tab+"]")
			h.update(click(x, y))
			h.update(drag(x+3, y+1))
			h.update(release(x+3, y+1))
			h.wantMouse("a drag", tab, left("press", 4, 2), left("motion", 7, 3), left("release", 7, 3))
			if h.m.OpenFloatNow() == nil || h.m.copy != nil {
				t.Fatal("the drag closed the float or started a selection")
			}

			h.update(click(x, y))
			h.update(drag(0, 0))
			h.update(release(0, 0))
			h.wantMouse("a drag past the edge", tab, left("press", 4, 2), left("motion", 0, 0), left("release", 0, 0))
			if h.m.OpenFloatNow() == nil {
				t.Fatal("letting go outside closed the float")
			}

			h.update(tea.MouseClickMsg{X: x + 1, Y: y, Button: tea.MouseLeft, Mod: tea.ModShift})
			x += h.m.gutter // the line numbers show while selecting
			h.update(drag(x+4, y))
			h.update(release(x+4, y))
			h.pump()
			h.wantCopied("quit")
			h.wantMouse("a selection", tab)

			h.update(click(0, 10)) // off the float: it closes, and nothing is the program's
			h.update(release(0, 10))
			h.wantMouse("a press off the float", tab)
			if h.m.OpenFloatNow() != nil {
				t.Fatal("a press off the float left it up")
			}
		})
	}
}

// moves puts a screen on tab id whose program asked for all movement.
func (h *harness) moves(id string) {
	h.t.Helper()
	m := screenOf(id, testTabH, map[int]string{0: "the board"})
	m.WantsMouse, m.WantsMotion = true, true
	h.server(m)
	h.srv.take()
}

func moved(x, y int) protocol.MouseEvent {
	return protocol.MouseEvent{X: x, Y: y, Kind: "motion"}
}

func TestPointerMovesGoToAProgramThatAskedForThem(t *testing.T) {
	h := mouseWindow(t)
	h.point(testTabX+2, testTabY+1)
	h.wantMouse("a program that only takes presses", "a")

	h.moves("a")
	h.point(testTabX+2, testTabY+1)
	h.point(testTabX+2, testTabY+1)
	h.point(testTabX+3, testTabY+1)
	h.wantMouse("two cells", "a", moved(2, 1), moved(3, 1))

	// It hears once that the pointer has gone.
	w, rows := h.m.tabArea()
	h.point(testTabX+3, testWinH-1)
	h.point(testTabX+4, testWinH-1)
	h.wantMouse("out of it", "a", moved(w, rows))

	h.point(testTabX+3, testTabY+1)
	h.srv.take()
	h.update(tea.BlurMsg{})
	h.wantMouse("the window left", "a", moved(w, rows))
}

func TestPointerMovesNeedNoKeysThere(t *testing.T) {
	h := mouseWindow(t)
	h.update(windowSize(160, testWinH))
	h.moves("a")
	h.m.zoomed = false
	h.m.Focus(BlockProjects)
	if h.m.shell.focus != BlockProjects {
		t.Fatalf("focus %v", h.m.shell.focus)
	}
	h.srv.take()
	x, y := h.m.tabOrigin()
	h.point(x+1, y)
	h.wantMouse("with the keys in the columns", "a", moved(1, 0))
	if h.m.shell.focus != BlockProjects {
		t.Error("moving the pointer took the keys")
	}
}

func TestPointerMovesStopAtWhatCoversTheProgram(t *testing.T) {
	h := mouseWindow(t)
	h.moves("a")
	h.press("ctrl+b", ":")
	h.srv.take()
	h.point(testTabX+30, testTabY+5)
	h.wantMouse("under the palette", "a")
}

// Moving across a program redraws nothing of the window.
func TestPointerOverAProgramDoesntRedraw(t *testing.T) {
	h := mouseWindow(t)
	h.moves("a")
	h.point(testTabX+2, testTabY+1)
	if h.point(testTabX+3, testTabY+1) {
		t.Error("the move reached the window")
	}
	h.wantMouse("two cells", "a", moved(2, 1), moved(3, 1))
}
