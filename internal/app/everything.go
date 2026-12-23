package app

// This file is the Everything block, at the top of column 1: what needs A
// across every project, and the way to everything's lists in column 2.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// everythingBlock is the Everything block.
type everythingBlock struct {
	emptyBlock
	list rowList // the cursor; the block is as tall as its rows, so it never scrolls
	fits int     // how many waiting rows the column had room for when last laid out
}

func newEverythingBlock() *everythingBlock { return &everythingBlock{fits: maxWaiting} }

// maxWaiting is the most waiting sessions the block lists, and
// projectsKeep how many rows, border included, it leaves Projects whatever
// waits.
const (
	maxWaiting   = 5
	projectsKeep = 10
)

// evKind is what a row of the block is.
type evKind int

const (
	evAll       evKind = iota // All projects, with the counts
	evWaiting                 // a session that needs A
	evMore                    // + n more
	evNothing                 // nothing waiting: not a row to land on
	evDecisions               // ◆ the decisions waiting
	evNotes                   // 🔔 the new notifications
)

// evRow is a row of the block.
type evRow struct {
	kind  evKind
	id    string // the tab of a waiting row
	lead  []seg
	name  seg
	right []seg
}

// allProjectsRow is the key of the All projects row.
const allProjectsRow = "all"

// tabRow is the key of tab id's row.
func tabRow(id string) string { return "t:" + id }

func (r evRow) key() string {
	switch r.kind {
	case evAll:
		return allProjectsRow
	case evWaiting:
		return tabRow(r.id)
	case evMore:
		return "more"
	case evDecisions:
		return "decisions"
	case evNotes:
		return "notes"
	}
	return ""
}

func (*everythingBlock) Title(m *Model) (left, right string) {
	if m.col1Strip() {
		return "", ""
	}
	key := shortKey(m.keymap.KeyFor(keys.GoToNeedsYou))
	if key == "" {
		return "EVERYTHING", "what needs you"
	}
	return "EVERYTHING", key + " what needs you"
}

// Rows is the block's rows and its border: it grows with what waits, up to
// maxWaiting sessions, fewer when Projects would be left too short.
func (b *everythingBlock) Rows(m *Model, w, avail int) int {
	if m.col1Strip() {
		return 3
	}
	b.fits = maxWaiting
	for b.fits > 1 && len(b.rows(m))+2 > avail-projectsKeep {
		b.fits--
	}
	return len(b.rows(m)) + 2
}

// cut reports whether it lists fewer waiting sessions than it would with more
// room: no blank rows go in column 1 then.
func (b *everythingBlock) cut(m *Model) bool {
	return !m.col1Strip() && b.fits < maxWaiting && len(m.waitingSessions()) > b.fits
}

// rows is the block's rows, with room for b.fits waiting ones: past that
// the last of them says how many more there are.
func (b *everythingBlock) rows(m *Model) []evRow {
	if m.col1Strip() {
		return m.everythingStrip()
	}
	t := m.theme
	working, needsYou, flagged, decisions := m.everythingCounts()
	all := evRow{kind: evAll, name: seg{text: "All projects", fg: t.Text}, right: m.countSegs(col1Counts{Working: working, NeedsYou: needsYou, Flagged: flagged})}
	if decisions > 0 {
		all.right = addSeg(all.right, seg{text: "◆" + strconv.Itoa(decisions), fg: t.NeedsYou})
	}
	rows := []evRow{all}
	waiting := m.waitingSessions()
	more := 0
	if len(waiting) > b.fits {
		more = len(waiting) - (b.fits - 1)
		waiting = waiting[:b.fits-1]
	}
	for _, s := range waiting {
		age := ""
		if s.since > 0 {
			age = ageText(m.now().Sub(time.Unix(s.since, 0)))
		}
		// The glyph, its space, the space before the age and the mark.
		room := m.shellLayout().Col1.W - 2 - 4 - ansi.StringWidth(age)
		rows = append(rows, evRow{
			kind: evWaiting, id: s.tab.ID,
			lead:  []seg{{text: s.glyph + " ", fg: t.NeedsYou}},
			name:  seg{text: m.waitingText(s.tab, room), fg: t.Text},
			right: []seg{{text: age, fg: t.Muted}},
		})
	}
	if more > 0 {
		rows = append(rows, evRow{kind: evMore, name: seg{text: "+ " + strconv.Itoa(more) + " more", fg: t.Muted}, right: m.keySegs(keys.GoToNeedsYou)})
	}
	if len(rows) == 1 {
		rows = append(rows, evRow{kind: evNothing, name: seg{text: "Nothing waiting on you", fg: t.Muted}})
	}
	if decisions > 0 {
		text := strconv.Itoa(decisions) + " decisions"
		if decisions == 1 {
			text = "1 decision"
		}
		rows = append(rows, evRow{
			kind: evDecisions, lead: []seg{{text: "◆ ", fg: t.NeedsYou}}, name: seg{text: text, fg: t.Text},
			right: m.keySegs(keys.Action(m.decisionsCommand())),
		})
	}
	if n := m.notesUnread(); n > 0 && !m.topShown() {
		text := strconv.Itoa(n) + " new notifications"
		if n == 1 {
			text = "1 new notification"
		}
		rows = append(rows, evRow{kind: evNotes, lead: []seg{{text: "🔔 ", fg: t.Muted}}, name: seg{text: text, fg: t.Text}, right: m.keySegs(keys.Notifications)})
	}
	return rows
}

