package app

// This file builds column 2's rows: one list of listRow for the project
// view, the top level and Everything, which the block's keys, mouse and
// drawing (and the narrow strip) all read, so order, numbering and
// what can be selected are worked out in one place.

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/timetext"
)

// listRowKind is what a listRow is.
type listRowKind int

// The kinds of row. (They carry an lr prefix: rowHeading is already the
// settings page's.)
const (
	lrText      listRowKind = iota // plain text; selected only when Selectable (the Global float row)
	lrHarness                      // ✳ Project harness, or a harness in Everything's lists
	lrForum                        // # Forum
	lrBoard                        // ☐ Board
	lrNotes                        // ✎ Notes
	lrOverview                     // ▦ Overview, in Everything's lists
	lrCatchUp                      // ◎ Catch me up, with it
	lrHeading                      // SESSIONS, NEEDS YOU: folds
	lrRepoAgent                    // ✳ <repo> main agent
	lrRepoOffer                    // + No main agent yet
	lrSession                      // a session (or an Everything row)
	lrNote                         // a dim sentence
	lrServer                       // a dev server, two rows, of which the keys stop on the first
	lrDecides                      // how much the project decides, a button (decidesline.go)
	lrSettings                     // Project settings, another
	lrCounts                       // how many are working, waiting and so on
)

// listRow is one row of column 2.
type listRow struct {
	Kind                          listRowKind
	Tab                           string // session / harness / forum / board / notes tab id; "" for text and headings
	Group                         string // heading id for folding: "repo", "project", "sessions", "waiting", "working", "finished", or a stage's (bayGroup)
	Num                           int    // 1-9 when numbered, else 0
	Depth                         int    // nesting under a parent session
	Symbol                        string // ◌ ● ✦ ✓ ✳ ☐ ✎, ▸ on a folded heading, or ""
	Left                          string // the text
	Right                         string // time, context %, badges, key hint
	Stage                         string // how far along a session is, left of Right where there is room
	Moving                        bool   // Stage isn't the heading's it's under, so it always shows (bays.go)
	Waiting, Leaving              int    // on a stage's heading: how many under it want A, and are waiting to move
	Dim, Purple, Bold, Selectable bool
	Server                        string // a dev server's key, on both its rows
	Opens                         string // the tab a click goes to, on a row the keys pass over
	Float                         bool   // a float's shell or pin: it opens there, and is no session
}

// spacer reports whether the row is a blank one between the parts of the list.
func (r listRow) spacer() bool { return r.Kind == lrText && r.Left == "" && !r.Selectable }

// staleMark is before the name of a tab that runs on an older build of
// InOut, which reloading it would move onto this one.
const staleMark = "↻"

// splitMark is before the name of a tab that's in a split, after staleMark.
const splitMark = "◧"

// listWidthDefault is the text width of column 2 (37 cells less its border
// and the cell the open row's mark goes in) when the shell isn't showing it.
const listWidthDefault = 34

// listWidth is how many cells wide column 2's text is.
func (m *Model) listWidth() int {
	if w := m.shellLayout().Col2.W; w > 0 {
		return max(w-3, 10)
	}
	return listWidthDefault
}

// rows is what column 2 lists now, less the rows under folded headings:
// Everything's lists while Everything is picked, else the window's project,
// or the top level's loose tabs. When they don't all fit, the text is
// wrapped a cell narrower, as the scroll bar takes the last one.
func (b *listBlock) rows(m *Model) []listRow {
	w := m.listWidth()
	if m.answers == nil {
		return b.fitRows(m, w)
	}
	return answered(&m.answers.list, func(a *listAnswer) bool { return a.fitted && a.w == w }, func() listAnswer {
		return listAnswer{w: w, fitted: true, rows: b.fitRows(m, w)}
	}).rows
}

func (b *listBlock) fitRows(m *Model, w int) []listRow {
	rows := b.unfolded(m, w)
	if h, ok := b.height(m); ok && len(rows) > h {
		// The blank rows go before anything has to scroll, the first first,
		// so the one over the sessions stays longest.
		rows = slices.Clone(rows)
		for len(rows) > h {
			i := slices.IndexFunc(rows, listRow.spacer)
			if i < 0 {
				break
			}
			rows = slices.Delete(rows, i, i+1)
		}
		if len(rows) > h {
			rows = slices.DeleteFunc(slices.Clone(b.unfolded(m, w-1)), listRow.spacer)
		}
	}
	return rows
}

