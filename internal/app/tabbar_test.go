package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

func TestAppNameShowsAtTheStripsRightEndOnlyWhenItFits(t *testing.T) {
	for _, tc := range []struct {
		w    int
		want bool
	}{{120, true}, {80, true}, {57, true}, {56, false}, {40, false}} {
		h := start(t, testSettings(t), tc.w, 30, lookTabs)
		h.press("ctrl+alt+p")
		if !h.m.paletteUp() {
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
		if !strings.HasPrefix(last, "^j/k move · tab next group") || strings.Contains(last, "…") && !tc.want && tc.w >= 50 {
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

// A save before the server has listed any tab keeps the folds saved.
func TestFoldsKeptBeforeTabsArrive(t *testing.T) {
	state := filepath.Join(t.TempDir(), "app.json")
	if err := saveAppState(state, appState{Folded: []string{"1b1", "x"}}); err != nil {
		t.Fatal(err)
	}
	s := testSettings(t)
	m := New(newFake(), Options{Settings: s, AppState: state})
	m.rememberState()
	if got := loadAppState(state).Folded; !slices.Equal(got, []string{"1b1", "x"}) {
		t.Fatalf("folds %v after an early save", got)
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

func TestTabBarNoProjectRowsInsideProject(t *testing.T) {
	h := treeWindow(t, Options{}, "sd-616", "main", treeTabs)
	for _, l := range barText(h) {
		if strings.Contains(l, "▸ SD-700") {
			t.Fatalf("a project row inside SD-616: %q", l)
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

func TestBarNoSectionsWhenOneEmpty(t *testing.T) {
	h := plannedWindow(t, "main", 0, plannedTabs(0)[0], plannedTabs(0)[2])
	text := strings.Join(barText(h), "\n")
	if strings.Contains(text, "PROJECT") || strings.Contains(text, "TABS") {
		t.Fatalf("sections with only the forum and main agent:\n%s", text)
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

func TestNumberKeyLooseTabAfterProjects(t *testing.T) {
	h := treeWindow(t, Options{}, "", "h", treeTabs)
	h.srv.take()
	h.press("ctrl+b", "1")
	wantWindowSide(t, h, "loose")
}
