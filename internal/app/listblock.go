package app

// This file is the list block, column 2's top: the project the window is
// in, the top level's loose tabs, or Everything's lists. Its rows are
// built in listrows.go and drawn in listdraw.go; here are the cursor, the
// keys and the mouse.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/textbox"
)

// listBlock is column 2's list.
type listBlock struct {
	emptyBlock
	cursor int             // the row the cursor is on, an index into rows; always a Selectable one
	on     rowID           // what that row stands for, to find it again when rows come and go
	listed string          // what column 2 listed when the cursor was put there (listing)
	top    int             // the first row drawn
	folded map[string]bool // the folded headings, by foldKey
	// wheeled is whether the wheel scrolled the list since the cursor last
	// moved: it stays where the wheel left it until the cursor moves.
	wheeled bool
	// pressed is the session whose row the mouse is held down on, "" for
	// none: moving it drags the session.
	pressed string
	// editing is the session being renamed in its row, "" for none, and
	// edit the box its new title is typed in.
	editing string
	edit    *textbox.Box
	// pendingMove is the sessions to move to a project being made, by its
	// name (movepicker.go).
	pendingMove map[string]pendingMove
	// forumAsked is the forum news the window last told the server it had
	// seen (forumseen.go).
	forumAsked forumAsk
}

func newListBlock() *listBlock { return &listBlock{} }

// Title names what column 2 lists: Everything's lists while Everything is
// picked, else the window's project, or the top level.
func (*listBlock) Title(m *Model) (left, right string) {
	switch {
	case m.shell.scope == ScopeEverything:
		return "EVERYTHING", "⏎ open"
	case m.project == "":
		return "TOP LEVEL", "⏎ open"
	}
	return "PROJECT", "⏎ open"
}

// Rows is 0: the list takes what the Session block leaves.
func (*listBlock) Rows(m *Model, w, avail int) int { return 0 }

// tabInfo is tab id, and whether the window knows it.
func (m *Model) tabInfo(id string) (protocol.TabInfo, bool) {
	for _, t := range m.allTabs {
		if t.ID == id {
			return t, true
		}
	}
	return protocol.TabInfo{}, false
}

// forumTab is the window's project's forum tab, "" when it has none open.
func (m *Model) forumTab() string {
	if m.project == "" {
		return ""
	}
	for _, t := range m.allTabs {
		if t.ProjectID == m.project && t.Kind == "forum" {
			return t.ID
		}
	}
	return ""
}

// rowID is what a row stands for, whatever its place in the list.
type rowID struct {
	kind listRowKind
	id   string
}

