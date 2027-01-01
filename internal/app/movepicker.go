package app

// This file is the move picker: a small float beside a session's row in
// column 2 that moves it, and every tab under it, to another project. It
// lists the top level, then the projects under their repos, filtered as A
// types, and ends with making a new one. m on a row opens it, as does the
// window's MoveTab action from anywhere. The project picker
// (projectpicker.go) is the older one, which still switches projects.

import (
	"maps"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/textbox"
	"github.com/AaronMachin/inout/internal/unseen"
	"github.com/AaronMachin/inout/internal/work"
)

// movePickerW and movePickerH are the move picker's size, border included.
const movePickerW, movePickerH = 32, 14

// movePicker is the move picker, open on session tab.
type movePicker struct {
	tab    string
	y      int          // the window row it sits beside
	filter *textbox.Box // what's typed: the filter, or the new project's name
	cursor int          // the highlighted row, an index into rows
	on     string       // that row's key, to find it again when rows come and go
	top    int          // the first row drawn
	naming bool         // + New project… was picked: the box is for its name
}

// moveRowKind is what a row of the move picker is.
type moveRowKind int

const (
	moveTop     moveRowKind = iota // ⌂ Top level
	moveProject                    // a project
	moveNew                        // + New project…
	moveHeading                    // a repo's name over its projects
	moveNote                       // what stands there when nothing matches
)

// moveRow is one row of the move picker.
type moveRow struct {
	kind    moveRowKind
	project string // its id, "" for any other row
	text    string
	home    string // the repo it's the home of: its heading as well, "" for any other
}

// picks reports whether the highlight can be on the row.
func (r moveRow) picks() bool { return r.kind <= moveNew }

// key is what the highlight remembers the row by.
func (r moveRow) key() string {
	switch r.kind {
	case moveTop:
		return topLevelRow
	case moveNew:
		return newRow
	case moveProject:
		return projectRow(r.project)
	}
	return ""
}

// pendingMove is a project being made for a session to move to: its name,
// and the projects there were when it was asked for, so the new one is
// known when it comes, whatever else has its name.
type pendingMove struct {
	name  string
	known map[string]bool
	at    time.Time
}

// projectAsk starts the id of an ask for a new project to move to; its name
// follows.
const projectAsk = "project-"

// projectRefused is the server refusing ask id: no session waits for that
// project any more, so the next try asks again.
func (b *listBlock) projectRefused(id string) {
	name, ok := strings.CutPrefix(id, projectAsk)
	if !ok {
		return
	}
	maps.DeleteFunc(b.pendingMove, func(_ string, w pendingMove) bool { return w.name == name })
}

// OpenMovePicker opens the move picker on session tab, beside window row y.
// The harness stays at the top level and a forum, a board and notes stay
// with their project, so for those, and a tab the window doesn't know, it opens
// nothing.
func (m *Model) OpenMovePicker(tab string, y int) tea.Cmd {
	t, ok := m.tabInfo(tab)
	if !ok || t.Role == roles.Harness || t.Kind == "forum" || t.Kind == "board" || t.Kind == "notes" {
		return nil
	}
	return m.OpenFloat(&movePicker{tab: tab, y: y, filter: textbox.New(textbox.Opts{SingleLine: true, Prompt: "/ "})})
}

// moveSession is the window's MoveTab action: the move picker on the open
// session, which rename and close act on too. With the picker up it puts it
// away.
func (m *Model) moveSession() tea.Cmd {
	if _, up := m.shell.float.(*movePicker); up {
		return m.CloseFloat()
	}
	b := m.shell.list
	b.stopRename()
	tab := m.Selection().Tab
	if m.staysPut(tab) {
		return nil
	}
	return m.OpenMovePicker(tab, b.rowY(m, tab))
}

// rowY is the window row session tab's row is drawn on, column 2's first
// when it isn't drawn.
func (b *listBlock) rowY(m *Model, tab string) int {
	r, _ := m.blockRect(BlockList)
	i := slices.IndexFunc(b.rows(m), func(r listRow) bool { return r.Tab == tab && tab != "" })
	if i < b.top || i >= b.top+r.H-2 {
		return r.Y + 1
	}
	return r.Y + 1 + i - b.top
}

