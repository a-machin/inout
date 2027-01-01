package app

// This file is the Projects block, column 1 under Everything: the harness,
// the top level, every project under its repo, and the archived ones.
// Moving through it switches the whole screen, as tabs do. Its rows are
// col1rows.go's; naming, renaming and archiving a project happen in its
// own row, in col1edit.go.

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// projectsBlock is the Projects block.
type projectsBlock struct {
	emptyBlock
	list rowList // the cursor, by col1Row.key, and the scroll
	// lost is set when the cursor's row went (its project was archived,
	// say): the cursor goes to the screen's project as soon as it can.
	lost bool
	edit *rowEdit     // the row being typed in or asked about, nil for none
	made *pendingMade // the project asked for and not yet come, nil for none
}

func newProjectsBlock() *projectsBlock { return &projectsBlock{} }

func (*projectsBlock) Title(m *Model) (left, right string) {
	if m.col1Strip() {
		return "", ""
	}
	return "PROJECTS", ""
}

// Rows is 0: Projects takes what Everything and the foot leave.
func (*projectsBlock) Rows(m *Model, w, avail int) int { return 0 }

// cursorRows is rows as the cursor sees them: their keys. What shows with
// no projects isn't a row to land on.
func cursorRows(rows []col1Row) []row {
	var out []row
	for _, r := range rows {
		if r.Kind != col1Empty {
			out = append(out, row{key: r.key()})
		}
	}
	return out
}

// home puts the cursor on the screen's project, or on its repo's heading
// while that's folded, and reports whether there was one. With the main
// harness open that's ✳ Main harness.
func (b *projectsBlock) home(m *Model, rows []col1Row) bool {
	keys := cursorRows(rows)
	if m.onMainHarness() {
		return b.list.find(keys, harnessRow)
	}
	if b.list.find(keys, m.rowOf(m.viewed())) {
		return true
	}
	for _, p := range m.projects {
		if p.ID == m.viewed() && !p.Archived {
			return b.list.find(keys, repoRow(repoOf(p)))
		}
	}
	return false
}

// sync puts the cursor back on its row, which may have moved or gone.
// Without focus it follows the screen, so focus arriving from anywhere
// finds it on the current project.
func (b *projectsBlock) sync(m *Model, rows []col1Row, focused bool) {
	if b.edit != nil {
		return
	}
	found := b.list.find(cursorRows(rows), b.list.key)
	if focused && found && !b.lost {
		return
	}
	if b.home(m, rows) {
		b.lost = false
		return
	}
	if !found {
		b.lost = true
		b.list.at(cursorRows(rows), b.list.cur)
	}
}

// scroll keeps the cursor in sight, with a row to spare at either end, when
// it has moved or the block's height has changed, and gives the rows to
// draw, the first of them replaced by the heading of the group scrolled
// into: which repo a project is in always shows.
func (b *projectsBlock) scroll(rows []col1Row, h int) []col1Row {
	l := &b.list
	if at := b.place(rows); at != l.seen || h != l.h {
		spare := 1
		if h < 3 {
			spare = 0
		}
		if at-spare < l.top {
			l.top = at - spare
		}
		if at+spare >= l.top+h {
			l.top = at + spare - h + 1
		}
		l.seen = at
	}
	l.top = max(min(l.top, len(rows)-h), 0)
	l.h = h
	shown := slices.Clone(rows[l.top:min(l.top+h, len(rows))])
	if i := stickyAt(rows, l.top); i >= 0 && len(shown) > 1 {
		shown[0] = rows[i]
	}
	return shown
}

// stickyAt is the place of the heading drawn over the row at top, -1 when
// that row is drawn itself.
func stickyAt(rows []col1Row, top int) int {
	if top >= len(rows) || !rows[top].Indent {
		return -1
	}
	for i := top - 1; i >= 0; i-- {
		if rows[i].heading() {
			return i
		}
	}
	return -1
}

