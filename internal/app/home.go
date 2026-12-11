package app

// This file is the home page: the top level and every project as one tree
// down the left of the tab area, archived projects folded at the bottom,
// and the highlighted row's details on the right. It shows over the tab A
// came from, which esc goes back to.

import (
	"cmp"
	"fmt"
	"github.com/AaronMachin/inout/internal/barorder"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// homeRowKind is what a row of the home page's tree is.
type homeRowKind int

const (
	homeTopRow      homeRowKind = iota // the top level
	homeProjectRow                     // a project
	homeArchivedRow                    // the heading over the archived projects
	homeTabRow                         // a tab, under its project or the top level
	homeRepoRow                        // a repo, in the by-repo view
)

// notInRepoHeading is the by-repo view's heading over tabs outside a git
// repo.
const notInRepoHeading = "Not in a repo"

// homeRow is one row of the home page's tree. project is the row's
// project ("" the top level), a tab row's being its tab's. In the by-repo
// view inRepo is set on every row and repo is the repo the row is under
// ("" for Not in a repo).
type homeRow struct {
	kind     homeRowKind
	project  string
	repo     string
	inRepo   bool
	name     string // a project's name
	ticket   string
	waiting  int // a project's tabs that need A or flagged A
	count    int // the archived heading's projects
	archived bool
	tab      protocol.TabInfo
	depth    int
}

// id is what the row's fold and highlight are kept by. In the by-repo
// view it starts with the repo, as a project can show under two.
func (r homeRow) id() string {
	if !r.inRepo {
		return r.viewID()
	}
	if r.kind == homeRepoRow {
		return "repo:" + r.repo
	}
	return r.repo + "|" + r.viewID()
}

// viewID is the row's id in the project view.
func (r homeRow) viewID() string {
	switch r.kind {
	case homeTopRow:
		return "top"
	case homeProjectRow:
		return "project:" + r.project
	case homeArchivedRow:
		return "archived"
	}
	return r.tab.ID
}

// label is the row's name as the tree shows it.
func (r homeRow) label() string {
	switch r.kind {
	case homeTopRow:
		return topLevelHeading
	case homeProjectRow:
		return cleanLine(r.name)
	case homeArchivedRow:
		return "Archived"
	case homeRepoRow:
		if r.repo == "" {
			return notInRepoHeading
		}
		return filepath.Base(r.repo)
	}
	return cleanLine(r.tab.Name)
}

// homePage is the home page's state, kept while the window runs so its
// folds and highlight are as A left them.
type homePage struct {
	rows     []homeRow
	sel, top int
	selID    string // the highlighted row, kept when the rows are made again
	folded   map[string]bool
	nav      *keys.Nav
	prefixed bool   // the prefix was just pressed
	search   *Input // the search being typed
	before   string // the row highlighted before the search
	naming   *Input // the new project's name being typed
	// asked is the project or session (detailsKey) whose details were
	// asked for while it is highlighted; details is the answers.
	asked   string
	askSeq  int
	details map[string]protocol.Message
	// folders is the worktree folder of each tab folder worked out so far
	// ("" while it is being worked out).
	folders map[string]string
	// byRepo is set while the tree is by repo, not by project.
	byRepo bool
	// gitRepos is, for each tab's Repo, whether it is a git repo (false
	// while it is being worked out too).
	gitRepos map[string]bool
	// dragging is the session row being dragged, from its press until it
	// is let go: onto a project's row it moves the session there.
	dragging string
	// pressed is the id of the row the mouse went down on, "" for none: a
	// release on the same row is a click.
	pressed string
}

// homeFoldersMsg brings worktree folders, and whether tabs' repos are git
// repos, worked out off the UI loop.
type homeFoldersMsg struct {
	folders map[string]string
	repos   map[string]bool
}

// homeShown reports whether the home page shows: open, or under a
// question it asked.
func (m *Model) homeShown() bool {
	return m.homePage != nil && (m.mode == modeHome || m.mode == modeConfirm && m.back == modeHome || m.mode == modeProjectPicker && m.picker != nil && m.picker.back == modeHome)
}

// openHome shows the home page with the row of the tab A is on
// highlighted. The float and the harness go, as they do when A changes tab.
// The caller runs homeFolders for the rows' folders.
func (m *Model) openHome() {
	m.walkBack = "" // a Back stop's Home is opened by landBack, which sets it again
	if m.homePage == nil {
		m.homePage = &homePage{folded: map[string]bool{"archived": true}, details: map[string]protocol.Message{}, folders: map[string]string{}, gitRepos: map[string]bool{}}
	}
	p := m.homePage
	p.nav, p.prefixed, p.search, p.naming, p.asked = keys.NewNav(m.set.Vim), false, nil, nil, ""
	if m.floatShown {
		m.hideFloat()
	}
	m.hideHarness()
	m.leaveCopy()
	m.syncShow()
	m.mode, m.popupShown = modeHome, false
	m.homeRebuild()
	if m.focused != "" {
		m.homeSelectTab(m.focused)
	}
	m.homeSync()
}

// closeHome takes the home page down, back to the tab under it.
func (m *Model) closeHome() {
	m.walkBack = ""
	if m.mode == modeHome {
		m.mode = modeTab
	}
	if p := m.homePage; p != nil {
		p.search, p.naming, p.prefixed = nil, nil, false
	}
}

// homeRebuild makes the tree again from the tabs and projects the server
// last sent, keeping the highlight on the same row while it is there.
func (m *Model) homeRebuild() {
	p := m.homePage
	var rows []homeRow
	if p.byRepo {
		rows = m.homeRepoRows()
	} else {
		rows = m.homeProjectRows()
	}
	was := homeRow{kind: homeArchivedRow}
	if p.sel >= 0 && p.sel < len(p.rows) {
		was = p.rows[p.sel]
	}
	p.rows = rows
	if len(rows) == 0 {
		p.sel, p.selID = 0, ""
		return
	}
	if at := slices.IndexFunc(rows, func(r homeRow) bool { return r.id() == p.selID }); at >= 0 {
		p.sel = at
	} else if p.selID == was.id() {
		// A tab or project that moved under another repo keeps the highlight.
		switch was.kind {
		case homeTabRow:
			m.homeSelectTab(was.tab.ID)
		case homeProjectRow:
			m.homeSelectProject(was.project)
		}
	}
	p.sel = max(min(p.sel, len(rows)-1), 0)
	p.sel = m.homeShownRow(p.sel)
	p.selID = rows[p.sel].id()
}

// homeProjectHeads is a row for each project, in the order the tree shows
// them: live ones as the server lists them, then ones only tabs name, then
// archived ones.
func (m *Model) homeProjectHeads() []homeRow {
	var live, archived []homeRow
	for _, pi := range m.projects {
		r := homeRow{kind: homeProjectRow, project: pi.ID, name: pi.Name, ticket: pi.Ticket}
		if pi.Archived {
			r.archived = true
			archived = append(archived, r)
			continue
		}
		r.waiting = pi.Waiting
		live = append(live, r)
	}
	listed := func(id string) bool {
		return slices.ContainsFunc(m.projects, func(pi protocol.ProjectInfo) bool { return pi.ID == id })
	}
	var unlisted []string
	for _, t := range m.allTabs {
		if t.ProjectID != "" && !listed(t.ProjectID) && !slices.Contains(unlisted, t.ProjectID) {
			unlisted = append(unlisted, t.ProjectID)
			live = append(live, homeRow{kind: homeProjectRow, project: t.ProjectID, name: t.ProjectID})
		}
	}
	return append(live, archived...)
}

// homeProjectRows is the tree by project: the top level, the live
// projects, then the archived ones under their heading.
func (m *Model) homeProjectRows() []homeRow {
	byProject := map[string][]protocol.TabInfo{}
	for _, t := range m.allTabs {
		byProject[t.ProjectID] = append(byProject[t.ProjectID], t)
	}
	var rows []homeRow
	add := func(head homeRow) {
		rows = append(rows, head)
		for _, t := range byProject[head.project] {
			rows = append(rows, homeRow{kind: homeTabRow, project: t.ProjectID, tab: t, depth: head.depth + 1 + t.Depth})
		}
	}
	add(homeRow{kind: homeTopRow})
	heads := m.homeProjectHeads()
	for i, head := range heads {
		if head.archived {
			if i == 0 || !heads[i-1].archived {
				n := len(heads) - i // the archived ones are last
				rows = append(rows, homeRow{kind: homeArchivedRow, count: n})
			}
			head.depth = 1
		}
		add(head)
	}
	return rows
}

// homeRepoRows is the tree by repo: each repo with a tab in it, by name
// then path, then Not in a repo; under each, the projects with tabs in it
// in the project view's order, then Top level; under those, their tabs in
// that repo. A tab keeps its nesting under a parent in the same repo and
// project, else sits directly under its project.
func (m *Model) homeRepoRows() []homeRow {
	byRepo := map[string][]protocol.TabInfo{}
	for _, t := range m.allTabs {
		repo := m.homeRepoOf(t)
		byRepo[repo] = append(byRepo[repo], t)
	}
	repos := slices.SortedFunc(maps.Keys(byRepo), func(a, b string) int {
		if (a == "") != (b == "") {
			if a == "" {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(filepath.Base(a), filepath.Base(b)), cmp.Compare(a, b))
	})
	waiting := func(tabs []protocol.TabInfo) int {
		n := 0
		for _, t := range tabs {
			if tabWaiting(t) {
				n++
			}
		}
		return n
	}
	heads := append(m.homeProjectHeads(), homeRow{kind: homeTopRow})
	var rows []homeRow
	for _, repo := range repos {
		tabs := byRepo[repo]
		rows = append(rows, homeRow{kind: homeRepoRow, repo: repo, inRepo: true, waiting: waiting(tabs)})
		for _, head := range heads {
			var in []protocol.TabInfo
			for _, t := range tabs {
				if t.ProjectID == head.project {
					in = append(in, t)
				}
			}
			if len(in) == 0 {
				continue
			}
			head.repo, head.inRepo, head.depth, head.waiting = repo, true, 1, waiting(in)
			rows = append(rows, head)
			depths := map[string]int{}
			for _, t := range in {
				d := 2
				if up, ok := depths[t.Parent]; ok && t.Parent != "" {
					d = up + 1
				}
				depths[t.ID] = d
				rows = append(rows, homeRow{kind: homeTabRow, project: t.ProjectID, repo: repo, inRepo: true, tab: t, depth: d})
			}
		}
	}
	return rows
}

// homeRepoOf is the repo tab is under in the by-repo view: its Repo once
// that is known to be a git repo, else "" for Not in a repo.
func (m *Model) homeRepoOf(t protocol.TabInfo) string {
	if t.Repo != "" && m.homePage.gitRepos[t.Repo] {
		return t.Repo
	}
	return ""
}

// homeDepths is the home page's tree: its rows' depths in order.
func (m *Model) homeDepths() []int {
	out := make([]int, len(m.homePage.rows))
	for i, r := range m.homePage.rows {
		out[i] = r.depth
	}
	return out
}

// homeShownMask is which rows of the home page's tree show: those not under
// a folded row.
func (m *Model) homeShownMask() []bool {
	p := m.homePage
	return treeShownRows(m.homeDepths(), func(i int) bool { return p.folded[p.rows[i].id()] })
}

// homeShownRows is the rows the tree draws, in order.
func (m *Model) homeShownRows() []int {
	var out []int
	for i, ok := range m.homeShownMask() {
		if ok {
			out = append(out, i)
		}
	}
	return out
}

// homeShownRow is row i if the tree draws it, else the folded row above
// it that hides it.
func (m *Model) homeShownRow(i int) int {
	return treeShownAt(m.homeDepths(), m.homeShownMask(), i)
}

// homeParent is the row row i is under, -1 at the root.
func (m *Model) homeParent(i int) int {
	rows := m.homePage.rows
	for j := i - 1; j >= 0; j-- {
		if rows[j].depth < rows[i].depth {
			return j
		}
	}
	return -1
}

// homeSelect highlights the row with id, unfolding the rows it is under.
func (m *Model) homeSelect(id string) {
	m.homeSelectFirst(func(r homeRow) bool { return r.id() == id })
}

// homeSelectTab highlights the first row of the tab with tabID, unfolding
// the rows it is under, in either view.
func (m *Model) homeSelectTab(tabID string) bool {
	return m.homeSelectFirst(func(r homeRow) bool { return r.kind == homeTabRow && r.tab.ID == tabID })
}

// homeSelectProject highlights the first row of project, unfolding the
// rows it is under, in either view.
func (m *Model) homeSelectProject(project string) bool {
	return m.homeSelectFirst(func(r homeRow) bool { return r.kind == homeProjectRow && r.project == project })
}

// homeSelectFirst highlights the first row that is, unfolding the rows it
// is under, and reports whether there was one.
func (m *Model) homeSelectFirst(is func(homeRow) bool) bool {
	p := m.homePage
	at := slices.IndexFunc(p.rows, is)
	if at < 0 {
		return false
	}
	for q := m.homeParent(at); q >= 0; q = m.homeParent(q) {
		delete(p.folded, p.rows[q].id())
	}
	p.sel, p.selID = at, p.rows[at].id()
	return true
}

// homeToggleView switches the tree between by project and by repo,
// keeping the same tab or project highlighted, else the first row.
func (m *Model) homeToggleView() {
	p := m.homePage
	var was homeRow
	if len(p.rows) > 0 {
		was = p.rows[p.sel]
	}
	p.byRepo = !p.byRepo
	p.sel, p.selID = 0, ""
	m.homeRebuild()
	switch {
	case len(p.rows) == 0:
	case was.kind == homeTabRow && m.homeSelectTab(was.tab.ID):
	case was.kind == homeProjectRow && m.homeSelectProject(was.project):
	default:
		p.sel, p.selID = 0, p.rows[0].id()
	}
}

// homeStep moves the highlight count rows down (up when negative) through
// the rows the tree draws, stopping at the ends.
func (m *Model) homeStep(count int) {
	p := m.homePage
	list := m.homeShownRows()
	if len(list) == 0 {
		return
	}
	at := max(slices.Index(list, p.sel), 0)
	p.sel = list[max(min(at+count, len(list)-1), 0)]
	p.selID = p.rows[p.sel].id()
}

// homeFold folds the highlighted row, or with it folded or nothing under
// it, moves to the row it is under; homeUnfold unfolds it.
func (m *Model) homeFold(fold bool) {
	p := m.homePage
	if len(p.rows) == 0 {
		return
	}
	id := p.rows[p.sel].id()
	has := treeHasChildren(m.homeDepths(), p.sel)
	switch {
	case !fold && has:
		delete(p.folded, id)
	case fold && has && !p.folded[id]:
		p.folded[id] = true
	case fold:
		if q := m.homeParent(p.sel); q >= 0 {
			p.sel, p.selID = q, p.rows[q].id()
		}
	}
}

// homeSync keeps the highlight in view and asks for the highlighted
// project's details when it has just been highlighted.
func (m *Model) homeSync() {
	p := m.homePage
	if p == nil || len(p.rows) == 0 {
		return
	}
	list := m.homeShownRows()
	at := max(slices.Index(list, p.sel), 0)
	_, rows := m.tabArea()
	p.top = max(min(p.top, at), at-rows+1, 0)
	r := p.rows[p.sel]
	ask := protocol.Message{Type: protocol.TypeProjectDetails, Project: r.project}
	switch {
	case r.kind == homeProjectRow:
	case r.kind == homeTabRow && r.project != "":
		ask.Tab = r.tab.ID // the session's own posts
	default:
		p.asked = ""
		return
	}
	if key := detailsKey(ask); p.asked != key {
		p.asked = key
		p.askSeq++
		ask.ID = "home-" + strconv.Itoa(p.askSeq)
		m.send(ask)
	}
}

// detailsKey is what a project-details ask or answer is kept by: the
// project, or "tab:" and the tab for a session's posts.
func detailsKey(msg protocol.Message) string {
	if msg.Tab != "" {
		return "tab:" + msg.Tab
	}
	return msg.Project
}

// homeDetailsCame keeps a project's details as the server sent them.
func (m *Model) homeDetailsCame(msg protocol.Message) {
	if m.homePage != nil {
		m.homePage.details[detailsKey(msg)] = msg
	}
}

// homeFolders works out, off the UI loop, the worktree folder of each
// tab folder not yet known; nil when they all are.
func (m *Model) homeFolders() tea.Cmd {
	p := m.homePage
	if p == nil {
		return nil
	}
	var dirs, repos []string
	for _, t := range m.allTabs {
		if _, ok := p.folders[t.Cwd]; !ok && t.Cwd != "" {
			p.folders[t.Cwd] = ""
			dirs = append(dirs, t.Cwd)
		}
		if _, ok := p.gitRepos[t.Repo]; !ok && t.Repo != "" {
			p.gitRepos[t.Repo] = false
			repos = append(repos, t.Repo)
		}
	}
	if len(dirs) == 0 && len(repos) == 0 {
		return nil
	}
	return func() tea.Msg {
		msg := homeFoldersMsg{folders: map[string]string{}, repos: map[string]bool{}}
		for _, d := range dirs {
			msg.folders[d] = worktreeOf(d)
		}
		for _, r := range repos {
			msg.repos[r] = repoIsGit(r)
		}
		return msg
	}
}

// homeFoldersCame keeps worktree folders and git repos worked out, the
// by-repo tree moving tabs to their repos.
func (m *Model) homeFoldersCame(msg homeFoldersMsg) {
	p := m.homePage
	if p == nil {
		return
	}
	for d, f := range msg.folders {
		p.folders[d] = f
	}
	for r, git := range msg.repos {
		p.gitRepos[r] = git
	}
	if p.byRepo && len(msg.repos) > 0 {
		m.homeRebuild()
		m.homeSync()
	}
}

// worktreeOf is worktreeFolder, swapped by tests whose folders aren't real.
var worktreeOf = worktreeFolder

// repoIsGit reports whether dir has a .git in it, swapped by tests whose
// folders aren't real.
var repoIsGit = func(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// worktreeFolder is the name of the checkout dir is in, as the floatterm's
// overview named it: the worktree's folder when it is in one, else the
// repo's (a worktree's .git is a file, the repo's a folder, and either
// ends the walk up), else dir's own name.
func worktreeFolder(dir string) string {
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return filepath.Base(d)
		}
		up := filepath.Dir(d)
		if up == d {
			return filepath.Base(dir)
		}
		d = up
	}
}

// homeKey is a key while the home page shows, with the text it types.
func (m *Model) homeKey(k, text string) tea.Cmd {
	p := m.homePage
	switch {
	case p.naming != nil:
		switch p.naming.Feed(k, text) {
		case Accepted:
			name := strings.TrimSpace(p.naming.Value())
			p.naming = nil
			if name != "" {
				m.send(protocol.Message{Type: protocol.TypeNewProject, Name: name})
				m.closeHome() // the server moves the window to its main agent
			}
		case Cancelled:
			p.naming = nil
		}
		return nil
	case p.search != nil:
		switch p.search.Feed(k, text) {
		case Accepted:
			p.search = nil
		case Cancelled:
			p.search = nil
			m.homeSelect(p.before)
		default:
			m.homeFind(p.search.Value())
		}
		m.homeSync()
		return nil
	case p.prefixed:
		// The prefix then an action leaves the home page for it; then h
		// again just leaves.
		p.prefixed = false
		a, ok := m.keymap.AfterPrefix(k)
		if !ok || a == keys.SendToTab {
			return nil
		}
		m.closeHome()
		switch {
		case a == keys.Home:
			return nil
		case a == keys.Palette:
			return m.openPalette(k == ":")
		}
		return m.do(a)
	case k == m.keymap.Prefix():
		p.prefixed = true
		return nil
	case len(k) == 1 && k[0] >= '1' && k[0] <= '9':
		// The number on a row goes there, as in the tab bar.
		if rows := barorder.Rows(m.allTabs, m.projects, ""); int(k[0]-'0') <= len(rows) {
			m.closeHome()
			m.goToRow(rows[k[0]-'1'])
		}
		return nil
	case m.walkKey(k):
		// Next and previous walk on from here, as from a tab.
		a, _ := m.keymap.Direct(k)
		return m.do(a)
	}
	var r homeRow // by repo with no tabs there are no rows
	if len(p.rows) > 0 {
		r = p.rows[p.sel]
	}
	switch k {
	case "esc", "q":
		m.closeHome()
		return nil
	case "enter":
		if len(p.rows) > 0 {
			m.homeEnter(r)
		}
		return nil
	case "l", "right":
		m.homeFold(false)
	case "h", "left":
		m.homeFold(true)
	case "n":
		p.naming = NewInput("", m.set.Vim)
		return nil
	case "m":
		if r.kind == homeTabRow {
			m.openProjectPicker(r.tab.ID)
		}
		return nil
	case "a":
		m.homeArchive(r)
		return nil
	case "r":
		m.homeToggleView()
	case "/":
		p.search, p.before = NewInput("", m.set.Vim), p.selID
		return nil
	case "ctrl+o":
		if r.kind == homeTabRow {
			p.askSeq++
			m.send(protocol.Message{Type: protocol.TypeOpenPR, ID: "home-pr-" + strconv.Itoa(p.askSeq), Tab: r.tab.ID})
		}
		return nil
	default:
		if a, ok := m.keymap.Direct(k); ok {
			m.closeHome()
			return m.do(a)
		}
		if !m.set.Vim {
			// j and k move whatever the vim setting.
			switch k {
			case "j":
				k = "down"
			case "k":
				k = "up"
			}
		}
		move, count, ok := p.nav.Feed(k)
		if !ok {
			return nil
		}
		_, rows := m.tabArea()
		page := max(rows/2, 1)
		all := len(p.rows)
		switch move {
		case keys.Up:
			m.homeStep(-count)
		case keys.Down:
			m.homeStep(count)
		case keys.HalfPageUp:
			m.homeStep(-page * count)
		case keys.HalfPageDown:
			m.homeStep(page * count)
		case keys.Top:
			m.homeStep(-all)
		case keys.Bottom:
			m.homeStep(all)
		}
	}
	m.homeSync()
	return nil
}

// homeFind highlights the first row whose name has q in it, any case,
// unfolding what it is under; with no match the highlight stays.
func (m *Model) homeFind(q string) {
	p := m.homePage
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		m.homeSelect(p.before)
		return
	}
	for _, r := range p.rows {
		if strings.Contains(strings.ToLower(r.label()), q) {
			m.homeSelect(r.id())
			return
		}
	}
}

