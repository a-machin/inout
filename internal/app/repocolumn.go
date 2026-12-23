package app

// This file is the repo's part of column 2 and the project float: the REPO
// rows, over PROJECT and SESSIONS, with the main agent of the repo's home and
// its board. Going to that agent from another project of the repo leaves
// column 2 on that project: the window's own project is then the home, as
// the open tab is the home's, and what A is viewing is kept here.

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// repoAgentTab is what the repo's main agent is called among the fixed rows
// (fixedRow) and the project float's tabs, where the project's own is
// "harness".
const repoAgentTab = "repo-agent"

// repoAsk is the ask for a repo's main agent the server hasn't answered: the
// message's id ("" for none) and the repo.
type repoAsk struct{ id, repo string }

// repoOf is the git root of the repo p is in, "" for none.
func repoOf(p protocol.ProjectInfo) string { return cmp.Or(p.Home, p.Repo) }

// isHome reports whether p is a repo's home: its main agent is the repo's.
func isHome(p protocol.ProjectInfo) bool { return p.Home != "" }

// projectNamed is the one of projects with the id, or an empty one when it
// isn't there.
func projectNamed(projects []protocol.ProjectInfo, id string) protocol.ProjectInfo {
	i := slices.IndexFunc(projects, func(p protocol.ProjectInfo) bool { return p.ID == id })
	if i < 0 {
		return protocol.ProjectInfo{}
	}
	return projects[i]
}

// projectInfo is project id, or an empty one when the window doesn't know it.
func (m *Model) projectInfo(id string) protocol.ProjectInfo { return projectNamed(m.projects, id) }

// homeOf is repo's home, an open one before an archived one.
func (m *Model) homeOf(repo string) (home protocol.ProjectInfo, ok bool) {
	for _, p := range m.projects {
		if repo != "" && p.Home == repo && (!ok || home.Archived) {
			home, ok = p, true
		}
	}
	return home, ok
}

// repoAgentOf is the main agent of the repo project is in, "" for none.
func (m *Model) repoAgentOf(project string) string {
	home, _ := m.homeOf(repoOf(m.projectInfo(project)))
	return m.mainAgentOf(home.ID)
}

// viewState is A viewing a project from its repo's main agent.
type viewState struct {
	project string // the project, "" for none
	home    string // the repo's home, whose main agent that is
	// last is the project each home's main agent was last viewed from, "" for
	// the home itself: going back to the agent goes back to that too.
	last map[string]string
}

// viewing is the project A went to the repo's main agent from, while that's
// open, or while the window is on its way there or back, else "".
func (m *Model) viewing() string {
	v := m.shell.view
	if v.project == "" || m.shell.scope != ScopeProject || m.picked {
		return ""
	}
	if m.isTab(m.focused) && (m.focused == m.mainAgentOf(v.home) || m.projectOf(m.focused) == v.project) {
		return v.project
	}
	return ""
}

// viewed is the project column 2 lists: the one A is viewing, else the
// window's. On the way to another project it's still the one A is leaving.
func (m *Model) viewed() string {
	if v := m.shell.view; v.project != "" && m.shell.scope == ScopeProject && m.project == v.home {
		return v.project
	}
	return cmp.Or(m.viewing(), m.project)
}

// view has column 2 list project while the main agent of home is open, or home
// itself when project is that or "".
func (m *Model) view(project, home string) {
	if project == home || home == "" {
		project = ""
	}
	m.shell.view.project, m.shell.view.home = project, home
}

// viewFrom keeps column 2 on the project it lists as the window goes to the
// main agent of home.
func (m *Model) viewFrom(home string) {
	if m.shell.scope == ScopeProject {
		m.view(m.viewed(), home)
	}
}

// viewAgain is view as it last was with tab open, when that's a repo's main
// agent: A is going back to it.
func (m *Model) viewAgain(tab string) {
	home := m.projectOf(tab)
	if v := m.shell.view.last[home]; v != "" && tab == m.mainAgentOf(home) && !m.isArchived(v) {
		m.view(v, home)
	}
}

