package app

import (
	"slices"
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
	harnessAsTab(h, on)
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

// walkSeq presses key n times, the server answering each, and gives the
// tab the window is on after each press ("home" while Home shows).
func walkSeq(h *harness, key string, n int) []string {
	h.t.Helper()
	var got []string
	for range n {
		h.press(key)
		follow(h)
		if h.m.homeShown() {
			got = append(got, "home")
			continue
		}
		got = append(got, h.m.focused)
	}
	return got
}

// Inside a project next goes round its sessions (column 2's list, not the
// forum or the main agent) and nothing else: no Back, no Home, no other
// project. InOut has the one session, 1A1, so next and previous stay on it.
func TestWalkInProjectGoesRound(t *testing.T) {
	h := walkWindow(t, "inm")
	if got, want := walkSeq(h, "ctrl+shift+n", 4), []string{"1a1", "1a1", "1a1", "1a1"}; !slices.Equal(got, want) {
		t.Fatalf("next\n got %q\nwant %q", got, want)
	}
	if got, want := walkSeq(h, "ctrl+shift+p", 4), []string{"1a1", "1a1", "1a1", "1a1"}; !slices.Equal(got, want) {
		t.Fatalf("previous\n got %q\nwant %q", got, want)
	}
	if h.m.project != "in" {
		t.Fatalf("window in %q, want InOut", h.m.project)
	}
}

// Off a project's last session, next never goes out to the top level.
func TestWalkNeverLeavesTheProject(t *testing.T) {
	h := walkWindow(t, "1a1")
	h.press("ctrl+shift+n")
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeProject {
			t.Fatalf("next from the last tab switched project: %+v", m)
		}
	}
	if h.m.homeShown() || h.m.focused != "1a1" {
		t.Fatalf("home %v, on %q; want 1A1 again, Home shut", h.m.homeShown(), h.m.focused)
	}
}

// At the top level next goes round the loose tabs only: the harness and
// the projects are column 1's, so next never goes into a project.
func TestWalkTopLevel(t *testing.T) {
	h := walkWindow(t, "h")
	if got, want := walkSeq(h, "ctrl+shift+n", 2), []string{"scratch", "notes"}; !slices.Equal(got, want) {
		t.Fatalf("next\n got %q\nwant %q", got, want)
	}
	h = walkWindow(t, "h")
	if got, want := walkSeq(h, "ctrl+shift+p", 4), []string{"notes", "scratch", "notes", "scratch"}; !slices.Equal(got, want) {
		t.Fatalf("previous\n got %q\nwant %q", got, want)
	}
	h = walkWindow(t, "notes")
	if got := walkSeq(h, "ctrl+shift+n", 1); got[0] != "scratch" {
		t.Fatalf("next from the last loose tab: %q, want the first, scratch", got)
	}
}

// Next from a harness closes it and goes on from the tab under it.
func TestWalkFromAHarness(t *testing.T) {
	h := walkWindow(t, "inm")
	openHarness(t, h, "h", "ctrl+space")
	h.press("ctrl+shift+n")
	if f := h.m.OpenFloatNow(); f != nil || h.m.focused != "1a1" {
		t.Fatalf("%v open, on %q; want nothing open and on 1a1", f, h.m.focused)
	}
}

// A project with no tabs has nothing to go round.
func TestWalkEmptyProject(t *testing.T) {
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, nil)
	h.m.openOn = "h"
	projects := []protocol.ProjectInfo{{ID: "e", Name: "Empty"}}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: walkTabs[:3], Projects: projects, Project: "e"})
	harnessAsTab(h, "h")
	h.srv.take()
	h.press("ctrl+shift+n")
	if sent := h.srv.take(); len(sent) > 0 {
		t.Fatalf("next in an empty project sent %+v", sent)
	}
}