// homeEnter goes where row r is: a tab, switching project if need be, or
// a project, or the top level. On the archived heading or a repo it folds
// or unfolds it; an archived project has nowhere to go.
func (m *Model) homeEnter(r homeRow) {
	switch {
	case r.kind == homeTabRow:
		m.closeHome()
		m.focusAsInput(r.tab.ID)
	case r.kind == homeArchivedRow || r.kind == homeRepoRow:
		m.homeFold(!m.homePage.folded[r.id()])
		m.homeSync()
	case r.archived:
	default:
		m.closeHome()
		m.send(protocol.Message{Type: protocol.TypeProject, Project: r.project})
	}
}

// homeArchive asks before archiving the project on row r, saying which
// of its tabs close and how many running programs stop with them.
func (m *Model) homeArchive(r homeRow) {
	if r.kind != homeProjectRow || r.archived {
		return
	}
	n, running := 0, 0
	for _, t := range m.allTabs {
		if t.ProjectID == r.project {
			n++
			if t.Running {
				running++
			}
		}
	}
	body := "It moves to Archived."
	if n > 0 {
		body = "Its " + plural(n, "tab") + " close"
		if running > 0 {
			body += ", stopping the " + plural(running, "program") + " running in them"
		}
		body += ". It moves to Archived, and its Claude sessions can be resumed later."
	}
	project := r.project
	m.ask("Archive "+r.label()+"?", body, "archive", "keep it", modeHome, func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeArchiveProject, Project: project})
		return nil
	})
}

