package app

import (
	tea "charm.land/bubbletea/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// topBarHarness is the toast harness's four tabs (two need A: one asks, one
// is flagged) in a window of w×h with the top bar on, on tab d. Three
// notifications are unseen, and a plugin has an item.
func topBarHarness(t *testing.T, w, h int) *harness {
	t.Helper()
	s := testSettings(t)
	s.TopBar = true
	s.KeyPopup.DelayMs = 0
	hh := start(t, s, w, h, waitTabs())
	hh.m.now = func() time.Time { return claudeNow }
	hh.press("ctrl+b", "4")
	hh.srv.take()
	hh.m.reads.Seen = noteAt(2, 20, 0)
	for _, n := range noteList()[:3] {
		hh.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{n}})
	}
	hh.server(protocol.Message{Type: protocol.TypeTabs, Tabs: waitTabs(), Topbar: []protocol.Decoration{
		{Plugin: "decisions", Slot: "topbar", Text: "◆ 4", Style: "accent", Command: "decisions.open"},
	}})
	hh.press("ctrl+b", "4")
	hh.srv.take()
	return hh
}

func TestTopBarGolden(t *testing.T) {
	offScreen(t, "the top bar")
	h := topBarHarness(t, 120, 30)
	golden(t, h, "topbar-120x30")
}

func TestTopBarShowsNothingAtZero(t *testing.T) {
	offScreen(t, "the top bar")
	s := testSettings(t)
	s.TopBar = true
	h := start(t, s, 120, 30, threeTabs)
	row := strings.Split(h.plain(), "\n")[0]
	if strings.TrimSpace(row) != "" {
		t.Fatalf("top bar with nothing to count: %q", row)
	}
	h2 := topBarHarness(t, 120, 30)
	row = strings.Split(h2.plain(), "\n")[0]
	for _, want := range []string{"◆ 4", "🔔 3", "● 2"} {
		if !strings.Contains(row, want) {
			t.Errorf("top bar %q lacks %q", row, want)
		}
	}
	if strings.Index(row, "◆ 4") > strings.Index(row, "🔔 3") || strings.Index(row, "🔔 3") > strings.Index(row, "● 2") {
		t.Errorf("order is plugin items, notifications, needs you: %q", row)
	}
	// Seeing the notifications and answering the tabs takes them away.
	h2.m.reads.Seen = noteAt(4, 0, 0)
	tabs := waitTabs()
	tabs[0].State, tabs[2].Look = "working", ""
	h2.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Topbar: []protocol.Decoration{{Plugin: "decisions", Slot: "topbar", Text: "◆ 4", Style: "accent"}}})
	row = strings.Split(h2.plain(), "\n")[0]
	if strings.Contains(row, "🔔") || strings.Contains(row, "●") || !strings.Contains(row, "◆ 4") {
		t.Errorf("zero counts should hide: %q", row)
	}
}

func TestTopBarTakesOneRow(t *testing.T) {
	offScreen(t, "the top bar")
	on := topBarHarness(t, 120, 30)
	s := testSettings(t)
	off := start(t, s, 120, 30, waitTabs())
	_, hOn := on.m.tabArea()
	_, hOff := off.m.tabArea()
	if hOn != hOff-1 {
		t.Fatalf("tab area is %d rows with the bar and %d without", hOn, hOff)
	}
	if rows := len(strings.Split(on.plain(), "\n")); rows != 30 {
		t.Fatalf("the view is %d rows, want the window's 30", rows)
	}
	// The program is told the smaller size.
	on.press("ctrl+b", "1")
	show := on.srv.last(t, protocol.TypeShow)
	if len(show.Shown) == 0 || show.Shown[0].Rows != hOn {
		t.Fatalf("show says %+v, want %d rows", show.Shown, hOn)
	}
	// The strip is still the last row and the bar the first.
	lines := strings.Split(on.plain(), "\n")
	if !strings.Contains(lines[29], "ctrl+b commands") {
		t.Errorf("last row is %q", lines[29])
	}
	// A window too short for it has none.
	s2 := testSettings(t)
	s2.TopBar = true
	if short := start(t, s2, 80, 7, threeTabs); short.m.topRows() != 0 {
		t.Fatal("a 7-row window got a top bar")
	}
}

