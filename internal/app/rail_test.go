package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// barColumns is the first n columns of each row of the plain view.
func barColumns(h *harness, n int) []string {
	var out []string
	for _, l := range strings.Split(h.plain(), "\n") {
		r := []rune(l)
		out = append(out, string(r[:min(n, len(r))]))
	}
	return out
}

func cols(t *testing.T, h *harness) int {
	t.Helper()
	return h.srv.last(t, protocol.TypeShow).Shown[0].Cols
}

func TestRailIsFourColumnsWithOneSymbolPerTab(t *testing.T) {
	offScreen(t, "the rail")
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+b", "R")
	if got := cols(t, h); got != 114 {
		t.Fatalf("the tab is %d columns wide beside a rail and inside its frame, want 114", got)
	}
	bar := strings.Join(barColumns(h, 4), "\n")
	if n := strings.Count(bar, "›"); n != 2 {
		t.Errorf("%d shell symbols, want 2:\n%s", n, bar)
	}
	if n := strings.Count(bar, "✳"); n != 1 {
		t.Errorf("%d Claude symbols, want 1:\n%s", n, bar)
	}
	if strings.Contains(bar, "zsh") {
		t.Errorf("a rail has no names:\n%s", bar)
	}
	if w := lipgloss.Width(h.m.tabBar(h.m.barWidth(), 29)); w != 4 {
		t.Errorf("the rail is %d columns wide, want 4", w)
	}
}

func TestRailDrawsARuleOnlyBetweenRepos(t *testing.T) {
	offScreen(t, "the rail")
	tabs := []protocol.TabInfo{
		{ID: "a", Name: "a", Kind: "shell", Repo: "/p/one", Colour: "#7dcfff", Order: 0},
		{ID: "b", Name: "b", Kind: "shell", Repo: "/p/one", Colour: "#7dcfff", Order: 1},
		{ID: "c", Name: "c", Kind: "claude", Repo: "/p/two", Colour: "#e0af68", Order: 2},
	}
	h := start(t, testSettings(t), 120, 30, tabs)
	h.press("ctrl+b", "R")
	rows := barColumns(h, 4)
	// Row 0 is the border; then a, b, rule, c.
	if !strings.Contains(rows[1], "›") || !strings.Contains(rows[2], "›") || strings.Contains(rows[2], "─") {
		t.Errorf("no rule inside a repo:\n%s", strings.Join(rows[:7], "\n"))
	}
	if !strings.Contains(rows[3], "─") {
		t.Errorf("a rule between the repos:\n%s", strings.Join(rows[:7], "\n"))
	}
	if !strings.Contains(rows[4], "✳") {
		t.Errorf("the next repo's tab follows the rule:\n%s", strings.Join(rows[:7], "\n"))
	}
}

func TestRailHighlightsTheFocusedTab(t *testing.T) {
	offScreen(t, "the rail")
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "R")
	rows := h.view()
	// The canvas merges attributes, so look for the accent, the selected background and bold before the symbol.
	if row := rows[1]; !strings.Contains(row, "38;2;169;139;255") || !strings.Contains(row, ";1m›") {
		t.Errorf("the focused tab's symbol isn't bold in the accent colour: %q", row)
	}
	if strings.Contains(rows[3], "38;2;169;139;255") {
		t.Errorf("an unfocused tab is highlighted: %q", rows[3])
	}
}