// Wants is how many rows the list would fill, the blank ones too.
func (b *listBlock) Wants(m *Model) int { return len(b.unfolded(m, m.listWidth())) }

// unfolded is the rows that aren't under a folded heading, with the text
// wrapped to w cells, whether or not they all fit.
func (b *listBlock) unfolded(m *Model, w int) []listRow {
	if m.answers == nil {
		return b.foldRows(m, b.rowsAt(m, w))
	}
	return answered(&m.answers.list, func(a *listAnswer) bool { return !a.fitted && a.w == w }, func() listAnswer {
		return listAnswer{w: w, rows: b.foldRows(m, b.rowsAt(m, w))}
	}).rows
}

// rowsAt is every row, folded or not, with the text wrapped to w cells.
func (b *listBlock) rowsAt(m *Model, w int) []listRow {
	m.working(askListRows)
	switch {
	case m.shell.scope == ScopeEverything:
		return b.everythingRows(m, w)
	case m.viewed() == "":
		return b.topLevelRows(m)
	}
	return b.projectRows(m, w)
}

// height is how many rows column 2 has room for, and whether it shows.
func (b *listBlock) height(m *Model) (int, bool) {
	r, ok := m.blockRect(BlockList)
	return max(r.H-2, 0), ok
}

// listing names what column 2 lists: "everything", or the window's project.
func listing(m *Model) string {
	if m.shell.scope == ScopeEverything {
		return "everything"
	}
	return "project:" + m.viewed()
}

// foldKey is the key in folded of heading group in what column 2 lists now.
func foldKey(m *Model, group string) string { return listing(m) + "/" + group }

// foldRows is rows without what is under each folded heading (up to the
// next heading), the heading itself marked ▸.
func (b *listBlock) foldRows(m *Model, rows []listRow) []listRow {
	var out []listRow
	hide, under := false, false // under is that the heading over a stage's is folded
	for _, r := range rows {
		if r.Kind == lrHeading {
			if r.isBay() && under {
				continue
			}
			if hide = b.folded[foldKey(m, r.Group)]; hide {
				r.Symbol = "▸"
				if r.Leaving > 0 {
					r.Right = strconv.Itoa(r.Leaving) + " moving"
				}
				if r.Waiting > 0 {
					r.Right = strings.TrimSpace(r.Right + " ●" + strconv.Itoa(r.Waiting))
				}
			}
			if !r.isBay() {
				under = hide
			}
		} else if hide {
			continue
		}
		out = append(out, r)
	}
	return out
}

// maxAboutRows is the most rows column 2 gives to what a project is about:
// two sentences of the length its main agent is asked for.
const maxAboutRows = 5