// homeTreeCols is the most columns the tree takes; the details get the rest.
const homeTreeCols = 48

// homeTreeWidth is the columns the tree takes of a page w cells wide.
func homeTreeWidth(w int) int {
	if w >= 60 {
		return min(max(w*2/5, 24), homeTreeCols)
	}
	return w
}

// homeRowAt is the tree row under window cell x, y, or -1 when it is off
// the tree.
func (m *Model) homeRowAt(x, y int) int {
	tabW, _ := m.tabArea()
	ox, oy := m.tabOrigin()
	list := m.homeShownRows()
	j := min(m.homePage.top, len(list)) + y - oy
	if x < ox || x >= ox+homeTreeWidth(tabW) || y < oy || j >= len(list) {
		return -1
	}
	return list[j]
}

// homeMouse is the mouse while the home page shows. A click (a press and
// a release on the same row) goes there as Enter does, or on a fold arrow
// folds or unfolds. Pressing a session's row picks it up, and letting go
// on a project's row (or the top level's) moves the session there, with
// the tabs under it.
func (m *Model) homeMouse(msg tea.MouseMsg) {
	p := m.homePage
	e := msg.Mouse()
	switch msg.(type) {
	case tea.MouseClickMsg:
		p.dragging, p.pressed = "", ""
		if e.Button != tea.MouseLeft {
			return
		}
		i := m.homeRowAt(e.X, e.Y)
		if i >= 0 {
			p.pressed = p.rows[i].id()
		}
		if i >= 0 && p.rows[i].kind == homeTabRow {
			p.dragging = p.rows[i].tab.ID
		}
	case tea.MouseReleaseMsg:
		id, pressed := p.dragging, p.pressed
		p.dragging, p.pressed = "", ""
		i := m.homeRowAt(e.X, e.Y)
		if i < 0 {
			return
		}
		if pressed != "" && p.rows[i].id() == pressed {
			m.homeClick(i, e.X)
			return
		}
		if id == "" {
			return
		}
		r := p.rows[i]
		if r.kind != homeTopRow && (r.kind != homeProjectRow || r.archived) {
			return
		}
		if at := m.allTabIndex(id); at >= 0 && m.allTabs[at].ProjectID != r.project {
			m.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: id, Project: r.project})
		}
	}
}

