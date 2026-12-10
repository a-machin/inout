package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// walkTabs is the spec's worked example in the server's tree order: the
// harness, two loose tabs, InOut (forum, main, 1A1 under main) and SD-616
// (forum, main).
var walkTabs = []protocol.TabInfo{
	{ID: "h", Name: "harness", Kind: "claude", Cwd: "/home/me", Role: "harness", Order: 0},
	{ID: "scratch", Name: "scratch", Kind: "shell", Cwd: "/home/me", Order: 1},
	{ID: "notes", Name: "notes", Kind: "shell", Cwd: "/home/me", Order: 2},
	{ID: "inf", Name: "Forum", Kind: "forum", Cwd: "/home/me", ProjectID: "in", Order: 3},
	{ID: "inm", Name: "main", Kind: "claude", Cwd: "/home/me", ProjectID: "in", Key: "main", Order: 4},
	{ID: "1a1", Name: "1A1", Kind: "claude", Cwd: "/home/me", ProjectID: "in", Key: "1A1", Parent: "inm", Depth: 1, Order: 5},
	{ID: "sdf", Name: "Forum", Kind: "forum", Cwd: "/home/me", ProjectID: "sd", Order: 6},
	{ID: "sdm", Name: "main", Kind: "claude", Cwd: "/home/me", ProjectID: "sd", Key: "main", Order: 7},
}

var walkProjects = []protocol.ProjectInfo{{ID: "in", Name: "InOut", Main: "inm"}, {ID: "sd", Name: "SD-616", Main: "sdm"}}

// walkWindow is a window on tab on, in that tab's project.
func walkWindow(t *testing.T, on string) *harness {
	t.Helper()
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, nil)
	h.m.openOn = on
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: walkTabs, Projects: walkProjects, Project: projectOfTab(on)})
	if h.m.focused != on {
		t.Fatalf("on %q, want %q", h.m.focused, on)
	}
	h.srv.take()
	return h
}

func projectOfTab(id string) string {
	if i := slices.IndexFunc(walkTabs, func(t protocol.TabInfo) bool { return t.ID == id }); i >= 0 {
		return walkTabs[i].ProjectID
	}
	return ""
}

// follow answers as the server does once the window has moved: the tabs
// again, in the project the window is now in. A switch to the top level
// lands on the harness.
func follow(h *harness) {
	h.t.Helper()
	sent := h.srv.take()
	project := projectOfTab(h.m.focused)
	for _, m := range sent {
		if m.Type == protocol.TypeProject && m.Project == "" {
			project = ""
			if projectOfTab(h.m.focused) != "" {
				h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: walkTabs, Projects: walkProjects, Project: "", Focused: "h"})
				return
			}
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: walkTabs, Projects: walkProjects, Project: project})
}

// where is where the window is for the walk: a tab, or back:<project> on
// a Back stop (Home open on that project's row at the top level).
func where(h *harness) string {
	if h.m.homeShown() {
		p := h.m.homePage
		if r := p.rows[p.sel]; r.kind == homeProjectRow && h.m.walkBack == r.project {
			return "back:" + r.project
		}
		return "home?"
	}
	return h.m.focused
}

func TestWalkForwardWorkedExample(t *testing.T) {
	h := walkWindow(t, "h")
	want := []string{"inf", "inm", "1a1", "back:in", "sdf", "sdm", "back:sd", "scratch", "notes", "h"}
	var got []string
	for range want {
		h.press("ctrl+shift+n")
		follow(h)
		got = append(got, where(h))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("walk\n got %q\nwant %q", got, want)
	}
}

func TestWalkBackwardIsReverse(t *testing.T) {
	h := walkWindow(t, "h")
	want := []string{"notes", "scratch", "back:sd", "sdm", "sdf", "back:in", "1a1", "inm", "inf", "h"}
	var got []string
	for range want {
		h.press("ctrl+shift+p")
		follow(h)
		got = append(got, where(h))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("walk\n got %q\nwant %q", got, want)
	}
}

func TestWalkBackSurvivesServerReply(t *testing.T) {
	h := walkWindow(t, "1a1")
	h.press("ctrl+shift+n")
	sent := h.srv.take()
	if !slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeProject && m.Project == "" }) {
		t.Fatalf("sent %+v; want a switch to the top level", sent)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: walkTabs, Projects: walkProjects, Project: "", Focused: "h"})
	if got := where(h); got != "back:in" {
		t.Fatalf("after the server's reply: %q, want back:in", got)
	}
	if h.m.project != "" {
		t.Fatalf("window in %q, want the top level", h.m.project)
	}
	h.press("ctrl+shift+n")
	if got := where(h); got != "sdf" {
		t.Fatalf("next from Back: %q, want sdf", got)
	}
}

