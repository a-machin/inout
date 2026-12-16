package app

import (
	"fmt"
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
// tab the window is on after each press.
func walkSeq(h *harness, key string, n int) []string {
	h.t.Helper()
	var got []string
	for range n {
		h.press(key)
		follow(h)
		got = append(got, h.m.focused)
	}
	return got
}

// Inside a project next goes round its sessions (column 2's list, not the
// forum or the main agent) and nothing else. InOut has the one session, 1A1, so next and previous stay on it.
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
	if h.m.focused != "1a1" {
		t.Fatalf("on %q, want 1A1 again", h.m.focused)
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

// treeTabs is every tab, in the tree order the server sends: the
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

// plannedTabs is a planned project, InOut, in the server's tree order: its
// forum, a loose ask, the main agent "planner" with the sessions it started
// (1B1 with a shell under it, and 2A1), and a zsh.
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

func TestNumberKeyLooseTabAfterProjects(t *testing.T) {
	h := treeWindow(t, Options{}, "", "h", treeTabs)
	h.srv.take()
	h.press("ctrl+b", "1")
	wantWindowSide(t, h, "loose")
}
