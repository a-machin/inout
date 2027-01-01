package app

// This file is the list block, column 2's top: the project the window is
// in, the top level's loose tabs, or Everything's lists. Its rows are
// built in listrows.go and drawn in listdraw.go; here are the cursor, the
// keys and the mouse.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/textbox"
	"github.com/AaronMachin/inout/internal/unseen"
)

// listBlock is column 2's list.
type listBlock struct {
	emptyBlock
	cursor int             // the row the cursor is on, an index into rows; always a Selectable one
	on     rowID           // what that row stands for, to find it again when rows come and go
	listed string          // what column 2 listed when the cursor was put there (listing)
	top    int             // the first row drawn
	folded map[string]bool // the folded headings, by foldKey
	bays   bays            // the sessions grouped by stage (bays.go)
	// gone is whether the row the cursor was on has gone, and it's on the one
	// that took its place: with above the one over it, as it went from the end.
	gone, above bool
	// step is the last step next or previous took in Everything's lists, nil
	// once A has gone anywhere another way (walk.go).
	step *listStepped
	// wheeled is whether the wheel scrolled the list since the cursor last
	// moved: it stays where the wheel left it until the cursor moves.
	wheeled bool
	// held is the press the mouse is on that waits for its release, on a row
	// here or a pane's title (panedrop.go), nil for none.
	held *heldPress
	// editing is the session being renamed in its row, "" for none, and
	// edit the box its new title is typed in.
	editing string
	edit    *textbox.Box
	// pendingMove is the sessions to move to a project being made, by tab
	// (movepicker.go).
	pendingMove map[string]pendingMove
	// forumAsked is the forum news the window last told the server it had
	// seen (forumseen.go).
	forumAsked forumAsk
}

func newListBlock() *listBlock { return &listBlock{folded: map[string]bool{}} }

// Title names what column 2 lists: Everything's lists while Everything is
// picked, else the window's project, or the top level.
func (*listBlock) Title(m *Model) (left, right string) {
	switch {
	case m.shell.scope == ScopeEverything:
		return "EVERYTHING", ""
	case m.viewed() == "":
		return "TOP LEVEL", ""
	}
	return "PROJECT", ""
}

// Rows is 0: the list takes what the Session block leaves.
func (*listBlock) Rows(m *Model, w, avail int) int { return 0 }

// tabInfo is tab id, and whether the window knows it.
func (m *Model) tabInfo(id string) (protocol.TabInfo, bool) {
	if i := tabIndex(m.allTabs, id); i >= 0 {
		return m.allTabs[i], true
	}
	return protocol.TabInfo{}, false
}

// forumTab is the window's project's forum tab, "" when it has none open.
func (m *Model) forumTab() string {
	return m.fixedTab(m.viewed(), "forum")
}

// rowID is what a row stands for, whatever its place in the list.
type rowID struct {
	kind listRowKind
	id   string
}

// idOf is row r's identity: a session's tab, a heading's group. The
// Harness, Forum, Board and Notes rows are one of a kind and are there
// before their tabs are, so they go by kind alone; Everything's harness
// rows (which have a group) go by tab. Global float is named, so it isn't
// the zero rowID, which is the cursor on no row.
func idOf(r listRow) rowID {
	switch {
	case r.Kind == lrSession || r.Kind == lrHarness && r.Group != "":
		return rowID{r.Kind, r.Tab}
	case r.Kind == lrHeading:
		return rowID{r.Kind, r.Group}
	case r.Kind == lrServer:
		return rowID{r.Kind, r.Server}
	case r.Kind == lrText && r.Selectable:
		return rowID{r.Kind, "global float"}
	}
	return rowID{kind: r.Kind}
}

// put puts the cursor on row i. The list scrolls to it when it's drawn.
func (b *listBlock) put(rows []listRow, i int) {
	if i < 0 || i >= len(rows) {
		b.cursor, b.on = 0, rowID{}
		return
	}
	if id := idOf(rows[i]); id != b.on {
		b.on, b.wheeled = id, false
	}
	b.cursor, b.gone, b.above = i, false, false
}

// row is the row the cursor is on, and whether there is one: a list with
// nothing to select has none.
func (b *listBlock) row(rows []listRow) (listRow, bool) {
	if b.cursor < 0 || b.cursor >= len(rows) || !rows[b.cursor].Selectable {
		return listRow{}, false
	}
	return rows[b.cursor], true
}