// pickersTabs is a tabs message arriving: a rename or a move picker whose
// session has closed goes, and a session waiting for a new project moves
// to it once it's there.
func (b *listBlock) pickersTabs(m *Model) {
	b.renaming(m)
	if p, up := m.shell.float.(*movePicker); up {
		if _, ok := m.tabInfo(p.tab); !ok {
			m.CloseFloat()
		}
	}
	for tab, w := range b.pendingMove {
		if _, open := m.tabInfo(tab); !open || m.now().Sub(w.at) > madeWait {
			delete(b.pendingMove, tab)
			continue
		}
		for _, p := range m.projects {
			if p.Name == w.name && !w.known[p.ID] {
				m.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: tab, Project: p.ID})
				delete(b.pendingMove, tab)
				break
			}
		}
	}
}

// tabsUnder is the tabs under session tab in its project, however deep:
// what the server moves along with it (family in the server).
func (m *Model) tabsUnder(tab string) []protocol.TabInfo {
	from := m.projectOf(tab)
	var own, out []protocol.TabInfo
	for _, t := range m.allTabs {
		if t.ProjectID == from {
			own = append(own, t)
		}
	}
	places := placesOf(own)
	for i, t := range own {
		if under(own, places, i, tab) {
			out = append(out, t)
		}
	}
	return out
}

// mainAgents reports whether moving session tab brings a main agent with
// it (itself, or a tab under it), and which projects have one. The server
// allows a project only one.
func (m *Model) mainAgents(tab string) (brings bool, has map[string]bool) {
	has = map[string]bool{}
	for _, t := range m.allTabs {
		if t.Key == "main" {
			has[t.ProjectID] = true
			brings = brings || t.ID == tab
		}
	}
	for _, t := range m.tabsUnder(tab) {
		brings = brings || t.Key == "main"
	}
	return brings, has
}

// rows is what the picker lists: the top level, the projects under their
// repos as column 1 has them, a repo's own project being its heading, then + New project…. The project the session
// is in, the archived ones and those the server would refuse are left out,
// and so is what the filter doesn't match.
func (p *movePicker) rows(m *Model) []moveRow {
	want := strings.ToLower(strings.TrimSpace(p.filter.Value()))
	matches := func(name string) bool { return strings.Contains(strings.ToLower(name), want) }
	here := m.projectOf(p.tab)
	main, has := m.mainAgents(p.tab)
	var rows []moveRow
	if here != "" && matches(topLevelHeading) {
		rows = append(rows, moveRow{kind: moveTop, text: "⌂ " + topLevelHeading})
	}
	byID := map[string]protocol.ProjectInfo{}
	for _, info := range m.projects {
		byID[info.ID] = info
	}
	repo, headed := "", false
	for _, id := range barorder.ProjectRows(m.projects) {
		info := byID[id]
		name := projectLabel(m.projects, info)
		if id == here || main && has[id] || !matches(name) && !matches(info.Name) {
			continue
		}
		if isHome(info) {
			repo, headed = info.Home, true
			rows = append(rows, moveRow{kind: moveProject, project: id, text: name, home: repo})
			continue
		}
		if !headed || info.Repo != repo {
			repo, headed = info.Repo, true
			label := "No repo"
			if repo != "" {
				label = repoLabel(m.projects, repo)
			}
			rows = append(rows, moveRow{kind: moveHeading, text: label})
		}
		rows = append(rows, moveRow{kind: moveProject, project: id, text: name})
	}
	if len(rows) == 0 {
		note := "No project matches."
		if want == "" {
			note = "No other project."
		}
		rows = append(rows, moveRow{kind: moveNote, text: note})
	}
	if main {
		return rows // a new project has a main agent already
	}
	return append(rows, moveRow{kind: moveNew, text: "+ New project…"})
}

// sync puts the highlight back on its row in rows, which may have moved or
// gone: then it goes to the nearest one it can be on.
func (p *movePicker) sync(rows []moveRow) {
	if i := slices.IndexFunc(rows, func(r moveRow) bool { return p.on != "" && r.key() == p.on }); i >= 0 {
		p.cursor = i
		return
	}
	p.cursor = max(min(p.cursor, len(rows)-1), 0)
	for i := p.cursor; i < len(rows); i++ {
		if rows[i].picks() {
			p.put(rows, i)
			return
		}
	}
	for i := p.cursor; i >= 0; i-- {
		if rows[i].picks() {
			p.put(rows, i)
			return
		}
	}
	p.on = ""
}

// put puts the highlight on row i.
func (p *movePicker) put(rows []moveRow, i int) { p.cursor, p.on = i, rows[i].key() }

