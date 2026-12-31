package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// rightOnly is a right press with no release after it, as Warp sends.
func (h *harness) rightOnly(x, y int) {
	h.update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight})
}

// findOnScreen is the cell where text is first drawn, in w's column or later.
func findOnScreen(t *testing.T, h *harness, text string, fromY int) (x, y int) {
	t.Helper()
	for i, row := range strings.Split(h.m.View().Content, "\n") {
		row = ansi.Strip(row)
		if at := strings.Index(row, text); at >= 0 && i >= fromY {
			return ansi.StringWidth(row[:at]), i
		}
	}
	t.Fatalf("%q isn't on the screen", text)
	return 0, 0
}

// nothingHeld checks that a press with no release left no drag or selection,
// and that the next plain click is a click of its own.
func nothingHeld(t *testing.T, h *harness) {
	t.Helper()
	m := h.m
	if m.shell.drag != BlockNone || m.shell.list.held != nil || m.shell.dragged != nil || m.progPress != nil || m.copy != nil || m.deadPress {
		t.Fatalf("something is held down: drag %v, held %v, copy %v, dead %v", m.shell.drag, m.shell.list.held, m.copy, m.deadPress)
	}
	h.update(tea.MouseMotionMsg{X: 60, Y: 20, Button: tea.MouseRight})
	if m.shell.drag != BlockNone || m.copy != nil {
		t.Fatal("moving the mouse after it drags something")
	}
	l, in := m.placeLayout(), m.openScope().Inner(m)
	for i, g := range m.placeGroupLines(l) {
		if g.group == "Look" {
			h.clicked(in.X+l.groups.X+3, in.Y+l.groups.Y+i)
		}
	}
	if m.settingsPage.group != "Look" {
		t.Fatalf("the next click did nothing: %q is still open", m.settingsPage.group)
	}
}

func TestARightClickOnAShortcutOpensIt(t *testing.T) {
	h, _ := settingsHarness(t, `{"vim": false}`)
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	if !hasHint(h, "more keys") {
		t.Fatal("the bar has no prefix to click")
	}
	x, y := findOnScreen(t, h, "more keys", h.m.shellLayout().Bar.Y)
	h.rightOnly(x, y)
	if !h.m.placeShowing() || h.m.settingsPage.sel != "/prefix/" {
		t.Fatalf("it didn't open the first key: %+v", h.m.settingsPage)
	}
	nothingHeld(t, h)
	h.m.rightHint(Hint{Action: keys.Palette})()
	if want := "/keys/" + string(keys.Palette); h.m.settingsPage.sel != want {
		t.Errorf("it's on %q, want %q", h.m.settingsPage.sel, want)
	}
	if h.m.rightHint(Hint{Key: "⏎", Label: "ok", Press: "enter"}) != nil {
		t.Error("a key that's no shortcut opens something")
	}
}

func hasHint(h *harness, label string) bool {
	_, hints, _ := h.m.barParts()
	for _, hint := range hints {
		if hint.Label == label {
			return true
		}
	}
	return false
}

func TestARightClickOnAProjectOpensItsColour(t *testing.T) {
	h := projectPage(t, own("about", "Panes."))
	id := h.m.settingsPage.here
	h.m.CloseFloat()
	h.update(themeSettledMsg{-1})
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	viewed := h.m.viewed()
	b, _ := h.m.blockAt(BlockProjects).(*projectsBlock)
	r, _ := h.m.blockRect(BlockProjects)
	at := -1
	for y := range r.H - 2 {
		if i := b.rowAt(h.m, h.m.col1Shown(), y); i >= 0 && h.m.col1Shown()[i].isProject() && h.m.col1Shown()[i].Project == id {
			at = y
		}
	}
	if at < 0 {
		t.Fatalf("project %s has no row", id)
	}
	for _, again := range []string{"once", "again, with it open"} {
		h.m.openColourOf(id)
		if h.m.CloseFloat(); again == "once" {
			h.update(themeSettledMsg{-1})
			h.rightOnly(r.X+6, r.Y+1+at)
		} else {
			h.update(themeSettledMsg{-1})
			h.m.openProjectSettings(id)
			h.m.openColourOf(id)
		}
		p := h.m.settingsPage
		if !h.m.placeShowing() || p.here != id || p.sel != id+"/colour/" || p.inside {
			t.Fatalf("%s: it isn't on the project's colour: %+v", again, p)
		}
	}
	if h.m.viewed() != viewed {
		t.Error("the window went to another project")
	}
	wantSaid(t, "the rest", pageText(t, h), "What it's for")
	nothingHeld(t, h)
}