func (b *projectsBlock) View(m *Model, w, h int, focused bool) string {
	if h <= 0 || w <= 0 {
		return ""
	}
	if !focused && b.edit != nil {
		b.edit = nil // focus went elsewhere: the row goes back to what it was
	}
	rows := m.col1Shown()
	if b.edit != nil && b.edit.kind == editAddAgent {
		if _, has := m.homeOf(repoOf(m.projectInfo(b.edit.project))); has {
			b.edit = nil // it has one now
		}
	}
	b.sync(m, rows, focused)
	if b.edit != nil && !b.list.find(cursorRows(rows), b.edit.row) {
		b.edit = nil // its project went, or its repo's heading folded
	}
	if m.col1Strip() {
		return m.spin(b.viewStrip(m, rows, w, h, focused))
	}
	var out []string
	for _, r := range b.scroll(rows, h) {
		out = append(out, b.draw(m, r, w, focused && r.key() == b.list.key))
	}
	return m.spin(strings.Join(out, "\n"))
}

// movedFor is how long the row of a project that moved repo stays
// highlighted. It's a colour and nothing moves, so motion off keeps it.
const movedFor = 2 * time.Second

// movedMsg redraws once a moved project's highlight is over.
type movedMsg struct{}

// noteMoved marks a project whose stored repo is about to change, as
// project_set_repo changes it: its row jumps to another heading.
func (m *Model) noteMoved(next []protocol.ProjectInfo) {
	for _, p := range next {
		i := slices.IndexFunc(m.projects, func(o protocol.ProjectInfo) bool { return o.ID == p.ID })
		if i >= 0 && p.RepoStored && m.projects[i].Repo != p.Repo {
			m.moved, m.movedAt, m.movedDue = p.ID, m.now(), true
		}
	}
}

// movedTick schedules the redraw that ends a highlight just begun.
func (m *Model) movedTick() tea.Cmd {
	if !m.movedDue {
		return nil
	}
	m.movedDue = false
	return tea.Tick(movedFor, func(time.Time) tea.Msg { return movedMsg{} })
}

// justMoved reports whether project id is still highlighted for having moved.
func (m *Model) justMoved(id string) bool { return id == m.moved && m.now().Sub(m.movedAt) < movedFor }

// foldCells is how many cells at the start of a repo's heading fold it: the
// arrow and the one either side.
const foldCells = 3

// folds reports whether a click on cell x of row r folds it. A repo's heading
// opens anywhere but on its arrow, and the others have nothing to open.
func (r col1Row) folds(x int) bool {
	return r.Kind == col1Archived || r.Kind == col1Repo && (r.Repo == "" || !r.Alone && x < foldCells)
}

func (m *Model) isDropTarget(r col1Row) bool {
	to, ok := m.dropTarget()
	return ok && to.key() == r.key()
}

// draw is row r, w cells wide.
func (b *projectsBlock) draw(m *Model, r col1Row, w int, selected bool) string {
	if b.edit != nil && r.key() == b.edit.row {
		return b.edit.draw(m, w)
	}
	t := m.theme
	selected = selected || r.isProject() && m.justMoved(r.Project)
	l := col1Line{open: r.Open, selected: selected, drop: m.isDropTarget(r), name: seg{text: r.Label, fg: t.Text}}
	indent := ""
	if r.Indent {
		indent = "  "
	}
	if r.Kind == col1Project && r.Own != nil {
		l.lead = []seg{{text: projectMark + " ", fg: r.Own}}
		if r.Num > 0 {
			l.lead = append(l.lead, seg{text: strconv.Itoa(r.Num) + " ", fg: t.Muted})
		}
	} else if r.Num > 0 {
		l.lead = []seg{{text: indent + strconv.Itoa(r.Num) + " ", fg: t.Muted}}
	} else if indent != "" {
		l.lead = []seg{{text: indent}}
	}
	switch r.Kind {
	case col1Harness:
		l = m.mainHarnessLine(l, r, w)
	case col1Top:
		l.name.text = "⌂ " + r.Label
		l.right = m.countSegs(r.Counts)
		if len(l.right) == 0 {
			l.name.fg = t.Muted
		}
	case col1Repo, col1Archived:
		fg := r.Colour
		if r.Own != nil {
			fg = r.Own
		} else if fg == nil {
			fg = t.Muted
		}
		arrow := "▾ "
		if r.Folded {
			arrow = "▸ "
		} else if r.Alone {
			arrow = "■ "
		}
		l.lead = []seg{{text: arrow, fg: fg}}
		if r.Num > 0 {
			l.lead = append(l.lead, seg{text: strconv.Itoa(r.Num) + " ", fg: t.Muted})
		}
		l.name = seg{text: r.Label, fg: fg, bold: r.Kind == col1Repo}
		l.right = m.countSegs(r.Counts)
	case col1Project:
		if r.Unsure {
			l.tail = []seg{{text: " ?", fg: t.Muted}}
		}
		l.right = m.countSegs(r.Counts)
	case col1ArchivedProject, col1Empty:
		l.name.fg = t.Muted
	}
	return l.draw(m, w)
}