// On Home next and previous move the highlight, as j/k and ctrl+n/p do.
func TestHomeWalkKeysMoveHighlight(t *testing.T) {
	offScreen(t, "Home")
	h := walkWindow(t, "inm")
	h.press("ctrl+b", "h")
	if !h.m.homeShown() {
		t.Fatal("home didn't open")
	}
	h.srv.take()
	sel := h.m.homePage.sel
	for _, k := range []struct {
		key  string
		step int
	}{{"ctrl+shift+n", 1}, {"ctrl+shift+p", -1}, {"ctrl+n", 1}, {"ctrl+p", -1}} {
		h.press(k.key)
		if !h.m.homeShown() || h.m.homePage.sel != sel+k.step {
			t.Fatalf("%s: home %v, highlight %d; want home open, highlight %d", k.key, h.m.homeShown(), h.m.homePage.sel, sel+k.step)
		}
		h.press(map[int]string{1: "k", -1: "j"}[k.step])
	}
	if h.m.focused != "inm" {
		t.Fatalf("on %q, want inm", h.m.focused)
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
	if h.m.focused != "1a1" {
		t.Fatalf("on %q, want 1a1, InOut's only session", h.m.focused)
	}
}

// Presses quicker than the server's answers still go on from the tab the
// window went to, in that tab's project.
func TestWalkAheadOfTheServer(t *testing.T) {
	h := walkWindow(t, "h")
	h.press("ctrl+shift+n", "ctrl+shift+n", "ctrl+shift+n")
	if h.m.focused != "scratch" {
		t.Fatalf("on %q, want scratch (scratch, notes, scratch round the loose tabs)", h.m.focused)
	}
}

// In the tab bar next and previous only move the highlight, stopping on
// Back and on project rows; the window stays where it is.
func TestTabBarWalkKeysMoveHighlight(t *testing.T) {
	offScreen(t, "the tab bar")
	h := walkWindow(t, "inm")
	h.press("ctrl+shift+b")
	h.srv.take()
	h.press("ctrl+shift+p")
	if !h.m.barOnTab() || h.m.tabs[h.m.barSel].ID != "inf" {
		t.Fatalf("highlight %+v on %d; want the forum", h.m.barPick, h.m.barSel)
	}
	h.press("ctrl+shift+p")
	if !h.m.barPick.back {
		t.Fatalf("highlight %+v; want Back", h.m.barPick)
	}
	h.press("ctrl+shift+n")
	if !h.m.barOnTab() || h.m.tabs[h.m.barSel].ID != "inf" {
		t.Fatalf("highlight %+v on %d; want the forum again", h.m.barPick, h.m.barSel)
	}
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeShow || m.Type == protocol.TypeProject {
			t.Fatalf("the window moved: %+v", m)
		}
	}
	if h.m.focused != "inm" || h.m.mode != modeTabBar {
		t.Fatalf("on %q in mode %v; want inm with the tab bar open", h.m.focused, h.m.mode)
	}
}

// At the top level in the tab bar, project rows are highlight stops too,
// for ctrl+shift+n and ctrl+n alike.
func TestTabBarProjectRowsAreStops(t *testing.T) {
	offScreen(t, "the tab bar")
	for _, k := range []string{"ctrl+shift+n", "ctrl+n", "down"} {
		h := walkWindow(t, "h")
		h.press("ctrl+shift+b", k)
		if h.m.barPick.project != "in" {
			t.Fatalf("%s from the harness: highlight %+v, want the InOut row", k, h.m.barPick)
		}
		if h.m.project != "" || h.m.focused != "h" {
			t.Fatalf("%s moved the window to %q in %q", k, h.m.focused, h.m.project)
		}
	}
}

// Enter on Back goes out to the top level as clicking it does: the bar
// stays open with the project left highlighted.
func TestTabBarEnterOnBack(t *testing.T) {
	offScreen(t, "the tab bar")
	h := walkWindow(t, "inf")
	h.press("ctrl+shift+b", "up")
	if !h.m.barPick.back {
		t.Fatalf("highlight %+v; want Back", h.m.barPick)
	}
	h.press("enter")
	sent := h.srv.take()
	if !slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeProject && m.Project == "" }) {
		t.Fatalf("enter on Back sent %+v; want a switch to the top level", sent)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: walkTabs, Projects: walkProjects, Project: "", Focused: "h"})
	if h.m.mode != modeTabBar || h.m.homeShown() || h.m.barPick.project != "in" {
		t.Fatalf("mode %v home %v highlight %+v; want the tab bar on the InOut row", h.m.mode, h.m.homeShown(), h.m.barPick)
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

// Landing on a tab under a fold unfolds what hides it.
func TestWalkUnfolds(t *testing.T) {
	tabs := walkTabsDeep()
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, nil)
	h.m.openOn = "1a1"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: walkProjects, Project: "in"})
	h.m.folded["1a1"] = true
	h.press("ctrl+shift+n")
	if h.m.focused != "1a2" {
		t.Fatalf("on %q, want 1a2", h.m.focused)
	}
	if h.m.folded["1a1"] {
		t.Fatal("1A1 is still folded over the tab next landed on")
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

// A focused tab moved into another project (move_tab) doesn't take next
// with it: the window is still at the top level, so next goes round
// the top level's loose tabs.
func TestWalkStaysInTheWindowsListWhenTheTabMoves(t *testing.T) {
	h := walkWindow(t, "scratch")
	tabs := slices.Clone(walkTabs)
	tabs[1].ProjectID = "in" // scratch, moved into InOut
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: walkProjects, Project: ""})
	h.srv.take()
	h.press("ctrl+shift+n")
	if h.m.focused != "notes" {
		t.Fatalf("on %q, want the first top-level row, notes (the only loose tab left)", h.m.focused)
	}
}