func TestTopBarOffRestoresTheLayout(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, lookTabs)
	if h.m.topRows() != 0 || h.m.h != 30 {
		t.Fatalf("top rows %d, h %d", h.m.topRows(), h.m.h)
	}
}

func TestTopBarPluginTextIsCutAndOneLine(t *testing.T) {
	h := topBarHarness(t, 120, 30)
	bad := []string{strings.Repeat("🎉", 5000), "ab\ncd\x1b[31mefghijkl", "a\x1b]0;x\x07b", strings.Repeat("x", 10<<10)}
	for _, text := range bad {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: waitTabs(), Topbar: []protocol.Decoration{
			{Plugin: "p", Slot: "topbar", Text: text, Style: "muted"}}})
		lines := strings.Split(h.plain(), "\n")
		if len(lines) != 30 {
			t.Fatalf("%q: the view is %d rows", text, len(lines))
		}
		if w := ansi.StringWidth(lines[0]); w != 120 {
			t.Fatalf("%q: the bar is %d columns", text, w)
		}
		items := h.m.topBarItems()
		if w := ansi.StringWidth(items[0].text); w > 8 {
			t.Fatalf("%q: item is %d columns", text, w)
		}
	}
}

func TestTopBarFitsNarrowWindows(t *testing.T) {
	for _, w := range []int{60, 30, 14, 6, 3} {
		h := topBarHarness(t, w, 12)
		for i, l := range strings.Split(h.plain(), "\n") {
			if got := ansi.StringWidth(l); got > w {
				t.Errorf("width %d: row %d is %d wide", w, i, got)
			}
		}
		if got := ansi.StringWidth(strings.Split(h.plain(), "\n")[0]); got != w {
			t.Errorf("width %d: the bar is %d wide", w, got)
		}
	}
}

func TestTopBarIconsOff(t *testing.T) {
	offScreen(t, "the top bar")
	h := topBarHarness(t, 120, 30)
	h.m.set.TabIcons = "off"
	row := strings.Split(h.plain(), "\n")[0]
	if strings.Contains(row, "🔔") || !strings.Contains(row, "N 3") {
		t.Fatalf("with icons off: %q", row)
	}
}

func TestTopBarClicks(t *testing.T) {
	offScreen(t, "the top bar")
	h := topBarHarness(t, 120, 30)
	x, y := at(t, h, "🔔 3")
	if y != 0 {
		t.Fatalf("notifications on row %d", y)
	}
	h.clicked(x, 0)
	if h.m.mode != modeNotifications {
		t.Fatalf("clicking notifications left mode %v", h.m.mode)
	}
	h.srv.last(t, protocol.TypeNotifications)
	h.clicked(x, 0) // again closes it
	if h.m.mode != modeTab {
		t.Fatalf("a second click left mode %v", h.m.mode)
	}

	// Needs you goes to the tab waiting longest, as ctrl+shift+g does.
	x, _ = at(t, h, "● 2")
	h.clicked(x+1, 0)
	if h.m.focused != "c" { // c was flagged 5 minutes ago, a asked 2 minutes ago
		t.Fatalf("clicking needs-you went to %q, want c", h.m.focused)
	}

	// A plugin item with a command runs it; one without does nothing.
	x, _ = at(t, h, "◆ 4")
	h.srv.take()
	h.m.pluginsInfo(&protocol.PluginsInfo{Commands: []protocol.PluginCommand{{ID: "decisions.open", Title: "Decisions: open", Plugin: "decisions", PluginName: "Decisions"}}})
	h.clicked(x, 0)
	cmds := commands(h)
	if len(cmds) != 1 || cmds[0].Name != "decisions.open" {
		t.Fatalf("plugin item sent %+v", cmds)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: waitTabs(), Topbar: []protocol.Decoration{
		{Plugin: "decisions", Slot: "topbar", Text: "◆ 4", Style: "accent"}}})
	h.clicked(x, 0)
	if len(commands(h)) != 0 {
		t.Fatal("an item with no command sent one")
	}

	// A click on blank bar does nothing; one under the bar reaches the tab bar.
	h.clicked(2, 0)
	h.clicked(5, barRowY(1)+1)
	if h.m.focused != "b" {
		t.Fatalf("a click on the tab bar's second tab went to %q", h.m.focused)
	}
}