// mainHarnessLine is l as the main harness's row r, w cells wide: its name,
// key and state, and ↻ before the name when it's on an older build. Short
// of room ↻ goes, then the key, before the name is cut.
func (m *Model) mainHarnessLine(l col1Line, r col1Row, w int) col1Line {
	muted := m.theme.Muted
	l.lead = append(l.lead, seg{text: "✳ ", fg: m.theme.Text})
	var state []seg
	if s := m.countSegs(r.Counts); len(s) > 0 {
		state = s[len(s)-1:]
		state[0].text = strings.TrimRight(state[0].text, "0123456789") // there's only the one
	}
	l.right = state
	if k := m.rowKey(keys.TopHarness); k != "" {
		l.right = []seg{{text: k, fg: muted}}
		if len(state) > 0 {
			l.right = addSeg(l.right, state[0])
		}
	}
	// What's left once the name, the open mark and a space have theirs.
	spare := w - 2 - segsWidth(l.lead) - ansi.StringWidth(r.Label) - segsWidth(l.right)
	mark := seg{text: staleMark + " ", fg: muted}
	if t, _ := m.tabInfo(m.topHarnessID()); t.Stale && spare >= ansi.StringWidth(mark.text) {
		l.lead = append(l.lead, mark)
	}
	if spare < 0 {
		l.right = state
	}
	return l
}

// Focused puts the cursor on the window's project (⌂ Top level at the top
// level), or on the first row when j carried on from Everything.
func (b *projectsBlock) Focused(m *Model, from BlockID) {
	rows := m.col1Shown()
	b.lost = false
	if from == BlockEverything || !b.home(m, rows) {
		b.list.at(cursorRows(rows), 0)
	}
}

// place is the cursor's row's place in rows, 0 when it isn't there. It's
// not list.cur, which doesn't count the rows that can't be landed on.
func (b *projectsBlock) place(rows []col1Row) int {
	return max(slices.IndexFunc(rows, func(r col1Row) bool { return r.Kind != col1Empty && r.key() == b.list.key }), 0)
}

// cursor is the row the cursor is on.
func (b *projectsBlock) cursor(rows []col1Row) (col1Row, bool) {
	r := rows[b.place(rows)] // there's always ✳ Main harness
	return r, r.key() == b.list.key
}