// nearest is the Selectable row nearest place i, the one below when two
// are as near, or -1 when there is none.
func nearest(rows []listRow, i int) int {
	i = max(min(i, len(rows)-1), 0)
	// A global page's row is taken only when there's nothing else: the cursor
	// left by a row that has gone wants a session.
	for _, pages := range []bool{false, true} {
		for d := range len(rows) {
			for _, at := range []int{i + d, i - d} {
				if at >= 0 && at < len(rows) && rows[at].Selectable && rows[at].global() == pages {
					return at
				}
			}
		}
	}
	return -1
}

// openRow is the place of the open session's row (the forum's, the board's
// and the notes' too), or of the stage's heading it's folded under, -1 for none. The Changes page leaves it as it was. A
// harness, forum, board or notes A has asked for that isn't here yet counts
// as open, so its row is highlighted at once.
func openRow(m *Model, rows []listRow) int {
	if project, which, ok := m.fixedComing(); ok {
		i := slices.IndexFunc(rows, func(r listRow) bool {
			kind := fixedRow(r.Kind)
			if kind == repoAgentTab {
				kind = "harness" // it's its project's
			}
			return kind == which && m.shell.list.harnessProject(m, r) == project
		})
		if i >= 0 {
			return i
		}
	}
	open := m.Selection().Tab
	if open == "" {
		return -1
	}
	if i := slices.IndexFunc(rows, func(r listRow) bool { return r.Selectable && r.Tab == open }); i >= 0 {
		return i
	}
	return m.bayRow(rows, open)
}

// home puts the cursor on the open session's row, else the first session,
// else ✳ Project harness, else the first row it can be on.
func (b *listBlock) home(m *Model, rows []listRow) {
	i := openRow(m, rows)
	for _, kind := range []listRowKind{lrSession, lrHarness, lrRepoAgent} {
		if i < 0 {
			i = slices.IndexFunc(rows, func(r listRow) bool { return r.Kind == kind })
		}
	}
	if i < 0 {
		i = nearest(rows, 0)
	}
	b.put(rows, i)
}

// sync finds the cursor's row again in rows, which may have moved or gone
// since: when it has gone the cursor goes to the nearest row at its place.
// When column 2 lists something else the cursor starts again at home, and
// without focus it follows the open session. The Session block having focus
// counts as column 2 having it: that block is about the highlighted row, so
// moving the cursor would change it under A's keys and clicks.
func (b *listBlock) sync(m *Model, rows []listRow) {
	if now := listing(m); now != b.listed {
		b.listed, b.top, b.wheeled = now, 0, false
		b.home(m, rows)
		return
	}
	if m.shell.focus != BlockList && m.shell.focus != BlockSession {
		if i := openRow(m, rows); i >= 0 {
			b.put(rows, i)
			return
		}
	}
	if i := slices.IndexFunc(rows, func(r listRow) bool { return r.Selectable && idOf(r) == b.on }); i >= 0 {
		b.cursor = i // the same row: the list stays where the wheel left it
		return
	}
	was := b.cursor
	b.put(rows, nearest(rows, was))
	b.gone, b.above = true, b.cursor < was
}

// move moves the cursor n Selectable rows (+ down), stopping at the ends,
// and reports whether it moved.
func (b *listBlock) move(rows []listRow, n int) bool {
	var stops []int
	at := 0
	for i, r := range rows {
		if r.Selectable {
			if i == b.cursor {
				at = len(stops)
			}
			stops = append(stops, i)
		}
	}
	if len(stops) == 0 {
		return false
	}
	was := b.cursor
	b.put(rows, stops[max(min(at+n, len(stops)-1), 0)])
	b.wheeled = false
	return b.cursor != was
}

// Focused puts the cursor on the open session's row (see home), except
// that back from the Session block it stays on a row that isn't a session's
// (✳ Project harness, say), which that block was about. A list that hasn't been
// drawn yet starts at its top.
func (b *listBlock) Focused(m *Model, from BlockID) {
	if now := listing(m); now != b.listed {
		b.listed, b.top = now, 0
	}
	b.stopRename() // focus was elsewhere since
	b.wheeled = false
	rows := b.rows(m)
	if from == BlockSession {
		b.sync(m, rows)
		if r, ok := b.row(rows); ok && r.Kind != lrSession {
			return
		}
	}
	b.home(m, rows)
}

