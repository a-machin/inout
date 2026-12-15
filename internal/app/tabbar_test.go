package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
	uv "github.com/charmbracelet/ultraviolet"
)

func TestAppNameShowsAtTheStripsRightEndOnlyWhenItFits(t *testing.T) {
	for _, tc := range []struct {
		w    int
		want bool
	}{{120, true}, {80, true}, {68, true}, {67, false}, {60, false}, {40, false}} {
		h := start(t, testSettings(t), tc.w, 30, lookTabs)
		h.press("ctrl+alt+p")
		if h.m.mode != modePalette {
			t.Fatalf("mode %v, want the palette", h.m.mode)
		}
		lines := strings.Split(h.plain(), "\n")
		last := lines[len(lines)-1]
		if got := strings.Contains(last, "InOut Term"); got != tc.want {
			t.Errorf("width %d: app name shown %v, want %v: %q", tc.w, got, tc.want, last)
		}
		if tc.want && !strings.HasSuffix(last, "InOut Term") {
			t.Errorf("width %d: the app name isn't at the right end: %q", tc.w, last)
		}
		if !strings.HasPrefix(last, "Palette  ctrl+j/k move") || strings.Contains(last, "…") && !tc.want && tc.w >= 60 {
			t.Errorf("width %d: the strip's own keys were cut: %q", tc.w, last)
		}
	}
}

func TestAppNameIsLeftOutWhenTheKeysFillTheStrip(t *testing.T) {
	h := lookHarness(t)
	h.m.notice = strings.Repeat("a notice that fills the bar ", 4)
	lines := strings.Split(h.plain(), "\n")
	if strings.Contains(lines[len(lines)-1], "InOut Term") {
		t.Errorf("the app name was squeezed in beside a full strip: %q", lines[len(lines)-1])
	}
}

func TestTabBarHasNoTitleRowAndTabNumbersAlign(t *testing.T) {
	offScreen(t, "the tab bar")
	var tabs []protocol.TabInfo
	for i := 0; i < 12; i++ {
		tabs = append(tabs, protocol.TabInfo{ID: fmt.Sprintf("t%d", i), Name: fmt.Sprintf("name%d", i+1), Kind: "shell", Repo: "/p", Colour: "#ff7eb6", Order: i})
	}
	h := start(t, testSettings(t), 120, 40, tabs)
	lines := strings.Split(h.plain(), "\n")
	if !strings.Contains(lines[1], "name1") {
		t.Fatalf("the first tab isn't on the first row inside the border: %q", lines[1])
	}
	col := func(name string) int {
		for _, l := range lines {
			if i := strings.Index(l, name); i >= 0 && i < 20 {
				return ansi.StringWidth(l[:i])
			}
		}
		t.Fatalf("%s isn't on screen", name)
		return 0
	}
	one, ten, twelve := col("name1 "), col("name10"), col("name12")
	if one != ten || one != twelve {
		t.Errorf("names start at columns %d (1), %d (10), %d (12), want the same", one, ten, twelve)
	}
	if !strings.Contains(lines[1], "▎  1  name1") && !strings.Contains(lines[1], "▎  1  ") {
		t.Errorf("a single digit isn't right-aligned in the number column: %q", lines[1])
	}
}

func TestTabBarQLeavesAndHLMoveWithVim(t *testing.T) {
	offScreen(t, "the tab bar")
	h := start(t, testSettings(t), 120, 32, threeTabs)
	h.press("ctrl+shift+b", "q")
	if h.m.mode != modeTab {
		t.Fatalf("q: mode %v, want the tab", h.m.mode)
	}
	h.press("ctrl+shift+b", "home", "l")
	if h.m.barSel != 1 {
		t.Fatalf("l: highlight %d, want 1", h.m.barSel)
	}
	h.press("h")
	if h.m.barSel != 0 {
		t.Fatalf("h: highlight %d, want 0", h.m.barSel)
	}
	h.press("l", "L")
	if mv := h.srv.last(t, protocol.TypeMove); mv.Tab != "b" || mv.To != 2 {
		t.Fatalf("L moves the selected tab later: %+v", mv)
	}
	h.press("H")
	if mv := h.srv.last(t, protocol.TypeMove); mv.Tab != "b" || mv.To != 0 {
		t.Fatalf("H moves the selected tab earlier: %+v", mv)
	}
}

func TestTabBarHLIgnoredWithVimOffButQLeaves(t *testing.T) {
	offScreen(t, "the tab bar")
	s := testSettings(t)
	s.Vim = false
	h := start(t, s, 120, 32, threeTabs)
	h.press("ctrl+shift+b", "home", "l", "h", "L", "H")
	if h.m.mode != modeTabBar || h.m.barSel != 0 {
		t.Fatalf("mode %v, highlight %d; want the bar, 0", h.m.mode, h.m.barSel)
	}
	h.srv.none(t, protocol.TypeMove)
	h.press("q")
	if h.m.mode != modeTab {
		t.Fatalf("q: mode %v, want the tab", h.m.mode)
	}
}

// treeTabs is every tab in a bar, in the tree order the server sends: the
// top level's (the harness first), then SD-616's (its main agent, 1B1
// under it with a shell under that, and 1C1), then a tab in SD-700.
var treeTabs = []protocol.TabInfo{
	{ID: "h", Name: "harness", Kind: "claude", Cwd: "/home/me", Role: "harness", RoleLabel: "Harness", Order: 0},
	{ID: "loose", Name: "zsh", Kind: "shell", Cwd: "/home/me", Order: 1},
	{ID: "main", Name: "main SD-616", Kind: "claude", Cwd: "/home/me/inout", Repo: "/home/me/inout", Colour: "#ff7eb6",
		ProjectID: "sd-616", Role: "planner", RoleLabel: "Planner", Key: "main", State: "done", Order: 2},
	{ID: "1b1", Name: "1B1 Expired sign-in", Kind: "claude", Cwd: "/home/me/inout-1b", Repo: "/home/me/inout", Colour: "#ff7eb6",
		ProjectID: "sd-616", Role: "builder", RoleLabel: "Builder", RoleLine: "Builder: Opus, all tools", Key: "1B1", Title: "Expired sign-in",
		Parent: "main", Depth: 1, State: "working", Order: 3},
	{ID: "sh", Name: "zsh", Kind: "shell", Cwd: "/home/me/inout-1b", Repo: "/home/me/inout", Colour: "#ff7eb6",
		ProjectID: "sd-616", Parent: "1b1", Depth: 2, Order: 4},
	{ID: "1c1", Name: "1C1 Session policy", Kind: "claude", Cwd: "/home/me/inout-1c", Repo: "/home/me/inout", Colour: "#ff7eb6",
		ProjectID: "sd-616", Role: "builder", RoleLabel: "Builder", Key: "1C1", Title: "Session policy",
		Parent: "main", Depth: 1, State: "needs_you", Order: 5},
	{ID: "other", Name: "SD-700 main", Kind: "claude", Cwd: "/home/me", ProjectID: "sd-700", Role: "planner", RoleLabel: "Planner", Key: "main", Order: 6},
}

var treeProjects = []protocol.ProjectInfo{
	{ID: "sd-616", Name: "SD-616", Main: "main", Waiting: 1},
	{ID: "sd-700", Name: "SD-700", Main: "other"},
}

// treeWindow is a 120×30 window in project ("" the top level) with
// treeTabs, on tab on.
func treeWindow(t *testing.T, o Options, project, on string, tabs []protocol.TabInfo) *harness {
	t.Helper()
	if o.Settings.TabBarWidth == 0 {
		o.Settings = testSettings(t)
	}
	h := startWith(t, o, 120, 30, nil)
	h.m.openOn = on // as the window opening on a tab that needs A does
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: treeProjects, Project: project})
	harnessAsTab(h, on)
	if h.m.focused != on {
		t.Fatalf("on %q, want %q", h.m.focused, on)
	}
	return h
}