// projectRows is the project view: its name, what it's about, what its main
// agent is doing, the counts, REPO when it's in one (repocolumn.go), PROJECT with the Project
// harness, Notes, Forum and Board, then SESSIONS. Text is wrapped to w cells.
func (b *listBlock) projectRows(m *Model, w int) []listRow {
	now := m.now()
	var proj protocol.ProjectInfo
	if i := slices.IndexFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == m.viewed() }); i >= 0 {
		proj = m.projects[i]
	}
	var harness *protocol.TabInfo
	if proj.Main != "" {
		if t, ok := m.tabInfo(proj.Main); ok {
			harness = &t
		}
	}
	list := listSessionTabs(m, barorder.Rows(m.allTabs, m.projects, m.viewed()))

	rows := []listRow{{Kind: lrText, Left: m.projectName(m.viewed()), Bold: true}}
	about, doing := maxAboutRows, 2
	if m.narrow() {
		about, doing = 1, 1
	}
	rows = append(rows, aboutRows(m, proj, w, about)...)
	if harness != nil && len(list) == 0 && harness.State != "working" && !harness.NeedsAttention() && accountOf(*harness) == (account{}) {
		rows = append(rows, listRow{Kind: lrText, Left: "No plan yet", Dim: true})
	} else {
		line := mainAgentLine(harness, now)
		if harness != nil {
			text, _ := doingNow(*harness, now)
			if off := m.offLabel(*harness, text); off != "" {
				line = off + text
			}
		}
		rows = append(rows, wrapRows(lrText, line, w, doing, true)...)
	}
	if left := projectCounts(m, proj); left != "" {
		rows = append(rows, listRow{Kind: lrCounts, Left: left})
	}
	rows = append(rows, m.decidesRows(proj.ID, w)...)

	rows = append(rows, repoRows(m, proj, now)...)
	rows = append(rows, listRow{Kind: lrText}, listRow{Kind: lrHeading, Group: "project", Left: "PROJECT", Selectable: true})

	hr := listRow{Kind: lrHarness, Symbol: "✳", Left: projectHarnessName, Selectable: true,
		Right: m.rowKey(keys.Harness)}
	if harness != nil {
		hr.Tab = harness.ID
		_, state := stateRight(*harness, now)
		badges, state := badgesAndState(m, *harness, state)
		hr.Right = strings.Join(strings.Fields(hr.Right+" "+strings.Join(badges, " ")+" "+state), " ")
	}
	if !isHome(proj) {
		rows = append(rows, hr) // in a repo's home it's the repo's, over PROJECT
	}
	rows = append(rows, notesRowOf(m, proj.ID), forumRowOf(m, proj))
	if repoOf(proj) == "" {
		rows = append(rows, boardRowOf(m, proj))
	}

	rows = append(rows, serverRows(m, proj)...)
	rows = append(rows, listRow{Kind: lrText})
	heading := listRow{Kind: lrHeading, Group: "sessions", Left: "SESSIONS " + strconv.Itoa(len(list)), Selectable: true}
	if k := m.rowKey(keys.NewTab); k != "" {
		heading.Right = k + " " + newShellClick
	}
	rows = append(rows, heading)
	if len(list) == 0 {
		return append(rows, wrapRows(lrNote, "No sessions yet. The harness starts the first ones, or "+m.keyOr(keys.NewTab)+" opens a shell.", w, 0, true)...)
	}
	sessions := listSessionRows(m, list, now)
	if m.grouped() {
		sessions = m.bayRows(sessions, list)
	}
	return append(rows, sessions...)
}

// What the harnesses are called wherever both can show.
const (
	mainHarnessName    = "Main harness"
	projectHarnessName = "Project harness"
)

// harnessWord is what a harness is called on its own, where its project is
// already on show, "" for a tab that isn't one. A repo's home's is the repo's.
func harnessWord(projects []protocol.ProjectInfo, t protocol.TabInfo) string {
	switch {
	case t.ProjectID == "" && t.Role == "harness":
		return mainHarnessName
	case t.ProjectID != "" && t.Key == "main":
		if p := projectNamed(projects, t.ProjectID); isHome(p) {
			return repoAgentName(projects, p.Home)
		}
		return projectHarnessName
	}
	return ""
}

// harnessName is what harness t is called in a list of every project's
// tabs: the main one, a repo's by its repo, or a project's with the project
// after it.
func (m *Model) harnessName(t protocol.TabInfo) string {
	if t.ProjectID == "" {
		return mainHarnessName
	}
	if p := m.projectInfo(t.ProjectID); isHome(p) {
		return repoAgentName(m.projects, p.Home)
	}
	return projectHarnessName + " · " + m.projectName(t.ProjectID)
}

// rowKey is the key that opens a row from anywhere, as it's drawn at the
// row's right: "^⇧s", or "^b f" after the prefix.
func (m *Model) rowKey(a keys.Action) string { return shortPrefixKey(m.keymap.KeyFor(a)) }

// listSessionTabs is the tabs of rs that are sessions, in order: no board or
// notes.
func listSessionTabs(m *Model, rs []barorder.Row) []protocol.TabInfo {
	var out []protocol.TabInfo
	for _, r := range rs {
		if t, ok := m.tabInfo(r.Tab); ok && t.Kind != "board" && t.Kind != "notes" {
			out = append(out, t)
		}
	}
	return out
}