func TestZoomLeavesNoBarAndRestoresWhichWasShowing(t *testing.T) {
	offScreen(t, "the tab bar")
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+b", "z")
	if got := cols(t, h); got != 118 {
		t.Errorf("zoomed, the tab is %d wide inside its frame, want 118", got)
	}
	for _, sym := range []string{"›", "✳", "claude", "idle"} {
		if strings.Contains(h.plain(), sym) {
			t.Errorf("zoomed view still shows %q:\n%s", sym, h.plain())
		}
	}
	if !strings.HasPrefix(h.plain(), "╭─ 1 · zsh") {
		t.Errorf("zoomed, the frame starts at the window's edge:\n%s", h.plain())
	}
	h.press("ctrl+b", "z")
	if got := cols(t, h); got != 90 {
		t.Errorf("unzoomed with the full bar, the tab is %d wide, want 90", got)
	}

	h.press("ctrl+b", "R")
	h.srv.take()
	h.press("ctrl+b", "z", "ctrl+b", "z")
	shows := 0
	var last protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeShow {
			shows++
			last = m
		}
	}
	if shows != 2 || last.Shown[0].Cols != 114 {
		t.Errorf("zooming twice with a rail: %d shows, last %+v, want 2 and 114 columns", shows, last.Shown)
	}
	if !strings.Contains(strings.Join(barColumns(h, 4), "\n"), "›") {
		t.Errorf("the rail is back:\n%s", h.plain())
	}
}

func TestNarrowWindowsGetARailOrNothing(t *testing.T) {
	offScreen(t, "the rail")
	// Each less the frame's two columns.
	for _, c := range []struct{ w, tab int }{{100, 70}, {99, 93}, {60, 54}, {59, 57}} {
		h := start(t, testSettings(t), c.w, 30, threeTabs)
		if got := cols(t, h); got != c.tab {
			t.Errorf("%d columns: tab %d wide, want %d", c.w, got, c.tab)
		}
	}
	h := start(t, testSettings(t), 80, 30, threeTabs)
	if bar := strings.Join(barColumns(h, 4), "\n"); !strings.Contains(bar, "›") || strings.Contains(bar, "zsh") {
		t.Errorf("80 columns should show a rail:\n%s", h.plain())
	}
}

func TestRailChoiceStaysThroughResizes(t *testing.T) {
	offScreen(t, "the rail")
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "R")
	h.update(tea.WindowSizeMsg{Width: 140, Height: 30})
	if got := cols(t, h); got != 134 {
		t.Errorf("a wide window keeps the rail the user chose: tab %d wide", got)
	}
	h.press("ctrl+b", "R")
	if got := cols(t, h); got != 110 {
		t.Errorf("choosing rail again goes back to the full bar: tab %d wide", got)
	}
}

func TestRailAndZoomSendNothingWhenTheSizeIsTheSame(t *testing.T) {
	h := start(t, testSettings(t), 50, 20, threeTabs) // too narrow for any bar
	h.srv.take()
	h.press("ctrl+b", "R")
	h.srv.none(t, protocol.TypeShow)
	h.press("ctrl+b", "R")
	h.srv.none(t, protocol.TypeShow)
	h.press("ctrl+b", "z")
	h.srv.none(t, protocol.TypeShow)
	h.press("ctrl+b", "z")
	h.srv.none(t, protocol.TypeShow)
	h = start(t, testSettings(t), 80, 20, threeTabs) // a rail already
	h.srv.take()
	h.press("ctrl+b", "R")
	h.srv.none(t, protocol.TypeShow)
}

func TestKeysStillGoToTheTabWhenZoomed(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "z")
	h.srv.take()
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a" || k.Key.Text != "x" {
		t.Errorf("sent %+v", k)
	}
}

func colourSeq(hex string) string {
	var r, g, b int
	fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b)
	return fmt.Sprintf("48;2;%d;%d;%d", r, g, b)
}

func TestFullBarTabsHaveARepoColouredEdge(t *testing.T) {
	offScreen(t, "the tab bar")
	h := start(t, testSettings(t), 120, 30, threeTabs)
	rows := h.view()
	// Each tab is two rows below the border; its first column after the bar's border is the edge, a thin bar in the repo colour.
	for i, want := range []string{"#7dcfff", "#e0af68", "#9ece6a"} {
		for _, row := range rows[1+2*i : 3+2*i] {
			if !strings.Contains(row, strings.Replace(colourSeq(want), "48;", "38;", 1)) {
				t.Errorf("tab %d: no %s edge in %q", i+1, want, row)
			}
		}
	}
	if edge := string([]rune(ansi.Strip(rows[1]))[1:2]); edge != "▎" {
		t.Errorf("the edge is one column of a thin bar: %q", edge)
	}
}