func TestARightClickOnANotificationOpensThem(t *testing.T) {
	const on = "/notify/"
	h, _ := settingsHarness(t, `{"vim": false}`)
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	h.m.startToast(&toast{kind: toastPlugin, line: "rain at 3", plugin: "weather", until: h.m.now().Add(time.Minute)})
	r := h.m.overlayRect(toastOverlay{})
	h.rightOnly(r.X+3, r.Y+1)
	if !h.m.placeShowing() || h.m.settingsPage.sel != on {
		t.Fatal("one that popped up didn't")
	}
	nothingHeld(t, h)

	h = topWindow(t, 160, 45)
	top, bell := h.m.shellLayout().Top, -1
	for x := top.X; x < top.X+top.W; x++ {
		if b, ok := h.m.topButtonAt(x); ok && b.name == "notifications" {
			bell = x
		}
	}
	if bell < 0 {
		t.Fatal("the top bar has no notifications button")
	}
	h.rightOnly(bell, top.Y)
	if !h.m.placeShowing() || h.m.settingsPage.sel != on {
		t.Fatal("the button in the top bar didn't")
	}
	nothingHeld(t, h)
}

// What's under a right click elsewhere gets it as before.
func TestARightClickElsewhereIsAsBefore(t *testing.T) {
	h, _ := settingsHarness(t, `{"vim": false}`)
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	bar := h.m.shellLayout().Bar
	for _, at := range [][2]int{{80, 20}, {bar.X + bar.W/2, bar.Y}, {2, 0}} {
		if h.rightOnly(at[0], at[1]); h.m.placeShowing() {
			t.Fatalf("a right click at %v opened Settings", at)
		}
	}
	h.m.mode = modeRename
	if _, on := h.m.rightPress(tea.MouseClickMsg{X: bar.X + 3, Y: bar.Y, Button: tea.MouseRight}); on {
		t.Error("it took a right click while a name is being typed")
	}
}

func TestSettingsSayTheRightClickOnlyWithRoom(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"vim": false}`)
	for _, c := range []struct {
		row, says string
	}{{"Quiet hours", "Right-click the bell or a notification to get here."}, {"First key of a shortcut", "Right-click a key in the bottom bar to get here."}, {"Program for a shell tab", ""}} {
		h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
		goToRow(t, h, c.row)
		if got := strings.Contains(pageText(t, h), "Right-click"); got != (c.says != "") {
			t.Errorf("%s: says it %v", c.row, got)
		}
		if c.says != "" {
			wantSaid(t, c.row, pageText(t, h), c.says)
		}
		h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
		if strings.Contains(pageText(t, h), "Right-click") {
			t.Errorf("%s: it takes room at 80x24", c.row)
		}
	}
}

// The 🔔 row in column 1, and one in the list of them.
func TestARightClickOnTheListOfNotificationsOpensTheirSettings(t *testing.T) {
	const on = "/notify/"
	h := s01Window(t, "5j1")
	h.m.notesAll = []protocol.Notification{{At: h.m.now().UnixMilli() + 1, Kind: "waiting", Tab: "ab642-1", Name: "5J1", Text: "rain at three"}}
	b := h.m.blockAt(BlockEverything).(*everythingBlock)
	r, _ := h.m.blockRect(BlockEverything)
	at := slices.IndexFunc(b.rows(h.m), func(r evRow) bool { return r.kind == evNotes })
	if at < 0 {
		t.Fatal("there's no 🔔 row")
	}
	h.rightOnly(r.X+4, r.Y+1+at)
	if !h.m.placeShowing() || h.m.settingsPage.sel != on {
		t.Fatal("the row in column 1 didn't")
	}
	h.m.CloseFloat()
	h.m.OpenScope(GlobalFloat, notesTab)
	h.update(themeSettledMsg{-1})
	if !h.m.notesShowing() {
		t.Fatal("the list isn't open")
	}
	in := h.m.openScope().Inner(h.m)
	lines := h.m.notesLines()
	row := slices.IndexFunc(lines, func(l noteRow) bool { return l.Heading == "" })
	h.rightOnly(in.X+4, in.Y+row)
	if !h.m.placeShowing() || h.m.settingsPage.sel != on {
		t.Fatal("one in the list didn't")
	}
	nothingHeld(t, h)
}
