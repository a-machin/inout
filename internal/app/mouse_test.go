package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

func click(x, y int) tea.MouseClickMsg { return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft} }
func drag(x, y int) tea.MouseMotionMsg { return tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft} }
func release(x, y int) tea.MouseReleaseMsg {
	return tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}
}

// clicked is a press and release at x, y.
// Clicks one after the other have time to read in between: clickedAgain is the
// second of a double click.
func (h *harness) clicked(x, y int) {
	h.t.Helper()
	h.m.pressed, h.m.entered = lastPress{}, lastEnter{}
	h.clickedAgain(x, y)
}

func (h *harness) clickedAgain(x, y int) {
	h.t.Helper()
	h.update(click(x, y))
	h.update(release(x, y))
}

// wantFocusShow checks the window went to tab id and told the server so,
// as input from this window.
func wantFocusShow(t *testing.T, h *harness, id string) {
	t.Helper()
	if h.m.focused != id {
		t.Fatalf("focused %q, want %q", h.m.focused, id)
	}
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != id || !s.Input {
		t.Fatalf("show %+v: want focus on %q, sent as input", s, id)
	}
}

func TestClickPaletteRowPicksIt(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, lookTabs)
	h.press("ctrl+b", ":")
	if !h.m.paletteUp() {
		t.Fatal("no palette")
	}
	h.srv.take()
	x, y := inPalette(t, h, "日本語のメモ")
	h.clicked(x, y)
	if h.m.OpenFloatNow() != nil || h.m.palette != nil {
		t.Fatal("the palette is still open after a click on a row")
	}
	if h.m.focused != "c" {
		t.Fatalf("focused %q, want c", h.m.focused)
	}

	// A click on a group's heading does nothing.
	h.press("ctrl+b", ":")
	x, y = inPalette(t, h, "SESSIONS")
	h.clicked(x, y)
	if !h.m.paletteUp() {
		t.Fatal("a click on a heading closed the palette")
	}

	// The wheel scrolls the list.
	px, py, _, _ := h.m.paletteRect()
	h.update(tea.MouseWheelMsg{X: px + 5, Y: py + 5, Button: tea.MouseWheelDown})
	if h.m.palette.top == 0 {
		t.Fatal("the wheel didn't scroll the palette")
	}
	h.srv.none(t, protocol.TypeWheel)
	h.update(tea.MouseWheelMsg{X: px + 5, Y: py + 5, Button: tea.MouseWheelUp})
	if h.m.palette.top != 0 {
		t.Fatalf("the wheel up left the palette at %d", h.m.palette.top)
	}
}

func TestClickOfferRowPicksIt(t *testing.T) {
	h, now := noteHarness(t)
	h.server(offerMsg("o1"))
	h.srv.take()
	x, y := at(t, h, "Edit")
	h.clicked(x, y)
	h.srv.none(t, protocol.TypePick) // not yet armed, as with a key
	*now = now.Add(offerArm)
	h.clicked(x, y)
	if p := picked(t, h); p.Choice != "edit" || p.ID != "o1" {
		t.Fatalf("pick %+v, want edit of o1", p)
	}
	if h.m.mode != modeTab {
		t.Fatalf("mode %v after the pick", h.m.mode)
	}
}

// Help has nothing to pick: clicks on its rows do nothing and never reach
// the tab.
func TestClickHelpRowDoesNothing(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, lookTabs)
	h.m.openHelp()
	h.srv.take()
	x, y := at(t, h, "MOVING BETWEEN BLOCKS")
	h.clicked(x, y)
	if !h.m.helpUp() || h.m.help == nil {
		t.Fatal("a click closed help")
	}
	if h.m.copy != nil {
		t.Fatal("a click on the help pop-up started copy mode")
	}
	h.srv.none(t, protocol.TypeShow)
}

// The terminal's own clicks are as in stage 1: a press there starts copy
// mode's drag-select, never a tab change, and the wheel still goes to a
// program that asks for it.
func TestTerminalClicksStillReachTheProgram(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	m := screenOf("a", testTabH, map[int]string{0: "vim"})
	m.WantsWheel = true
	h.server(m)
	h.srv.take()
	h.update(click(testTabX+2, testTabY+1))
	if h.m.copy == nil || !h.m.copy.dragging {
		t.Fatal("a press on the terminal didn't start a drag-select")
	}
	h.update(release(testTabX+2, testTabY+1))
	h.srv.none(t, protocol.TypeMove)
	if h.m.focused != "a" {
		t.Fatal("a click on the terminal went to another tab")
	}
	h.update(wheel(true, testTabX+5, testTabY+2))
	if w := h.srv.last(t, protocol.TypeWheel); w.Tab != "a" {
		t.Fatalf("wheel %+v", w)
	}
}

// inPalette finds text inside the palette's box, as x, y.
func inPalette(t *testing.T, h *harness, text string) (int, int) {
	t.Helper()
	px, py, pw, ph := h.m.paletteRect()
	for y, l := range strings.Split(h.plain(), "\n")[py : py+ph] {
		box := ansi.Cut(l, px, px+pw)
		if i := strings.Index(box, text); i >= 0 {
			return px + ansi.StringWidth(box[:i]), py + y
		}
	}
	t.Fatalf("%q isn't in the palette:\n%s", text, h.plain())
	return 0, 0
}

// Going to a tab is A's input, even onto the tab already shown: going to a
// tab by its number (the prefix and 2), next and previous go to the tab as
// input, so the server counts this window as the one A used.
func TestKeyGoToSendsInput(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, lookTabs)
	h.srv.take()
	// A number goes to the tab itself, as a click does.
	h.press("ctrl+b", "2")
	wantFocusShow(t, h, lookTabs[1].ID)
	// Next and previous too.
	h.press("ctrl+shift+n")
	wantFocusShow(t, h, "c")
	h.press("ctrl+shift+p")
	wantFocusShow(t, h, "b")
}

// The prefix menu takes what's on it: no click reaches what it covers, and no
// wheel.
func TestPrefixMenuTakesItsOwnMouse(t *testing.T) {
	var tabs []protocol.TabInfo
	for i := range 20 {
		tabs = append(tabs, protocol.TabInfo{ID: fmt.Sprint("t", i), Name: fmt.Sprint("sess", i), Kind: "shell", Order: i})
	}
	h := start(t, testSettings(t), 220, 30, tabs)
	h.press("ctrl+b")
	h.update(popupMsg{h.m.prefixSeq})
	x, y, w, ht := h.m.popupRect()
	before := h.m.focused
	h.srv.take()
	for j := y; j < y+ht; j++ {
		for i := x; i < x+w; i += 3 {
			h.update(tea.MouseClickMsg{X: i, Y: j, Button: tea.MouseLeft})
			h.update(tea.MouseReleaseMsg{X: i, Y: j, Button: tea.MouseLeft})
			h.update(tea.MouseWheelMsg{X: i, Y: j, Button: tea.MouseWheelDown})
			if h.m.focused != before || h.m.mode != modePrefix {
				t.Fatalf("at %d,%d: focused %q, mode %v", i, j, h.m.focused, h.m.mode)
			}
		}
	}
	if sent := h.srv.take(); len(sent) != 0 {
		t.Fatalf("sent %v", sent[0].Type)
	}
}
