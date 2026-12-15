package app

// This file is opening and closing the harnesses, the main one and each
// project's, which show as floats (harnessfloat.go). Opening one asks the
// server for it: the server may start the main one fresh first, and only
// says which tab it is once it's ready to show.

import (
	"slices"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// harnessNoProject is the notice for a project's harness with no project
// highlighted in column 1.
const harnessNoProject = "No project highlighted. Pick one in column 1 for its harness."

// mainAgentID is the window's project's main agent tab, "" outside a project
// or when the project has none.
func (m *Model) mainAgentID() string { return m.mainAgentOf(m.project) }

// mainAgentOf is project's main agent tab, which is its harness, "" when it
// has none or project is "".
func (m *Model) mainAgentOf(project string) string {
	if project == "" {
		return ""
	}
	if i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ID != "" && t.ProjectID == project && t.Key == "main" }); i >= 0 {
		return m.allTabs[i].ID
	}
	return ""
}

// topHarnessID is the main harness's tab, "" when there is none yet.
func (m *Model) topHarnessID() string {
	if i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.Role == "harness" }); i >= 0 {
		return m.allTabs[i].ID
	}
	return ""
}

// projectHarnessKey is the key for the highlighted project's harness. It
// closes any project's harness that's open, as that float's line says it
// does. With no project highlighted it only says so.
func (m *Model) projectHarnessKey() tea.Cmd {
	if f := m.openHarnessFloat(); f != nil && f.project != "" {
		return m.CloseFloat()
	}
	s := m.Selection()
	if s.Scope == ScopeEverything || s.Project == "" {
		m.notice = harnessNoProject
		return nil
	}
	return m.ToggleHarness(s.Project)
}

// ToggleHarness closes project's harness ("" for the main one) when it's
// the open float, and otherwise opens it in place of any other float. For a
// project with no main agent that is the main harness.
func (m *Model) ToggleHarness(project string) tea.Cmd {
	if m.harnessIsUp(project) {
		return m.CloseFloat()
	}
	return m.OpenHarness(project)
}

// harnessOf is the project whose harness opens for project: its own, or ""
// (the main one) when it has no main agent.
func (m *Model) harnessOf(project string) string {
	if m.mainAgentOf(project) == "" {
		return ""
	}
	return project
}

// harnessIsUp reports whether the open float is what OpenHarness(project)
// opens.
func (m *Model) harnessIsUp(project string) bool {
	f := m.openHarnessFloat()
	return f != nil && f.project == m.harnessOf(project)
}

// OpenHarness opens project's harness, the main one for "" or for a project
// with no main agent, unless it's open already. The project may be one the
// window isn't in: the server then moves the window there, and closing the
// float goes back to the tab A came from.
func (m *Model) OpenHarness(project string) tea.Cmd {
	if m.harnessIsUp(project) {
		return nil
	}
	if !m.harnessFits() {
		m.notice = tooSmallFor(theHarness)
		return nil
	}
	of := m.harnessOf(project)
	m.harnessSeq++
	f := &harnessFloat{project: of, ask: "harness-" + strconv.Itoa(m.harnessSeq)}
	cmd := m.OpenFloat(f)
	m.send(protocol.Message{Type: protocol.TypeHarness, ID: f.ask, Project: of})
	if of != project {
		m.notice = m.projectName(project) + " has no harness yet, so this is the main one."
	}
	return cmd
}
