package app

// This file is the last project key (the prefix then shift+tab): it switches
// the window back to the project it was in before this one, as cd - does, and
// pressed again it comes back. The top level counts as a project. Going to the
// repo's main agent from a project doesn't leave it, as column 2 stays on it.
// Everything is a view of every project, so picking it is no visit.

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// noLastProject is what the bottom bar says with nowhere to go back to.
const noLastProject = "No other project to go back to"

// projectVisits is where the last project key goes back to.
type projectVisits struct {
	on     bool     // the window has been somewhere: where it starts is no visit
	in     string   // the project it's in, as column 2 lists it (viewed)
	tab    string   // the tab open there
	before []string // the projects it was in before, most recent first
	// harness is whether the main harness was open as it last left the top
	// level, which SelectProject doesn't go back to.
	harness bool
}

// noteProject remembers the project the window was in once it has gone on to
// another. It is still in the last one while it's on its way, even through a
// third, while search shows what it has found, and while a new window or
// connection waits to be put on its tab: the server starts both at the top
// level.
func (m *Model) noteProject() {
	v := &m.shell.visits
	onWay := m.showMoved && m.showTo != m.project || m.picked && m.pickedTo != m.project
	if m.rejoining || m.w == 0 || m.h == 0 || onWay || m.searching() != nil || !v.on && m.focused == "" {
		return
	}
	in := m.viewed()
	if m.shell.scope == ScopeEverything && v.on && m.focused == v.tab {
		return // picked from the repo's main agent, the window's project is the agent's own
	}
	if v.on && v.in != in {
		v.before = recentFirst(v.in, v.before)
		if v.in == "" {
			v.harness = v.tab != "" && v.tab == m.topHarnessID()
		}
	}
	v.on, v.in, v.tab = true, in, m.focused
}

// lastProject switches the window to the project it was in most recently
// other than this one, passing over any archived or deleted since. It lands
// as SelectProject does, on the session last open there, or on the main
// harness when that was open at the top level. With none, the bottom bar says
// so and nothing moves.
func (m *Model) lastProject() tea.Cmd {
	for _, id := range m.shell.visits.before {
		switch {
		case id == m.shell.visits.in || !m.projectLive(id):
		case id == "" && m.shell.visits.harness && m.topHarnessID() != "":
			return m.GoToFixed("", "harness")
		default:
			return m.SelectProject(id)
		}
	}
	m.notice = noLastProject
	return nil
}

// projectLive reports whether id is the top level or a project that is
// still there and not archived.
func (m *Model) projectLive(id string) bool {
	return id == "" || slices.ContainsFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == id && !p.Archived })
}
