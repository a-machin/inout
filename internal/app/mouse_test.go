package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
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

func TestClickTabGoesToIt(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, lookTabs)
	if h.m.focused != "a" {
		t.Fatalf("starts on %q", h.m.focused)
	}
	// Either of a tab's two rows goes to it.
	h.clicked(5, barRowY(2))
	wantFocusShow(t, h, "c")
	h.clicked(10, barRowY(1)+1)
	wantFocusShow(t, h, "b")
	// Clicking the tab already shown still counts as input from this window.
	h.clicked(10, barRowY(1))
	wantFocusShow(t, h, "b")
	// Below the last tab, and on the bar's border, nothing happens.
	h.srv.take()
	h.clicked(5, barRowY(4))
	h.clicked(5, 0)
	h.srv.none(t, protocol.TypeShow)
	if h.m.focused != "b" {
		t.Fatalf("a click off the tabs moved to %q", h.m.focused)
	}

	// From tab bar mode, a click goes to the tab and leaves the mode.
	h.press("ctrl+b", "b")
	if h.m.mode != modeTabBar {
		t.Fatal("ctrl+b b isn't the tab bar key")
	}
	h.clicked(5, barRowY(3))
	wantFocusShow(t, h, "d")
	if h.m.mode != modeTab {
		t.Fatalf("still in mode %v after the click", h.m.mode)
	}
}

func TestClickTabGoesToItInTheRail(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, lookTabs)
	h.m.railChosen = true
	h.m.syncShow()
	if !h.m.railShown() {
		t.Fatal("no rail")
	}
	// The rail: a (1), b (2), a rule between the repos (3), c (4), d (5).
	h.clicked(1, 4)
	wantFocusShow(t, h, "c")
	h.clicked(2, 5)
	wantFocusShow(t, h, "d")
	h.srv.take()
	h.clicked(1, 3) // the rule
	h.srv.none(t, protocol.TypeShow)
	if h.m.focused != "d" {
		t.Fatalf("a click on the rule moved to %q", h.m.focused)
	}
}

// While the bar slides between full and rail, clicks on it are ignored.
func TestClickDuringTheSlideIsIgnored(t *testing.T) {
	s := testSettings(t)
	s.Motion = "on"
	h := start(t, s, 120, 30, lookTabs)
	h.press("ctrl+b", "R")
	if h.m.slide == nil {
		t.Fatal("ctrl+b R doesn't slide to the rail")
	}
	h.srv.take()
	h.clicked(1, 2)
	h.srv.none(t, protocol.TypeShow)
	if h.m.focused != "a" {
		t.Fatalf("a click mid-slide went to %q", h.m.focused)
	}
}

func TestDragTabReorders(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, fiveTabs)
	h.srv.take()
	// Press tab 2, drag it down onto tab 4.
	h.update(click(8, barRowY(1)))
	h.update(drag(8, barRowY(2)))
	h.update(drag(8, barRowY(3)+1))
	golden(t, h, "drag")

	// The drop line is the row after tab 4, in the accent colour, with tab 5
	// below it; tab 2's rows are drawn muted.
	lines := strings.Split(h.plain(), "\n")
	line := barRowY(4)
	if !strings.Contains(lines[line], "━━━━") {
		t.Fatalf("no drop line on row %d:\n%s", line, h.plain())
	}
	if !strings.Contains(lines[line+1], "htop") {
		t.Fatalf("tab 5 isn't below the drop line:\n%s", h.plain())
	}
	th := theme.Default()
	buf := screenOfView(h)
	wantCell(t, buf, "the drop line", 4, line, th.Accent, nil)
	x, y := at(t, h, "stage 1 plan")
	wantCell(t, buf, "the dragged tab's name", x, y, th.Muted, nil)
	h.srv.none(t, protocol.TypeMove)

	// Letting go sends one move: b to place 3 (0-based), so the order is
	// a, c, d, b, e - tabs 1, 3, 4, 2, 5.
	h.update(release(8, barRowY(3)+1))
	mv := h.srv.last(t, protocol.TypeMove)
	if mv.Tab != "b" || mv.To != 3 {
		t.Fatalf("move %+v, want b to 3", mv)
	}
	if h.m.drag != nil || strings.Contains(h.plain(), "━━━━━━━━") {
		t.Fatal("the drag is still showing after letting go")
	}
	if h.m.focused != "a" {
		t.Fatalf("a drag moved focus to %q", h.m.focused)
	}

	// Dragging up puts the tab above the one it is let go on.
	h.update(click(8, barRowY(3)))
	h.update(drag(8, barRowY(0)))
	if lines := strings.Split(h.plain(), "\n"); !strings.Contains(lines[barRowY(0)], "━━━━") {
		t.Fatalf("no drop line above tab 1:\n%s", h.plain())
	}
	h.update(release(8, barRowY(0)))
	if mv := h.srv.last(t, protocol.TypeMove); mv.Tab != "d" || mv.To != 0 {
		t.Fatalf("move %+v, want d to 0", mv)
	}
}