// doingNow is what main agent t is doing: its now line (said is true), else
// what its record has instead, else its state in words. It is never what its
// project is for, which only the project's own about says (projectAbout).
func doingNow(t protocol.TabInfo, now time.Time) (text string, said bool) {
	a := accountOf(t)
	switch {
	case a.Now != "":
		return a.Now, true
	case a.Summary != "":
		return a.Summary, false
	case t.State == "needs_you" || t.NeedsYou != "":
		return "needs you", false
	case t.State == "error":
		return stoppedText(t), false
	case t.State == "paused":
		return "paused", false
	case t.State == "working":
		if t.Since == 0 {
			return "working", false
		}
		return "working " + workingFor(now.Sub(time.Unix(t.Since, 0))), false
	case t.State == "done" && t.Since != 0:
		return "idle, last spoke " + timetext.Time(time.Unix(t.Since, 0).In(now.Location())), false
	}
	return "idle", false
}

// mainAgentLine is what a project's main agent t is doing, under what the
// project is about: "Now: ...", or, with no now line, "Main agent: ...". nil
// is no main agent.
func mainAgentLine(t *protocol.TabInfo, now time.Time) string {
	if t == nil {
		return "No main agent running."
	}
	text, said := doingNow(*t, now)
	if said {
		return nowLabel(accountOf(*t), now) + text
	}
	return "Main agent: " + text
}

// noAbout stands where a project's about would be when it has none.
const noAbout = "No description yet."

// aboutRows is what project p is about in w cells, at most lines rows, or
// that nobody has said and the key to its settings page, where you can.
func aboutRows(m *Model, p protocol.ProjectInfo, w, lines int) []listRow {
	about, set := m.projectAbout(p.ID)
	switch {
	case about != "":
		return wrapRows(lrText, about, w, lines, false)
	case set:
		return nil
	}
	return wrapRows(lrText, noAbout+" "+m.keyOr(keys.ProjectSettings)+" adds one", w, lines, true)
}

// wrapRows is text wrapped to w cells as rows of kind, at most max of them
// (0 for no limit), the last ending … when text is cut.
func wrapRows(kind listRowKind, text string, w, max int, dim bool) []listRow {
	lines := strings.Split(ansi.Wrap(text, w, ""), "\n")
	if max > 0 && len(lines) > max {
		rest := strings.Join(lines[max-1:], " ")
		lines = append(lines[:max-1], ansi.Truncate(rest, w, "…"))
	}
	rows := make([]listRow, len(lines))
	for i, l := range lines {
		rows[i] = listRow{Kind: kind, Left: l, Dim: dim}
	}
	return rows
}

// decisionBadge is the decisions plugin's count badge: ◆ and a number.
var decisionBadge = regexp.MustCompile(`◆ *(\d+)`)

// decisionCount is the decisions the badges on tabs add up to.
func decisionCount(m *Model, tabs []protocol.TabInfo) int {
	n := 0
	for _, t := range tabs {
		for _, d := range m.TabBadges(t.ID) {
			if sub := decisionBadge.FindStringSubmatch(d.Text); sub != nil {
				v, _ := strconv.Atoi(sub[1])
				n += v
			}
		}
	}
	return n
}

// countsLine is the counts row, zero counts left out; ✓ shows only when
// nothing is working or waiting.
func countsLine(working, waiting, flagged, done, decisions int) string {
	var parts []string
	for _, c := range []struct {
		sym string
		n   int
	}{{"◌", working}, {"●", waiting}, {"✦", flagged}, {"✓", done}, {"◆", decisions}} {
		if c.n == 0 || c.sym == "✓" && (working > 0 || waiting > 0) {
			continue
		}
		parts = append(parts, c.sym+strconv.Itoa(c.n))
	}
	return strings.Join(parts, " ")
}

// projectCounts is the counts row of the window's project.
func projectCounts(m *Model, p protocol.ProjectInfo) string {
	var tabs []protocol.TabInfo
	for _, t := range m.allTabs {
		if t.ProjectID == m.viewed() {
			tabs = append(tabs, t)
		}
	}
	return countsLine(p.Working, p.NeedsYou, p.Flagged, p.Done, decisionCount(m, tabs))
}

// forumRowOf is the # Forum row: the latest post's poster and words, and
// how many are new, or its key when none are. The forum's tab may not be
// open yet (enter opens it).
func forumRowOf(m *Model, p protocol.ProjectInfo) listRow {
	r := listRow{Kind: lrForum, Tab: m.forumTab(), Left: "# Forum", Selectable: true}
	if post := p.ForumLatest; post != nil {
		key, _, _ := strings.Cut(cleanLine(post.From), " ")
		if key == "A" { // the stored key of the user's own posts
			key = "you"
		}
		text := cleanLine(post.Text)
		if text == "" {
			text = cleanLine(post.Kind)
		}
		if key != "" && text != "" {
			r.Left += " · " + key + ": " + text
		}
	}
	r.Right = m.rowKey(keys.Forum)
	if p.ForumNew > 0 {
		r.Right = strconv.Itoa(p.ForumNew) + " new"
	}
	return r
}