func TestTabBorderTakesTheActiveRepoColour(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.m.shell.focus = BlockList // while the terminal has focus its border is blue; no key can move it here, terminal-only
	fg := strings.Replace(colourSeq("#7dcfff"), "48;", "38;", 1)
	if !strings.Contains(h.view()[0], fg) {
		t.Errorf("the frame beside the terminal isn't in the focused tab's repo colour")
	}
	h.press("ctrl+b", "2")
	fg = strings.Replace(colourSeq("#e0af68"), "48;", "38;", 1)
	if !strings.Contains(h.view()[0], fg) {
		t.Errorf("after moving to tab 2 the frame should take its repo colour")
	}
}

func TestRailScrollsToTheSelection(t *testing.T) {
	offScreen(t, "the rail")
	var tabs []protocol.TabInfo
	for i := range 20 {
		tabs = append(tabs, protocol.TabInfo{ID: fmt.Sprintf("t%d", i), Name: "x", Kind: "shell", Repo: "/p", Colour: "#7dcfff", Order: i})
	}
	tabs[19].Kind = "claude"
	h := start(t, testSettings(t), 120, testWinH, tabs)
	h.press("ctrl+b", "R", "ctrl+b", "9")
	h.press("ctrl+b", "b", "G")
	if !strings.Contains(strings.Join(barColumns(h, 4), "\n"), "✳") {
		t.Errorf("the selected last tab scrolls into view:\n%s", h.plain())
	}
}

func TestRailSymbolsAreOneCellWide(t *testing.T) {
	m := New(newFake(), Options{})
	for _, tab := range []protocol.TabInfo{
		{Kind: "shell"}, {Kind: "claude"}, {Kind: "command"},
		{Kind: "claude", State: "needs_you"}, {Kind: "claude", State: "working"},
		{Kind: "claude", State: "done"}, {Kind: "claude", Look: "stuck"},
	} {
		if sym, _ := m.railSymbol(tab); ansi.StringWidth(sym) != 1 {
			t.Errorf("%s %s%s symbol %q is %d cells wide", tab.Kind, tab.State, tab.Look, sym, ansi.StringWidth(sym))
		}
	}
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "R")
	for i, row := range strings.Split(h.m.tabBar(4, 29), "\n") {
		if w := ansi.StringWidth(row); w != 4 {
			t.Errorf("rail row %d is %d wide", i, w)
		}
	}
}

func TestFullBarRowsStayTheSameWidthWithWideNames(t *testing.T) {
	tabs := []protocol.TabInfo{
		{ID: "a", Name: "日本語のとても長いタブの名前です", Kind: "shell", Cwd: "/home/me/日本語のフォルダ/さらに深い", Repo: "/p", Colour: "#7dcfff", Running: true, Order: 0},
		{ID: "b", Name: "x", Kind: "claude", Order: 1},
	}
	h := start(t, testSettings(t), 120, 30, tabs)
	for i, row := range strings.Split(h.m.tabBar(28, 29), "\n") {
		if w := ansi.StringWidth(row); w != 28 {
			t.Errorf("row %d is %d wide: %q", i, w, ansi.Strip(row))
		}
	}
	if edge := string([]rune(ansi.Strip(strings.Split(h.m.tabBar(28, 29), "\n")[1]))[1:2]); edge != "▎" {
		t.Errorf("edge %q", edge)
	}
}