// barText is the bar's rows as plain text, inside its border.
func barText(h *harness) []string {
	var out []string
	w := h.m.barWidth()
	for _, l := range strings.Split(h.plain(), "\n")[1 : h.m.bodyRows()-1] {
		out = append(out, strings.TrimRight(ansi.Cut(l, 1, w-1), " "))
	}
	return out
}

func TestTabBarProjectTree(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "sd-616", "1b1", treeTabs)
	golden(t, h, "tree-project")
	// Wider, so nothing is cut.
	s := testSettings(t)
	s.TabBarWidth = 42
	bar := barText(treeWindow(t, Options{Settings: s}, "sd-616", "1b1", treeTabs))
	want := []string{
		" ‹ Back to top level",
		" SD-616",
		" PROJECT",
		"▎     main SD-616               Planner",
		"▎     ✓ done",
		"",
		" TABS",
		"▎ 1 ▾ 1B1 Expired sign-in       Builder",
		"▎     ◌ working",
		"▎ 3     zsh",
		"▎       idle · ~/inout-1b",
		"▎ 2   1C1 Session policy        Builder",
		"▎     ● needs you",
	}
	for i, w := range want {
		if bar[i] != w {
			t.Errorf("bar row %d is %q, want %q", i, bar[i], w)
		}
	}
	for _, gone := range []string{"harness", "SD-700"} {
		if strings.Contains(strings.Join(bar, "\n"), gone) {
			t.Errorf("the bar shows %q from outside SD-616", gone)
		}
	}
	// The numbers are column 2's: sessions only, those working or waiting
	// on A first, so 1C1 (waiting) is 2 though the bar draws it last.
	h.press("ctrl+b", "2")
	wantWindowSide(t, h, "1c1")
}

func TestTabBarTopLevel(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	golden(t, h, "tree-top-level")
	bar := barText(h)
	if bar[0] != " Top level" || !strings.HasPrefix(bar[1], "▎     harness") || !strings.HasSuffix(bar[1], "Harness") {
		t.Fatalf("bar:\n%s", strings.Join(bar, "\n"))
	}
	// Each project is one row after the harness, its tab count under it,
	// and what waits on A at the right. Neither is numbered: column 2
	// numbers sessions only.
	if !strings.HasPrefix(bar[3], "    ▸ SD-616") || !strings.HasSuffix(bar[3], "● 1") {
		t.Errorf("the SD-616 row is %q", bar[3])
	}
	if !strings.Contains(bar[4], "4 tabs") {
		t.Errorf("the SD-616 row's detail is %q", bar[4])
	}
	// A project's name starts in the column a tab's does, and its count
	// under it.
	col := func(row, text string) int { return len([]rune(row[:strings.Index(row, text)])) }
	if a, b := col(bar[3], "SD-616"), col(bar[1], "harness"); a != b {
		t.Errorf("SD-616 starts in column %d, harness in %d", a, b)
	}
	if a, b := col(bar[4], "4 tabs"), col(bar[3], "SD-616"); a != b {
		t.Errorf("4 tabs starts in column %d, SD-616 in %d", a, b)
	}
	if !strings.Contains(bar[5], "▸ SD-700") || strings.Contains(bar[5], "●") || !strings.Contains(bar[6], "1 tab") {
		t.Errorf("the SD-700 rows are %q, %q", bar[5], bar[6])
	}
	if !strings.HasPrefix(bar[7], "▎ 1   zsh") {
		t.Errorf("the loose tab after the projects is %q", bar[7])
	}
	if bar[9] != "" {
		t.Errorf("a third tab at the top level: %q", bar[9])
	}
}

// With fold arrows in the bar (a top-level tab has tabs under it) a
// project's name still starts where a tab's does.
func TestTabBarProjectNameLinesUpWithFoldArrows(t *testing.T) {
	offScreen(t, "the tab bar")
	tabs := slices.Clone(treeTabs)
	tabs = append(tabs, protocol.TabInfo{ID: "child", Name: "child", Kind: "shell", Cwd: "/home/me", Parent: "loose", Depth: 1, Order: 7})
	h := treeWindow(t, Options{}, "", "loose", tabs)
	if h.m.foldRoom() == 0 {
		t.Fatal("no fold arrows in the bar")
	}
	bar := barText(h)
	col := func(row, text string) int { return len([]rune(row[:strings.Index(row, text)])) }
	if a, b := col(bar[3], "SD-616"), col(bar[1], "harness"); a != b {
		t.Errorf("SD-616 starts in column %d, harness in %d:\n%s", a, b, strings.Join(bar, "\n"))
	}
	if a, b := col(bar[4], "4 tabs"), col(bar[3], "SD-616"); a != b {
		t.Errorf("4 tabs starts in column %d, SD-616 in %d", a, b)
	}
}

func TestTabBarFolded(t *testing.T) {
	offScreen(t, "the tab bar")
	state := filepath.Join(t.TempDir(), "app.json")
	s := testSettings(t)
	s.Vim = true // for za
	h := treeWindow(t, Options{AppState: state, Settings: s}, "sd-616", "1c1", treeTabs)
	h.press("ctrl+shift+b", "home", "j", "j") // past Back and main to 1B1
	h.press("-")
	golden(t, h, "tree-folded")
	bar := barText(h)
	if !strings.HasPrefix(bar[7], "▎▶1 ▸ 1B1 Expired sign-") || !strings.HasPrefix(bar[9], "▎ 2   1C1") {
		t.Fatalf("1B1 folded:\n%s", strings.Join(bar, "\n"))
	}
	// Moving down skips the shell under 1B1.
	h.press("j")
	if h.m.barSel != 3 {
		t.Fatalf("j from folded 1B1 highlights %d, want 3 (1C1)", h.m.barSel)
	}
	// The fold is saved, and a new window starts with it.
	if saved := loadAppState(state); !slices.Equal(saved.Folded, []string{"1b1"}) {
		t.Fatalf("app.json folds %v", saved.Folded)
	}
	h2 := treeWindow(t, Options{AppState: state}, "sd-616", "main", treeTabs)
	if bar := barText(h2); !strings.Contains(bar[7], "▸ 1B1") {
		t.Fatalf("a new window doesn't start folded:\n%s", strings.Join(bar, "\n"))
	}
	// On the shell under the fold, the bar highlights 1B1.
	h2.server(protocol.Message{Type: protocol.TypeScreen, Tab: "sh", Focused: "sh"})
	if h2.m.focused != "sh" || h2.m.barSelection() != 1 {
		t.Fatalf("on %q, the bar highlights %d; want sh, 1 (1B1)", h2.m.focused, h2.m.barSelection())
	}

	// + unfolds, and za folds and unfolds again with vim.
	h.press("k", "+")
	if strings.Contains(barText(h)[7], foldShut) {
		t.Fatal("+ didn't unfold")
	}
	h.press("z", "a")
	if !strings.Contains(barText(h)[7], foldShut) {
		t.Fatal("za didn't fold")
	}
	h.press("z", "a")
	if strings.Contains(barText(h)[7], foldShut) {
		t.Fatal("za didn't unfold")
	}
	// A tab with nothing under it doesn't fold.
	h.press("j", "j", "-")
	if len(h.m.folded) != 0 {
		t.Fatalf("folded %v", h.m.folded)
	}

	// A click on the arrow folds; on the name it goes to the tab.
	h.press("esc")
	x := 1 + h.m.foldArrowCol(1)
	y := barRowY(1) + 5 // under the Back row, the heading, PROJECT, the break and TABS
	if got := ansi.Cut(strings.Split(h.plain(), "\n")[y], x, x+1); got != foldOpen {
		t.Fatalf("no arrow at %d: %q", x, got)
	}
	h.clicked(x, y)
	if !h.m.folded["1b1"] || h.m.focused != "1c1" {
		t.Fatalf("click on the arrow: folded %v, on %q", h.m.folded, h.m.focused)
	}
	h.clicked(x, y)
	if h.m.folded["1b1"] {
		t.Fatal("a second click didn't unfold")
	}
}