// homeClick is a click on row i at window column x: on its fold arrow it
// folds or unfolds the row, anywhere else it goes there as Enter does.
func (m *Model) homeClick(i, x int) {
	p := m.homePage
	ox, _ := m.tabOrigin()
	p.sel, p.selID = i, p.rows[i].id()
	if x-ox == m.homeArrowCol(p.rows[i]) && treeHasChildren(m.homeDepths(), i) {
		if p.folded[p.selID] {
			m.homeFold(false)
		} else {
			m.homeFold(true)
		}
		m.homeSync()
		return
	}
	m.homeEnter(p.rows[i])
}

// homeView is the home page, w by h cells: the tree, a line, and the
// highlighted row's details.
func (m *Model) homeView(w, h int) string {
	p := m.homePage
	t := m.theme
	treeW := homeTreeWidth(w)
	list := m.homeShownRows()
	var tree []string
	for _, i := range list[min(p.top, len(list)):min(p.top+h, len(list))] {
		tree = append(tree, m.homeTreeRow(p.rows[i], i, treeW))
	}
	var details []string
	detailW := w - treeW - 3
	if detailW > 0 && len(p.rows) > 0 {
		details = m.homeDetails(p.rows[p.sel], detailW)
	}
	plain := lipgloss.NewStyle()
	line := plain.Foreground(t.Border).Render("│")
	var out []string
	for y := range h {
		row := strings.Repeat(" ", treeW)
		if y < len(tree) {
			row = tree[y]
		}
		if detailW > 0 {
			d := ""
			if y < len(details) {
				d = details[y]
			}
			row += " " + line + " " + fitStyled(ansi.Truncate(d, detailW, "…"), detailW, plain)
		}
		out = append(out, row)
	}
	return strings.Join(out, "\n")
}