// viewMoved ends viewing a project once A has gone on from it, and the server
// has the window there: until then the window's project is still the last
// one's. Everything picked ends it too, and so does archiving the project.
func (m *Model) viewMoved() {
	v := &m.shell.view
	at := m.projectOf(m.focused)
	agent := m.focused != "" && m.focused == m.mainAgentOf(v.home)
	switch {
	case v.project == "":
	case m.shell.scope != ScopeProject, m.isArchived(v.project),
		!agent && !m.showMoved && !m.picked && m.isTab(m.focused) && m.project == at:
		v.project = ""
	}
	if home := m.projectInfo(at); isHome(home) && m.focused == m.mainAgentOf(at) && m.shell.scope == ScopeProject && !m.nothingOpen() {
		if v.last == nil {
			v.last = map[string]string{}
		}
		v.last[at] = v.project
	}
}

// viewingTab is where a new tab opens from while A is viewing a project from
// the repo's main agent: a tab of that project, or the project itself when it
// has none. Both are "" when the open tab is the project's own.
func (m *Model) viewingTab() (tab, project string) {
	v := m.viewing()
	if v == "" || m.projectOf(m.focused) == v {
		return "", ""
	}
	if t := m.lastSession(v); t != "" {
		return t, ""
	}
	if i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ProjectID == v }); i >= 0 {
		return m.allTabs[i].ID, ""
	}
	return "", v
}

// landOnRepoAgent opens the main agent of home, leaving the keys and column 2
// where they are. One that isn't running waits for enter.
func (m *Model) landOnRepoAgent(home string) tea.Cmd {
	if m.mainAgentOf(home) == "" {
		return nil
	}
	m.viewFrom(home)
	return m.showFixed(home, "harness")
}

// goToRepoAgent goes to the main agent of home with the keys, leaving column 2
// where it is. One that isn't running is started, and gone to when it's there.
func (m *Model) goToRepoAgent(home string) tea.Cmd {
	if m.mainAgentOf(home) == "" {
		from := m.viewed()
		cmd := m.GoToFixed(home, "harness")
		if project, which, ok := m.fixedComing(); ok && project == home && which == "harness" {
			m.shell.places.from = from // askTab forgets the last ask's
		}
		return cmd
	}
	m.viewFrom(home)
	return m.GoToFixed(home, "harness")
}

// makeRepoAgent asks the server for a main agent for the repo of the project
// column 2 lists, a home for it first when it has none. That starts a Claude,
// so only enter or a click on its row does this.
func (m *Model) makeRepoAgent() {
	m.makeRepoAgentFor(m.projectInfo(m.viewed()))
}

// makeRepoAgentFor is makeRepoAgent for the repo of project p.
func (m *Model) makeRepoAgentFor(p protocol.ProjectInfo) {
	if m.shell.repoAsk.repo == repoOf(p) {
		return // on its way
	}
	m.newSeq++
	m.shell.repoAsk = repoAsk{id: "repo-home-" + strconv.Itoa(m.newSeq), repo: repoOf(p)}
	m.send(protocol.Message{Type: protocol.TypeRepoHome, ID: m.shell.repoAsk.id, Project: p.ID})
}

// repoAnswered is the server's answer to message id, or its refusal.
func (m *Model) repoAnswered(id string) {
	if id != "" && id == m.shell.repoAsk.id {
		m.shell.repoAsk = repoAsk{}
	}
}

// repoLabel is what repo is called: its folder, with as many of the folders
// it's in as tell it from another repo in projects ("work/app").
func repoLabel(projects []protocol.ProjectInfo, repo string) string {
	parts := strings.Split(strings.Trim(repo, "/"), "/")
	for n := 1; n < len(parts); n++ {
		name := strings.Join(parts[len(parts)-n:], "/")
		if !slices.ContainsFunc(projects, func(p protocol.ProjectInfo) bool {
			other := repoOf(p)
			return !p.Archived && other != repo && strings.HasSuffix(other, "/"+name)
		}) {
			return cleanLine(name)
		}
	}
	return cleanLine(strings.Join(parts, "/"))
}