// Review Focus 2: a tab whose parent closed comes at its project's root
// (the server gives it depth 0, after the main agent's tree) and is drawn
// there, not lost.
func TestTabBarOrphanAtRoot(t *testing.T) {
	offScreen(t, "the tab bar")
	tabs := slices.Clone(treeTabs)
	tabs = slices.Insert(tabs, 6, protocol.TabInfo{ID: "orphan", Name: "1D1 Left behind", Kind: "claude", Cwd: "/home/me/inout", Repo: "/home/me/inout",
		Colour: "#ff7eb6", ProjectID: "sd-616", Role: "builder", RoleLabel: "Builder", Key: "1D1", Parent: "closed-long-ago", Depth: 0, Order: 7})
	h := treeWindow(t, Options{}, "sd-616", "orphan", tabs)
	golden(t, h, "tree-orphan")
	bar := barText(h)
	if !strings.HasPrefix(bar[13], "▎ 4   1D1 Left behind") {
		t.Fatalf("the orphan isn't at the root after the tree:\n%s", strings.Join(bar, "\n"))
	}
	// Folding 1B1 (the main agent shows alone, so it has nothing to fold)
	// leaves the orphan showing.
	h.press("ctrl+shift+b", "home", "j", "j", "-")
	bar = barText(h)
	if !strings.HasPrefix(bar[11], "▎ 4   1D1 Left behind") {
		t.Fatalf("folding 1B1 hid the orphan:\n%s", strings.Join(bar, "\n"))
	}
}

func TestRailShowsTree(t *testing.T) {
	offScreen(t, "the rail")
	h := treeWindow(t, Options{}, "sd-616", "1b1", treeTabs)
	h.press("ctrl+b", "R")
	golden(t, h, "tree-rail")
	// The break between the main agent and the Tabs section is an empty row.
	want := []string{" ‹", " ◆", " ✓", "", "▎◌", " ›", " ●", ""}
	if rows := barText(h); !slices.Equal(rows[:8], want) {
		t.Fatalf("rail rows %q, want %q", rows[:8], want)
	}
	// Folded and highlighted, 1B1 keeps the highlight's mark; the shell
	// under it goes.
	h.press("ctrl+shift+b", "home", "j", "j", "-", "esc")
	if rows := barText(h); !slices.Equal(rows[:7], []string{" ‹", " ◆", " ✓", "", "▎◌", " ●", ""}) {
		t.Fatalf("rail rows %q with 1B1 folded", rows[:7])
	}
	// Folded and not highlighted, it has ▸.
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "main", Focused: "main"})
	if rows := barText(h); !slices.Equal(rows[:6], []string{" ‹", " ◆", "▎✓", "", "▸◌", " ●"}) {
		t.Fatalf("rail rows %q on main with 1B1 folded", rows[:6])
	}
}

// The forum, once a project has one, comes first under the heading, as
// the server's tree order puts it, and keeps its place.
func TestTabBarForumPinnedFirst(t *testing.T) {
	offScreen(t, "the tab bar")
	forum := protocol.TabInfo{ID: "forum", Name: "Forum", Kind: "forum", ProjectID: "sd-616", Parent: "main", Order: 8}
	tabs := slices.Concat(treeTabs[:2], []protocol.TabInfo{forum}, treeTabs[2:])
	h := treeWindow(t, Options{}, "sd-616", "main", tabs)
	bar := barText(h)
	if !strings.HasPrefix(bar[3], "▎     Forum") || !strings.Contains(bar[3], "Forum") || strings.Contains(bar[3], "▾") {
		t.Fatalf("the forum isn't first at the root:\n%s", strings.Join(bar, "\n"))
	}
	if !strings.Contains(bar[5], "main SD-616") {
		t.Fatalf("main isn't after the forum:\n%s", strings.Join(bar, "\n"))
	}
	// Neither moves, nor takes another's place.
	h.press("ctrl+shift+b", "home", "j", "J", "j", "K", "J")
	h.srv.none(t, protocol.TypeMove)
}

// K and J move a tab past its neighbour under the same parent, which the
// server places by every tab's order, across projects.
func TestTabBarMovesAmongSiblings(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "sd-616", "1c1", treeTabs)
	h.press("ctrl+shift+b", "K")
	if mv := h.srv.last(t, protocol.TypeMove); mv.Tab != "1c1" || mv.To != 3 {
		t.Fatalf("K on 1C1 sent %+v, want it to 1B1's place (3)", mv)
	}
	h.press("J")
	h.srv.none(t, protocol.TypeMove) // the last under main
	h.press("k", "J")                // the shell under 1B1 has no sibling
	h.srv.none(t, protocol.TypeMove)
	h.press("k", "J")
	if mv := h.srv.last(t, protocol.TypeMove); mv.Tab != "1b1" || mv.To != 5 {
		t.Fatalf("J on 1B1 sent %+v, want it to 1C1's place (5)", mv)
	}
}

// The server moving the window to a tab in another project (going to what
// needs A) takes it there: the bar becomes that project's.
func TestTabBarFollowsTheWindowsProject(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "sd-616", "main", treeTabs)
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "other", Focused: "other"})
	if h.m.focused != "other" {
		t.Fatalf("on %q, want other", h.m.focused)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: treeProjects, Project: "sd-700"})
	bar := barText(h)
	if bar[1] != " SD-700" || !strings.HasPrefix(bar[2], "▎    SD-700 main") || bar[4] != "" {
		t.Fatalf("bar:\n%s", strings.Join(bar, "\n"))
	}
}

func TestTabPopupDescribesTheRole(t *testing.T) {
	h := treeWindow(t, Options{}, "sd-616", "1b1", treeTabs)
	h.press("ctrl+shift+b")
	lines := h.m.tabPopupLines(h.m.tabs[1], 1)
	if !slices.Contains(lines, "Builder: Opus, all tools") {
		t.Errorf("popup lines %q lack the role", lines)
	}
	if last := lines[len(lines)-1]; !strings.Contains(last, "-/+ fold") {
		t.Errorf("popup keys %q lack folding", last)
	}
	if lines := h.m.tabPopupLines(h.m.tabs[3], 3); !slices.Contains(lines, "Started as Builder") {
		t.Errorf("a role without its line: %q", lines)
	}
}

// Dragging a tab onto one that isn't under the same parent, or onto a
// pinned tab, shows no landing place and moves nothing: a move only
// changes the order, so the tab wouldn't land there.
func TestTabBarDropsOnlyAmongSiblings(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "sd-616", "main", treeTabs)
	for _, tc := range []struct {
		onto int // the bar tab dropped on
		want string
	}{{2, ""}, {0, ""}, {1, "1b1"}} {
		// Under the Back row and the heading, PROJECT, and from tab 1 the
		// break and TABS.
		y := func(i int) int { return barRowY(i) + 3 + 2*min(i, 1) }
		h.update(click(8, y(3))) // 1C1
		h.update(drag(8, y(tc.onto)))
		if _, _, dropping := h.m.dropAt(); dropping != (tc.want != "") {
			t.Errorf("onto %d: drop line shown %v", tc.onto, dropping)
		}
		h.update(release(8, y(tc.onto)))
		if tc.want == "" {
			h.srv.none(t, protocol.TypeMove)
			continue
		}
		if mv := h.srv.last(t, protocol.TypeMove); mv.Tab != "1c1" || mv.To != 3 {
			t.Errorf("onto %d sent %+v, want 1c1 to 3", tc.onto, mv)
		}
	}
	// At the top level nothing takes the harness's place.
	top := treeWindow(t, Options{}, "", "loose", treeTabs)
	top.press("ctrl+shift+b", "K")
	top.srv.none(t, protocol.TypeMove)
}