// homeNumber is row r's number in the top level's list, as the bar shows
// it there: a project that isn't archived, or a tab at the top level. 0
// for any other row.
func (m *Model) homeNumber(r homeRow) int {
	var want barorder.Row
	switch {
	case r.kind == homeProjectRow && !r.archived:
		want.Project = r.project
	case r.kind == homeTabRow && r.tab.ProjectID == "":
		want.Tab = r.tab.ID
	default:
		return 0
	}
	return slices.Index(barorder.Rows(m.allTabs, m.projects, ""), want) + 1
}

// homeArrowCol is the column of row r's fold arrow in its tree row: past
// the number and its spaces, and the row's indent.
func (m *Model) homeArrowCol(r homeRow) int {
	numW := len(strconv.Itoa(len(barorder.Rows(m.allTabs, m.projects, ""))))
	return 1 + numW + 1 + depthCols*r.depth
}

// homeTreeRow is row r (row i) of the tree, w cells wide: indented by its
// depth, its fold arrow, then for a project its name and what's waiting,
// and for a tab its state, name and worktree folder.
func (m *Model) homeTreeRow(r homeRow, i, w int) string {
	p, t := m.homePage, m.theme
	bg := lipgloss.NewStyle()
	mark := " "
	if i == p.sel {
		bg, mark = bg.Background(t.Selected), selectedMark
	}
	text, muted := bg.Foreground(t.Text), bg.Foreground(t.Muted)
	arrow := " "
	if treeHasChildren(m.homeDepths(), i) {
		arrow = foldOpen
		if p.folded[r.id()] {
			arrow = foldShut
		}
	}
	num := ""
	if n := m.homeNumber(r); n > 0 {
		num = strconv.Itoa(n)
	}
	numW := len(strconv.Itoa(len(barorder.Rows(m.allTabs, m.projects, ""))))
	s := bg.Foreground(t.Text).Render(mark) + muted.Render(fmt.Sprintf("%*s ", numW, num)) + bg.Render(strings.Repeat(" ", depthCols*r.depth)) + muted.Render(arrow) + bg.Render(" ")
	switch r.kind {
	case homeTopRow:
		s += text.Bold(true).Render(r.label())
	case homeRepoRow:
		s += text.Bold(true).Render(r.label())
		if r.waiting > 0 {
			s += bg.Foreground(t.NeedsYou).Render(" ● " + strconv.Itoa(r.waiting))
		}
	case homeProjectRow:
		if r.archived {
			s += muted.Render(r.label())
		} else {
			s += text.Bold(true).Render(r.label())
		}
		if r.waiting > 0 {
			s += bg.Foreground(t.NeedsYou).Render(" ● " + strconv.Itoa(r.waiting))
		}
	case homeArchivedRow:
		s += muted.Render(r.label() + " (" + strconv.Itoa(r.count) + ")")
	case homeTabRow:
		glyph, colour := "·", t.Muted
		switch r.tab.State {
		case "needs_you":
			glyph, colour = "●", t.NeedsYou
		case "working":
			glyph, colour = "◌", t.Working
		case "done":
			glyph, colour = "✓", t.Done
		}
		s += bg.Foreground(colour).Render(glyph) + bg.Render(" ") + text.Render(r.label())
		// By repo, the folder only shows when it isn't the repo's own.
		if f := p.folders[r.tab.Cwd]; f != "" && (!r.inRepo || f != filepath.Base(r.repo)) {
			s += muted.Render("  " + f)
		}
	}
	return fitStyled(ansi.Truncate(s, w, "…"), w, bg)
}