func TestTopBarPopupsAndToastsStayUnderIt(t *testing.T) {
	h := topBarHarness(t, 120, 30)
	h.press("ctrl+alt+p")
	for i, l := range strings.Split(h.plain(), "\n") {
		if i > 0 && strings.Contains(l, "◆ 4") {
			t.Fatalf("a bar item shows on row %d", i)
		}
	}
	if y := strings.Index(strings.Split(h.plain(), "\n")[0], "Command"); y >= 0 {
		t.Fatal("the palette drew over the bar")
	}
}

func TestTopBarMovesTheCursorDown(t *testing.T) {
	offScreen(t, "the top bar")
	h := topBarHarness(t, 120, 30)
	h.press("ctrl+b", "1")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: 26, Full: true,
		Lines: map[int]string{0: "x"}, Cursor: &protocol.Cursor{X: 0, Y: 0}})
	c := h.m.View().Cursor
	if c == nil {
		t.Skip("no cursor")
	}
	ox, oy := h.m.termOrigin()
	if c.Y != oy+1 || c.X != ox+h.m.gutter {
		t.Fatalf("cursor at %d,%d with the terminal at %d,%d", c.X, c.Y, ox, oy)
	}
}

func TestTopBarCountsNotificationsFromBeforeTheWindowStarted(t *testing.T) {
	offScreen(t, "the top bar")
	s := testSettings(t)
	s.TopBar = true
	h := start(t, s, 120, 30, waitTabs())
	ask := h.srv.last(t, protocol.TypeNotifications)
	if ask.ID != notesAsk {
		t.Fatalf("asked with id %q", ask.ID)
	}
	h.m.reads.Seen = noteAt(2, 20, 0)
	before := h.m.reads.Seen
	h.server(protocol.Message{Type: protocol.TypeNotifications, ID: notesAsk, Notifications: noteList()})
	if h.m.mode != modeTab || h.m.notes != nil || h.m.reads.Seen != before {
		t.Fatalf("the reply opened the list or moved the last look: mode %v", h.m.mode)
	}
	if n := h.m.notesUnseenCount(); n != 3 {
		t.Fatalf("unseen %d, want 3", n)
	}
	if row := strings.Split(h.plain(), "\n")[0]; !strings.Contains(row, "🔔 3") {
		t.Fatalf("bar %q", row)
	}
}

func TestTopBarPressEndsATabDrag(t *testing.T) {
	offScreen(t, "the top bar")
	h := topBarHarness(t, 120, 30)
	h.update(click(5, barRowY(0)+1))
	if h.m.drag == nil {
		t.Fatal("no drag started")
	}
	h.update(click(2, 0))
	if h.m.drag != nil {
		t.Fatal("a press on the top bar left the drag going")
	}
}