// Next, previous and go-to-number landing on a tab under a fold unfold
// what it is under, so the bar highlights the tab itself.
func TestTabBarMovingIntoAFoldUnfoldsIt(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "sd-616", "1b1", treeTabs)
	h.press("ctrl+shift+b", "-", "esc")
	if !h.m.folded["1b1"] {
		t.Fatal("1B1 didn't fold")
	}
	h.press("ctrl+shift+n", "ctrl+shift+n") // 1C1 (waiting), then the shell under 1B1
	if h.m.focused != "sh" || h.m.folded["1b1"] || h.m.barSelection() != 2 {
		t.Fatalf("on %q, folded %v, highlight %d; want sh, unfolded, 2", h.m.focused, h.m.folded, h.m.barSelection())
	}
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "main", Focused: "main"})
	h.press("ctrl+shift+b", "home", "j", "j", "-", "esc", "ctrl+b", "3")
	if h.m.focused != "sh" || h.m.folded["1b1"] {
		t.Fatalf("go-to-number 3: on %q, folded %v", h.m.focused, h.m.folded)
	}
	// The server moving the window there for another reason leaves the fold.
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "main", Focused: "main"})
	h.press("ctrl+shift+b", "home", "j", "j", "-", "esc")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "sh", Focused: "sh"})
	if !h.m.folded["1b1"] {
		t.Fatal("a goto unfolded 1B1")
	}
}

// A save before the server has listed any tab keeps the folds saved.
func TestFoldsKeptBeforeTabsArrive(t *testing.T) {
	state := filepath.Join(t.TempDir(), "app.json")
	if err := saveAppState(state, appState{Folded: []string{"1b1", "x"}}); err != nil {
		t.Fatal(err)
	}
	s := testSettings(t)
	m := New(newFake(), Options{Settings: s, AppState: state})
	m.rememberDock()
	if got := loadAppState(state).Folded; !slices.Equal(got, []string{"1b1", "x"}) {
		t.Fatalf("folds %v after an early save", got)
	}
}

// However deep a tab is, a narrow bar keeps room for its name.
func TestTabBarIndentLeavesRoomForTheName(t *testing.T) {
	offScreen(t, "the tab bar")
	var tabs []protocol.TabInfo
	for d := range 12 {
		tabs = append(tabs, protocol.TabInfo{ID: fmt.Sprintf("t%d", d), Name: fmt.Sprintf("name%d", d), Kind: "shell",
			ProjectID: "sd-616", Depth: d, Order: d})
	}
	s := testSettings(t)
	s.TabBarWidth = 28
	h := treeWindow(t, Options{Settings: s}, "sd-616", "t0", tabs)
	for d, row := range barText(h)[2:] { // under the Back row and the heading
		if d%2 == 1 || d/2 >= 12 {
			continue
		}
		name := fmt.Sprintf("name%d", d/2)
		if !strings.Contains(row, name[:min(len(name), 6)]) {
			t.Errorf("depth %d: %q has no room for its name", d/2, row)
		}
	}
}

// A plugin's label is drawn at the right end of the tab's first row, before
// the badges, in its style's colour; the rail leaves it out.
func TestTabBarDrawsLabelBeforeBadges(t *testing.T) {
	offScreen(t, "the tab bar")
	h := badgeHarness(t)
	tabs := slices.Clone(h.m.tabs)
	tabs[1].Decorations = []protocol.Decoration{
		{Plugin: "decisions", Slot: "tab.badge", Text: "◆ 2", Style: "needs-you"},
		{Plugin: "notes", Slot: "tab.label", Text: "✎ review-and-more", Style: "accent"},
	}
	tabs[2].Decorations = []protocol.Decoration{{Plugin: "notes", Slot: "tab.label", Text: "parked", Style: "muted"}}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	row := func(name string) string {
		for _, l := range strings.Split(h.plain(), "\n") {
			if strings.Contains(l, name) {
				return l
			}
		}
		t.Fatalf("no row with %q", name)
		return ""
	}
	bar := func(l string) string { return strings.TrimRight(strings.SplitN(l, "│", 3)[1], " ") }
	if r := bar(row("🐝 ring")); !strings.HasSuffix(r, " ✎ review ◆ 2") {
		t.Fatalf("row %q", r)
	}
	if r := bar(row("zsh")); !strings.HasSuffix(r, " parked") || ansi.StringWidth(r) != 26 {
		t.Fatalf("row %q", r)
	}
	x, y := at(t, h, "✎ review")
	wantCell(t, screenOfView(h), "the label", x, y, theme.Default().Accent, nil)

	h.press("ctrl+b", "R")
	if strings.Contains(h.plain(), "review") || strings.Contains(h.plain(), "parked") {
		t.Fatalf("the rail shows a label:\n%s", h.plain())
	}
	if sym, _ := h.m.railSymbol(h.m.tabs[2]); sym != "›" {
		t.Fatalf("a shell with only a label has the rail symbol %q", sym)
	}
}

func TestTabBarBackRowInProject(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "sd-616", "main", treeTabs)
	bar := barText(h)
	if bar[0] != " ‹ Back to top level" || bar[1] != " SD-616" || bar[2] != " PROJECT" || !strings.Contains(bar[3], "main SD-616") {
		t.Fatalf("bar:\n%s", strings.Join(bar, "\n"))
	}
	golden(t, h, "tree-back")
}

// sentShows is the show messages sent since the last take, failing on a
// project switch.
func sentShows(t *testing.T, h *harness) []protocol.Message {
	t.Helper()
	var out []protocol.Message
	for _, m := range h.srv.take() {
		switch m.Type {
		case protocol.TypeProject:
			t.Fatalf("a project switch was sent: %+v", m)
		case protocol.TypeShow:
			out = append(out, m)
		}
	}
	return out
}

// Enter on Back goes out to the top level, as clicking it does: the bar
// stays open on the top level with the project left highlighted.
func TestTabBarEnterOnBackGoesOut(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "sd-616", "main", treeTabs)
	h.srv.take()
	h.press("ctrl+shift+b", "home", "enter")
	if p := h.srv.last(t, protocol.TypeProject); p.Project != "" {
		t.Fatalf("enter on Back sent %+v; want the top level", p)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: h.m.projects, Project: "", Focused: "h"})
	if bar := barText(h); bar[0] != " Top level" || h.m.barPick.project != "sd-616" {
		t.Fatalf("picked %+v, bar after Back:\n%s", h.m.barPick, strings.Join(bar, "\n"))
	}
	if h.m.mode != modeTabBar || h.m.homeShown() {
		t.Fatalf("mode %v, home %v; want still in the bar, Home shut", h.m.mode, h.m.homeShown())
	}
}

// Esc after peeking into a project ends the peek: the bar is back on the
// window's own list.
func TestTabBarEscEndsBrowse(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+shift+b", "home", "j", "enter")
	if !h.m.browsing {
		t.Fatal("enter on SD-616 didn't peek into it")
	}
	h.press("esc", "ctrl+shift+b")
	if bar := barText(h); bar[0] != " Top level" {
		t.Fatalf("bar after esc:\n%s", strings.Join(bar, "\n"))
	}
	if h.m.browsing || h.m.focused != "loose" {
		t.Fatalf("browsing %v on %q; want not browsing, on loose", h.m.browsing, h.m.focused)
	}
}