// homeDetails is the details of row r, as lines w cells wide at most.
func (m *Model) homeDetails(r homeRow, w int) []string {
	t := m.theme
	title := lipgloss.NewStyle().Foreground(t.Accent).Bold(true)
	text := lipgloss.NewStyle().Foreground(t.Text)
	muted := lipgloss.NewStyle().Foreground(t.Muted)
	var out []string
	say := func(style lipgloss.Style, s string) {
		for _, l := range strings.Split(ansi.Wordwrap(s, w, ""), "\n") {
			out = append(out, style.Render(l))
		}
	}
	gap := func() { out = append(out, "") }
	say(title, r.label())
	switch r.kind {
	case homeTopRow, homeArchivedRow:
		if r.kind == homeArchivedRow {
			say(text, plural(r.count, "archived project"))
			break
		}
		tabs := m.allTabs
		if r.inRepo {
			tabs = slices.DeleteFunc(slices.Clone(tabs), func(tab protocol.TabInfo) bool { return m.homeRepoOf(tab) != r.repo })
		}
		waiting, n, _ := projectWaiting(tabs, "")
		say(text, plural(n, "tab")+" outside any project")
		if waiting > 0 {
			say(lipgloss.NewStyle().Foreground(t.NeedsYou), strconv.Itoa(waiting)+" waiting on you")
		}
	case homeRepoRow:
		if r.repo != "" {
			say(muted, folder(r.repo, m.home, 1<<16))
		}
		tabs, projects := 0, map[string]bool{}
		for _, tab := range m.allTabs {
			if m.homeRepoOf(tab) == r.repo {
				tabs++
				if tab.ProjectID != "" {
					projects[tab.ProjectID] = true
				}
			}
		}
		say(text, plural(tabs, "tab")+" in "+plural(len(projects), "project"))
		if r.waiting > 0 {
			say(lipgloss.NewStyle().Foreground(t.NeedsYou), strconv.Itoa(r.waiting)+" waiting on you")
		}
	case homeProjectRow:
		m.homeProjectDetails(r, say, gap, text, muted)
	case homeTabRow:
		m.homeTabDetails(r.tab, say, text, muted)
		if r.project != "" {
			gap()
			heading, none := "Its latest in the forum", "No forum posts from it yet"
			if r.tab.Kind == "forum" {
				// The forum tab writes nothing itself: it shows everyone's.
				heading, none = "Latest posts", "No forum posts yet"
			}
			if d, ok := m.homePage.details["tab:"+r.tab.ID]; ok {
				m.homePosts(d.Posts, heading, none, say, gap, text, muted)
			} else {
				say(muted, "Reading the forum…")
			}
		}
	}
	return out
}