// boardRowOf is the ☐ Board row under the forum. Its tab is the project's
// board tab when one is open, else "" (enter opens it). The count at the
// right is the cards in todo · doing, or its key when there are none of
// either.
func boardRowOf(m *Model, p protocol.ProjectInfo) listRow {
	r := listRow{Kind: lrBoard, Symbol: "☐", Left: "Board", Right: m.rowKey(keys.Board), Selectable: true}
	if p.BoardTodo > 0 || p.BoardDoing > 0 {
		r.Right = strconv.Itoa(p.BoardTodo) + " · " + strconv.Itoa(p.BoardDoing)
	}
	for _, t := range m.allTabs {
		if t.ProjectID == m.viewed() && t.Kind == "board" {
			r.Tab = t.ID
			break
		}
	}
	return r
}

// notesRowOf is the ✎ Notes row of project, "" for the top level's: under the
// harness, or first. As with the others enter opens its tab when it isn't yet.
func notesRowOf(m *Model, project string) listRow {
	return listRow{Kind: lrNotes, Tab: m.fixedTab(project, "notes"), Symbol: "✎", Left: "Notes", Right: m.rowKey(keys.Notes), Selectable: true}
}

// listSessionRows is tabs as numbered session rows: their key and title, the
// badges, state and context at the right, and nesting under a parent.
func listSessionRows(m *Model, tabs []protocol.TabInfo, now time.Time) []listRow {
	depth := nesting(tabs)
	rows := make([]listRow, len(tabs))
	for i, t := range tabs {
		sym, state := stateRight(t, now)
		name := tabLabel(t) + ranBefore(t)
		if run := shellRun(t); run != nil {
			name, state = shellRow(t, run, state, now)
		}
		r := listRow{Kind: lrSession, Tab: t.ID, Group: "sessions", Depth: depth[i], Symbol: sym,
			Left: name, Right: sessionRight(m, t, state), Selectable: true,
			Purple: wantsYou(sym), Dim: sym == "✓" && mostlyDone(t) == 0}
		if !m.narrow() {
			r.Stage = cleanLine(t.Stage)
			if mostlyDone(t) > 0 {
				r.Stage = mostlyDoneWords
			}
		}
		if i < 9 {
			r.Num = i + 1
		}
		rows[i] = r
	}
	return rows
}

// tabLabel is "<key> <title>" for a tab, its name when it has neither.
func tabLabel(t protocol.TabInfo) string {
	return strings.TrimSpace(cleanLine(t.Key) + " " + tabTitle(t))
}

// ranBefore is what follows the name of a shell InOut brought back, " · ran
// npm run dev", so one can be told from another. It's "" for any other tab.
func ranBefore(t protocol.TabInfo) string {
	if ran := cleanLine(t.RanBefore); ran != "" {
		return " · ran " + ran
	}
	return ""
}

// tabTitle is tab t's title without its key, as one short line.
func tabTitle(t protocol.TabInfo) string { return titleOf(t, cleanLine) }

// titleOf is tab t's title without its key: the one its session started
// with, or its name once it has been renamed, which changes only the name.
// A session starts named "<key> <title>", or after its role when it has no
// key (openSession in the server), so any other name is a rename. line is
// cleanLine or cleanWhole, which makes each part safe to draw.
func titleOf(t protocol.TabInfo, line func(string) string) string {
	key, title, name := line(t.Key), line(t.Title), line(t.Name)
	given := strings.TrimSpace(key + " " + title)
	if key == "" {
		given = line(t.RoleLabel)
	}
	if title != "" && (name == "" || name == given) {
		return title
	}
	if rest, ok := strings.CutPrefix(name, key+" "); ok && key != "" {
		return rest
	}
	return name
}

