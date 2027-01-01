package app

// This file is going to the tabs that are always there, the fixed ones: a
// project's harness, forum, board and notes, and the main harness and the
// top level's notes.
// Their rows and keys show them in the main area, as a session's row does.
// A project's key pressed again goes back to where A was (fixedKey), so the
// window keeps the places A left that way.

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/protocol"
)

// place is somewhere in the window A can go back to: what column 2 listed,
// the window's project, the open session and the block that had the keys.
type place struct {
	scope        Scope
	project, tab string
	block        BlockID
}

// placesState is what going to the fixed tabs and back has to remember.
type placesState struct {
	left []place // the places A left by a project's key, the last one last
	// now is where the last of those keys went, fixed being which fixed tab
	// that is, "" when it went back to now.tab. The selection being anywhere
	// else means A has gone another way, and left is forgotten.
	now   place
	fixed string
	// asked is what column 2 listed as a tab that isn't here yet was asked
	// for (askFixed).
	asked Scope
	// from is the project column 2 stays on when that tab comes, being the
	// repo's main agent, "" for none.
	from string
	// pages is the notes, forums and boards on their way to a pane (panepage.go).
	pages []pageAsk
	// session is each project's last open tab that isn't a fixed one.
	session map[string]string
}

// fixedTab is project's harness, forum, board or notes tab, as which says,
// and the main harness for the harness of "". It's "" when it isn't open.
func (m *Model) fixedTab(project, which string) string {
	if which == "harness" {
		if project == "" {
			return m.topHarnessID()
		}
		return m.mainAgentOf(project)
	}
	i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ProjectID == project && t.Kind == which })
	if i < 0 {
		return ""
	}
	return m.allTabs[i].ID
}

// fixedOf is which of the fixed tabs tab is, and whether it's one.
func (m *Model) fixedOf(tab string) (which string, ok bool) {
	t, ok := m.tabInfo(tab)
	switch {
	case !ok:
		return "", false
	case t.Kind == "forum", t.Kind == "board", t.Kind == "notes":
		return t.Kind, true
	case tab == m.topHarnessID(), tab == m.mainAgentOf(t.ProjectID):
		return "harness", true
	}
	return "", false
}

// staysPut says that tab is a fixed one, which can't be closed, renamed or
// moved, and reports whether it is.
func (m *Model) staysPut(tab string) bool {
	which, ok := m.fixedOf(tab)
	if ok {
		m.alwaysThere(which)
	}
	return ok
}

// alwaysThere is what staysPut says, for a row whose tab may not be open.
func (m *Model) alwaysThere(which string) {
	if which == repoAgentTab {
		which = "repo's main agent"
	}
	is := " is"
	if which == "notes" {
		is = " are"
	}
	m.notice = "The " + which + is + " always there"
}

// fixedRow is which fixed tab a row of column 2 is for, "" for any other row.
func fixedRow(kind listRowKind) string {
	switch kind {
	case lrRepoAgent:
		return repoAgentTab
	case lrHarness:
		return "harness"
	case lrForum:
		return "forum"
	case lrBoard:
		return "board"
	case lrNotes:
		return "notes"
	}
	return ""
}

// GoToFixed shows project's harness, forum, board or notes in the main area,
// as which says, with the keys, and has column 2 list the project. The harness
// and the notes of "" are the top level's. Going to one this way isn't a place
// to come back from: only a key is (fixedKey).
func (m *Model) GoToFixed(project, which string) tea.Cmd {
	if m.asksToStart(project, which) {
		return nil
	}
	return m.goToFixed(project, which)
}

// goToPost goes to project's forum with post open.
func (m *Model) goToPost(project, post string) tea.Cmd {
	m.send(protocol.Message{Type: protocol.TypeForumAt, Project: project, Text: post})
	return m.GoToFixed(project, "forum")
}

func (m *Model) goToFixed(project, which string) tea.Cmd {
	m.closeFloats()
	starts := m.startsHarness(project, which)
	if why := m.noFixed(project, which); why != "" && !starts {
		m.notice = why
		return nil
	}
	m.leaveSearch()
	m.shell.scope = ScopeProject
	var cmd tea.Cmd
	if starts {
		m.comesFixed(project, which)
	} else {
		cmd = m.showFixed(project, which)
	}
	m.Focus(BlockTerminal)
	m.selectionMoved()
	return cmd
}

// asksToStart asks before starting the harness of a project whose last one an
// agent closed, and reports whether it did. Its work was most likely
// finished, so looking in on the project shouldn't bring it back.
func (m *Model) asksToStart(project, which string) bool {
	p := m.projectInfo(project)
	if !p.MainFinished || !m.startsHarness(project, which) {
		return false
	}
	if of, w, coming := m.fixedComing(); coming && of == project && w == which {
		return false // A has said yes
	}
	m.closeFloats()
	m.ask("Start "+cleanLine(p.Name)+"'s harness again?",
		"An agent closed it. If the project is finished, a on its row in the projects list archives it.",
		"start it", "not now", func() tea.Cmd { return m.goToFixed(project, which) })
	return true
}