// move moves the highlight to the next row it can be on that way (+1
// down), staying at the ends.
func (p *movePicker) move(rows []moveRow, d int) {
	for i := p.cursor + d; i >= 0 && i < len(rows); i += d {
		if rows[i].picks() {
			p.put(rows, i)
			return
		}
	}
}

// note is the line under the title that says what moves along, "" for
// nothing.
func (p *movePicker) note(m *Model) string {
	if n := len(m.tabsUnder(p.tab)); n > 0 {
		return "with " + plural(n, "tab") + " under it"
	}
	return ""
}

// listTop is the row of the picker the list starts on, under the border,
// the note when there is one, and the filter.
func (p *movePicker) listTop(m *Model) int {
	if p.note(m) != "" {
		return 3
	}
	return 2
}

// room is how many rows the list has in a picker h high: what's left under
// listTop of + New project…, a blank row above it and the border.
func (p *movePicker) room(m *Model, h int) int { return max(h-3-p.listTop(m), 0) }

// scroll moves the first row drawn so the highlight is among the room
// drawn, with its repo's heading when that's the row above.
func (p *movePicker) scroll(rows []moveRow, room int) {
	if p.cursor >= len(rows) {
		// On + New project…, which always shows; the list may have got
		// shorter than where it was scrolled to.
		p.top = max(min(p.top, len(rows)-room), 0)
		return
	}
	first := p.cursor
	if first > 0 && !rows[first-1].picks() {
		first--
	}
	if p.cursor >= p.top+room {
		p.top = p.cursor - room + 1
	}
	p.top = max(min(p.top, first, len(rows)-room), 0)
}

// split is rows without + New project…, which is drawn at the bottom, and
// whether it's there.
func split(rows []moveRow) (list []moveRow, hasNew bool) {
	if n := len(rows); n > 0 && rows[n-1].kind == moveNew {
		return rows[:n-1], true
	}
	return rows, false
}

func (*movePicker) Name() string { return "move-picker" }

// Rect is beside the row it's for, just right of column 2, moved up when
// there's no room under it.
func (p *movePicker) Rect(m *Model, window, term Rect) Rect {
	col := m.shellLayout().Col2
	w, h := min(movePickerW, window.W), min(movePickerH, window.H)
	return Rect{X: max(min(col.X+col.W, window.W-w), 0), Y: max(min(p.y, window.H-h), 0), W: w, H: h}
}

func (p *movePicker) View(m *Model, w, h int) string {
	if w < 4 || h < 5 {
		return ""
	}
	line := lipgloss.NewStyle().Foreground(m.theme.Focus)
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	e, inner := m.theme.Edge, w-2
	t, _ := m.tabInfo(p.tab)

	body := make([]string, h-2) // row y of the picker is body[y-1]
	from := p.listTop(m) - 1
	if note := p.note(m); note != "" {
		body[0] = muted.Render(" " + note)
	}
	if p.naming {
		body[from-1] = muted.Render(" Name the new project:")
		body[from] = text.Render(" " + p.filter.View(inner-1))
	} else {
		body[from-1] = text.Render(" " + p.filter.View(inner-1))
		rows := p.rows(m)
		p.sync(rows)
		list, hasNew := split(rows)
		room := p.room(m, h)
		p.scroll(list, room)
		rowW := inner
		var bar []string
		if len(list) > room && room > 0 {
			rowW--
			bar = m.listBar(len(list), room, p.top)
		}
		for i := p.top; i < len(list) && i < p.top+room; i++ {
			body[from+i-p.top] = p.drawRow(m, list[i], rowW, i == p.cursor)
			if bar != nil {
				body[from+i-p.top] += bar[i-p.top]
			}
		}
		if hasNew {
			body[len(body)-1] = p.drawRow(m, rows[len(rows)-1], inner, p.cursor == len(rows)-1)
		}
	}

	out := []string{line.Render(e.TopLeft) + m.edgeTitle("Move "+tabLabel(t)+"…", "", inner, line) + line.Render(e.TopRight)}
	for _, row := range body {
		out = append(out, line.Render(e.Left)+fit(row, inner)+line.Render(e.Right))
	}
	out = append(out, line.Render(e.BottomLeft+strings.Repeat(e.Bottom, inner)+e.BottomRight))
	return strings.Join(out, "\n")
}

// drawRow is row r, w cells wide, on the selected background when it's
// highlighted.
func (p *movePicker) drawRow(m *Model, r moveRow, w int, on bool) string {
	base := lipgloss.NewStyle()
	if on && r.picks() {
		base = base.Background(m.theme.Selected)
	}
	colour := m.theme.Text
	if !r.picks() {
		colour = m.theme.Muted
	}
	if r.home != "" {
		base = base.Bold(true)
		if c := m.repoColours()[r.home]; c != nil {
			colour = c
		}
	}
	return fitStyled(base.Foreground(colour).Render(" "+r.text), w, base)
}