// sessionRight is what is at the right of a session row: sideMark while its
// side view isn't on screen, the plugins' badges as they draw them, sameMark, their points with no answer, then the state with its time, then how full
// the context is, which a narrow window has no room for.
func sessionRight(m *Model, t protocol.TabInfo, state string) string {
	var parts []string
	if m.sideViewHidden(t.ID) {
		parts = append(parts, strings.TrimSpace(sideMark))
	}
	badges, state := badgesAndState(m, t, state)
	parts = append(parts, badges...)
	if same := sameRight(m, t); same != "" {
		parts = append(parts, same)
	}
	if left := pointsRight(t); left != "" {
		parts = append(parts, left)
	}
	if state != "" {
		parts = append(parts, state)
	}
	if t.ContextWindow > 0 && t.ContextUsed > 0 && !m.narrow() {
		parts = append(parts, strconv.Itoa(t.ContextUsed*100/t.ContextWindow)+"%")
	}
	return strings.Join(parts, " ")
}

// badgesAndState is the plugins' badges on tab t as they draw them, and its
// state without the mark a badge already carries.
func badgesAndState(m *Model, t protocol.TabInfo, state string) ([]string, string) {
	var badges []string
	for _, d := range m.TabBadges(t.ID) {
		if s := cleanLine(d.Text); s != "" {
			badges = append(badges, s)
			if d.Plugin == decisionsPlugin && strings.HasPrefix(s, "◆") && decisionBlocked(t) {
				// The count already carries this source's attention mark.
				state = strings.Replace(state, "◆", "", 1)
			}
		}
	}
	return badges, state
}

// nesting is how far each of tabs is indented. A session is nested only
// when its parent is above it and everything between is under that parent
// too, so it sits right under it (or under a sibling's tree): a working
// child of a done parent, listed first, isn't indented, and sessions under
// the main agent (not a row) are top level.
func nesting(tabs []protocol.TabInfo) []int {
	depth := make([]int, len(tabs))
	places := placesOf(tabs)
	for i, t := range tabs {
		if t.Parent == "" {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if tabs[j].ID == t.Parent {
				depth[i] = depth[j] + 1
				break
			}
			if !under(tabs, places, j, t.Parent) {
				break
			}
		}
	}
	return depth
}

// placesOf is each of tabs' place in it, by id.
func placesOf(tabs []protocol.TabInfo) map[string]int {
	places := make(map[string]int, len(tabs))
	for i, t := range tabs {
		places[t.ID] = i
	}
	return places
}

// under reports whether tabs[j] is somewhere under the tab with id parent,
// places being placesOf(tabs).
func under(tabs []protocol.TabInfo, places map[string]int, j int, parent string) bool {
	for range tabs {
		p := tabs[j].Parent
		if p == "" {
			return false
		}
		if p == parent {
			return true
		}
		k, ok := places[p]
		if !ok {
			return false
		}
		j = k
	}
	return false
}

// stateRight is what tab t's Claude is doing as a symbol and as the text
// at the right of its row: ● for needing you, ◌ with how long for working,
// ✗ for stopped on an error, ✦ for flagged, ✓ for done, ‖ for paused, nothing
// for none.
func stateRight(t protocol.TabInfo, now time.Time) (symbol, right string) {
	symbol, right = stateBase(t, now)
	// Each plugin with attention on the tab adds its own mark, after the
	// state: a tab with the agent's flag and a blocked decision shows ✦◆.
	if marks := pluginMarks(t); marks != "" {
		switch {
		case symbol == "●", symbol == "✗":
		case t.Look != "":
			symbol = "✦"
		default:
			symbol = "◆"
		}
		if strings.HasPrefix(right, "✓") { // blocked is not finished
			right = ""
		}
		right += marks
	}
	return symbol, right
}

// pluginMarks is the marks of the plugins that have set attention on t.
func pluginMarks(t protocol.TabInfo) string {
	var marks string
	for _, a := range t.Attention {
		if a.Source != "agent" {
			marks += a.Mark
		}
	}
	return marks
}