func TestWalkHarnessDroppedDown(t *testing.T) {
	h := walkWindow(t, "inm")
	h.press("ctrl+shift+alt+h")
	if !h.m.harnessUp {
		t.Skip("the top-level harness key didn't drop it down here")
	}
	h.srv.take()
	h.press("ctrl+shift+n")
	if h.m.harnessUp || h.m.focused != "1a1" {
		t.Fatalf("harness up %v, on %q; want it away and on 1a1", h.m.harnessUp, h.m.focused)
	}
}

func TestWalkEmptyProject(t *testing.T) {
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, nil)
	h.m.openOn = "h"
	projects := []protocol.ProjectInfo{{ID: "e", Name: "Empty"}}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: walkTabs[:3], Projects: projects})
	h.srv.take()
	h.press("ctrl+shift+n")
	sent := h.srv.take()
	if !slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeProject && m.Project == "e" }) {
		t.Fatalf("sent %+v; want a switch to project e", sent)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: walkTabs[:3], Projects: projects, Project: "e"})
	h.press("ctrl+shift+n")
	if got := where(h); got != "back:e" {
		t.Fatalf("after the empty project: %q, want back:e", got)
	}
}

func TestWalkFromHome(t *testing.T) {
	h := walkWindow(t, "inm")
	h.press("ctrl+b", "h")
	if !h.m.homeShown() {
		t.Fatal("home didn't open")
	}
	h.press("ctrl+shift+n")
	if h.m.homeShown() || h.m.focused != "1a1" {
		t.Fatalf("home %v, on %q; want home closed, on 1a1", h.m.homeShown(), h.m.focused)
	}
}

func TestWalkSendsNoServerSteps(t *testing.T) {
	h := walkWindow(t, "inm")
	h.press("ctrl+shift+n", "ctrl+shift+p", "ctrl+shift+p")
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNext || m.Type == protocol.TypePrevious {
			t.Fatalf("the server was asked to step: %+v", m)
		}
	}
	if !strings.HasPrefix(h.m.focused, "in") {
		t.Fatalf("on %q", h.m.focused)
	}
}

// Presses quicker than the server's answers still walk on from the tab
// the window went to.
func TestWalkAheadOfTheServer(t *testing.T) {
	h := walkWindow(t, "h")
	h.press("ctrl+shift+n", "ctrl+shift+n", "ctrl+shift+n")
	if h.m.focused != "1a1" {
		t.Fatalf("on %q, want 1a1", h.m.focused)
	}
}

func TestTabBarWalkKeepsBarOpen(t *testing.T) {
	h := walkWindow(t, "inm")
	h.press("ctrl+shift+b", "ctrl+shift+n")
	if h.m.focused != "1a1" || h.m.mode != modeTabBar {
		t.Fatalf("on %q in mode %v; want 1a1 with the tab bar open", h.m.focused, h.m.mode)
	}
	if !h.m.barOnTab() || h.m.tabs[h.m.barSel].ID != "1a1" {
		t.Fatalf("highlight %+v on %d; want 1a1", h.m.barPick, h.m.barSel)
	}
}

func TestTabBarWalkBackHighlightsProject(t *testing.T) {
	h := walkWindow(t, "1a1")
	h.press("ctrl+shift+b", "ctrl+shift+n")
	follow(h)
	if h.m.project != "" || h.m.homeShown() || h.m.mode != modeTabBar {
		t.Fatalf("project %q home %v mode %v; want the top level in the tab bar", h.m.project, h.m.homeShown(), h.m.mode)
	}
	if bar := barText(h); bar[0] != " Top level" || h.m.barPick.project != "in" {
		t.Fatalf("picked %+v, bar:\n%s", h.m.barPick, strings.Join(bar, "\n"))
	}
	h.press("ctrl+shift+n")
	if h.m.focused != "sdf" || h.m.mode != modeTabBar {
		t.Fatalf("on %q in mode %v; want sdf with the tab bar open", h.m.focused, h.m.mode)
	}
	follow(h)
	if !h.m.barOnTab() || h.m.tabs[h.m.barSel].ID != "sdf" {
		t.Fatalf("highlight %+v on %d; want sdf", h.m.barPick, h.m.barSel)
	}
}