func TestTabBarWidthSetting(t *testing.T) {
	offScreen(t, "the tab bar")
	s := testSettings(t)
	s.TabBarWidth = 40
	h := start(t, s, 140, 30, threeTabs)
	if got := h.m.barWidth(); got != 40 {
		t.Fatalf("the bar is %d columns wide, want 40", got)
	}
	if x, _ := h.m.tabOrigin(); x != 41 {
		t.Errorf("the tab's origin is %d, want 41", x)
	}
	if got := cols(t, h); got != 98 {
		t.Errorf("the tab is %d columns wide, want 98", got)
	}
	// A wide bar in a narrow window gives way to the rail.
	s.TabBarWidth = 60
	h = start(t, s, 110, 30, threeTabs)
	if got := h.m.barWidth(); got != 4 {
		t.Errorf("60 wide in 110 columns gave %d, want the 4-column rail", got)
	}
	// A model built without the setting gets the default.
	s.TabBarWidth = 0
	h = start(t, s, 140, 30, threeTabs)
	if got := h.m.barWidth(); got != 28 {
		t.Errorf("unset width gave %d, want 28", got)
	}
}

// At the top level the rail has one row per project, after the harness's.
func TestRailProjectRows(t *testing.T) {
	offScreen(t, "the rail")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+b", "R")
	want := []string{" ⌂", " ✳", " ▸", " ▸", "▎›"}
	if rows := barText(h); !slices.Equal(rows[:5], want) {
		t.Fatalf("rail rows %q, want %q", rows[:5], want)
	}
}

// Inside a project the Back row is above the heading's symbol.
func TestRailBackRow(t *testing.T) {
	offScreen(t, "the rail")
	h := treeWindow(t, Options{}, "sd-616", "main", treeTabs)
	h.press("ctrl+b", "R")
	if rows := barText(h); rows[0] != " ‹" || rows[1] != " ◆" {
		t.Fatalf("rail rows %q, want the Back row then the heading", rows[:2])
	}
}

// A project's symbol is in the needs-you colour while something in it
// waits on A, its row on the purple background when a tab in it is purple,
// and on the selected one when picked.
func TestRailProjectRowColours(t *testing.T) {
	offScreen(t, "the rail")
	th := theme.Default()
	tabs := slices.Clone(treeTabs)
	tabs[6].Look = "question" // other, in SD-700
	h := treeWindow(t, Options{}, "", "loose", tabs)
	h.press("ctrl+b", "R")
	buf := screenOfView(h)
	wantCell(t, buf, "SD-616 (a tab needs A)", 2, 3, th.NeedsYou, th.Surface)
	wantCell(t, buf, "SD-700 (a purple tab)", 1, 4, nil, th.LookBackground)
	h.press("ctrl+shift+b", "home", "j")
	wantCell(t, screenOfView(h), "the picked project", 2, 3, nil, th.Selected)
}

// The rail scrolls to the project row picked, as it does to a tab.
func TestRailScrollsToProjectRow(t *testing.T) {
	offScreen(t, "the rail")
	projects := slices.Clone(treeProjects)
	for i := 3; i <= 7; i++ {
		projects = append(projects, protocol.ProjectInfo{ID: fmt.Sprintf("p%d", i), Name: fmt.Sprintf("Extra %d", i)})
	}
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 8, nil)
	h.m.openOn = "loose"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: projects, Project: ""})
	h.press("ctrl+b", "R", "ctrl+shift+b", "home", "j", "j", "j", "j", "j", "j", "j")
	if h.m.barPick.project != "p7" {
		t.Fatalf("picked %+v, want the last project's row", h.m.barPick)
	}
	th := theme.Default()
	buf := screenOfView(h)
	found := false
	for y := range 8 {
		if c := buf.CellAt(2, y); c != nil && c.Content == "▸" && sameColour(c.Style.Bg, th.Selected) {
			found = true
		}
	}
	if !found {
		t.Fatalf("the picked project's row isn't in view:\n%s", strings.Join(barText(h), "\n"))
	}
}
