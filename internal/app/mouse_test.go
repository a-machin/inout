package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// fiveTabs are lookTabs and one more, so a tab can be dragged below tab 4.
var fiveTabs = append(append([]protocol.TabInfo(nil), lookTabs...),
	protocol.TabInfo{ID: "e", Name: "htop", Kind: "shell", Cwd: "/home/me/notes", Repo: "/home/me/notes", Colour: "#7dcfff", Order: 4})

// barRowY is the window row of tab i's first (top) row in the full bar,
// with the bar scrolled to the top: below the bar's border, two rows a tab.
func barRowY(i int) int { return 1 + 2*i }

func click(x, y int) tea.MouseClickMsg { return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft} }
func drag(x, y int) tea.MouseMotionMsg { return tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft} }
func release(x, y int) tea.MouseReleaseMsg {
	return tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}
}

// clicked is a press and release at x, y.
func (h *harness) clicked(x, y int) {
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

func TestDragCancelledByEsc(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, fiveTabs)
	h.srv.take()
	h.update(click(8, barRowY(1)))
	h.update(drag(8, barRowY(3)))
	h.press("esc")
	if h.m.drag != nil || strings.Contains(h.plain(), "━━━━━━━━") {
		t.Fatal("Esc left the drag showing")
	}
	h.update(release(8, barRowY(3)))
	h.srv.none(t, protocol.TypeMove)
	h.srv.none(t, protocol.TypeKey) // the Esc never reached the tab
	if h.m.focused != "a" {
		t.Fatalf("focused %q after a cancelled drag", h.m.focused)
	}

	// Letting go outside the bar cancels too.
	h.update(click(8, barRowY(1)))
	h.update(drag(8, barRowY(3)))
	h.update(drag(60, barRowY(3)))
	h.update(release(60, barRowY(3)))
	h.srv.none(t, protocol.TypeMove)
	if h.m.drag != nil {
		t.Fatal("the drag is still on after letting go outside the bar")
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
	if h.m.focused != "a" || h.m.drag != nil {
		t.Fatal("a click on the terminal touched the tab bar")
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

// Tab bar Enter is A's input, even onto the tab already shown. Going to a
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