// Do moves the cursor, switching the screen to a project it lands on;
// enter on a project, a repo's heading that is one included, moves focus into
// column 2 (the project is already open), on ✳ Main harness moves it into the
// main harness, on a repo with no project of its own offers one, and on No repo
// and Archived folds it; space folds any heading; a number goes to that row as column 1 numbers it.
func (b *projectsBlock) Do(m *Model, a keys.Action, n int) (bool, tea.Cmd) {
	if b.edit != nil {
		return true, b.editDo(m, a)
	}
	rows := m.col1Shown()
	b.sync(m, rows, true)
	b.lost = false
	r, ok := b.cursor(rows)
	switch a {
	case keys.ListDown, keys.ListUp, keys.ListTop, keys.ListBottom:
		if !b.list.move(cursorRows(rows), listStep(a, n, len(rows))) {
			return false, nil // at the end: the shell moves focus on
		}
		return true, b.land(m, rows)
	case keys.ListOpen:
		if ok {
			return true, b.open(m, r)
		}
		return true, nil
	case keys.ListFold:
		if ok && r.heading() && !r.Alone && !m.col1Strip() {
			m.col1Fold(r.ID)
		}
		return true, nil
	case keys.NewProject:
		return true, b.startNew(m)
	case keys.Archive:
		if !ok || !r.isProject() {
			m.notice = "Only a project can be archived"
			return true, nil
		}
		m.unfoldFor(r)
		return true, b.startArchive(m, r, BlockProjects)
	case keys.RenameTab:
		if ok && r.Kind == col1Repo && r.isProject() {
			m.notice = r.Label + " is named after its repo's folder"
			return true, nil
		}
		if !ok || r.Kind != col1Project {
			m.notice = "Only a project can be renamed"
			return true, nil
		}
		m.unfoldFor(r)
		return true, b.startRename(m, r)
	case keys.ProjectSettings:
		if ok && r.Kind == col1Repo && !r.isProject() && r.Repo != "" {
			m.notice = r.Label + " has no settings yet. ⏎ adds a main agent, which makes a project of it"
			return true, nil
		}
		return true, m.openProjectSettings(r.Project)
	case keys.Restore:
		if !ok || r.Kind != col1ArchivedProject {
			m.notice = "Only an archived project can be restored"
			return true, nil
		}
		m.send(protocol.Message{Type: protocol.TypeRestoreProject, Project: r.ID})
		// On to the next one in Archived, or the one before: this row is
		// about to go, and u again restores another.
		at := b.place(rows)
		if at+1 == len(rows) {
			at -= 2
		}
		b.list.find(cursorRows(rows), rows[at+1].key())
		return true, nil
	case keys.CloseTab, keys.MoveTab, keys.MoveTabEarlier, keys.MoveTabLater:
		// These are the open session's, so they only work from the row of
		// the project it's in.
		if !ok || !r.isProject() && r.Kind != col1Top || r.Project != m.viewed() || m.shell.scope != ScopeProject {
			return true, nil
		}
	}
	if num := a.TabNumber(); num > 0 {
		return true, b.number(m, num)
	}
	return false, nil
}

// open does what enter does on row r. On a project that's one step along the
// lists, so the sessions list has the keys next, and slides out where there's no
// room for it. Any other way of picking one goes into what it opens (intoProject).
func (b *projectsBlock) open(m *Model, r col1Row) tea.Cmd {
	switch {
	case r.Kind == col1Harness:
		return m.GoToFixed("", "harness")
	case r.Kind == col1Archived, r.Kind == col1Repo && r.Repo == "":
		m.col1Fold(r.ID)
	case r.Kind == col1Repo && !r.isProject():
		b.startAddAgent(m, r)
	case r.Kind == col1Top, r.isProject():
		// Everything may be picked still, the cursor having come down here
		// from it by ctrl+shift+j, without landing anywhere, or the screen have moved to
		// another project since (ctrl+shift+g).
		var cmd tea.Cmd
		if m.shell.scope == ScopeEverything || r.Project != m.viewed() {
			cmd = m.SelectProject(r.Project)
		}
		m.Focus(BlockList)
		return cmd
	case r.Kind == col1ArchivedProject:
		m.notice = "It's archived. u restores it"
	}
	return nil
}

// number goes to row num as column 1 numbers it: 1 the main harness, 2-9
// the projects, unfolding the repo one is under.
func (b *projectsBlock) number(m *Model, num int) tea.Cmd {
	if num == 1 {
		return m.GoToFixed("", "harness")
	}
	all := m.col1AllRows()
	i := slices.IndexFunc(all, func(r col1Row) bool { return r.Num == num })
	if i < 0 {
		return nil
	}
	if !m.col1Strip() {
		m.unfoldFor(all[i]) // the strip has every row
	}
	rows := m.col1Shown()
	b.list.find(cursorRows(rows), all[i].key())
	return b.land(m, rows)
}

