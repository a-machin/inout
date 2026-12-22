package app

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// back presses the last project key, the prefix then shift+tab, and has the
// server answer.
func back(h *harness) {
	h.t.Helper()
	h.press("ctrl+b", "shift+tab")
	h.answerAll()
}

// goPick picks project in the picker and has the server answer.
func goPick(h *harness, project string) {
	h.t.Helper()
	pick(h, project)
	h.answerAll()
}

// The key swaps between the two projects last visited, each time on the
// session that was open there.
func TestLastProjectToggles(t *testing.T) {
	h := stepWindow(t, "a1")
	goPick(h, "pb")
	h.m.SelectTab("b2")
	h.answerAll()
	wantPlace(t, h, "going to b2", ScopeProject, "pb", "b2", BlockTerminal)

	back(h)
	wantPlace(t, h, "the first press", ScopeProject, "pa", "a1", BlockTerminal)
	back(h)
	wantPlace(t, h, "the second press", ScopeProject, "pb", "b2", BlockTerminal)
	back(h)
	wantPlace(t, h, "the third press", ScopeProject, "pa", "a1", BlockTerminal)
}

// A remembered project that has been archived or deleted since is passed
// over for the one before it.
func TestLastProjectSkipsGoneProjects(t *testing.T) {
	gone := map[string]func([]protocol.ProjectInfo) []protocol.ProjectInfo{
		"archived": func(ps []protocol.ProjectInfo) []protocol.ProjectInfo {
			ps = slices.Clone(ps)
			for i := range ps {
				if ps[i].ID == "pc" {
					ps[i].Archived = true
				}
			}
			return ps
		},
		"deleted": func(ps []protocol.ProjectInfo) []protocol.ProjectInfo {
			return slices.DeleteFunc(slices.Clone(ps), func(p protocol.ProjectInfo) bool { return p.ID == "pc" })
		},
	}
	for how, change := range gone {
		h := stepWindow(t, "a1")
		goPick(h, "pc")
		goPick(h, "pb")
		h.tabs(change(h.m.projects), h.m.allTabs, h.m.focused)
		back(h)
		if s := h.m.Selection(); s.Project != "pa" {
			t.Fatalf("with Gamma %s, the key went to %+v, want Alpha", how, s)
		}
	}
}

// With nowhere to go back to, the key says so and the window stays put.
func TestLastProjectWithNowhereToGo(t *testing.T) {
	h := stepWindow(t, "a1")
	back(h)
	wantPlace(t, h, "the key with no history", ScopeProject, "pa", "a1", BlockTerminal)
	if h.m.notice != "No other project to go back to" {
		t.Fatalf("notice %q", h.m.notice)
	}
}

// The top level is somewhere to go back to like any project.
func TestLastProjectCountsTheTopLevel(t *testing.T) {
	h := stepWindow(t, "a1")
	goPick(h, "")
	top := h.m.Selection()
	if top.Project != "" {
		t.Fatalf("picking the top level left the window at %+v", top)
	}
	back(h)
	wantPlace(t, h, "the first press", ScopeProject, "pa", "a1", BlockTerminal)
	back(h)
	if s := h.m.Selection(); s.Project != "" || s.Tab != top.Tab {
		t.Fatalf("the second press went to %+v, want back to %+v", s, top)
	}
}

// Everything is a view, not a project: picking it and coming back is no
// visit.
func TestEverythingIsNotAVisit(t *testing.T) {
	h := stepWindow(t, "a1")
	goPick(h, "pb")
	h.m.SelectEverything()
	h.answerAll()
	h.m.SelectProject("pb")
	h.answerAll()
	back(h)
	if s := h.m.Selection(); s.Project != "pa" {
		t.Fatalf("the key went to %+v, want Alpha", s)
	}
}

// A reconnect starts the new connection at the top level until the window's
// show puts it back: that's no visit, so the key still goes to the project
// before.
func TestLastProjectOverAReconnect(t *testing.T) {
	h := stepWindow(t, "a1")
	goPick(h, "pb")
	h.update(reconnectedMsg{h.srv})
	h.tabsIn(h.m.allTabs, "") // the new connection, at the top level
	h.answerAll()
	h.tabsIn(h.m.allTabs, "pb") // the server, told where the window is
	h.answerAll()
	if s := h.m.Selection(); s.Project != "pb" {
		t.Fatalf("after the reconnect the window is at %+v, want Beta", s)
	}
	back(h)
	if s := h.m.Selection(); s.Project != "pa" {
		t.Fatalf("the key went to %+v, want Alpha", s)
	}
}