func TestTabBarBrowsedTabGoesThere(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+shift+b")
	h.m.browseTo("sd-616")
	if !h.m.barPick.back {
		t.Fatal("browsing into a project doesn't start on the Back row")
	}
	h.press("j", "j", "enter")
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "1b1" || !s.Input {
		t.Fatalf("sent %+v, want a show of 1b1 as input", s)
	}
	if h.m.mode != modeTab || h.m.browsing {
		t.Fatalf("mode %v, browsing %v; want the tab, not browsing", h.m.mode, h.m.browsing)
	}
}

func TestTabBarDigitWhileBrowsing(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+shift+b")
	h.m.browseTo("sd-616")
	h.srv.take()
	h.press("2")
	var show protocol.Message
	for _, m := range h.srv.take() {
		switch m.Type {
		case protocol.TypeGoToNumber:
			t.Fatalf("sent %+v: the server numbers the window's project", m)
		case protocol.TypeShow:
			show = m
		}
	}
	if show.Focused != "1c1" || !show.Input || h.m.focused != "1c1" {
		t.Fatalf("on %q, sent %+v; want a show of 1c1 (SD-616's second session, the waiting one after the working 1B1)", h.m.focused, show)
	}
}

func TestTabBarBrowseKeepsFocusWhenFocusedTabCloses(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+shift+b")
	h.m.browseTo("sd-616")
	var without []protocol.TabInfo
	for _, tab := range treeTabs {
		if tab.ID != "loose" {
			without = append(without, tab)
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: without, Projects: treeProjects, Project: ""})
	if h.m.focused != "h" {
		t.Fatalf("on %q after loose closed, want h (the top level's)", h.m.focused)
	}
	if bar := barText(h); !h.m.browsing || bar[1] != " SD-616" {
		t.Fatalf("browsing %v, bar:\n%s", h.m.browsing, strings.Join(bar, "\n"))
	}
}

func TestTabBarBrowsedProjectArchived(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "sd-700", "other", treeTabs)
	h.press("ctrl+shift+b")
	h.m.browseTo("sd-616")
	archived := slices.Clone(treeProjects)
	archived[0].Archived = true
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: archived, Project: "sd-700"})
	if bar := barText(h); bar[0] != " Top level" {
		t.Fatalf("bar after SD-616 was archived:\n%s", strings.Join(bar, "\n"))
	}
}

func TestTabBarLeavingAnyWayEndsBrowse(t *testing.T) {
	for _, k := range []string{"esc", "q", "ctrl+shift+b", "1"} {
		t.Run(k, func(t *testing.T) {
			h := treeWindow(t, Options{}, "", "loose", treeTabs)
			h.press("ctrl+shift+b")
			h.m.browseTo("sd-616")
			h.press(k)
			if h.m.browsing || h.m.mode != modeTab {
				t.Fatalf("after %s: browsing %v, mode %v", k, h.m.browsing, h.m.mode)
			}
		})
	}
}

func TestTabBarBackRowIgnoresTabKeys(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "sd-616", "main", treeTabs)
	h.press("ctrl+shift+b", "home")
	if h.m.barSelection() != -1 {
		t.Fatalf("on the Back row the bar highlights tab %d too", h.m.barSelection())
	}
	if box, _, _ := h.m.tabPopup(); box != "" {
		t.Fatal("the Back row has a tab's popup")
	}
	for _, k := range []string{"x", "r", "m"} {
		h.press(k)
		if h.m.mode != modeTabBar || h.m.confirm != nil || h.m.picker != nil || !h.m.barPick.back {
			t.Fatalf("%s on the Back row: mode %v", k, h.m.mode)
		}
	}
}

func TestTabBarProjectRowPurple(t *testing.T) {
	offScreen(t, "the tab bar")
	tabs := slices.Clone(treeTabs)
	tabs[4].Look = "question" // sh, in SD-616
	h := treeWindow(t, Options{}, "", "loose", tabs)
	bar := barText(h)
	if !strings.Contains(bar[3], "▸ SD-616") || !strings.HasSuffix(bar[3], "● 2") {
		t.Fatalf("the SD-616 row is %q; want needs you and purple counted, ● 2", bar[3])
	}
	th := theme.Default()
	buf := screenOfView(h)
	x, y := at(t, h, "▸ SD-616")
	wantCell(t, buf, "the purple project's name", x+2, y, nil, th.LookBackground)
	x, y = at(t, h, "▸ SD-700")
	wantCell(t, buf, "a project with nothing purple", x+2, y, nil, th.Surface)
}

func TestTabBarSelectedRowsUseTheSelectedColour(t *testing.T) {
	offScreen(t, "the tab bar")
	th := theme.Default()
	h := treeWindow(t, Options{}, "sd-616", "main", treeTabs)
	h.press("ctrl+shift+b", "home")
	x, y := at(t, h, "Back to top level")
	wantCell(t, screenOfView(h), "the picked Back row", x, y, nil, th.Selected)
	h.press("enter")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: h.m.projects, Project: "", Focused: "h"})
	if h.m.barPick.project != "sd-616" {
		t.Fatalf("picked %+v, want the SD-616 row", h.m.barPick)
	}
	x, y = at(t, h, "▸ SD-616")
	wantCell(t, screenOfView(h), "the picked project row", x+2, y, nil, th.Selected)
}

func TestTabBarEnterProjectRow(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.srv.take()
	h.press("ctrl+shift+b", "home", "j", "enter")
	bar := barText(h)
	if bar[0] != "▶‹ Back to top level" || bar[1] != " SD-616" {
		t.Fatalf("bar after enter on SD-616:\n%s", strings.Join(bar, "\n"))
	}
	if h.m.focused != "loose" || h.m.mode != modeTabBar {
		t.Fatalf("on %q in mode %v; want loose, still in the bar", h.m.focused, h.m.mode)
	}
	for _, s := range sentShows(t, h) {
		if s.Focused != "loose" {
			t.Fatalf("a show for another tab was sent: %+v", s)
		}
	}
}

func TestTabBarStepCrossesProjectRows(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+shift+b", "home")
	if !h.m.barOnTab() || h.m.tabs[h.m.barSel].ID != "h" {
		t.Fatalf("home: picked %+v, tab %d; want the harness", h.m.barPick, h.m.barSel)
	}
	h.press("j")
	if h.m.barPick.project != "sd-616" || h.m.barSelection() != -1 {
		t.Fatalf("j: picked %+v, highlight %d; want the SD-616 row and no tab", h.m.barPick, h.m.barSelection())
	}
	h.press("j", "j")
	if !h.m.barOnTab() || h.m.tabs[h.m.barSel].ID != "loose" {
		t.Fatalf("j j j: picked %+v, tab %d; want loose", h.m.barPick, h.m.barSel)
	}
	h.press("k")
	if h.m.barPick.project != "sd-700" {
		t.Fatalf("k: picked %+v; want the SD-700 row", h.m.barPick)
	}
}

func TestTabBarNoProjectRowsInsideProject(t *testing.T) {
	h := treeWindow(t, Options{}, "sd-616", "main", treeTabs)
	for _, l := range barText(h) {
		if strings.Contains(l, "▸ SD-700") {
			t.Fatalf("a project row inside SD-616: %q", l)
		}
	}
}

func TestTabBarProjectRowIgnoresTabKeys(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+shift+b", "home", "j")
	if box, _, _ := h.m.tabPopup(); box != "" {
		t.Fatal("a project row has a tab's popup")
	}
	for _, k := range []string{"x", "r", "m"} {
		h.press(k)
		if h.m.mode != modeTabBar || h.m.confirm != nil || h.m.picker != nil || h.m.barPick.project != "sd-616" {
			t.Fatalf("%s on a project row: mode %v, picked %+v", k, h.m.mode, h.m.barPick)
		}
	}
}