// idOf is row r's identity: a session's tab, a heading's group. The
// project's Harness, Forum and Board rows are one of a kind and are there
// before their tabs are, so they go by kind alone; Everything's harness
// rows (which have a group) go by tab. Floating space is named, so it isn't
// the zero rowID, which is the cursor on no row.
func idOf(r listRow) rowID {
	switch {
	case r.Kind == lrSession || r.Kind == lrHarness && r.Group != "":
		return rowID{r.Kind, r.Tab}
	case r.Kind == lrHeading:
		return rowID{r.Kind, r.Group}
	case r.Kind == lrText && r.Selectable:
		return rowID{r.Kind, "floating space"}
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
	b.cursor = i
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
	for d := range len(rows) {
		for _, at := range []int{i + d, i - d} {
			if at >= 0 && at < len(rows) && rows[at].Selectable {
				return at
			}
		}
	}
	return -1
}

// openRow is the place of the open session's row (the forum's and the
// board's too), -1 for none.
func openRow(m *Model, rows []listRow) int {
	open := m.Selection().Tab
	if open == "" {
		return -1
	}
	return slices.IndexFunc(rows, func(r listRow) bool { return r.Selectable && r.Tab == open })
}

// home puts the cursor on the open session's row, else the first session,
// else ✳ Harness, else the first row it can be on.
func (b *listBlock) home(m *Model, rows []listRow) {
	i := openRow(m, rows)
	for _, kind := range []listRowKind{lrSession, lrHarness} {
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
// without focus it follows the open session.
func (b *listBlock) sync(m *Model, rows []listRow) {
	if now := listing(m); now != b.listed {
		b.listed, b.top, b.wheeled = now, 0, false
		b.home(m, rows)
		return
	}
	if m.shell.focus != BlockList {
		if i := openRow(m, rows); i >= 0 {
			b.put(rows, i)
			return
		}
	}
	if i := slices.IndexFunc(rows, func(r listRow) bool { return r.Selectable && idOf(r) == b.on }); i >= 0 {
		b.cursor = i // the same row: the list stays where the wheel left it
		return
	}
	b.put(rows, nearest(rows, b.cursor))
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

// Focused puts the cursor on the open session's row (see home). A list
// that hasn't been drawn yet starts at its top.
func (b *listBlock) Focused(m *Model, from BlockID) {
	if now := listing(m); now != b.listed {
		b.listed, b.top = now, 0
	}
	b.stopRename() // focus was elsewhere since
	b.wheeled = false
	b.home(m, b.rows(m))
}

// Highlighted is the tab of the row the cursor is on, and whether that row
// is a harness's. tab is "" for a heading or a row with no tab. It moves
// nothing and stores nothing: when the rows have changed since the last
// draw it answers for the row the cursor would be put on. It works with or
// without focus.
func (b *listBlock) Highlighted(m *Model) (tab string, harness bool) {
	rows := b.rows(m)
	c := *b // sync puts the cursor on a row; on a copy, so the real one stays
	c.sync(m, rows)
	r, ok := c.row(rows)
	if !ok {
		return "", false
	}
	return r.Tab, r.Kind == lrHarness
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

// Hints are the bottom bar's buttons while column 2 has focus. j/k (↑/↓
// with vim off) is two keys, so a click on it does nothing.
func (b *listBlock) Hints(m *Model) []Hint {
	if b.renaming(m) {
		return renameHints
	}
	return []Hint{
		{Key: m.dropMoves(), Label: "switch"}, {Key: "⏎", Label: "open", Action: keys.ListOpen},
		{Key: "r", Label: "rename", Action: keys.RenameTab}, {Key: "m", Label: "move", Action: keys.MoveTab},
		{Key: "x", Label: "close", Action: keys.CloseTab}, {Key: "esc", Label: "back", Action: keys.ListBack},
	}
}

// startRename turns session tab's row into a field holding its title. The
// key isn't part of it, as the key can't be changed.
func (b *listBlock) startRename(m *Model, tab string) {
	t, ok := m.tabInfo(tab)
	if !ok {
		return
	}
	b.editing, b.edit = tab, textbox.New(textbox.Opts{SingleLine: true})
	b.edit.SetValue(tabTitle(t))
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
	tab, title := b.editing, strings.TrimSpace(cleanLine(b.edit.Value()))
	b.stopRename()
	t, ok := m.tabInfo(tab)
	if !ok {
		return
	}
	key := cleanLine(t.Key)
	if title == tabTitle(t) {
		return // as it was, even when the title itself starts with the key
	}
	if rest, typed := strings.CutPrefix(title+" ", key+" "); typed && key != "" {
		title = strings.TrimSpace(rest) // the key was typed too
	}
	if title == "" || title == tabTitle(t) {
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
	switch a {
	case keys.ListDown, keys.ListUp, keys.ListTop, keys.ListBottom:
		if !b.move(rows, listStep(a, n, len(rows))) {
			return false, nil // at the end: the shell moves focus on
		}
		return true, b.land(m, rows)
	case keys.ListOpen:
		return true, b.open(m, rows)
	case keys.ListFold:
		if ok && r.Kind == lrHeading {
			b.fold(m, r.Group)
		}
		return true, nil
	case keys.CloseTab:
		// Only a session row closes: Floating space and the harness rows
		// (waiting ones too) aren't closed from here.
		if ok && r.Kind == lrSession {
			b.reveal(m, rows)
			return true, listClose(m, r.Tab)
		}
		return true, nil
	case keys.Record:
		open, found := openRecordOf(m)
		if !found {
			return false, nil // until the record float is merged
		}
		if ok && r.Kind == lrSession {
			b.reveal(m, rows)
			return true, open(r.Tab)
		}
		return true, nil
	case keys.RenameTab:
		if ok && r.Kind == lrSession {
			b.reveal(m, rows)
			b.startRename(m, r.Tab)
		}
		return true, nil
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

// land opens what the cursor landed on: a session, the forum (the server
// opens its tab when it has none yet) or the board. Any other row opens
// nothing: j/k never opens a float.
func (b *listBlock) land(m *Model, rows []listRow) tea.Cmd {
	r, _ := b.row(rows)
	switch r.Kind {
	case lrForum:
		if r.Tab == "" {
			m.goToForum()
			return nil
		}
		return m.SelectTab(r.Tab)
	case lrSession, lrBoard:
		return m.SelectTab(r.Tab) // nothing for a board with no tab yet
	}
	return nil
}

// open is enter on the cursor's row: a heading folds, a harness drops
// down, Floating space comes up, and a session, the forum or the board
// opens in the terminal, which takes focus. With Everything picked column
// 2 stays on Everything's lists.
func (b *listBlock) open(m *Model, rows []listRow) tea.Cmd {
	r, ok := b.row(rows)
	switch {
	case !ok:
		return nil
	case r.Kind == lrHeading:
		b.fold(m, r.Group)
		return nil
	case r.Kind == lrHarness:
		project := m.project
		if t, known := m.tabInfo(r.Tab); known {
			project = t.ProjectID
		}
		return openHarnessOf(m, project)
	case r.Kind == lrText:
		return openFloatingSpace(m)
	case r.Kind == lrBoard && r.Tab == "":
		return nil // TypeBoard opens it once the board's server work is in
	}
	cmd := b.land(m, rows)
	m.Focus(BlockTerminal)
	return cmd
}

// fold folds heading group, or unfolds it. The cursor stays on it.
func (b *listBlock) fold(m *Model, group string) {
	if b.folded == nil {
		b.folded = map[string]bool{}
	}
	k := foldKey(m, group)
	b.folded[k] = !b.folded[k]
}

// openHarnessOf drops down project's harness ("" the top one), the window
// and what column 2 lists staying as they are. 1F's OpenHarness replaces
// it. The drop-down only knows the window's own project, so for another
// one the window's project is that one while it asks. Asking again would
// put a harness that's down away, whoever's it is: this one only gets the
// keys, and another (or one the server hasn't answered for yet, which
// could be any) goes first.
func openHarnessOf(m *Model, project string) tea.Cmd {
	was := m.project
	m.project = project
	main := m.mainAgentID()
	if down := m.shownHarness(); down != "" && (down == main || main == "" && m.harnessTop) {
		m.project = was
		m.Focus(BlockTerminal)
		return nil
	}
	m.hideHarness()
	cmd := m.do(keys.Harness)
	m.project = was
	m.syncShow() // the one put away, when this one didn't come down
	if m.harnessUp {
		m.Focus(BlockTerminal) // keys go to the harness, not to the list behind it
	}
	return cmd
}

// openFloatingSpace shows the top harness's floating space. Today's
// floating space is over the open tab, so the harness is opened first.
func openFloatingSpace(m *Model) tea.Cmd {
	floats := topFloatTabs(m)
	if len(floats) == 0 {
		return nil
	}
	cmd := m.SelectTab(floats[0].FloatOf)
	m.Focus(BlockTerminal)
	if m.floatShown {
		return cmd
	}
	return tea.Batch(cmd, m.do(keys.Float))
}

// Mouse is a press on a row, which does what enter does there, and a
// session dragged from its row, for column 1 to take (1C). A press in the
// row being renamed leaves it as it is, and one anywhere else ends that.
func (b *listBlock) Mouse(m *Model, e BlockMouse) tea.Cmd {
	switch e.Kind {
	case MouseMotion:
		if b.pressed != "" {
			m.StartDrag(Drag{From: BlockList, Tab: b.pressed})
		}
		return nil
	case MouseRelease:
		b.pressed = ""
		return nil
	}
	b.pressed = ""
	rows := b.rows(m)
	i := b.top + e.Y
	if b.renaming(m) {
		if e.Y >= 0 && i < len(rows) && rows[i].Tab == b.editing {
			return nil
		}
		b.stopRename()
	}
	if e.Button != tea.MouseLeft || e.Y < 0 || i >= len(rows) || !rows[i].Selectable {
		return nil
	}
	if rows[i].Kind == lrSession {
		b.pressed = rows[i].Tab
	}
	b.put(rows, i)
	return b.open(m, rows)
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

// askCloseOf is v's AskClose, when it has one: the Session block's close
// question (1E), which isn't merged here yet. It is looked for rather than
// named, so x switches to it on its own once it is.
func askCloseOf(v any) (func(m *Model, tab string) tea.Cmd, bool) {
	a, ok := v.(interface {
		AskClose(m *Model, tab string) tea.Cmd
	})
	if !ok {
		return nil, false
	}
	return a.AskClose, true
}

// openRecordOf is v's OpenRecord, when it has one: it opens a session's
// record float (rd-session). The form with no return value works too.
func openRecordOf(v any) (func(tab string) tea.Cmd, bool) {
	switch o := v.(type) {
	case interface{ OpenRecord(tab string) tea.Cmd }:
		return o.OpenRecord, true
	case interface{ OpenRecord(tab string) }:
		return func(tab string) tea.Cmd { o.OpenRecord(tab); return nil }, true
	}
	return nil, false
}

// listClose is x on a session row: the Session block's close question when
// it has one, else today's: a finished session closes at once and a running
// one asks first in the confirm pop-up.
func listClose(m *Model, tab string) tea.Cmd {
	if ask, ok := askCloseOf(m.shell.session); ok {
		return ask(m, tab)
	}
	if at := m.tabIndex(tab); at >= 0 {
		m.closeTab(at, modeTab)
		return nil
	}
	// A session of another project (Everything's rows) isn't in the
	// window's own tabs, which closeTab counts in, so its question is
	// repeated here. Both go once the Session block's AskClose is merged
	// (rd-session).
	t, known := m.tabInfo(tab)
	if !known {
		return nil
	}
	close := func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeClose, Tab: tab})
		return nil
	}
	if !t.Running {
		return close()
	}
	body := "Its program stops. This can't be undone."
	if hasClaude(t) {
		body = "Its program stops. The Claude session can be resumed later."
	}
	m.ask("Close "+t.Name+"?", body, "close", "keep it", modeTab, close)
	return nil
}
