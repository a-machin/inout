package app

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// shellHarness is a 200×50 window, wide enough for both columns, on lookTabs.
func shellHarness(t *testing.T) *harness {
	t.Helper()
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	return start(t, s, 200, 50, lookTabs)
}

func TestShellDrawsFiveBlocks(t *testing.T) {
	h := shellHarness(t)
	view := h.plain()
	for _, want := range []string{"EVERYTHING", "PROJECTS", "TOP LEVEL", "SESSION", "Top level › zsh", "keys go to the program"} {
		if !strings.Contains(view, want) {
			t.Errorf("%q isn't on screen:\n%s", want, view)
		}
	}
	rows := strings.Split(view, "\n")
	if len(rows) != 50 {
		t.Fatalf("%d rows, want 50", len(rows))
	}
	if !strings.HasPrefix(rows[49], "^b prefix · ^⌥p palette · ^⇧? help") {
		t.Errorf("the bottom bar doesn't start with the terminal's hints: %q", rows[49])
	}
	if foot := ansi.Cut(rows[48], 0, 32); !strings.HasPrefix(foot, " ^⇧? help") || !strings.HasSuffix(foot, appLabel+" ") {
		t.Errorf("column 1's foot isn't help then the app's name: %q", foot)
	}
}

func TestShellListTitledByProject(t *testing.T) {
	h := shellHarness(t)
	h.m.project = "p1"
	if !strings.Contains(h.plain(), "PROJECT ") {
		t.Errorf("column 2 isn't titled PROJECT in a project:\n%s", h.plain())
	}
}

func TestNoTabBarTopBarHome(t *testing.T) {
	h := shellHarness(t)
	h.m.set.TopBar = true
	if n := h.m.topRows(); n != 0 {
		t.Errorf("topRows %d, want 0", n)
	}
	if n := h.m.barWidth(); n != 0 {
		t.Errorf("barWidth %d, want 0", n)
	}
	if h.m.homeShown() {
		t.Error("Home shows")
	}
	view := h.plain()
	if strings.Contains(view, " Home ") {
		t.Errorf("a Home title is on screen:\n%s", view)
	}
	// The tab bar listed each tab by name down the left, where column 1
	// is now (column 2 lists them, further right).
	for _, row := range strings.Split(view, "\n") {
		if strings.Contains(ansi.Cut(row, 0, 32), "stage 1 plan") {
			t.Errorf("the tab bar is on screen:\n%s", view)
			break
		}
	}
}

func TestTabAreaIsTerminalInside(t *testing.T) {
	h := shellHarness(t)
	if w, ht := h.m.tabArea(); w != 129 || ht != 48 {
		t.Errorf("tabArea %d×%d, want 129×48", w, ht)
	}
	if x, y := h.m.tabOrigin(); x != 70 || y != 1 {
		t.Errorf("tabOrigin %d,%d, want 70,1", x, y)
	}
	if !h.m.framed() {
		t.Error("the terminal isn't framed")
	}
}

func TestTerminalBorderBlueWhenFocused(t *testing.T) {
	h := shellHarness(t)
	th := theme.Default()
	wantCell(t, screenOfView(h), "the terminal's corner", 69, 0, th.Accent, nil)
	h.m.Focus(BlockList)
	buf := screenOfView(h)
	if c := buf.CellAt(69, 0); sameColour(c.Style.Fg, th.Accent) {
		t.Error("the terminal's border is still blue with the list focused")
	}
	wantCell(t, buf, "the list's corner", 32, 0, th.Accent, nil)
	if strings.Contains(h.plain(), "keys go to the program") {
		t.Error("the terminal says keys go to it with the list focused")
	}
}

func TestShellGolden(t *testing.T) {
	h := shellHarness(t)
	golden(t, h, "shell-200x50")
}

// Zoom hides the columns: the terminal takes the window's width, and
// coming back out puts the columns back.
func TestZoomHidesTheColumns(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+b", "z")
	if w, _ := h.m.tabArea(); w != 198 {
		t.Errorf("zoomed, the tab is %d wide, want 198", w)
	}
	if strings.Contains(h.plain(), "PROJECTS") {
		t.Errorf("zoomed, the columns still show:\n%s", h.plain())
	}
	h.press("ctrl+b", "z")
	if w, _ := h.m.tabArea(); w != 129 {
		t.Errorf("unzoomed, the tab is %d wide, want 129", w)
	}
	if !strings.Contains(h.plain(), "PROJECTS") {
		t.Errorf("unzoomed, the columns are gone:\n%s", h.plain())
	}
}

// A plugin's panel doesn't dock any more: the bottom bar says panels come
// as floats, and nothing is sent to open one.
func TestPluginPanelSaysFloats(t *testing.T) {
	info := &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{{ID: "tally.panel", Title: "Tally: show panel", Panel: "tally", Plugin: "tally", PluginName: "Tally"}},
		Panels:   tallyInfo.Panels,
	}
	h := startTally(t, info)
	h.srv.take()
	h.m.runPlugin("tally.panel")
	h.srv.none(t, protocol.TypePanel)
	if h.m.dock != "" {
		t.Errorf("docked %q", h.m.dock)
	}
	if !strings.Contains(h.plain(), "Plugin panels open as floats with 1F") {
		t.Errorf("no notice in the bottom bar:\n%s", h.plain())
	}
}

// The rail isn't built until 2I: its key says so.
func TestRailIsAStub(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+b", "R")
	if !strings.Contains(h.plain(), "The rail isn't built yet (2I)") {
		t.Errorf("no stub notice:\n%s", h.plain())
	}
	if w, _ := h.m.tabArea(); w != 129 {
		t.Errorf("the rail key resized the tab to %d", w)
	}
}

// Home and the tab bar's keys open nothing: neither is on screen.
// ctrl+shift+b focuses column 2 now (focus_test.go).
func TestHomeAndTabBarKeysOpenNothing(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+b", "h")
	if h.m.mode != modeTab {
		t.Errorf("prefix h: mode %v, want the tab", h.m.mode)
	}
	h.press("ctrl+b", "b")
	if h.m.mode != modeTab {
		t.Errorf("prefix b: mode %v, want the tab", h.m.mode)
	}
}

// A block's title has its left and right text with padding and edge cells
// between when there's room, goes tight (one space between, no edge cells)
// when there isn't, and drops the right text only when even that won't fit.
func TestEdgeTitle(t *testing.T) {
	m := New(newFake(), Options{Settings: testSettings(t)})
	line := lipgloss.NewStyle()
	for _, c := range []struct {
		w    int
		want string
	}{
		{20, " LEFT ─────── right "}, // normal
		{12, " LEFT right─"},         // tight
		{11, " LEFT right"},          // tight, exactly
		{10, " LEFT ────"},           // too narrow: right goes
	} {
		got := ansi.Strip(m.edgeTitle("LEFT", "right", c.w, line))
		if got != c.want || ansi.StringWidth(got) != c.w {
			t.Errorf("width %d: %q, want %q", c.w, got, c.want)
		}
	}
}