func TestTabBarProjectRowCantBeDragged(t *testing.T) {
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.srv.take()
	h.update(click(4, 8)) // loose, after the two projects
	h.update(drag(4, 4))
	h.update(release(4, 4)) // let go on the SD-616 row
	h.srv.none(t, protocol.TypeMove)
	h.update(click(4, 4)) // a press on a project row starts no drag
	if h.m.drag != nil {
		t.Fatalf("a drag started on a project row: %+v", h.m.drag)
	}
}

// Letting go of a dragged tab on a row that isn't a tab (a project's, the
// Back row, the heading) cancels the drag: nothing moves, and the mode and
// the focused tab stay as they were.
func TestTabBarDragReleasedOnProjectRowCancels(t *testing.T) {
	offScreen(t, "the tab bar")
	for _, tc := range []struct {
		name string
		y    int
	}{{"the SD-616 row", 4}, {"the heading", 1}} {
		h := treeWindow(t, Options{}, "", "loose", treeTabs)
		h.press("ctrl+shift+b")
		h.srv.take()
		h.update(click(4, 8)) // loose, after the two projects
		if h.m.drag == nil {
			t.Fatalf("%s: no drag started on loose", tc.name)
		}
		h.update(drag(4, tc.y))
		h.update(release(4, tc.y))
		h.srv.none(t, protocol.TypeMove)
		if h.m.mode != modeTabBar || h.m.focused != "loose" || h.m.drag != nil {
			t.Errorf("%s: mode %v, focused %q, drag %v; want the tab bar, loose, no drag", tc.name, h.m.mode, h.m.focused, h.m.drag)
		}
		for _, s := range sentShows(t, h) {
			t.Errorf("%s: a show was sent: %+v", tc.name, s)
		}
	}
}

func TestTabBarScrollsToProjectRow(t *testing.T) {
	offScreen(t, "the tab bar")
	projects := slices.Clone(treeProjects)
	for i := 3; i <= 7; i++ {
		projects = append(projects, protocol.ProjectInfo{ID: fmt.Sprintf("p%d", i), Name: fmt.Sprintf("Extra %d", i)})
	}
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 12, nil)
	h.m.openOn = "loose"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: projects, Project: ""})
	h.press("ctrl+shift+b", "home", "j", "j", "j", "j", "j", "j", "j")
	if h.m.barPick.project != "p7" {
		t.Fatalf("picked %+v, want the last project's row", h.m.barPick)
	}
	if bar := strings.Join(barText(h), "\n"); !strings.Contains(bar, "▸ Extra 7") {
		t.Fatalf("the picked row is out of view:\n%s", bar)
	}
	h.press("j")
	if bar := strings.Join(barText(h), "\n"); !strings.Contains(bar, "zsh") {
		t.Fatalf("loose is out of view:\n%s", bar)
	}
	h.press("home")
	if bar := strings.Join(barText(h), "\n"); !strings.Contains(bar, "harness") {
		t.Fatalf("the harness is out of view:\n%s", bar)
	}
}

func TestTabBarBrowsedTabsChange(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+shift+b")
	h.m.browseTo("sd-616")
	h.press("G")
	if h.m.tabs[h.m.barSel].ID != "1c1" {
		t.Fatalf("G: on tab %d, want 1c1", h.m.barSel)
	}
	var without []protocol.TabInfo
	for _, tab := range treeTabs {
		if tab.ID != "1c1" {
			without = append(without, tab)
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: without, Projects: treeProjects, Project: ""})
	if !h.m.barOnTab() || h.m.barSel < 0 || h.m.barSel >= len(h.m.tabs) {
		t.Fatalf("picked %+v, tab %d of %d", h.m.barPick, h.m.barSel, len(h.m.tabs))
	}
	if bar := barText(h); bar[1] != " SD-616" {
		t.Fatalf("bar:\n%s", strings.Join(bar, "\n"))
	}
}

func TestTabBarArchivedProjectNoRow(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	archived := slices.Clone(treeProjects)
	archived[1].Archived = true
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: archived, Project: ""})
	if bar := strings.Join(barText(h), "\n"); strings.Contains(bar, "SD-700") || !strings.Contains(bar, "▸ SD-616") {
		t.Fatalf("bar with SD-700 archived:\n%s", bar)
	}
}

// When the server moves the window out of its project, the Back row goes
// and nothing stays picked that the bar no longer draws.
func TestTabBarPickGoesWithItsRow(t *testing.T) {
	h := treeWindow(t, Options{}, "sd-616", "main", treeTabs)
	h.press("ctrl+shift+b", "home")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: treeProjects, Project: ""})
	if !h.m.barOnTab() {
		t.Fatalf("picked %+v after the Back row went", h.m.barPick)
	}
	h.press("enter")
	if h.m.browsing {
		t.Fatal("enter browsed from a row the bar no longer shows")
	}
	// A picked project row that goes, archived.
	h = treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+shift+b", "home", "j", "j")
	archived := slices.Clone(treeProjects)
	archived[1].Archived = true
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: archived, Project: ""})
	if !h.m.barOnTab() {
		t.Fatalf("picked %+v after SD-700 was archived", h.m.barPick)
	}
	// Browsing when the server moves the window: the selection lands on
	// the focused tab.
	h = treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+shift+b")
	h.m.browseTo("sd-616")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "other", Focused: "other"})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: treeProjects, Project: "sd-700"})
	if h.m.browsing || !h.m.barOnTab() || h.m.tabs[h.m.barSel].ID != "other" {
		t.Fatalf("browsing %v, picked %+v, tab %d; want on other", h.m.browsing, h.m.barPick, h.m.barSel)
	}
}

// The strip lists only the keys that work on a row that isn't a tab.
func TestTabBarHintsOnRowsThatArentTabs(t *testing.T) {
	offScreen(t, "the tab bar")
	strip := func(h *harness) string {
		lines := strings.Split(h.plain(), "\n")
		return lines[len(lines)-1]
	}
	h := treeWindow(t, Options{}, "sd-616", "main", treeTabs)
	h.press("ctrl+shift+b")
	if s := strip(h); !strings.Contains(s, "x close") {
		t.Fatalf("on a tab the strip is %q", s)
	}
	h.press("home")
	onBack := strip(h)
	h.press("enter", "j")
	onProject := strip(h)
	for _, s := range []string{onBack, onProject} {
		for _, gone := range []string{"close", "rename", "move tab", "found", "command", "fold"} {
			if strings.Contains(s, gone) {
				t.Errorf("the strip lists %q on a row that isn't a tab: %q", gone, s)
			}
		}
		if !strings.Contains(s, "enter") || !strings.Contains(s, "esc") {
			t.Errorf("the strip is %q", s)
		}
	}
}