// Highlighted is the tab of the row the cursor is on, and whether that row
// is a harness's. tab is "" for a heading or a row with no tab. It moves
// nothing and stores nothing: when the rows have changed since the last
// draw it answers for the row the cursor would be put on. It works with or
// without focus.
func (b *listBlock) Highlighted(m *Model) (tab string, harness bool) {
	// Which row it is doesn't depend on how the text wraps, so this doesn't
	// ask for the list's height: that asks for the Session block's, which
	// asks which row is highlighted, and the list would be built twice.
	rows := b.unfolded(m, m.listWidth())
	c := *b // sync puts the cursor on a row; on a copy, so the real one stays
	c.sync(m, rows)
	r, ok := c.row(rows)
	if !ok {
		return "", false
	}
	return r.Tab, r.Kind == lrHarness || r.Kind == lrRepoAgent
}

// reveal scrolls the cursor's row into view, which the wheel may have
// scrolled away. The actions on a row (x, o, r and m) call it first, so
// A sees which row they act on.
func (b *listBlock) reveal(m *Model, rows []listRow) {
	b.wheeled = false
	if h, ok := b.height(m); ok {
		b.scroll(rows, h)
	}
}

// renameHints are the bottom bar's buttons while a session is renamed.
var renameHints = []Hint{
	{Key: "⏎", Label: "save", Action: keys.ListOpen}, {Key: "esc", Label: "cancel", Action: keys.ListBack},
}

// Hints are the bottom bar's buttons while column 2 has focus: what the keys
// do on the cursor's row. A heading folds, and only a session can be closed,
// renamed or moved. j/k (↑/↓ with vim off) is two keys, so a click on it does
// nothing.
func (b *listBlock) Hints(m *Model) []Hint {
	if b.renaming(m) {
		return renameHints
	}
	rows := b.rows(m)
	b.sync(m, rows)
	var hints []Hint
	if r, ok := b.row(rows); ok {
		act := Hint{Key: "⏎", Label: "open", Action: keys.ListOpen}
		if r.Kind == lrRepoOffer {
			act.Label = "add one"
		}
		if r.Kind == lrRepoAgent && r.Tab == "" {
			act.Label = "start"
		}
		if r.Kind == lrHeading {
			act.Label = "fold"
			if b.folded[foldKey(m, r.Group)] {
				act.Label = "unfold"
			}
		}
		if r.Kind == lrServer {
			hints = append(hints, m.serverHints(r)...)
		} else {
			hints = append(hints, act)
		}
		if t, ok := m.tabInfo(r.Tab); r.Kind == lrSession && !r.Float && ok && kindOf(t, false) != kindShell {
			hints = append(hints, Hint{Key: "o", Label: "record", Action: keys.Record})
		}
		if r.Kind == lrSession && !r.Float {
			hints = append(hints, peekHint, Hint{Key: "x", Label: "close", Action: keys.CloseTab},
				Hint{Key: "r", Label: "rename", Action: keys.RenameTab}, Hint{Key: "m", Label: "to project", Action: keys.MoveTab})
		}
	}
	if m.narrow() {
		left := "h"
		if !m.set.Vim {
			left = "←"
		}
		hints = append(hints, Hint{Key: left, Label: "projects", Action: keys.FocusLeft})
	}
	return append(hints, Hint{Key: m.dropMoves(), Label: "move"}, Hint{Key: "esc", Label: "back", Action: keys.ListBack})
}

// startRename turns session tab's row into a field holding its title. The
// key isn't part of it, as the key can't be changed.
func (b *listBlock) startRename(m *Model, tab string) {
	t, ok := m.tabInfo(tab)
	if !ok {
		return
	}
	b.editing, b.edit = tab, textbox.New(textbox.Opts{SingleLine: true})
	b.edit.SetValue(titleOf(t, unseen.TypedLine)) // as it is, not as it's drawn
}

// stopRename puts the row being renamed back to what it was.
func (b *listBlock) stopRename() { b.editing, b.edit = "", nil }

// renaming reports whether a session is being renamed, ending the rename
// first when its row has gone: the session closed, or column 2 lists
// something else now.
func (b *listBlock) renaming(m *Model) bool {
	if b.edit == nil {
		return false
	}
	if listing(m) != b.listed || !slices.ContainsFunc(b.rows(m), func(r listRow) bool { return r.Kind == lrSession && r.Tab == b.editing }) {
		b.stopRename()
	}
	return b.edit != nil
}