// Dragging past the bar's bottom edge scrolls it to the tabs below.
func TestDragScrollsTheBar(t *testing.T) {
	var many []protocol.TabInfo
	for i := range 20 {
		id := string(rune('a' + i))
		many = append(many, protocol.TabInfo{ID: id, Name: "tab " + id, Kind: "shell", Order: i})
	}
	h := start(t, testSettings(t), 120, 30, many)
	h.srv.take()
	h.update(click(8, barRowY(0)))
	bottom := h.m.bodyRows() - 1
	for range 6 {
		h.update(drag(8, bottom))
	}
	if h.m.barTop == 0 {
		t.Fatal("the bar didn't scroll while dragging past its bottom")
	}
	h.update(release(8, bottom-1))
	mv := h.srv.last(t, protocol.TypeMove)
	if mv.Tab != "a" || mv.To <= 13 {
		t.Fatalf("move %+v, want a past the tabs first shown", mv)
	}
}

func TestClickWithoutMotionIsNotADrag(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, fiveTabs)
	h.srv.take()
	h.update(click(8, barRowY(2)))
	h.update(release(8, barRowY(2)))
	wantFocusShow(t, h, "c")
	h.srv.none(t, protocol.TypeMove)
	// Moving within the same tab and letting go on it is still a click.
	h.update(click(8, barRowY(3)))
	h.update(drag(8, barRowY(3)+1))
	h.update(release(8, barRowY(3)+1))
	h.srv.none(t, protocol.TypeMove)
	if h.m.focused != "d" {
		t.Fatalf("focused %q, want d", h.m.focused)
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
	if h.m.mode != modePalette {
		t.Fatal("no palette")
	}
	h.srv.take()
	x, y := inPalette(t, h, "日本語のメモ")
	h.clicked(x, y)
	if h.m.mode != modeTab || h.m.palette != nil {
		t.Fatal("the palette is still open after a click on a row")
	}
	if h.m.focused != "c" {
		t.Fatalf("focused %q, want c", h.m.focused)
	}

	// A click on a section title, or outside the box, does nothing.
	h.press("ctrl+b", ":")
	x, y = inPalette(t, h, "TABS")
	h.clicked(x, y)
	h.clicked(1, 1)
	if h.m.mode != modePalette {
		t.Fatal("a click on a title or outside closed the palette")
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

func TestClickFoundRowPicksIt(t *testing.T) {
	tabs := append([]protocol.TabInfo(nil), lookTabs...)
	tabs[1].Found = 2
	tabs[1].FoundItems = []protocol.FoundItem{{ID: "f1", Path: "/tmp/one.md"}, {ID: "f2", Path: "/tmp/two.md"}}
	h := start(t, testSettings(t), 120, 30, tabs)
	h.press("ctrl+b", "b")
	h.press("j", "f")
	if h.m.mode != modeFound {
		t.Fatal("the found list didn't open")
	}
	x, y := at(t, h, "/tmp/one.md")
	h.clicked(x, y)
	if h.m.mode != modeOffer || h.m.offer == nil || h.m.offer.id != "f1" {
		t.Fatalf("a click on the found row didn't open its pop-up: mode %v", h.m.mode)
	}
}

// Help has nothing to pick: clicks on its rows do nothing, in the pop-up
// and docked, and never reach the tab.
func TestClickHelpRowDoesNothing(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, lookTabs)
	h.m.openHelp()
	h.srv.take()
	x, y := at(t, h, "Keys")
	h.clicked(x, y)
	if h.m.mode != modeHelp || h.m.help == nil {
		t.Fatal("a click closed help")
	}
	if h.m.copy != nil {
		t.Fatal("a click on the help pop-up started copy mode")
	}
	h.srv.none(t, protocol.TypeShow)
	h.press("d")
	if !h.m.helpPanelShown() {
		t.Fatal("help didn't dock")
	}
	h.press("esc")
	h.srv.take()
	h.clicked(h.m.w-5, 5)
	if h.m.copy != nil || h.m.mode != modeTab {
		t.Fatal("a click on the docked panel reached the tab")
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

func TestDragTabReordersInTheRail(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, lookTabs)
	h.m.railChosen = true
	h.m.syncShow()
	h.srv.take()
	// The rail: a (1), b (2), a rule (3), c (4), d (5).
	h.update(click(1, 1))
	h.update(drag(1, 4))
	if lines := strings.Split(h.plain(), "\n"); !strings.Contains(lines[5], "━━") {
		t.Fatalf("no drop line below c:\n%s", h.plain())
	}
	h.update(release(1, 4))
	if mv := h.srv.last(t, protocol.TypeMove); mv.Tab != "a" || mv.To != 2 {
		t.Fatalf("move %+v, want a to 2", mv)
	}
}

// A drag whose release never came (the pointer let go over another app)
// is dropped by the next press, which is a press of its own: it never
// moves the old tab.
func TestStaleDragEndsOnTheNextPress(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, fiveTabs)
	h.srv.take()
	h.update(click(8, barRowY(1)))
	h.update(drag(8, barRowY(3)))
	h.clicked(8, barRowY(4))
	h.srv.none(t, protocol.TypeMove)
	if h.m.focused != "e" || h.m.drag != nil {
		t.Fatalf("focused %q, drag %+v: want tab 5 and no drag", h.m.focused, h.m.drag)
	}

	// Losing focus ends one too.
	h.update(click(8, barRowY(1)))
	h.update(drag(8, barRowY(3)))
	h.update(tea.BlurMsg{})
	if h.m.drag != nil || strings.Contains(h.plain(), "━━━━") {
		t.Fatal("the drag outlived the window losing focus")
	}
	if !h.m.View().ReportFocus {
		t.Fatal("the window doesn't ask for focus reports")
	}
}

// An offer's pop-up opening mid-press ends the drag: letting go then
// neither moves a tab nor closes the pop-up.
func TestOfferMidPressEndsTheDrag(t *testing.T) {
	h, now := noteHarness(t)
	h.srv.take()
	h.update(click(8, barRowY(0)))
	h.update(drag(8, barRowY(2)))
	h.server(offerMsg("o1"))
	if h.m.mode != modeOffer || h.m.drag != nil {
		t.Fatalf("mode %v, drag %+v: want the pop-up and no drag", h.m.mode, h.m.drag)
	}
	*now = now.Add(offerArm)
	h.update(release(8, barRowY(2)))
	h.srv.none(t, protocol.TypeMove)
	if h.m.mode != modeOffer {
		t.Fatalf("letting go closed the pop-up: mode %v", h.m.mode)
	}
}

// Tab bar Enter is A's input, even onto the tab already shown. Going to a
// tab by its number (the prefix and 2), next and previous ask the server,
// which moves the window and counts it as the one A used.
func TestKeyGoToSendsInput(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, lookTabs)
	h.srv.take()
	for _, tc := range []struct {
		keys []string
		want protocol.Message
	}{
		{[]string{"ctrl+b", "2"}, protocol.Message{Type: protocol.TypeGoToNumber, Index: 2}},
		{[]string{"ctrl+shift+n"}, protocol.Message{Type: protocol.TypeNext}},
		{[]string{"ctrl+shift+p"}, protocol.Message{Type: protocol.TypePrevious}},
	} {
		h.press(tc.keys...)
		if got := h.srv.last(t, tc.want.Type); got.Index != tc.want.Index {
			t.Errorf("%v sent %+v, want %+v", tc.keys, got, tc.want)
		}
	}
	h.press("ctrl+b", "b", "j", "enter")
	wantFocusShow(t, h, "c")
	h.press("ctrl+b", "b", "enter")
	wantFocusShow(t, h, "c")
}