// backTo presses the key in a repoWindow and checks which project column 2
// lists once the server has answered, and the tab open.
func backTo(t *testing.T, h *harness, when, project, tab string) {
	t.Helper()
	h.press("ctrl+b", "shift+tab")
	h.repoFollow()
	h.update(nil)
	if h.m.viewed() != project || h.m.focused != tab {
		t.Fatalf("%s: on %q listing %q, want %q listing %q", when, h.m.focused, h.m.viewed(), tab, project)
	}
}

func goToTab(h *harness, id string) {
	h.m.SelectTab(id)
	h.repoFollow()
	h.update(nil)
}

// Going to the repo's main agent from Beta isn't leaving Beta, as column 2
// stays on it: the key goes to the project before Beta, and then to Beta, never
// to InOut, whose tab the agent is.
func TestLastProjectFromTheRepoAgent(t *testing.T) {
	h := repoWindow(t, "o1", 200, 60)
	h.repoFollow()
	goToTab(h, "b1")
	h.m.goToRepoAgent("in")
	h.repoFollow()
	h.update(nil)
	onRepoAgent(t, h, "going there")
	backTo(t, h, "from the agent", "pl", "o1")
	backTo(t, h, "again", "pb", "b1")
	backTo(t, h, "and again", "pl", "o1")
}

// With only the agent gone to there's no other project, and Everything picked
// from it is no visit either. Picking InOut itself is.
func TestTheRepoAgentIsNotAVisit(t *testing.T) {
	h := viewingBeta(t)
	h.update(nil)
	backTo(t, h, "with only the agent gone to", "pb", "inm")
	if h.m.notice != noLastProject {
		t.Errorf("notice %q", h.m.notice)
	}
	h.m.SelectEverything()
	h.update(nil)
	goToTab(h, "b1")
	h.m.SelectProject("pb")
	h.repoFollow()
	h.update(nil)
	backTo(t, h, "by way of Everything", "pb", "b1")

	h = viewingBeta(t)
	h.update(nil)
	h.m.SelectProject("in")
	h.repoFollow()
	h.update(nil)
	if h.m.viewed() != "in" {
		t.Fatalf("picking InOut lists %q", h.m.viewed())
	}
	backTo(t, h, "from InOut", "pb", "b1")
	backTo(t, h, "back to InOut", "in", "inm")
}

// A window opens at the top level until the server puts it on its first tab:
// that isn't a visit.
func TestLastProjectInANewWindow(t *testing.T) {
	for _, late := range []bool{false, true} { // whether its size comes after its tabs
		h := start(t, testSettings(t), 200, 60, nil)
		h.m.openOn = "b1"
		if late {
			h.m.w, h.m.h = 0, 0
		}
		h.repoServer("")
		h.update(tea.WindowSizeMsg{Width: 200, Height: 60})
		h.repoFollow()
		h.update(nil)
		backTo(t, h, "in a new window", "pb", "b1")
		if h.m.notice != noLastProject {
			t.Errorf("size late %v: notice %q", late, h.m.notice)
		}
	}
}

// Archived by hand or by itself for being quiet, a project is passed over.
func TestLastProjectPassesOverAnArchivedOne(t *testing.T) {
	h := repoWindow(t, "o1", 200, 60)
	h.repoFollow()
	goToTab(h, "s1")
	goToTab(h, "b1")
	archived := slices.Clone(h.m.projects)
	i := slices.IndexFunc(archived, func(p protocol.ProjectInfo) bool { return p.ID == "ps" })
	archived[i].Archived = true // its tabs are kept
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: archived, Project: "pb"})
	h.press("ctrl+b", "shift+tab")
	if h.m.focused != "o1" {
		t.Fatalf("went to %q, want o1", h.m.focused)
	}
}

// oneList is the server's list with the window in project, and nothing else
// answered yet.
func oneList(h *harness, projects []protocol.ProjectInfo, project string) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: h.m.allTabs, Projects: projects, Project: project})
}

// emptyProject is stepProjects and Empty, which has no tabs.
var emptyProject = append(slices.Clone(stepProjects), protocol.ProjectInfo{ID: "pe", Name: "Empty"})

// A project the window only passes through, on its way to an empty one A has
// picked since, isn't one it was in.
func TestLastProjectWhenPassingThrough(t *testing.T) {
	h := stepWindow(t, "a1")
	oneList(h, emptyProject, "pa")
	h.answerAll()
	h.m.SelectProject("pb")
	h.update(nil)
	h.srv.take()
	h.m.SelectProject("pe")
	h.update(nil)
	oneList(h, emptyProject, "pb") // the answer to the first
	oneList(h, emptyProject, "pe")
	h.srv.take()
	if p := h.m.Selection().Project; p != "pe" {
		t.Fatalf("the window is in %q, want Empty", p)
	}
	back(h)
	if p := h.m.Selection().Project; p != "pa" {
		t.Fatalf("the key went to %q, want Alpha", p)
	}
}

