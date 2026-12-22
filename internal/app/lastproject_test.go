package app

import (
	"slices"
	"testing"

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
	s := testSettings(t)
	h := start(t, s, 200, 60, nil)
	h.m.openOn = "b1"
	h.repoServer("")
	h.repoFollow()
	h.update(nil)
	backTo(t, h, "in a new window", "pb", "b1")
	if h.m.notice != noLastProject {
		t.Errorf("notice %q", h.m.notice)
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