func stateBase(t protocol.TabInfo, now time.Time) (symbol, right string) {
	switch {
	case t.State == "needs_you" || t.NeedsYou != "":
		return "●", "●"
	case t.State == "error":
		return "✗", "✗"
	case t.State == "working":
		if t.Since == 0 {
			return "◌", "◌"
		}
		return "◌", "◌" + workingFor(now.Sub(time.Unix(t.Since, 0)))
	case t.Look != "":
		return "✦", "✦"
	case waitsNow(t):
		w, _ := openWait(t)
		return waitMark, waitMark + workingFor(now.Sub(time.Unix(w.Since, 0)))
	case t.State == "done", t.State == "" && t.LooseEnds.Count() > 0: // "" once its program has started again
		return "✓", doneMark(t.LooseEnds.Count())
	case t.State == "paused":
		return "‖", "‖"
	}
	return "", ""
}

// wantsYou reports whether a tab's symbol says it waits on A.
func wantsYou(symbol string) bool {
	return symbol == "●" || symbol == "✗" || symbol == "✦" || symbol == "◆"
}

// stoppedText is what a tab whose turn stopped on an error says of itself.
func stoppedText(t protocol.TabInfo) string {
	return "stopped: " + cmp.Or(cleanWhole(t.Stopped), "error")
}

// newShellClick ends the SESSIONS heading; a click on it opens a new shell.
const newShellClick = "+new"

// globalFloatRow is Top level's row that opens the global float.
const globalFloatRow = "Global float"

// topLevelRows is its notes, the loose tabs, numbered, then Global float when
// it has any shells or pins.
func (b *listBlock) topLevelRows(m *Model) []listRow {
	var tabs []protocol.TabInfo
	for _, r := range barorder.Rows(m.allTabs, m.projects, "") {
		if t, ok := m.tabInfo(r.Tab); ok {
			tabs = append(tabs, t)
		}
	}
	rows := []listRow{notesRowOf(m, "")}
	if len(tabs) > 0 {
		rows = append(rows, listRow{Kind: lrText})
	}
	rows = append(rows, listSessionRows(m, tabs, m.now())...)
	if shells := shellTabs(m, GlobalFloat, ""); len(shells) > 0 {
		r := listRow{Kind: lrText, Left: globalFloatRow, Right: m.rowKey(keys.GlobalFloat), Selectable: true}
		for _, t := range shells {
			if t.State == "working" {
				r.Symbol = "◌"
			}
		}
		rows = append(rows, r)
	}
	return rows
}

// everythingNote is the board's sentence for an empty Everything.
const everythingNote = "Once there is work, this lists what needs you, what is working and what finished since you last looked."