// saveRename ends the rename, asking the server for the title typed with
// the session's key in front, as the server names one when it starts. An
// empty title, or the one it has, asks for nothing.
func (b *listBlock) saveRename(m *Model) {
	tab, title := b.editing, unseen.TypedLine(b.edit.Value())
	b.stopRename()
	t, ok := m.tabInfo(tab)
	if !ok {
		return
	}
	key, was := unseen.TypedLine(t.Key), titleOf(t, unseen.TypedLine)
	if title == was {
		return // as it was, even when the title itself starts with the key
	}
	if rest, typed := strings.CutPrefix(title+" ", key+" "); typed && key != "" {
		title = strings.TrimSpace(rest) // the key was typed too
	}
	if title == "" || title == was {
		return
	}
	m.send(protocol.Message{Type: protocol.TypeRename, Tab: tab, Name: strings.TrimSpace(key + " " + title)})
}

// Key has every key while a session is being renamed, and none otherwise.
func (b *listBlock) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	if b.edit == nil {
		return false, nil
	}
	if !b.renaming(m) {
		return true, nil // typed for a row that has just gone
	}
	switch k.String() {
	case "enter", "ctrl+m":
		b.saveRename(m)
		return true, nil
	case "esc":
		b.stopRename()
		return true, nil
	}
	_, cmd := b.edit.Update(k)
	return true, cmd
}

// Paste puts text in the title being typed.
func (b *listBlock) Paste(m *Model, text string) bool {
	if !b.renaming(m) {
		return false
	}
	b.edit.Update(tea.PasteMsg{Content: text})
	return true
}

// Do moves the cursor, opening the session, forum or board it lands on
// (land); enter opens its row (open); space folds the heading it's on; a
// number opens that session. x closes the session the cursor is on and o
// opens its record; r renames it in its row and m opens the move picker
// beside it. Search and archive are the window's own, so they're left.
//
// During a rename the keys are Key's, so what comes here is a hint clicked.
func (b *listBlock) Do(m *Model, a keys.Action, n int) (bool, tea.Cmd) {
	if b.renaming(m) {
		switch a {
		case keys.ListOpen:
			b.saveRename(m)
		case keys.ListBack:
			b.stopRename()
		}
		return true, nil
	}
	rows := b.rows(m)
	b.sync(m, rows)
	r, ok := b.row(rows)
	if ok && r.Kind == lrServer {
		switch a {
		case keys.CloseTab, keys.RenameTab:
			if b.behind(m) {
				return true, nil
			}
			b.reveal(m, rows)
			m.doServer(r, map[keys.Action]string{keys.CloseTab: stopServer, keys.RenameTab: restartServer}[a])
			return true, nil
		case keys.ListFold, keys.Record, keys.MoveTab, keys.MoveTabEarlier, keys.MoveTabLater:
			return true, nil
		}
	}
	if ok && r.Float {
		switch a {
		case keys.CloseTab, keys.Record, keys.RenameTab, keys.MoveTab, keys.MoveTabEarlier, keys.MoveTabLater:
			return true, nil
		}
	}
	switch a {
	case keys.CloseTab, keys.RenameTab, keys.MoveTab, keys.MoveTabEarlier, keys.MoveTabLater:
		if b.behind(m) {
			return true, nil
		}
		if which := fixedRow(r.Kind); ok && which != "" {
			m.alwaysThere(which)
			return true, nil
		}
	}
	if s := m.Selection(); s.Scope == ScopeProject && m.picked && m.pickedTo != s.Project {
		switch {
		case a == keys.ListDown, a == keys.ListUp, a == keys.ListTop, a == keys.ListBottom, a == keys.ListOpen, a == keys.Archive, a.TabNumber() > 0:
			return true, nil // the rows are still the project left, on the way to an empty one
		}
	}
	switch a {
	case keys.ListDown, keys.ListUp, keys.ListTop, keys.ListBottom:
		if !b.move(rows, listStep(a, n, len(rows))) {
			return false, nil // at the end: the shell moves focus on
		}
		return true, b.land(m, rows)
	case keys.ListOpen:
		return true, b.open(m, rows)
	case keys.ListFold:
		switch {
		case ok && r.Kind == lrHeading:
			b.fold(m, r.Group)
		case ok && r.Kind == lrSession:
			b.reveal(m, rows)
			var ids []string
			for _, row := range rows {
				if row.Kind == lrSession {
					ids = append(ids, row.Tab)
				}
			}
			return true, m.openPeek(ids, r.Tab)
		}
		return true, nil
	case keys.CloseTab:
		// Only a session row closes: Global float and the harness rows
		// (waiting ones too) aren't closed from here.
		if ok && r.Kind == lrSession {
			b.reveal(m, rows)
			return true, m.shell.session.AskClose(m, r.Tab)
		}
		return true, nil
	case keys.Record:
		if ok && r.Kind == lrSession {
			b.reveal(m, rows)
			return true, m.OpenRecord(r.Tab)
		}
		return true, nil
	case keys.RenameTab:
		if ok && r.Kind == lrSession {
			b.reveal(m, rows)
			b.startRename(m, r.Tab)
		}
		return true, nil
	case keys.MoveTabEarlier, keys.MoveTabLater:
		// These move the open session, which the cursor is on only here.
		if !ok || r.Kind != lrSession {
			return true, nil
		}
	case keys.MoveTab:
		if ok && r.Kind == lrSession {
			b.reveal(m, rows)
			return true, m.OpenMovePicker(r.Tab, b.rowY(m, r.Tab))
		}
		return true, nil
	}
	if num := a.TabNumber(); num > 0 {
		// Everything's rows have no numbers, so there it opens nothing.
		i := slices.IndexFunc(rows, func(r listRow) bool { return r.Num == num })
		if i < 0 {
			return true, nil
		}
		b.put(rows, i)
		return true, m.SelectTab(rows[i].Tab)
	}
	return false, nil
}