// homeProjectDetails says what the home page knows of project row r: its
// ticket, what's waiting, its main agent's now line and its latest posts.
func (m *Model) homeProjectDetails(r homeRow, say func(lipgloss.Style, string), gap func(), text, muted lipgloss.Style) {
	t := m.theme
	if r.ticket != "" {
		say(text, "Ticket "+cleanLine(r.ticket))
	}
	if r.archived {
		say(muted, "Archived")
		return
	}
	if r.waiting > 0 {
		say(lipgloss.NewStyle().Foreground(t.NeedsYou), strconv.Itoa(r.waiting)+" waiting on you")
	} else {
		say(muted, "Nothing waiting on you")
	}
	d, ok := m.homePage.details[r.project]
	gap()
	switch {
	case !ok:
		say(muted, "Reading the main agent and the forum…")
		return
	case d.Text != "":
		say(text, "Main agent now: "+cleanLine(d.Text))
	default:
		say(muted, "The main agent hasn't said what it's doing")
	}
	gap()
	m.homePosts(d.Posts, "Latest in the forum", "No forum posts yet", say, gap, text, muted)
}

// homePosts says posts under heading, each with who wrote it, its kind and
// how long ago, or none when there are none.
func (m *Model) homePosts(posts []protocol.ForumPost, heading, none string, say func(lipgloss.Style, string), gap func(), text, muted lipgloss.Style) {
	if len(posts) == 0 {
		say(muted, none)
		return
	}
	say(muted, heading)
	for _, post := range posts {
		gap()
		head := cleanLine(post.From) + " · " + cleanLine(post.Kind)
		if post.At > 0 {
			head += " · " + workingFor(m.now().Sub(time.Unix(post.At, 0))) + " ago"
		}
		say(muted, head)
		say(text, cleanLine(post.Text))
	}
}