func TestTopBarBreadcrumb(t *testing.T) {
	offScreen(t, "the top bar")
	s := testSettings(t)
	s.TopBar = true
	h := treeWindow(t, Options{Settings: s}, "sd-616", "1b1", treeTabs)
	row := strings.Split(h.plain(), "\n")[0]
	if !strings.HasPrefix(strings.TrimLeft(row, " "), "◆ SD-616 › 1B1 Expired sign-in") {
		t.Errorf("left of the top bar: %q", row)
	}
	// The right keeps its counts, then the harness's key: the real prefix, then space.
	i, j := strings.Index(row, "● "), strings.Index(row, "^b ␣ main agent")
	if i < 0 || j < i {
		t.Errorf("right of the top bar: %q", row)
	}
	// Waiting covers every project's tabs: 1C1 in SD-616 needs A, and this
	// window is in SD-700 here.
	other := treeWindow(t, Options{Settings: s}, "sd-700", "other", treeTabs)
	row = strings.Split(other.plain(), "\n")[0]
	if !strings.Contains(row, "◆ SD-700 › SD-700 main") || !strings.Contains(row, "● 1") {
		t.Errorf("top bar in SD-700: %q", row)
	}
	top := treeWindow(t, Options{Settings: s}, "", "loose", treeTabs)
	if row = strings.Split(top.plain(), "\n")[0]; !strings.Contains(row, "◆ Top level › zsh") {
		t.Errorf("top bar at the top level: %q", row)
	}
}

func TestTopBarNarrowCutsBreadcrumbFirst(t *testing.T) {
	offScreen(t, "the top bar")
	s := testSettings(t)
	s.TopBar = true
	h := treeWindow(t, Options{Settings: s}, "sd-616", "1b1", treeTabs)
	h.update(tea.WindowSizeMsg{Width: 40, Height: 30})
	row := strings.TrimRight(strings.Split(h.plain(), "\n")[0], " ")
	if !strings.Contains(row, "^b ␣ main agent") || !strings.Contains(row, "● 1") {
		t.Errorf("a narrow bar lost its right side: %q", row)
	}
	if !strings.Contains(row, "…") || !strings.HasPrefix(strings.TrimLeft(row, " "), "◆ SD-616") {
		t.Errorf("a narrow bar did not cut the breadcrumb: %q", row)
	}
	if ansi.StringWidth(row) > 40 {
		t.Errorf("row is %d columns in 40", ansi.StringWidth(row))
	}
}

func TestBreadcrumbInStripWhenTopBarOff(t *testing.T) {
	offScreen(t, "the top bar's breadcrumb")
	s := testSettings(t)
	s.TopBar = false
	h := treeWindow(t, Options{Settings: s}, "sd-616", "1b1", treeTabs)
	lines := strings.Split(h.plain(), "\n")
	strip := lines[len(lines)-1]
	if !strings.Contains(strip, "◆ SD-616 › 1B1 Expired sign-in") {
		t.Errorf("strip: %q", strip)
	}
	s.TopBar = true
	on := treeWindow(t, Options{Settings: s}, "sd-616", "1b1", treeTabs)
	lines = strings.Split(on.plain(), "\n")
	if strings.Contains(lines[len(lines)-1], "◆") {
		t.Errorf("strip repeats the breadcrumb with the top bar on: %q", lines[len(lines)-1])
	}
}

// Inside a project the harness key opens the project's main agent, so the
// hint says so; at the top level, or in a project with no main agent, it
// still says harness.
func TestTopBarHintNamesMainAgent(t *testing.T) {
	offScreen(t, "the top bar")
	s := testSettings(t)
	s.TopBar = true
	hint := func(h *harness) string {
		return strings.Split(h.plain(), "\n")[0]
	}
	in := treeWindow(t, Options{Settings: s}, "sd-616", "1b1", treeTabs)
	if row := hint(in); !strings.Contains(row, "^b ␣ main agent") {
		t.Errorf("in a project: %q", row)
	}
	top := treeWindow(t, Options{Settings: s}, "", "loose", treeTabs)
	if row := hint(top); !strings.Contains(row, "^b ␣ harness") || strings.Contains(row, "main agent") {
		t.Errorf("at the top level: %q", row)
	}
	noMain := slices.DeleteFunc(slices.Clone(treeTabs), func(t protocol.TabInfo) bool { return t.ID == "main" })
	bare := treeWindow(t, Options{Settings: s}, "sd-616", "1b1", noMain)
	if row := hint(bare); !strings.Contains(row, "^b ␣ harness") || strings.Contains(row, "main agent") {
		t.Errorf("in a project with no main agent: %q", row)
	}
}