// noFixed is why there's no such tab to go to, "" when there is.
func (m *Model) noFixed(project, which string) string {
	switch {
	case project == "" && which != "harness" && which != "notes":
		return "The top level has no " + which
	case project != "" && which == "harness" && m.fixedTab(project, which) == "":
		return m.projectName(project) + " has no harness"
	}
	return ""
}

// startsHarness reports whether going to this fixed tab starts it: the harness
// of a project whose own has exited. Only going there does (GoToFixed). Landing
// on its row, on the way past, starts nothing (showFixed).
func (m *Model) startsHarness(project, which string) bool {
	return project != "" && which == "harness" && m.fixedTab(project, which) == "" &&
		slices.ContainsFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == project && !p.Archived })
}

// showFixed opens a fixed tab in the terminal, leaving the keys and what
// column 2 lists as they are: landing on its row. One that isn't open is
// asked for, once. So is the main harness whenever it isn't the open tab, as
// the server may start it fresh first.
func (m *Model) showFixed(project, which string) tea.Cmd {
	if m.startsHarness(project, which) {
		m.notice = m.projectName(project) + "'s harness isn't running. Enter starts it."
		return nil
	}
	if why := m.noFixed(project, which); why != "" {
		m.notice = why
		return nil
	}
	tab := m.fixedTab(project, which)
	startsFresh := project == "" && which == "harness"
	if tab != "" && (!startsFresh || tab == m.Selection().Tab) {
		return m.SelectTab(tab)
	}
	m.comesFixed(project, which)
	return nil
}

// comesFixed asks for a fixed tab, unless it's on its way already.
func (m *Model) comesFixed(project, which string) {
	if p, w, ok := m.fixedComing(); !ok || p != project || w != which {
		m.askFixed(project, which)
	} else {
		m.shell.places.asked = m.shell.scope // asked for by its row, and gone to now: its answer is for here
	}
}

// askFixed asks the server for a fixed tab. It answers with the tab, and the
// window goes there (fixedCame).
func (m *Model) askFixed(project, which string) {
	m.shell.places.asked = m.shell.scope
	switch which {
	case "harness":
		m.askTab(protocol.TypeHarness, project)
	case "forum":
		m.askTab(protocol.TypeForum, project)
	case "board":
		m.askTab(protocol.TypeBoard, project)
	case "notes":
		m.askTab(protocol.TypeNotes, project)
	}
}

// fixedComing is the fixed tab A has asked for that isn't here yet, and
// whether there is one. There's none once A has gone elsewhere.
func (m *Model) fixedComing() (project, which string, ok bool) {
	if m.forumAsked == "" || !m.isComing(m.forumAsked) {
		return "", "", false
	}
	return m.forumOf, m.forumKind, true
}

// fixedCame is the server's answer to message id, tab being ready. It reports
// whether the window went there. It doesn't when the message wasn't askFixed's,
// or A has gone elsewhere since (letFixedGo).
func (m *Model) fixedCame(id, tab string) bool {
	if m.pageCame(id, tab) {
		return false
	}
	if id == "" || id != m.forumAsked || tab == "" {
		return false
	}
	m.forumAsked = ""
	if m.shell.scope != m.shell.places.asked {
		return false
	}
	m.settled()
	if from := m.shell.places.from; from != "" {
		m.view(from, m.forumOf)
	}
	m.goToNew(tab)
	m.askCame(id, tab)
	return true
}

// fixedRefused is the server not opening the main harness asked for with id, and
// reports whether askFixed asked.
func (m *Model) fixedRefused(id string) bool {
	if id == "" || id != m.forumAsked {
		return false
	}
	m.forumAsked = ""
	return true
}

// fixedKey is a project's key: it goes to the harness, forum, board or notes
// of the project A is in, or from there back to where they were. That's the open
// tab's project, as the window's own is only as new as the server's last
// list, or with nothing open the window's. On the way to a project with no
// tabs it's that one, with nothing open in it. Pressed from another fixed tab
// that A came through it goes back to that one, so two keys never go to and
// fro for ever. A float over the tab it's for only closes.
func (m *Model) fixedKey(which string) tea.Cmd {
	p, covered := &m.shell.places, m.shell.float != nil
	m.closeFloats()
	s, project := m.Selection(), m.project
	if m.goingTo(m.focused) {
		s.Tab = m.focused // from a project with nothing open, as the list still has it
	}
	if m.goingEmpty() {
		s.Tab, project, p.left = "", m.pickedTo, nil // A has left where they'd go back to
	}
	if s.Tab != "" {
		project = m.projectOf(s.Tab)
	}
	if v := m.viewing(); v != "" {
		project = v
	}
	switch {
	case project == "" && which == "harness":
		m.notice = "The top level has no project harness"
		return nil
	case m.noFixed(project, which) != "" && !m.startsHarness(project, which):
		return m.GoToFixed(project, which) // which says so
	}
	here := place{s.Scope, project, s.Tab, m.shell.focus}
	if m.searching() != nil {
		here.block = BlockTerminal // search goes as the window moves
	}
	tab := m.fixedTab(project, which)
	ofProject, w, coming := m.fixedComing()
	coming = coming && ofProject == project && w == which
	if on := tab != "" && s.Tab == tab && s.Scope == ScopeProject; on && covered {
		return m.GoToFixed(project, which)
	} else if on || coming {
		return m.goBack(project)
	}
	if i := slices.IndexFunc(p.left, func(l place) bool { return l.scope == ScopeProject && l.tab == tab && tab != "" }); i >= 0 {
		p.left = p.left[:i]
	} else if here.tab != "" {
		p.left = append(p.left, here)
	}
	p.now, p.fixed = place{scope: ScopeProject, project: project}, which
	return m.GoToFixed(project, which)
}