// keySegs is the key action a has, for the right of a row; after the prefix
// it reads "^b N".
func (m *Model) keySegs(a keys.Action) []seg {
	return []seg{{text: m.shortKeys(m.keymap.KeyFor(a)), fg: m.theme.Muted}}
}

// shortKeys is keys pressed one after another ("ctrl+b N"), each as
// shortKey has it.
func (m *Model) shortKeys(k string) string {
	parts := strings.Fields(k)
	for i, p := range parts {
		parts[i] = shortKey(p)
	}
	return strings.Join(parts, " ")
}

// decisionsCommand is what the decisions plugin's topbar text runs when
// picked, "" when it has none.
func (m *Model) decisionsCommand() string {
	for _, d := range m.topbar {
		if d.Slot == "topbar" && d.Plugin == decisionsPlugin {
			return d.Command
		}
	}
	return ""
}

// waitingSession is a session that needs A: ● for one asking, ✦ for one
// that flagged itself, since when.
type waitingSession struct {
	tab   protocol.TabInfo
	glyph string
	since int64
}

// waitingSessions is every session that needs A, the longest waiting
// first, the floats' shells among them. A plugin's space stands for
// its tab.
func (m *Model) waitingSessions() []waitingSession {
	var out []waitingSession
	for _, id := range m.waitingOrder() {
		tab, ok := m.toastTab(id)
		if !ok {
			continue
		}
		s := waitingSession{tab: tab, glyph: "✦"}
		for _, t := range append([]protocol.TabInfo{tab}, m.floats...) {
			if standsFor(t) != id || !t.NeedsAttention() {
				continue
			}
			if t.State == "needs_you" {
				s.glyph = "●"
			}
			if at := waitingSince(t); at != 0 && (s.since == 0 || at < s.since) {
				s.since = at
			}
		}
		if s.glyph == "✦" && decisionBlocked(s.tab) && s.tab.Look == "" {
			s.glyph = "◆"
		}
		out = append(out, s)
	}
	return out
}

// waitingText is tab t's name and project in w cells, a harness called
// what column 2 calls it. A harness's project gives way down to a letter
// before its name does, so the row still says which harness it is.
func (m *Model) waitingText(t protocol.TabInfo, w int) string {
	switch {
	case !m.isHarness(t):
		return nameAndProject(cleanLine(t.Name), m.projectName(t.ProjectID), w, 8)
	case t.ProjectID == "":
		return mainHarnessName
	}
	if p := m.projectInfo(t.ProjectID); isHome(p) {
		return ansi.Truncate(repoAgentName(m.projects, p.Home), w, "…")
	}
	return nameAndProject(projectHarnessName, m.projectName(t.ProjectID), w, 1)
}

// isHarness reports whether tab t is the main harness or a project's.
func (m *Model) isHarness(t protocol.TabInfo) bool {
	if t.ProjectID == "" {
		return t.Role == "harness"
	}
	return slices.ContainsFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.Main == t.ID && p.ID == t.ProjectID })
}

// nameAndProject is "name · project" in w cells: the project gives way
// first, down to its first least letters as the boards have it
// ("book-clu"), then the name.
func nameAndProject(name, project string, w, least int) string {
	if over := ansi.StringWidth(name+" · "+project) - w; over > 0 {
		pw := ansi.StringWidth(project)
		project = ansi.Truncate(project, max(pw-over, min(pw, least)), "")
		name = ansi.Truncate(name, max(w-3-ansi.StringWidth(project), 1), "…")
	}
	return name + " · " + project
}

func (b *everythingBlock) View(m *Model, w, h int, focused bool) string {
	rows := b.rows(m)
	b.sync(m, rows)
	var out []string
	for _, r := range rows {
		l := col1Line{
			open:     r.kind == evAll && m.shell.scope == ScopeEverything,
			selected: focused && r.key() == b.list.key,
			waits:    r.kind == evWaiting,
			lead:     r.lead, name: r.name, right: r.right,
		}
		out = append(out, l.draw(m, w))
	}
	return m.spin(strings.Join(out, "\n"))
}

// cursorRows is rows as the cursor sees them: the ones it can land on.
func (*everythingBlock) cursorRows(rows []evRow) []row {
	var out []row
	for _, r := range rows {
		if r.kind != evNothing {
			out = append(out, row{key: r.key()})
		}
	}
	return out
}