// Key types in the box, but for the keys that move the highlight and
// enter. Esc, the prefix and the window's own keys are left to the window.
func (p *movePicker) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	s := k.String()
	d := 0
	switch s {
	case "esc":
		return false, nil
	case "enter", "ctrl+m":
		return true, p.enter(m)
	case "down", "ctrl+j", "ctrl+n":
		d = 1
	case "up", "ctrl+k", "ctrl+p":
		d = -1
	}
	if d != 0 {
		if !p.naming {
			rows := p.rows(m)
			p.sync(rows)
			p.move(rows, d)
		}
		return true, nil
	}
	if _, direct := m.direct(s); direct || s == m.keymap.Prefix() {
		return false, nil
	}
	return true, p.typed(k)
}

// typed gives msg to the box. The highlight goes to the first row when
// that changes the filter.
func (p *movePicker) typed(msg tea.Msg) tea.Cmd {
	was := p.filter.Value()
	_, cmd := p.filter.Update(msg)
	if p.filter.Value() != was {
		p.cursor, p.on, p.top = 0, "", 0
	}
	return cmd
}

// Paste puts text in the box.
func (p *movePicker) Paste(m *Model, text string) bool {
	p.typed(tea.PasteMsg{Content: text})
	return true
}

// enter picks the highlighted row, or makes the project named.
func (p *movePicker) enter(m *Model) tea.Cmd {
	if p.naming {
		return p.create(m)
	}
	rows := p.rows(m)
	p.sync(rows)
	return p.pick(m, rows[p.cursor])
}

// pick moves the session to row r's project, or asks for the name of a new
// one, starting with what was typed. A refusal comes back in the notice.
func (p *movePicker) pick(m *Model, r moveRow) tea.Cmd {
	switch r.kind {
	case moveTop, moveProject:
		m.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: p.tab, Project: r.project})
		return m.CloseFloat()
	case moveNew:
		p.naming = true
		p.filter.SetPrompt("")
	}
	return nil
}

// create asks the server for the project named in the box, which the
// session moves to once it's made (pickersTabs). No name makes nothing.
func (p *movePicker) create(m *Model) tea.Cmd {
	name := unseen.TypedLine(p.filter.Value()) // as the server keeps it (pickersTabs)
	if err := work.NameTooLong(name); err != nil {
		m.notice = upperFirst(err.Error())
		return nil
	}
	if name != "" {
		known := map[string]bool{}
		for _, info := range m.projects {
			known[info.ID] = true
		}
		b := m.shell.list
		asked := false // for another session, and on its way
		for _, w := range b.pendingMove {
			asked = asked || w.name == name && m.now().Sub(w.at) <= madeWait
		}
		if b.pendingMove == nil {
			b.pendingMove = map[string]pendingMove{}
		}
		b.pendingMove[p.tab] = pendingMove{name: name, known: known, at: m.now()}
		if !asked {
			m.send(protocol.Message{Type: protocol.TypeNewProject, ID: projectAsk + name, Name: name})
		}
	}
	return m.CloseFloat()
}

// Mouse is a press on a row, which picks it.
func (p *movePicker) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft || p.naming {
		return nil
	}
	h := m.slotRect(p).H
	rows := p.rows(m)
	list, hasNew := split(rows)
	y := e.Y - p.listTop(m)
	i := p.top + y
	switch {
	case hasNew && e.Y == h-2:
		i = len(rows) - 1
	case y < 0 || y >= p.room(m, h) || i >= len(list) || !list[i].picks():
		return nil
	}
	p.put(rows, i)
	return p.pick(m, rows[i])
}

// Hints are the bottom bar's buttons while it's up. Cancel's action is the
// window's MoveTab, which puts an open picker away.
func (p *movePicker) Hints(m *Model) []Hint {
	enter, cancel := Hint{Key: "⏎", Label: "move here", Press: "enter"}, Hint{Key: "esc", Label: "cancel", Action: keys.MoveTab}
	if p.naming {
		enter.Label = "create"
		return []Hint{enter, cancel}
	}
	return []Hint{enter, {Key: "↑/↓", Label: "move"}, cancel}
}

func (*movePicker) Dims() bool { return false }

func (*movePicker) Closed(m *Model) {}