// plannedTabs is a planned project, InOut, in the server's tree order: its
// forum, a loose ask, the main agent "planner" with the sessions it started
// (1B1 with a shell under it, and 2A1), and a zsh. The bar shows the forum
// and planner under PROJECT, the rest under TABS.
func plannedTabs(extra int) []protocol.TabInfo {
	tabs := []protocol.TabInfo{
		{ID: "forum", Name: "Forum", Kind: "forum", ProjectID: "p1", Order: 0},
		{ID: "ask", Name: "ask", Kind: "claude", Cwd: "/home/me", ProjectID: "p1", Order: 1},
		{ID: "main", Name: "planner", Kind: "claude", Cwd: "/home/me", ProjectID: "p1", Role: "planner", RoleLabel: "Planner", Key: "main", Order: 2},
		{ID: "1b1", Name: "1B1 Expired sign-in", Kind: "claude", Cwd: "/home/me", ProjectID: "p1", Key: "1B1", Parent: "main", Depth: 1, Order: 3},
		{ID: "1b1x", Name: "claude", Kind: "claude", Cwd: "/home/me", ProjectID: "p1", Parent: "1b1", Depth: 2, Order: 4},
		{ID: "2a1", Name: "2A1 Bar sections", Kind: "claude", Cwd: "/home/me", ProjectID: "p1", Key: "2A1", Parent: "main", Depth: 1, Order: 5},
		{ID: "zsh", Name: "zsh", Kind: "shell", Cwd: "/home/me", ProjectID: "p1", Order: 6},
	}
	for i := range extra {
		tabs = append(tabs, protocol.TabInfo{ID: fmt.Sprintf("x%d", i), Name: fmt.Sprintf("extra %d", i), Kind: "shell", Cwd: "/home/me", ProjectID: "p1", Order: 7 + i})
	}
	return tabs
}

// plannedWindow is treeWindow on plannedTabs, in project InOut.
func plannedWindow(t *testing.T, on string, extra int, tabs ...protocol.TabInfo) *harness {
	t.Helper()
	if tabs == nil {
		tabs = plannedTabs(extra)
	}
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, nil)
	h.m.openOn = on
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Project: "p1",
		Projects: []protocol.ProjectInfo{{ID: "p1", Name: "InOut", Main: "main"}}})
	if h.m.focused != on {
		t.Fatalf("on %q, want %q", h.m.focused, on)
	}
	return h
}

// rowIndex is the first of rows whose words, fold arrows left out, start
// with words, -1 for none.
func rowIndex(rows []string, words ...string) int {
	for i, r := range rows {
		f := slices.DeleteFunc(strings.Fields(strings.TrimLeft(r, "▎▶")), func(w string) bool { return w == "▾" || w == "▸" })
		if len(f) >= len(words) && slices.Equal(f[:len(words)], words) {
			return i
		}
	}
	return -1
}

func TestBarSectionsDrawn(t *testing.T) {
	offScreen(t, "the tab bar")
	h := plannedWindow(t, "main", 0)
	bar := barText(h)
	// Each row after the one before it, the break right after planner's two.
	want := [][]string{{"‹", "Back", "to", "top", "level"}, {"InOut"}, {"PROJECT"}, {"Forum"}, {"planner"}}
	at := -1
	for _, w := range want {
		i := rowIndex(bar[at+1:], w...)
		if i < 0 {
			t.Fatalf("no %q after row %d:\n%s", w, at, strings.Join(bar, "\n"))
		}
		at += 1 + i
	}
	if bar[at+2] != "" || rowIndex(bar[at+3:at+4], "TABS") != 0 || rowIndex(bar[at+4:at+5], "2", "1B1") != 0 {
		t.Fatalf("after planner, want the break, TABS and 2 1B1:\n%s", strings.Join(bar, "\n"))
	}
}

func TestBarSectionsKeys(t *testing.T) {
	offScreen(t, "the tab bar")
	h := plannedWindow(t, "main", 0)
	h.press("ctrl+shift+b")
	if h.m.mode != modeTabBar || h.m.tabs[h.m.barSel].ID != "main" {
		t.Fatalf("mode %v, selection %d", h.m.mode, h.m.barSel)
	}
	h.press("j")
	if got := h.m.tabs[h.m.barSel].ID; got != "1b1" || !h.m.barOnTab() {
		t.Fatalf("j from planner: on %q, want 1b1", got)
	}
	h.press("k")
	if got := h.m.tabs[h.m.barSel].ID; got != "main" {
		t.Fatalf("k back: on %q, want main", got)
	}
	h.press("G")
	if got := h.m.tabs[h.m.barSel].ID; got != "zsh" {
		t.Fatalf("G: on %q, want zsh", got)
	}
	h.press("g", "g")
	if !h.m.barPick.back {
		t.Fatalf("gg: on %+v %d, want the Back row", h.m.barPick, h.m.barSel)
	}
	h.press("j")
	if got := h.m.tabs[h.m.barSel].ID; got != "forum" || !h.m.barOnTab() {
		t.Fatalf("j from Back: on %q, want forum", got)
	}
}

func TestBarSectionHeadingClickDoesNothing(t *testing.T) {
	offScreen(t, "the tab bar")
	h := plannedWindow(t, "main", 0)
	bar := barText(h)
	tabs := rowIndex(bar, "TABS")
	if tabs < 1 || bar[tabs-1] != "" {
		t.Fatalf("no TABS after an empty row:\n%s", strings.Join(bar, "\n"))
	}
	project := rowIndex(bar, "PROJECT")
	h.srv.take()
	for _, r := range []int{project, tabs - 1, tabs} {
		y := r + 1 // the bar's top border
		h.update(click(3, y))
		if h.m.drag != nil {
			t.Fatalf("a press on bar row %d %q starts a drag", r, bar[r])
		}
		h.update(release(3, y))
	}
	h.srv.none(t, protocol.TypeShow)
	if h.m.focused != "main" || h.m.mode != modeTab {
		t.Fatalf("on %q in mode %v after the clicks", h.m.focused, h.m.mode)
	}
}

func TestBarNoSectionsWhenOneEmpty(t *testing.T) {
	h := plannedWindow(t, "main", 0, plannedTabs(0)[0], plannedTabs(0)[2])
	text := strings.Join(barText(h), "\n")
	if strings.Contains(text, "PROJECT") || strings.Contains(text, "TABS") {
		t.Fatalf("sections with only the forum and main agent:\n%s", text)
	}
}

func TestBarSectionsScroll(t *testing.T) {
	offScreen(t, "the tab bar")
	h := plannedWindow(t, "main", 12)
	h.press("ctrl+shift+b", "G")
	if got := h.m.tabs[h.m.barSel].ID; got != "x11" {
		t.Fatalf("G: on %q, want x11", got)
	}
	bar := barText(h)
	// The forum and the main agent have no number, so the last is two short.
	if rowIndex(bar, fmt.Sprint(len(h.m.tabs)-2), "extra", "11") < 0 {
		t.Fatalf("the last tab isn't drawn:\n%s", strings.Join(bar, "\n"))
	}
	// Stepping down one at a time from the top, with the headings in view,
	// the selection is always drawn: the scroll counts their rows.
	h.press("g", "g")
	for range len(h.m.tabs) {
		h.press("j")
		bar := barText(h)
		words := []string{fmt.Sprint(h.m.tabNumber(h.m.tabs[h.m.barSel].ID))}
		if words[0] == "0" { // the forum and the main agent have no number
			words = strings.Fields(h.m.tabs[h.m.barSel].Name)[:1]
		}
		if rowIndex(bar, words...) < 0 {
			t.Fatalf("on tab %d, not drawn:\n%s", h.m.barSel+1, strings.Join(bar, "\n"))
		}
	}
	// And back to the top: the headings come back with the first tabs.
	h.press("g", "g", "j")
	bar = barText(h)
	if rowIndex(bar, "PROJECT") != 2 || rowIndex(bar, "Forum") != 3 {
		t.Fatalf("at the top:\n%s", strings.Join(bar, "\n"))
	}
}