// sync puts the cursor back on its row after the rows changed.
func (b *everythingBlock) sync(m *Model, rows []evRow) { b.list.sync(b.cursorRows(rows), "") }

// cursor is the row the cursor is on.
func (b *everythingBlock) cursor(rows []evRow) evRow {
	if i := slices.IndexFunc(rows, func(r evRow) bool { return r.key() == b.list.key }); i >= 0 {
		return rows[i]
	}
	return rows[0]
}

// Focused puts the cursor on All projects, or coming up from Projects on
// the last row, k carrying on as through one list.
func (b *everythingBlock) Focused(m *Model, from BlockID) {
	rows := b.cursorRows(b.rows(m))
	b.list.at(rows, 0)
	if from == BlockProjects {
		b.list.at(rows, len(rows)-1)
	}
}

// land picks Everything for column 2 when the cursor is on All projects.
// The other rows open nothing until enter.
func (b *everythingBlock) land(m *Model) tea.Cmd {
	if b.list.key == allProjectsRow {
		return m.SelectEverything()
	}
	return nil
}

// Do moves the cursor, and on enter goes to what the row is about. A number
// goes to Projects' row of that number, column 1's numbers being one list,
// and n names a new project there.
func (b *everythingBlock) Do(m *Model, a keys.Action, n int) (bool, tea.Cmd) {
	rows := b.rows(m)
	b.sync(m, rows)
	switch {
	case a == keys.ListDown, a == keys.ListUp, a == keys.ListTop, a == keys.ListBottom:
		cr := b.cursorRows(rows)
		if !b.list.move(cr, listStep(a, n, len(cr))) {
			return false, nil // at the end: the shell moves focus on
		}
		return true, b.land(m)
	case a == keys.ListOpen:
		return true, b.open(m, b.cursor(rows))
	case a == keys.ListFold:
		// Nothing here folds: on a waiting session it peeks.
		if r := b.cursor(rows); r.kind == evWaiting {
			var ids []string
			for _, s := range m.waitingSessions() {
				ids = append(ids, s.tab.ID)
			}
			return true, m.openPeek(ids, r.id)
		}
		return true, nil
	case a == keys.RenameTab, a == keys.Archive, a == keys.CloseTab, a == keys.MoveTab, a == keys.MoveTabEarlier, a == keys.MoveTabLater:
		return true, nil // these are a project's or the open session's, and neither is highlighted
	case a.TabNumber() > 1 && !slices.ContainsFunc(m.col1AllRows(), func(r col1Row) bool { return r.Num == a.TabNumber() }):
		return true, nil // no such project
	case a == keys.NewProject, a.TabNumber() > 0:
		if m.focusable(BlockProjects) {
			m.Focus(BlockProjects)
		}
		return m.shell.projects.Do(m, a, n)
	}
	return false, nil
}

// open goes to what row r is about.
func (b *everythingBlock) open(m *Model, r evRow) tea.Cmd {
	switch r.kind {
	case evAll, evMore:
		cmd := m.SelectEverything()
		m.Focus(BlockList)
		return cmd
	case evWaiting:
		return m.goToWaiting(r.id)
	case evDecisions:
		m.runPlugin(m.decisionsCommand())
	case evNotes:
		return m.do(keys.Notifications)
	}
	return nil
}

// goToWaiting goes to session id in its own project, so column 2 shows what
// is around it, and gives it the keys. A harness shows in the main
// area, as from its own row, and a shell in its float.
func (m *Model) goToWaiting(id string) tea.Cmd {
	if tabIndex(m.FloatingSpaceTabs(), id) >= 0 {
		return m.goToWaitingTab(id)
	}
	t, ok := m.tabInfo(id)
	if !ok {
		return nil
	}
	if m.isHarness(t) {
		m.view("", t.ProjectID)
		return m.GoToFixed(t.ProjectID, "harness")
	}
	m.shell.scope = ScopeProject
	return m.goToAttention(id)
}

// Mouse goes to what the row clicked is about, as enter does.
func (b *everythingBlock) Mouse(m *Model, e BlockMouse) tea.Cmd {
	rows := b.rows(m)
	if e.Kind != MousePress || e.Button != tea.MouseLeft || e.Y < 0 || e.Y >= len(rows) || rows[e.Y].kind == evNothing {
		return nil
	}
	r := rows[e.Y]
	b.list.find(b.cursorRows(rows), r.key())
	if r.kind == evDecisions || r.kind == evNotes || r.kind == evWaiting && tabIndex(m.FloatingSpaceTabs(), r.id) >= 0 {
		m.unpress()
	}
	return b.open(m, r)
}

// Hints are the bottom bar's buttons.
func (b *everythingBlock) Hints(m *Model) []Hint {
	hints := []Hint{{Key: "⏎", Label: "open", Action: keys.ListOpen}}
	if b.cursor(b.rows(m)).kind == evWaiting {
		hints = append(hints, peekHint)
	}
	return append(hints, Hint{Key: m.dropMoves(), Label: "move"}, m.backHint())
}