// everythingRows is what is waiting on A, working and finished since A
// last looked, across every project. Text is wrapped to w cells.
func (b *listBlock) everythingRows(m *Model, w int) []listRow {
	now := m.now()
	rows := []listRow{{Kind: lrText, Left: "All projects", Bold: true}}
	repos := map[string]bool{}
	n := 0
	for _, p := range m.projects {
		if !p.Archived {
			n++
			repos[p.Repo] = true
		}
	}
	if n == 0 {
		rows = append(rows, listRow{Kind: lrText, Left: "No projects yet."})
	} else {
		rows = append(rows, listRow{Kind: lrText, Left: plural(n, "project") + " in " + plural(len(repos), "repo") + "."})
		var top *protocol.TabInfo
		for i, t := range m.allTabs {
			if t.Role == "harness" && t.ProjectID == "" {
				top = &m.allTabs[i]
				break
			}
		}
		line := "No harness running. " + m.keyOr(keys.TopHarness) + " starts it."
		if top != nil {
			text, _ := doingNow(*top, now)
			line = "Harness: " + m.offLabel(*top, text) + text
		}
		if !strings.HasSuffix(line, ".") {
			line += "."
		}
		rows = append(rows, wrapRows(lrText, line, w, 2, false)...)
	}

	// A project's main agent is listed like a session (S01 shows main under
	// WORKING and FINISHED). The top harness shows while waiting or at work.
	mains := map[string]bool{}
	for _, p := range m.projects {
		if p.Main != "" {
			mains[p.Main] = true
		}
	}
	isMain := func(t protocol.TabInfo) bool { return t.ProjectID != "" && (t.Key == "main" || mains[t.ID]) }
	var waiting, working, finished, all []protocol.TabInfo
	seen := m.everythingSeen
	// As column 1 has it, so a float's shells are here too.
	order := m.waitingOrder()
	floats := map[string]bool{}
	for _, t := range m.openSpaceTabs() {
		if slices.Contains(order, t.ID) {
			floats[t.ID] = true
			all = append(all, t)
			waiting = append(waiting, t)
		}
	}
	for _, t := range m.focusTabs(m.allTabs) {
		if t.Kind == "forum" || t.Kind == "board" || t.Kind == "notes" {
			continue
		}
		all = append(all, t)
		switch {
		case t.NeedsAttention() || t.NeedsYou != "" || slices.Contains(order, t.ID):
			waiting = append(waiting, t)
		case t.State == "working":
			working = append(working, t)
		case t.Role == "harness" && t.ProjectID == "": // it finishes each time it is talked to
		// Since is whole seconds, so a tab finishing in the second A left
		// still shows: err towards showing.
		case t.State == "done" && (seen == 0 || (t.Since+1)*1000 > seen):
			finished = append(finished, t)
		}
	}
	if n == 0 && len(waiting)+len(working)+len(finished) == 0 {
		return append(rows, wrapRows(lrNote, everythingNote, w, 0, true)...)
	}
	// The counts are All projects' in column 1, so the two always agree.
	nw, nn, nf, _ := m.everythingCounts()
	nd := 0
	for _, t := range all {
		if t.State == "done" {
			nd++
		}
	}
	if left := countsLine(nw, nn, nf, nd, decisionCount(m, all)); left != "" {
		rows = append(rows, listRow{Kind: lrCounts, Left: left})
	}
	rows = append(rows, pageRows(m)...)
	for _, g := range []struct {
		id, title string
		tabs      []protocol.TabInfo
	}{{"waiting", "NEEDS YOU", waiting}, {"working", "WORKING", working}, {"finished", "FINISHED SINCE YOU LOOKED", finished}} {
		if len(g.tabs) == 0 {
			continue
		}
		slices.SortStableFunc(g.tabs, func(a, b protocol.TabInfo) int { return int(a.Created - b.Created) })
		rows = append(rows, listRow{Kind: lrHeading, Group: g.id, Left: g.title, Selectable: true})
		for _, t := range g.tabs {
			sym, _ := stateRight(t, now)
			r := listRow{Kind: lrSession, Tab: t.ID, Group: g.id, Symbol: sym, Selectable: true,
				Left: tabLabel(t) + " · " + m.projectName(t.ProjectID), Purple: wantsYou(sym)}
			project := t.ProjectID
			if r.Float = floats[t.ID]; r.Float {
				_, project = m.floatOf(t)
				r.Left = tabLabel(t) + " · " + m.projectName(project)
			}
			if project == "" {
				r.Left = tabLabel(t)
			}
			if isMain(t) || t.Role == "harness" {
				r.Kind, r.Left = lrHarness, m.harnessName(t)
			}
			switch {
			case g.id == "finished":
				r.Dim = true
				if t.Since != 0 {
					r.Right = timetext.Time(time.Unix(t.Since, 0).In(now.Location()))
				}
				if n := mostlyDone(t); n > 0 {
					r.Dim, r.Right = false, strings.TrimRight(doneMark(n)+" "+r.Right, " ")
				}
			case g.id == "waiting" && waitingSince(t) != 0:
				r.Right = workingFor(now.Sub(time.Unix(waitingSince(t), 0)))
			case t.Since != 0:
				r.Right = workingFor(now.Sub(time.Unix(t.Since, 0)))
			}
			rows = append(rows, r)
		}
	}
	return rows
}

// leftEverything is called when Everything's list stops showing: what
// finished since A looked starts counting from now, and that is saved.
func (b *listBlock) leftEverything(m *Model) {
	m.everythingSeen = m.now().UnixMilli()
	m.save(toSave{everythingSeen: m.everythingSeen})
}

// quit is called when the window is closed: if Everything is showing it
// has just stopped.
func (b *listBlock) quit(m *Model) {
	if m.shell.scope == ScopeEverything {
		b.leftEverything(m)
	}
}

// workingFor is how long a Claude has been working:
// "45s", "4m", "1h 5m".
func workingFor(d time.Duration) string {
	d = max(d, 0)
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d/time.Second)) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	}
	h, mins := int(d/time.Hour), int(d%time.Hour/time.Minute)
	if mins == 0 {
		return strconv.Itoa(h) + "h"
	}
	return strconv.Itoa(h) + "h " + strconv.Itoa(mins) + "m"
}