// projectLabel is what p is called: a repo's home is called what the repo is,
// as the repo's heading in column 1 is that project. An archived one has its
// own name again.
func projectLabel(projects []protocol.ProjectInfo, p protocol.ProjectInfo) string {
	if isHome(p) && !p.Archived {
		return repoLabel(projects, p.Home)
	}
	return cleanLine(p.Name)
}

// repoAgentName is what repo's main agent is called.
func repoAgentName(projects []protocol.ProjectInfo, repo string) string {
	return repoLabel(projects, repo) + " main agent"
}

// repoRows is the REPO section for project p: the repo's main agent, or the
// offer to make one, and its board. None when p is in no repo. The rows show
// no keys.
func repoRows(m *Model, p protocol.ProjectInfo, now time.Time) []listRow {
	repo := repoOf(p)
	if repo == "" {
		return nil
	}
	rows := []listRow{{Kind: lrText}, {Kind: lrHeading, Group: "repo", Left: "REPO", Selectable: true}}
	home, ok := m.homeOf(repo)
	switch {
	case ok && !home.Archived:
		r := listRow{Kind: lrRepoAgent, Symbol: "✳", Left: repoAgentName(m.projects, repo), Selectable: true, Tab: m.mainAgentOf(home.ID)}
		if t, up := m.tabInfo(r.Tab); up {
			_, r.Right = stateRight(t, now)
		} else if project, which, coming := m.fixedComing(); m.shell.repoAsk.repo == repo || coming && project == home.ID && which == "harness" {
			r.Right = "starting"
		} else {
			r.Right = "stopped"
		}
		rows = append(rows, r)
	case ok:
		rows = append(rows, listRow{Kind: lrNote, Left: "Its home, " + cleanLine(home.Name) + ", is archived", Dim: true})
	case m.shell.repoAsk.repo == repo:
		rows = append(rows, listRow{Kind: lrRepoOffer, Symbol: "+", Left: "Adding a main agent…", Selectable: true})
	default:
		rows = append(rows, listRow{Kind: lrRepoOffer, Symbol: "+", Left: "No main agent · add one", Selectable: true})
	}
	board := boardRowOf(m, p)
	if p.BoardTodo == 0 && p.BoardDoing == 0 {
		board.Right = "" // its key, elsewhere
	}
	return append(rows, board)
}

// repoFloatTabs is the project float's own tabs in column 2's order: the
// repo's main agent and board first for a project in a repo, and in the home
// the one main agent once. Any other float's are as they are.
func (m *Model) repoFloatTabs(f *scopeFloat, tabs []FloatTab) []FloatTab {
	p := m.projectInfo(f.project)
	repo := repoOf(p)
	if f.scope != ProjectFloat || repo == "" {
		return tabs
	}
	var first, rest []FloatTab
	if home, ok := m.homeOf(repo); ok && !home.Archived && !isHome(p) {
		first = append(first, FloatTab{Name: repoAgentTab, Mark: "✳", Title: repoAgentName(m.projects, repo), Find: (*Model).repoAgentOf})
	}
	for _, t := range tabs {
		switch {
		case t.Name == "harness" && isHome(p):
			t.Title = repoAgentName(m.projects, repo)
			first = append([]FloatTab{t}, first...)
		case t.Name == protocol.TypeBoard:
			first = append(first, t)
		default:
			rest = append(rest, t)
		}
	}
	return append(first, rest...)
}

// firstOwnTab is the tab a project's float opens on the first time: the
// project's harness, which the repo's agent isn't.
func firstOwnTab(tabs []FloatTab) string {
	if i := slices.IndexFunc(tabs, func(t FloatTab) bool { return t.Name == "harness" }); i >= 0 {
		return tabs[i].Name
	}
	return tabs[0].Name
}