// land switches the screen to the project the cursor landed on, or to the
// main harness on its own row. A heading that is no project, or an archived
// project, opens nothing.
// Landing on a project with a ? says what that means and how to settle it.
func (b *projectsBlock) land(m *Model, rows []col1Row) tea.Cmd {
	r, ok := b.cursor(rows)
	if ok && r.Kind == col1Harness {
		m.shell.scope = ScopeProject
		return m.showFixed("", "harness")
	}
	if !ok || !r.isProject() && r.Kind != col1Top {
		return nil
	}
	cmd := m.SelectProject(r.Project)
	if r.Unsure {
		m.notice = repoUnsure(m.projects, r.ID)
	}
	return cmd
}

// repoUnsure says what the ? after project id's name means and what settles
// it, the names last as a narrow window cuts the end.
func repoUnsure(projects []protocol.ProjectInfo, id string) string {
	for _, p := range projects {
		if p.ID == id && len(p.RepoSeen) > 0 {
			var names []string
			for _, f := range p.RepoSeen {
				names = append(names, filepath.Base(f))
			}
			return "? InOut isn't sure of this project's repo. Tell the harness: " + strings.Join(names, " or ")
		}
	}
	return ""
}

// listStep is how far list action a, n times, moves a cursor in a list of
// size rows: gg and G go past either end, which stops at the end.
func listStep(a keys.Action, n, size int) int {
	switch a {
	case keys.ListDown:
		return n
	case keys.ListUp:
		return -n
	case keys.ListTop:
		return -size
	}
	return size
}

// rowAt is the row drawn y rows down the block: the heading drawn over the
// first row is that heading.
func (b *projectsBlock) rowAt(m *Model, rows []col1Row, y int) int {
	rect, _ := m.blockRect(BlockProjects)
	h := rect.H - 2
	i := b.list.top + y
	if y < 0 || y >= h || i >= len(rows) || rows[i].Kind == col1Empty {
		return -1
	}
	if y == 0 && h > 1 {
		if s := stickyAt(rows, i); s >= 0 {
			return s
		}
	}
	return i
}

// Mouse puts the cursor on the row clicked and goes there as j/k then enter
// would: the screen switches to a project and focus moves into column 2. A
// click ends whatever was being typed in a row. One on a heading's arrow only
// folds it: the cursor stays where it is, as the screen does.
func (b *projectsBlock) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	rows := m.col1Shown()
	if way := b.arrowAt(m, rows, e.Y); way != 0 {
		b.Wheel(m, way*max(b.list.h-2, 1))
		return nil
	}
	i := b.rowAt(m, rows, e.Y)
	if b.edit != nil {
		if i >= 0 && rows[i].key() == b.edit.row {
			return nil // in the row itself
		}
		// The row clicked is the one drawn there, with the row being typed
		// in still up; it may move as that goes.
		key := ""
		if i >= 0 {
			key = rows[i].key()
		}
		b.edit = nil
		rows = m.col1Shown()
		i = slices.IndexFunc(rows, func(r col1Row) bool { return key != "" && r.key() == key })
	}
	m.notice = ""
	if i < 0 {
		return nil
	}
	if r := rows[i]; !m.col1Strip() && r.folds(e.X) {
		m.col1Fold(r.ID)
		if viewed := m.projectInfo(m.viewed()); b.list.key == r.ID && r.Repo != "" && repoOf(viewed) == r.Repo {
			b.home(m, m.col1Shown()) // back from the heading it went to when this folded
		}
		return nil
	}
	b.list.find(cursorRows(rows), rows[i].key())
	b.lost = false
	cmd, notice := b.land(m, rows), m.notice
	if r := rows[i]; (r.isProject() || r.Kind == col1Top) && m.shellLayout().Columns() {
		m.keysInto(r.Project) // the sessions list is in sight already
		return cmd
	}
	open := b.open(m, rows[i])
	if notice != "" {
		m.notice = notice
	}
	return tea.Batch(cmd, open)
}