// goBack goes to the last place A left by a project's key that's still
// there. With none it goes to the session project last had open, else its
// first, and with no sessions it stays where it is.
func (m *Model) goBack(project string) tea.Cmd {
	p := &m.shell.places
	for len(p.left) > 0 {
		to := p.left[len(p.left)-1]
		p.left = p.left[:len(p.left)-1]
		if m.isTab(to.tab) {
			return m.goToPlace(to)
		}
	}
	to := place{scope: ScopeProject, project: project, tab: m.lastSession(project), block: BlockTerminal}
	if rows := barorder.Rows(m.allTabs, m.projects, project); to.tab == "" && len(rows) > 0 {
		to.tab = rows[0].Tab
	}
	if to.tab == "" {
		return nil
	}
	return m.goToPlace(to)
}

// goToPlace puts the window back at to, with the keys where they were.
func (m *Model) goToPlace(to place) tea.Cmd {
	m.shell.places.now, m.shell.places.fixed = to, ""
	if to.tab == m.mainAgentOf(m.projectOf(to.tab)) {
		m.view(to.project, m.projectOf(to.tab))
	}
	m.leaveSearch()
	m.shell.scope = to.scope
	cmd := m.SelectTab(to.tab)
	m.Focus(to.block)
	return cmd
}

// placesMoved is the selection moving to now: the places A left are
// forgotten unless a project's key took them there, or is about to.
func (m *Model) placesMoved(prev, now Selection) {
	p := &m.shell.places
	tab := p.now.tab
	if p.fixed != "" {
		tab = m.fixedTab(p.now.project, p.fixed)
	}
	project, which, coming := m.fixedComing()
	coming = coming && project == p.now.project && which == p.fixed && now.Tab == prev.Tab
	if now.Scope != p.now.scope || now.Tab != tab && !coming {
		p.left = nil
	}
}

// keepSession notes the window's open tab as its project's last session,
// unless it's a fixed one.
func (m *Model) keepSession() {
	if _, fixed := m.fixedOf(m.focused); fixed {
		return
	}
	if m.shell.places.session == nil {
		m.shell.places.session = map[string]string{}
	}
	m.shell.places.session[m.project] = m.focused
}

// lastSession is the session project last had open in this window, "" when
// there's none or it has gone.
func (m *Model) lastSession(project string) string {
	t := m.shell.places.session[project]
	if !m.isTab(t) || m.projectOf(t) != project {
		return ""
	}
	return t
}

// harnessSlow is how long the main harness may take before the bottom bar
// says it's starting. One that's running answers sooner.
const harnessSlow = 200 * time.Millisecond

// harnessSlowMsg is the main harness having been asked for that long ago.
type harnessSlowMsg struct{}

// harnessComing reports whether A is on the way to the main harness in the
// main area, and the server hasn't answered.
func (m *Model) harnessComing() bool {
	return m.forumAsked != "" && m.forumKind == protocol.TypeHarness
}

// letFixedGo ends the main area's wait for a fixed tab, as A has gone
// elsewhere: what they type isn't for it, and its answer moves nothing. A show
// for another tab ends it too (sendShow). It leaves a float waiting for its own.
func (m *Model) letFixedGo() {
	if m.forumAsked != "" {
		m.forgetAsk(m.forumAsked)
		m.forumAsked = ""
	}
}

// slowTick wakes the window when the main harness has taken long enough to
// say so, nil when it isn't waited for, has already, or that's on its way.
func (m *Model) slowTick() tea.Cmd {
	left := harnessSlow - m.now().Sub(m.forumAt)
	if !m.harnessComing() || m.slowTicking || left <= 0 {
		return nil
	}
	m.slowTicking = true
	return tea.Tick(left, func(time.Time) tea.Msg { return harnessSlowMsg{} })
}

// barNotice is what the bottom bar says before its hints: the notice, else
// that the main harness is starting while what A types is kept for it, or how
// much is kept for a tab that's still to come back.
func (m *Model) barNotice() string {
	if m.notice == "" && m.shell.float == nil && m.harnessComing() && m.forTab() && m.comingAsk() == m.forumAsked && m.now().Sub(m.forumAt) >= harnessSlow {
		return harnessStarting
	}
	if !m.stoppedAt.IsZero() && strings.HasSuffix(m.notice, typeAgain) {
		return m.stopNotice()
	}
	if id := m.termID(); m.notice == "" && id != "" && m.isReturning(id) {
		if n := m.backCount(id); n != "" {
			return n + " kept, sent when it's back"
		}
	}
	return m.notice
}