func TestRailSectionsBreakOnly(t *testing.T) {
	offScreen(t, "the rail")
	h := plannedWindow(t, "main", 0)
	h.m.railChosen = true
	h.m.syncShow()
	if !h.m.railShown() {
		t.Fatal("no rail")
	}
	text := h.plain()
	if strings.Contains(text, "PROJECT") || strings.Contains(text, "TABS") {
		t.Fatal("heading words in the rail")
	}
	// ‹, ◆, the forum, planner, the break, 1B1.
	var kinds []barLineKind
	for _, r := range h.m.barLayout(h.m.barRows(), true)[:6] {
		kinds = append(kinds, r.kind)
	}
	if want := []barLineKind{rowBack, rowHeading, rowName, rowName, rowBreak, rowName}; !slices.Equal(kinds, want) {
		t.Fatalf("rail rows %v, want %v", kinds, want)
	}
	bar := barText(h)
	if bar[3] == "" || bar[4] != "" || bar[5] == "" {
		t.Fatalf("want an empty row between planner and 1B1:\n%q", bar[:6])
	}
	if h.m.barTabAt(5) != -1 {
		t.Fatal("the break is a tab's row")
	}
}

// wantWindowSide wants the window to have gone to id itself, as a click
// does, and not asked the server to step or number.
func wantWindowSide(t *testing.T, h *harness, id string) {
	t.Helper()
	sent := h.srv.take()
	for _, m := range sent {
		switch m.Type {
		case protocol.TypeNext, protocol.TypePrevious, protocol.TypeGoToNumber:
			t.Fatalf("the server was asked to move: %+v", m)
		}
	}
	if h.m.focused != id {
		t.Fatalf("focused %q, want %q", h.m.focused, id)
	}
	if i := slices.IndexFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeShow && m.Focused == id }); i < 0 || sent[i].Focused != id || !sent[i].Input {
		t.Fatalf("no show of %q as input in %+v", id, sent)
	}
}

func TestNextTabFollowsSections(t *testing.T) {
	h := plannedWindow(t, "main", 0)
	h.srv.take()
	h.press("ctrl+shift+n")
	wantWindowSide(t, h, "ask") // main isn't in column 2, so next goes to its first session
}

// Previous from a project's first tab goes round to its last, staying in
// the project, and next comes back.
func TestPrevTabWrapsInTheProject(t *testing.T) {
	h := plannedWindow(t, "forum", 0)
	last := h.m.tabs[len(h.m.tabs)-1].ID
	h.srv.take()
	h.press("ctrl+shift+p")
	if h.m.homeShown() {
		t.Fatal("previous from the forum opened Home")
	}
	wantWindowSide(t, h, last)
	h.press("ctrl+shift+n")
	wantWindowSide(t, h, "ask") // the forum isn't in column 2, so next wraps to the first session
}

func TestNumberKeysFollowSections(t *testing.T) {
	h := plannedWindow(t, "main", 0)
	h.srv.take()
	h.press("ctrl+b", "2")
	wantWindowSide(t, h, "1b1") // the forum and main aren't numbered: ask is 1
	h.press("ctrl+b", "9")      // past the last: stays
	if h.m.focused != "1b1" {
		t.Fatalf("on %q after 9, want 1b1", h.m.focused)
	}
}

func TestDragNotAcrossRealParent(t *testing.T) {
	h := plannedWindow(t, "main", 0)
	idx := func(id string) int { return h.m.tabIndex(id) }
	if h.m.dropsOnto(idx("1b1"), idx("zsh")) {
		t.Error("1B1 drops onto zsh, across a real parent")
	}
	if !h.m.dropsOnto(idx("zsh"), idx("ask")) {
		t.Error("zsh doesn't drop onto ask")
	}
	if !h.m.dropsOnto(idx("1b1"), idx("2a1")) {
		t.Error("1B1 doesn't drop onto 2A1, its sibling")
	}
}

// At the top level only the loose tabs are numbered (column 2's list): the
// harness and the project rows are not.
func TestTopLevelOnlyLooseTabsNumbered(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	bar := barText(h)
	if !strings.HasPrefix(bar[1], "▎     harness") {
		t.Errorf("harness row %q", bar[1])
	}
	if !strings.HasPrefix(bar[3], "    ▸ SD-616") {
		t.Errorf("SD-616 row %q", bar[3])
	}
	if !strings.HasPrefix(bar[5], "    ▸ SD-700") {
		t.Errorf("SD-700 row %q", bar[5])
	}
	if !strings.HasPrefix(bar[7], "▎ 1   zsh") {
		t.Errorf("loose row %q", bar[7])
	}
}

func TestNumberKeyLooseTabAfterProjects(t *testing.T) {
	h := treeWindow(t, Options{}, "", "h", treeTabs)
	h.srv.take()
	h.press("ctrl+b", "1")
	wantWindowSide(t, h, "loose")
}

// A click on Back goes out to the top level, Home open on the project's
// row.
func TestClickBackGoesOut(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "sd-616", "1b1", treeTabs)
	h.srv.take()
	h.clicked(2, 1) // the bar's first row inside its border
	sent := h.srv.take()
	if !slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeProject && m.Project == "" }) {
		t.Fatalf("sent %+v; want a switch to the top level", sent)
	}
	if !h.m.homeShown() || h.m.homePage.rows[h.m.homePage.sel].id() != "project:sd-616" {
		t.Fatalf("home %v; want it open on SD-616", h.m.homeShown())
	}
}

func TestClickBackInTabBar(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "sd-616", "1b1", treeTabs)
	h.press("ctrl+shift+b")
	h.srv.take()
	h.clicked(2, 1)
	if h.m.homeShown() || h.m.mode != modeTabBar || h.m.barPick.project != "sd-616" {
		t.Fatalf("home %v mode %v picked %+v; want the tab bar on SD-616's row", h.m.homeShown(), h.m.mode, h.m.barPick)
	}
	if bar := barText(h); bar[0] != " Top level" {
		t.Fatalf("bar:\n%s", strings.Join(bar, "\n"))
	}
}

// A click on a project's row goes into it, onto its first tab.
func TestClickProjectRowGoesIn(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.srv.take()
	h.clicked(4, 4) // the SD-616 row: below the border, the heading and the harness's two rows
	wantWindowSide(t, h, "main")
	if h.m.mode == modeTabBar {
		t.Fatal("the click left the tab bar open")
	}
}

func TestSelectedRowMarker(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "sd-616", "1b1", treeTabs)
	if strings.Contains(strings.Join(barText(h), "\n"), "▶") {
		t.Errorf("a row is marked outside the tab bar")
	}
	h.press("ctrl+shift+b")
	marked := 0
	for _, r := range barText(h) {
		if strings.Contains(r, "▶") {
			marked++
			if !strings.Contains(r, "1B1") {
				t.Errorf("the marked row is %q, want 1B1's", r)
			}
		}
	}
	if marked != 1 {
		t.Fatalf("%d rows marked ▶, want 1:\n%s", marked, strings.Join(barText(h), "\n"))
	}
	if th := theme.Default(); !sameColour(th.Selected, lipgloss.Color("#363a52")) {
		t.Errorf("selected colour %v, want #363a52", th.Selected)
	}
}

func TestTabBarBoldFollowsHighlight(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "sd-616", "1b1", treeTabs)
	h.press("ctrl+shift+b", "j") // from 1B1 down to zsh
	buf := screenOfView(h)
	x, y := at(t, h, "1C1 Session")
	if c := buf.CellAt(x, y); c == nil || c.Style.Attrs&uv.AttrBold != 0 {
		t.Errorf("1C1 is bold while the highlight isn't on it")
	}
	h.press("j")
	buf = screenOfView(h)
	x, y = at(t, h, "1C1 Session")
	if c := buf.CellAt(x, y); c == nil || c.Style.Attrs&uv.AttrBold == 0 {
		t.Errorf("the highlighted 1C1 isn't bold")
	}
	x, y = at(t, h, "1B1 Expired")
	if c := buf.CellAt(x, y); c == nil || c.Style.Attrs&uv.AttrBold != 0 {
		t.Errorf("1B1, the tab on screen, is bold though the highlight moved off it")
	}
}