// homeTabDetails says what the home page knows of tab: its role, what its
// Claude is doing and since when, what it last did, and its folder.
func (m *Model) homeTabDetails(tab protocol.TabInfo, say func(lipgloss.Style, string), text, muted lipgloss.Style) {
	t := m.theme
	if line := cleanLine(tab.RoleLine); line != "" {
		say(text, line)
	} else if label := roleLabel(tab); label != "" {
		say(text, "Started as "+label)
	}
	since := ""
	if tab.Since != 0 {
		since = spelledOut(m.now().Sub(time.Unix(tab.Since, 0)))
	}
	switch tab.State {
	case "needs_you":
		s := "Needs you"
		if q := cleanLine(tab.NeedsYou); q != "" {
			s += ": " + q
		}
		say(lipgloss.NewStyle().Foreground(t.NeedsYou), s)
		if since != "" {
			say(muted, "Waiting for "+since)
		}
	case "working":
		s := "Working"
		if since != "" {
			s += " for " + since
		}
		say(lipgloss.NewStyle().Foreground(t.Working), s)
	case "done":
		say(lipgloss.NewStyle().Foreground(t.Done), "Done")
		if since != "" {
			say(muted, "Idle for "+since)
		}
	default:
		if tab.Running {
			say(text, "Running")
		} else {
			say(muted, "Idle")
		}
	}
	if action := cleanLine(tab.LastAction); action != "" {
		say(text, "Last did: "+action)
	}
	if tab.Cwd != "" {
		say(muted, "In "+folder(tab.Cwd, m.home, 1<<16))
	}
}

// homeStrip is the strip while the home page shows: the name or search
// being typed, else the page's keys.
func (m *Model) homeStrip(mode, muted, text lipgloss.Style, hints func([][2]string) string) string {
	p := m.homePage
	switch {
	case p.naming != nil:
		return mode.Render("New project") + " " + text.Render(p.naming.Value())
	case p.search != nil:
		return "/" + p.search.Value()
	}
	move := "↑/↓"
	if m.set.Vim {
		move = "j/k"
	}
	view := "by repo"
	if p.byRepo {
		view = "by project"
	}
	// esc comes before the tab-only keys, so a narrow strip cuts those, not
	// the way out.
	pairs := [][2]string{{move, "move"}, {"enter", "go"}, {"l/h", "unfold/fold"}, {"n", "new project"}, {"a", "archive"}, {"/", "search"}, {"esc", "back"}, {"r", view}}
	if len(p.rows) > 0 && p.rows[p.sel].kind == homeTabRow {
		pairs = append(pairs, [2]string{"m", "move"}, [2]string{"ctrl+o", "open PR"})
	}
	s := mode.Render("Home") + "  " + hints(pairs)
	if m.notice != "" {
		s = text.Render(m.notice) + "  " + s
	}
	return s
}

// homeCursor is where the cursor goes while the home page shows: in the
// name or search being typed, else nowhere.
func (m *Model) homeCursor() *tea.Cursor {
	p := m.homePage
	switch {
	case p.naming != nil:
		return tea.NewCursor(min(len("New project ")+p.naming.Cursor(), m.w-1), m.h-1)
	case p.search != nil:
		return tea.NewCursor(min(1+p.search.Cursor(), m.w-1), m.h-1)
	}
	return nil
}

// homePaste puts pasted text into the name or search being typed, if one is.
func (m *Model) homePaste(s string) {
	p := m.homePage
	switch {
	case p.naming != nil:
		p.naming.Insert(s)
	case p.search != nil:
		p.search.Insert(s)
		m.homeFind(p.search.Value())
		m.homeSync()
	}
}
