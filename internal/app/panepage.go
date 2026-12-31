package app

// This file is what can go in a pane: any open tab, and a project's notes,
// forum and board, which have a row in column 2 before they're ever opened. One
// that isn't open yet is asked for without leaving the session the user is in, and
// goes in its pane when it's here.

import (
	"slices"
	"strconv"
	"time"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// paneTab is what's picked to go in a pane: tab, or project's notes, forum or
// board when kind says one, open or not.
type paneTab struct{ tab, kind, project string }

// pageAsk is a page asked for, with message id, to go in a pane.
type pageAsk struct {
	id     string
	page   paneTab
	beside besidePane
	at     time.Time
}

// paneTabNow is p's tab, "" for a page that isn't open, and false when p can't
// go in a pane any more.
func (m *Model) paneTabNow(p paneTab) (tab string, ok bool) {
	if p.kind != "" {
		return m.pageTab(p.project, p.kind), true
	}
	return p.tab, m.isTab(p.tab)
}

// pageTab is project's notes, forum or board tab, "" when it isn't open. The
// projects of a repo have one board between them, which is in the project that
// last went to it.
func (m *Model) pageTab(project, kind string) string {
	tab, repo := m.fixedTab(project, kind), repoOf(m.projectInfo(project))
	if tab != "" || kind != "board" || repo == "" {
		return tab
	}
	for _, t := range m.allTabs {
		if t.Kind == "board" && t.ProjectID != "" && repoOf(m.projectInfo(t.ProjectID)) == repo {
			return t.ID
		}
	}
	return ""
}

// paneTabName is what p is called while it's dragged or picked.
func (m *Model) paneTabName(p paneTab) string {
	if p.kind != "" {
		return m.paneName(protocol.TabInfo{Kind: p.kind, ProjectID: p.project})
	}
	t, _ := m.tabInfo(p.tab)
	return m.paneName(t)
}

// putInPane puts p on a side of the pane showing at, and reports whether it did.
// The bottom bar says why not, or that it's on its way, or has left another
// split. The keys stay where they are, open or not.
func (m *Model) putInPane(p paneTab, at string, side layout.Side) bool {
	tab, ok := m.paneTabNow(p)
	switch {
	case !ok:
		m.notice = splitTabGone
		return false
	case tab == "":
		return m.askPage(p, at, side)
	}
	was := m.splitWith(tab)
	moved := was >= 0 && was != m.splitWith(at)
	if !m.AddPane(tab, at, side) {
		return false
	}
	m.shell.list.forumTabs(m) // a forum's posts are on show now
	t, _ := m.tabInfo(tab)
	if p.kind == "board" && t.ProjectID != p.project {
		m.send(protocol.Message{Type: protocol.TypeBoard, Project: p.project, Tab: tab, Stay: true}) // it's this project's now, as when the user goes to it
	}
	if moved {
		m.notice = sessionName(m.projects, t) + " moved here from another split"
	}
	return true
}

// askPage asks the server to open page p and leave the window where it is. One
// already on its way goes to the new place instead.
func (m *Model) askPage(p paneTab, at string, side layout.Side) bool {
	switch {
	case !slices.Contains(m.sidesFor("", at), side):
		m.notice = noPaneRoom
		return false
	case m.link != linkUp:
		m.notice = pageLate(p.kind)
		return false
	}
	m.notice = m.pageOpening(p)
	places := &m.shell.places
	if i := slices.IndexFunc(places.pages, func(a pageAsk) bool { return a.page == p }); i >= 0 {
		places.pages[i].beside, places.pages[i].at = besidePane{at, side}, m.now()
		return true
	}
	m.askSeq++
	ask := pageAsk{id: p.kind + "-pane-" + strconv.Itoa(m.askSeq), page: p, beside: besidePane{at, side}, at: m.now()}
	places.pages = append(places.pages, ask)
	m.send(protocol.Message{Type: p.kind, ID: ask.id, Project: p.project, Stay: true})
	return true
}

func (m *Model) pageOpening(p paneTab) string { return "Opening " + m.paneTabName(p) }

// takePage is the page asked for with message id, which is waited on no more.
func (m *Model) takePage(id string) (pageAsk, bool) {
	pages := &m.shell.places.pages
	i := slices.IndexFunc(*pages, func(a pageAsk) bool { return a.id == id })
	if i < 0 {
		return pageAsk{}, false
	}
	a := (*pages)[i]
	*pages = slices.Delete(*pages, i, i+1)
	return a, true
}

// pageCame is the server's answer to message id, tab being ready, and reports
// whether it was for a page asked for here. When its pane or the room has gone,
// it's left as an open tab.
func (m *Model) pageCame(id, tab string) bool {
	a, ok := m.takePage(id)
	if !ok {
		return false
	}
	if m.notice == m.pageOpening(a.page) {
		m.notice = ""
	}
	switch {
	case !m.isTab(tab):
		m.notice = pageLate(a.page.kind)
	case !m.isTab(a.beside.tab):
		m.notice = paneHadGone
	case !m.splitFits(m.besideIn(tab, a.beside.tab, a.beside.side)):
		m.notice = paneRoomGone
	default:
		side := m.inSide()
		m.putInPane(paneTab{tab: tab}, a.beside.tab, a.beside.side)
		if side {
			m.Focus(BlockSide) // the user has gone into it since, and may be typing
		}
	}
	return true
}

// pagesLost forgets the pages asked for, the server that was to open them having
// gone.
func (m *Model) pagesLost() {
	if pages := m.shell.places.pages; len(pages) > 0 {
		m.notice, m.shell.places.pages = pageLate(pages[0].page.kind), nil
	}
}

// pageRefused is the server failing message id. Any other than a page's
// changes nothing.
func (m *Model) pageRefused(id string) { m.takePage(id) }

// pagesLate stops waiting for the pages asked for too long ago, and says so.
func (m *Model) pagesLate() {
	pages := &m.shell.places.pages
	*pages = slices.DeleteFunc(*pages, func(a pageAsk) bool {
		late := m.now().Sub(a.at) >= awaitFor
		if late {
			m.notice = pageLate(a.page.kind)
		}
		return late
	})
}

// pageLate says that a page didn't open.
func pageLate(kind string) string { return "The " + kind + " didn't open" }

// closedPages is project's notes, forum and board that aren't open, for the list
// of what can go in a split.
func (m *Model) closedPages(project string) []paneTab {
	var out []paneTab
	if m.projectInfo(project).Archived {
		return nil
	}
	for _, kind := range []string{"notes", "forum", "board"} {
		if m.noFixed(project, kind) == "" && m.pageTab(project, kind) == "" {
			out = append(out, paneTab{kind: kind, project: project})
		}
	}
	return out
}

// draggedRow is what row r of column 2 drags, and why it can't be a pane.
func (b *listBlock) draggedRow(m *Model, r listRow) (p paneTab, why string) {
	p.tab = r.Tab
	switch r.Kind {
	case lrNotes, lrForum, lrBoard:
		return paneTab{tab: r.Tab, kind: fixedRow(r.Kind), project: b.harnessProject(m, r)}, ""
	case lrOverview, lrCatchUp:
		return p, r.Left + " is a page, so it can't be a pane"
	case lrRepoOffer:
		return p, "There's no main agent to put in a pane"
	case lrText:
		return p, r.Left + " opens over the window, so it can't be a pane"
	case lrServer:
		return p, "Drag the server's tab, which is with the sessions"
	case lrHarness, lrRepoAgent:
		p.project = b.harnessProject(m, r)
		if !m.isTab(r.Tab) {
			return p, harnessStopped
		}
	}
	if r.Float {
		return p, "This opens in its float, so it can't be a pane"
	}
	return p, ""
}

// harnessStopped is why a harness that isn't running can't be dragged. A drag
// never starts a Claude.
const harnessStopped = "It isn't running: enter on its row starts it"

// dragAt is what the Main harness's row at y in Projects drags. No other row
// there is a tab.
func (b *projectsBlock) dragAt(m *Model, y int) (p paneTab, why string) {
	rows := m.col1Shown()
	if b.edit != nil || b.arrowAt(m, rows, y) != 0 {
		return paneTab{}, ""
	}
	if i := b.rowAt(m, rows, y); i < 0 || rows[i].Kind != col1Harness {
		return paneTab{}, ""
	}
	if p.tab = m.topHarnessID(); p.tab == "" {
		why = harnessStopped
	}
	return p, why
}