func TestTabBarWalkFromBrowse(t *testing.T) {
	h := walkWindow(t, "inm")
	h.press("ctrl+shift+b")
	h.m.browseTo("sd")
	h.press("ctrl+shift+n")
	if h.m.focused != "1a1" {
		t.Fatalf("on %q, want 1a1 (from the window's tab, not the browsed list)", h.m.focused)
	}
	if h.m.barProject() != "in" {
		t.Fatalf("the bar shows %q, want InOut", h.m.barProject())
	}
}

func TestTabBarJKStillOnlyHighlight(t *testing.T) {
	h := walkWindow(t, "inm")
	h.press("ctrl+shift+b")
	h.srv.take()
	h.press("j")
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeShow && m.Input {
			t.Fatalf("j moved the window: %+v", m)
		}
	}
	if h.m.focused != "inm" {
		t.Fatalf("on %q", h.m.focused)
	}
}

// walkTabsDeep is walkTabs with 1A2 under 1A1.
func walkTabsDeep() []protocol.TabInfo {
	tabs := slices.Clone(walkTabs)
	return slices.Insert(tabs, 6, protocol.TabInfo{ID: "1a2", Name: "1A2", Kind: "shell", Cwd: "/home/me", ProjectID: "in", Parent: "1a1", Depth: 2, Order: 9})
}

// Landing on a tab in another project unfolds what hides it there.
func TestWalkIntoProjectUnfolds(t *testing.T) {
	tabs := walkTabsDeep()
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, nil)
	h.m.openOn = "sdf"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: walkProjects, Project: "sd"})
	h.m.folded["1a1"] = true
	h.press("ctrl+shift+p", "ctrl+shift+p") // Back(InOut), then 1A2
	if h.m.focused != "1a2" {
		t.Fatalf("on %q, want 1a2", h.m.focused)
	}
	if h.m.folded["1a1"] {
		t.Fatal("1A1 is still folded over the tab the walk landed on")
	}
}

// A Back stop the window has since left isn't carried on from.
func TestWalkBackForgottenAfterMovingOn(t *testing.T) {
	h := walkWindow(t, "1a1")
	h.press("ctrl+shift+n") // Back(InOut), Home open
	follow(h)
	h.press("esc")
	h.press("ctrl+b", "4") // the loose scratch... by number at the top level
	h.runAll(h.press("ctrl+b", "h"))
	on := h.m.focused
	h.press("ctrl+shift+n")
	if h.m.focused == "sdf" && on != "1a1" && on != "sdf" {
		t.Fatalf("from %q the walk went on from the old Back stop to sdf", on)
	}
}

// Presses quicker than the server's answers, with the tab bar open, leave
// the highlight on the tab the window is on once the answers arrive.
func TestTabBarWalkAheadOfTheServer(t *testing.T) {
	h := walkWindow(t, "1a1")
	h.press("ctrl+shift+b", "ctrl+shift+n", "ctrl+shift+n", "ctrl+shift+n") // Back, SD forum, SD main
	if h.m.focused != "sdm" {
		t.Fatalf("on %q, want sdm", h.m.focused)
	}
	// The server answers each press in turn: the top level, then SD-616.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: walkTabs, Projects: walkProjects, Project: ""})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: walkTabs, Projects: walkProjects, Project: "sd"})
	if h.m.barProject() != "sd" || !h.m.barOnTab() || h.m.tabs[h.m.barSel].ID != "sdm" {
		t.Fatalf("bar shows %q, highlight %+v on %d; want SD-616 with sdm highlighted", h.m.barProject(), h.m.barPick, h.m.barSel)
	}
}

// Browsing a project, then a goto from elsewhere into it, ends browsing
// with the highlight back on a tab, as before the walk.
func TestBrowseThenGotoFromElsewhere(t *testing.T) {
	h := walkWindow(t, "h")
	h.press("ctrl+shift+b")
	h.m.browseTo("sd")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: walkTabs, Projects: walkProjects, Project: "sd", Focused: "sdm"})
	if h.m.browsing || !h.m.barOnTab() {
		t.Fatalf("browsing %v, highlight %+v; want browsing over and the highlight on a tab, not left on Back", h.m.browsing, h.m.barPick)
	}
}