// Wheel scrolls the block, the cursor staying where it is. It does nothing
// while a row is being typed in or asked about, which has to stay in sight.
func (b *projectsBlock) Wheel(m *Model, delta int) {
	if b.edit != nil {
		return
	}
	b.list.top = max(min(b.list.top+delta, len(m.col1Shown())-b.list.h), 0)
}

// target is the row y down the block that d, let go there, would move to.
func (b *projectsBlock) target(m *Model, d Drag, y int) (col1Row, bool) {
	rows := m.col1Shown()
	i := b.rowAt(m, rows, y)
	// An arrow stands for several, none of them in sight.
	if b.arrowAt(m, rows, y) != 0 || i < 0 || d.Tab == "" || !m.isTab(d.Tab) {
		return col1Row{}, false
	}
	r := rows[i]
	return r, (r.isProject() || r.Kind == col1Top) && m.projectOf(d.Tab) != r.Project
}

// dropTarget is the row what's being dragged is over, if it can go there.
func (m *Model) dropTarget() (col1Row, bool) {
	if m.shell.dragged == nil {
		return col1Row{}, false
	}
	id, _, y := m.BlockAt(m.shell.dragX, m.shell.dragY)
	b, ok := m.blockAt(id).(*projectsBlock)
	if !ok || id != BlockProjects {
		return col1Row{}, false
	}
	return b.target(m, *m.shell.dragged, y)
}

// Drop moves a session dragged here onto the project it's let go on, or to
// the top level.
func (b *projectsBlock) Drop(m *Model, d Drag, x, y int) tea.Cmd {
	r, ok := b.target(m, d, y)
	if !ok {
		return nil
	}
	m.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: d.Tab, Project: r.Project})
	return nil
}

// Hints are the bottom bar's buttons for the row the cursor is on.
func (b *projectsBlock) Hints(m *Model) []Hint {
	if b.edit != nil {
		return b.edit.hints()
	}
	act := Hint{Key: "⏎", Label: "sessions", Action: keys.ListOpen}
	r, _ := b.cursor(m.col1Shown())
	fold := Hint{Key: "space", Label: "fold", Action: keys.ListFold}
	if r.Folded {
		fold.Label = "unfold"
	}
	switch {
	case r.Kind == col1Harness:
		act.Label = "open"
	case r.Kind == col1Archived, r.Kind == col1Repo && r.Repo == "":
		act.Label = fold.Label
	case r.Kind == col1Repo && !r.isProject():
		act.Label = "add main agent"
	case r.Kind == col1ArchivedProject:
		act = Hint{Key: "u", Label: "restore", Action: keys.Restore}
	}
	back := m.backHint()
	hs := []Hint{act}
	if _, archived := m.homeOf(r.Repo); archived && r.Kind == col1Repo && !r.isProject() {
		hs = nil // enter only says it's archived
	}
	if r.Kind == col1Repo && r.Repo != "" && !r.Alone && !m.col1Strip() {
		hs = append(hs, fold)
	}
	hs = append(hs, Hint{Key: "n", Label: "new project", Action: keys.NewProject})
	if r.Kind == col1Project {
		hs = append(hs, Hint{Key: "r", Label: "rename", Action: keys.RenameTab, Spare: true})
	}
	if r.isProject() {
		hs = append(hs, Hint{Key: "a", Label: "archive", Action: keys.Archive, Spare: true},
			Hint{Key: ".", Label: "settings", Action: keys.ProjectSettings, Spare: true})
		back.Label = "back" // as column 2's: the bar under whole columns has room for them all then
	}
	return append(hs, Hint{Key: m.dropMoves(), Label: "move"}, back)
}