// behind is whether column 2 still lists a project the window has left: the
// open session changes at once, its project only when the server answers, and
// with a project that has no tabs neither does until then. The cursor is then
// on a session nobody chose.
func (b *listBlock) behind(m *Model) bool {
	s := m.Selection()
	if s.Scope != ScopeProject {
		return false
	}
	return m.picked && m.pickedTo != s.Project || m.isTab(s.Tab) && m.projectOf(s.Tab) != s.Project
}

// land opens what the cursor landed on: a session, a harness, the forum,
// the board or the notes (the server opens the last three when they have no tab
// yet). Column 2 goes on listing what it lists, so going through Everything's
// lists doesn't end them at a harness. Any other row opens nothing: j/k never
// opens a float or a page, as that would take the keys and
// leave A unable to go on past it.
func (b *listBlock) land(m *Model, rows []listRow) tea.Cmd {
	r, _ := b.row(rows)
	switch r.Kind {
	case lrRepoAgent:
		return m.landOnRepoAgent(b.harnessProject(m, r))
	case lrHarness:
		return m.showFixed(b.harnessProject(m, r), "harness")
	case lrForum:
		return m.showFixed(m.viewed(), "forum")
	case lrBoard:
		return m.showFixed(m.viewed(), "board")
	case lrNotes:
		return m.showFixed(m.viewed(), "notes")
	case lrSession:
		return m.SelectTab(r.Tab)
	case lrServer:
		if r.Opens != "" {
			return m.SelectTab(r.Opens)
		}
	}
	return nil
}

// harnessProject is the project harness row r is of, "" for the main one: the
// window's, or with Everything picked the tab's. The repo's agent's is the
// repo's home.
func (b *listBlock) harnessProject(m *Model, r listRow) string {
	if r.Kind == lrRepoAgent {
		home, _ := m.homeOf(repoOf(m.projectInfo(m.viewed())))
		return home.ID
	}
	if t, known := m.tabInfo(r.Tab); known {
		return t.ProjectID
	}
	return m.viewed()
}

// open is enter on the cursor's row: a heading folds, Global float opens
// as a float, and a session, a harness, the forum, the board or the notes open in the
// terminal, which takes focus. With Everything picked column 2 stays on
// Everything's lists, but for a harness, whose project it goes to.
func (b *listBlock) open(m *Model, rows []listRow) tea.Cmd {
	r, ok := b.row(rows)
	switch {
	case !ok:
		return nil
	case r.Kind == lrHeading:
		b.fold(m, r.Group)
		return nil
	case r.Kind == lrRepoAgent:
		return m.goToRepoAgent(b.harnessProject(m, r))
	case r.Kind == lrRepoOffer:
		m.makeRepoAgent()
		return nil
	case r.Kind == lrHarness:
		return m.GoToFixed(b.harnessProject(m, r), "harness")
	case r.global():
		return m.openPage(r.Kind)
	case r.Kind == lrText:
		return m.OpenScope(GlobalFloat, "")
	case r.Float:
		return m.goToWaitingTab(r.Tab)
	case r.Kind == lrServer:
		if r.Opens == "" {
			return nil
		}
		return m.goTo(r.Opens)
	}
	cmd := b.land(m, rows)
	m.Focus(BlockTerminal)
	return cmd
}