// Nor is the top level, where the server starts a new connection, with the
// window in an empty project.
func TestLastProjectOverAReconnectInAnEmptyProject(t *testing.T) {
	h := stepWindow(t, "a1")
	oneList(h, emptyProject, "pa")
	h.answerAll()
	h.m.SelectProject("pe")
	h.answerAll()
	h.update(reconnectedMsg{h.srv})
	oneList(h, emptyProject, "")
	oneList(h, emptyProject, "pe")
	h.answerAll()
	if p := h.m.Selection().Project; p != "pe" {
		t.Fatalf("after the reconnect the window is in %q, want Empty", p)
	}
	back(h)
	if p := h.m.Selection().Project; p != "pa" {
		t.Fatalf("the key went to %q, want Alpha", p)
	}
}

// From Everything, picked on the repo's main agent, the project before Beta is
// still the one the key goes to when that's InOut, whose tab the agent is.
func TestLastProjectFromEverythingOnTheRepoAgent(t *testing.T) {
	h := repoWindow(t, "in1", 200, 60)
	h.repoFollow()
	goToTab(h, "b1")
	h.m.goToRepoAgent("in")
	h.repoFollow()
	h.update(nil)
	h.m.SelectEverything()
	h.repoFollow()
	h.update(nil)
	h.press("ctrl+b", "shift+tab")
	h.repoFollow()
	h.update(nil)
	if h.m.shell.scope != ScopeProject || h.m.viewed() != "in" {
		t.Fatalf("the key went to %+v, want InOut", h.m.Selection())
	}
	backTo(t, h, "again", "pb", "b1")
}

// What search shows on the way isn't a visit, unless A goes there.
func TestSearchIsNotAProjectVisit(t *testing.T) {
	for end, want := range map[string]string{"esc": "pb", "enter": "pa"} {
		h := stepWindow(t, "b1")
		goPick(h, "pa")
		h.tabsIn(append(slices.Clone(h.m.allTabs), protocol.TabInfo{ID: "c1", Name: "zebra", Kind: "shell", ProjectID: "pc"}), "pa")
		h.m.Focus(BlockProjects)
		h.press("/")
		searchFor(h, "zebra")
		h.answerAll()
		if p := h.m.Selection().Project; p != "pc" {
			t.Fatalf("search shows %q, want Gamma", p)
		}
		h.press(end)
		h.answerAll()
		h.update(nil)
		back(h)
		if p := h.m.Selection().Project; p != want {
			t.Errorf("after %s the key went to %q, want %q", end, p, want)
		}
	}
}

// Two presses go back to the main harness when that was what was open, and to
// the session at the top level when that was.
func TestLastProjectGoesBackToTheMainHarness(t *testing.T) {
	h := stepWindow(t, "a1")
	h.m.GoToFixed("", "harness")
	h.answerAll()
	h.update(nil)
	if !h.m.onMainHarness() {
		t.Fatalf("the window is at %+v, want the main harness", h.m.Selection())
	}
	back(h)
	wantPlace(t, h, "the first press", ScopeProject, "pa", "a1", BlockTerminal)
	back(h)
	if !h.m.onMainHarness() {
		t.Fatalf("the second press went to %+v, want the main harness", h.m.Selection())
	}
	h.m.SelectTab("l1")
	h.answerAll()
	back(h)
	back(h)
	if s := h.m.Selection(); s.Tab != "l1" {
		t.Fatalf("from l1 two presses went to %+v", s)
	}
}

// With the only other project archived there's nowhere to go, even though
// this one was visited before it.
func TestLastProjectWithTheOnlyOtherArchived(t *testing.T) {
	h := stepWindow(t, "a1")
	goPick(h, "pb")
	goPick(h, "pa")
	projects := slices.Clone(h.m.projects)
	projects[slices.IndexFunc(projects, func(p protocol.ProjectInfo) bool { return p.ID == "pb" })].Archived = true
	oneList(h, projects, "pa")
	back(h)
	if h.m.notice != noLastProject {
		t.Fatalf("notice %q, at %+v", h.m.notice, h.m.Selection())
	}
}

// A session of another project opened from Everything's lists is a visit to
// that project.
func TestLastProjectAfterASessionFromEverything(t *testing.T) {
	h := stepWindow(t, "b1")
	h.m.SelectEverything()
	h.answerAll()
	h.m.SelectTab("a1")
	h.answerAll()
	h.update(nil)
	back(h)
	if s := h.m.Selection(); s.Project != "pb" || s.Scope != ScopeProject {
		t.Fatalf("the key went to %+v, want Beta", s)
	}
}