// fold folds heading group, or unfolds it, and has it saved for the next run,
// with the folds of projects that have gone taken out. The cursor stays on it.
func (b *listBlock) fold(m *Model, group string) {
	k := foldKey(m, group)
	changed := map[string]bool{k: !b.folded[k]}
	for x := range b.folded {
		if foldGone(m, x) {
			changed[x] = false
		}
	}
	for x, folded := range changed {
		if folded {
			b.folded[x] = true
		} else {
			delete(b.folded, x)
		}
	}
	m.save(toSave{folds2: changed})
}

// foldGone reports whether k, a foldKey, is of a project that has gone, once
// the projects are known.
func foldGone(m *Model, k string) bool {
	of, _, _ := strings.Cut(k, "/")
	id, isProject := strings.CutPrefix(of, "project:")
	return isProject && id != "" && len(m.projects) > 0 &&
		!slices.ContainsFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == id })
}

// dragAt is what the row at x, y drags, nothing for one that can't be: any but
// a heading goes in a pane, or says why it can't (draggedRow), and a session goes
// to another project too. The mark of a decision is a button, and a row being
// renamed takes its own clicks.
func (b *listBlock) dragAt(m *Model, x, y int) (p paneTab, session bool, why string) {
	rows, i := b.rows(m), b.top+y
	if y < 0 || i >= len(rows) {
		return paneTab{}, false, ""
	}
	r := rows[i]
	session = r.Kind == lrSession && !r.Float
	if !r.Selectable || r.Kind == lrHeading || b.edit != nil && r.Tab == b.editing || r.Kind == lrSession && b.decisionAt(m, r, len(rows), x) {
		return paneTab{}, false, ""
	}
	p, why = b.draggedRow(m, r)
	return p, session, why
}

// Mouse is a press on a row, which does what enter does there. On a row that
// can be dragged it comes once the button is up again (holdPress). A press in
// the row being renamed leaves it as it is, and one anywhere else ends that.
func (b *listBlock) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress {
		return nil
	}
	rows := b.rows(m)
	i := b.top + e.Y
	if b.renaming(m) {
		if e.Y >= 0 && i < len(rows) && rows[i].Tab == b.editing {
			return nil
		}
		b.stopRename()
	}
	if e.Button == tea.MouseLeft && e.Y >= 0 && i < len(rows) && rows[i].name(m) {
		return m.settingsFromName()
	}
	if e.Button == tea.MouseLeft && e.Y >= 0 && i < len(rows) && rows[i].button() {
		a := m.buttonLine(rows[i]).actAt(e.X - 1)
		if a == actNone {
			return nil
		}
		m.unpress()
		return m.pressDecides(protocol.TabAbout{Project: m.viewed()}, a)
	}
	if e.Button == tea.MouseLeft && e.Y >= 0 && i < len(rows) && rows[i].Kind == lrServer {
		return b.serverPress(m, rows, i, e.X)
	}
	if e.Button != tea.MouseLeft || e.Y < 0 || i >= len(rows) || !rows[i].Selectable {
		return nil
	}
	if rows[i].Kind == lrSession && b.decisionAt(m, rows[i], len(rows), e.X) {
		b.put(rows, i)
		return m.goToDecision(rows[i].Tab)
	}
	if b.newAt(m, rows[i], len(rows), e.X) {
		m.askNewTab(protocol.Message{Kind: "shell"})
		return nil
	}
	b.put(rows, i)
	// Global float and a float's shell open as floats.
	if r := rows[i]; r.Kind == lrText || r.Float {
		m.unpress()
	}
	return b.open(m, rows)
}

// newAt reports whether cell x is on the +new at the right of the SESSIONS
// heading r.
func (b *listBlock) newAt(m *Model, r listRow, rows, x int) bool {
	if r.Kind != lrHeading || !strings.HasSuffix(r.Right, newShellClick) {
		return false
	}
	rect, ok := m.blockRect(BlockList)
	if !ok {
		return false
	}
	w := rect.W - 2
	if rows > rect.H-2 {
		w-- // scrollbar
	}
	// The key is part of the button, as it's read with it.
	return x >= w-ansi.StringWidth(r.Right) && x < w
}

// Wheel scrolls the list, the cursor staying where it is. It does nothing
// during a rename, whose row has to stay in sight.
func (b *listBlock) Wheel(m *Model, delta int) {
	if b.renaming(m) {
		return
	}
	rows := b.rows(m)
	b.sync(m, rows)
	h, _ := b.height(m)
	was := b.top
	b.top = max(min(b.top+delta, len(rows)-h), 0)
	b.wheeled = b.wheeled || b.top != was
}
