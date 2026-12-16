package app

// This file is plugins' lists: dropped from the top centre of the tab area
// as the tab history is, drawn here from rows the server already sent, so
// opening one waits on nothing. Enter, a click or one of the list's keys
// tells the plugin which row was picked.

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// pluginList is a plugin's list while it shows: which list, the command
// that dropped it, whose key after the prefix closes it, the id of the row
// selected, and whether the person has moved the highlight or used one of
// the list's keys since it opened. Until they have, the highlight stays on
// the top row when the rows change, so rows arriving just after it opens
// (newer ones at the top) don't push it off the newest; after, it follows
// the row it's on.
type pluginList struct {
	dropList
	id, command, on string
	moved           bool
}

// pluginListDef is list id as the plugins declare it.
func (m *Model) pluginListDef(id string) (protocol.PluginList, bool) {
	i := slices.IndexFunc(m.plugins.Lists, func(l protocol.PluginList) bool { return l.ID == id })
	if i < 0 {
		return protocol.PluginList{}, false
	}
	return m.plugins.Lists[i], true
}

// togglePluginList drops command c's list, or takes it down when it shows.
func (m *Model) togglePluginList(c protocol.PluginCommand) {
	if m.plist != nil && m.plist.id == c.List {
		m.closePluginList()
		return
	}
	if _, ok := m.pluginListDef(c.List); !ok {
		return
	}
	m.leaveCopy()
	m.plist = &pluginList{dropList: newDropList(m.set.Vim), id: c.List, command: c.ID}
	m.mode, m.popupShown = modePluginList, false
	m.pluginListClamp()
	m.send(protocol.Message{Type: protocol.TypeListOpened, List: c.List, Tab: m.listTab()})
}

// listTab is the tab a plugin's list is about: the harness when one is up,
// as it's what A is looking at, else the open session; "" when nothing is
// open, so the list isn't about a session left behind in another project.
func (m *Model) listTab() string {
	if f := m.openHarnessFloat(); f != nil {
		return f.Tab()
	}
	if m.nothingOpen() {
		return ""
	}
	return m.focused
}

// closePluginList takes the list down.
func (m *Model) closePluginList() {
	m.plist = nil
	if m.mode == modePluginList {
		m.mode = modeTab
	}
}

// visibleRows is list id's rows that show for listTab: those with
// no project, and those whose project is its repo (git root), less those
// for another tab. A floating space isn't m.focused: its tab still is.
func (m *Model) visibleRows(id string) []protocol.ListRow {
	project := ""
	on := m.listTab()
	if tab, ok := m.tabInfo(on); ok {
		project = tab.Repo
	}
	var out []protocol.ListRow
	for _, r := range m.listRows[id] {
		if (r.Project == "" || r.Project == project) && (r.Tab == "" || r.Tab == on) {
			out = append(out, r)
		}
	}
	return out
}

// listRowsArrived takes a list's rows from the server. An open list keeps
// its highlight on the same row, or at the same place when that row has
// gone.
func (m *Model) listRowsArrived(msg protocol.Message) {
	if m.listRows == nil {
		m.listRows = map[string][]protocol.ListRow{}
		m.listNotes = map[string]string{}
	}
	if msg.ListNote == "" {
		delete(m.listNotes, msg.List)
	} else {
		m.listNotes[msg.List] = msg.ListNote
	}
	if len(msg.ListRows) == 0 {
		delete(m.listRows, msg.List)
	} else {
		m.listRows[msg.List] = msg.ListRows
	}
	m.pluginListFollow()
}

// pluginListFollow keeps an open list's highlight on the row it was on
// when the rows that show change (new rows, or another tab focused with
// another project), or at the same place when that row no longer shows.
func (m *Model) pluginListFollow() {
	l := m.plist
	if l == nil {
		return
	}
	if !l.moved {
		l.sel, l.top = 0, 0
	} else if i := slices.IndexFunc(m.visibleRows(l.id), func(r protocol.ListRow) bool { return r.ID == l.on }); i >= 0 {
		l.sel = i
	}
	m.pluginListClamp()
}

// listCloseArrived is the plugin closing list id.
func (m *Model) listCloseArrived(id string) {
	if m.plist != nil && m.plist.id == id {
		m.closePluginList()
	}
}

// pluginListsChanged closes the list showing when its plugin no longer
// declares it, and drops rows no list declares.
func (m *Model) pluginListsChanged() {
	if m.plist != nil {
		if _, ok := m.pluginListDef(m.plist.id); !ok {
			m.closePluginList()
		}
	}
	for id := range m.listRows {
		if _, ok := m.pluginListDef(id); !ok {
			delete(m.listRows, id)
		}
	}
}

// pluginListClamp keeps the selection on a row and in view, and notes
// which row that is.
func (m *Model) pluginListClamp() {
	if l := m.plist; l != nil {
		rows := m.visibleRows(l.id)
		l.clamp(len(rows), m.dropShown(len(rows)))
		if l.sel < len(rows) {
			l.on = rows[l.sel].ID
		}
	}
}

// pluginListKey is a key while the list shows: one of the list's own keys
// picks the selected row with it; the rest are the dropped lists' keys.
func (m *Model) pluginListKey(k string) {
	l := m.plist
	n := len(m.visibleRows(l.id))
	if def, ok := m.pluginListDef(l.id); ok && !l.prefixed && k != m.keymap.Prefix() {
		if i := slices.IndexFunc(def.Keys, func(lk protocol.PluginListKey) bool { return lk.Key == k }); i >= 0 {
			l.nav.Reset()
			l.moved = true
			m.choosePluginRow(l.sel, k, def.Keys[i].Stay)
			m.pluginListClamp()
			return
		}
	}
	sel := l.sel
	m.dropKey(&l.dropList, k, n, keys.Action(l.command), m.acceptPluginRow, m.closePluginList)
	l.moved = l.moved || l.sel != sel
	m.pluginListClamp()
}

// pluginListHints are the bottom bar's buttons while the list shows, its own
// keys after enter.
func (m *Model) pluginListHints() []Hint {
	def, _ := m.pluginListDef(m.plist.id)
	var own []Hint
	for _, k := range def.Keys {
		own = append(own, Hint{Key: shortKey(cleanLine(k.Key)), Label: cleanLine(k.Label), Press: k.Key})
	}
	return m.dropHints("open", len(m.visibleRows(m.plist.id)), own...)
}

// pluginListClick is a click while the list shows: a row is Enter on it,
// or its mark key when the click is in the mark column and the list has
// one, and anywhere outside the box closes the list.
func (m *Model) pluginListClick(x, y int) {
	l := m.plist
	box, bx, by := m.pluginListBox()
	accept := m.acceptPluginRow
	if def, ok := m.pluginListDef(l.id); ok && def.MarkKey != "" && markedRows(m.visibleRows(l.id)) {
		// The column is the last markW cells of the rows, which start
		// inside the box's edge and a space.
		if inner, ok := m.dropInner(); ok && x >= bx+2+inner-markW && x < bx+2+inner {
			i := slices.IndexFunc(def.Keys, func(k protocol.PluginListKey) bool { return k.Key == def.MarkKey })
			stay := i >= 0 && def.Keys[i].Stay
			accept = func(i int) {
				m.choosePluginRow(i, def.MarkKey, stay)
				m.pluginListClamp()
			}
		}
	}
	m.dropClick(&l.dropList, box, bx, by, x, y, len(m.visibleRows(l.id)), accept, m.closePluginList)
}

// markW is the column a list's marks take at its rows' right edge: a space,
// then the mark padded to 2 cells.
const markW = 3

// markedRows says whether any of rows has a mark, so the list draws the
// mark column.
func markedRows(rows []protocol.ListRow) bool {
	return slices.ContainsFunc(rows, func(r protocol.ListRow) bool { return r.Mark != "" })
}

// acceptPluginRow is Enter on row i.
func (m *Model) acceptPluginRow(i int) { m.choosePluginRow(i, "enter", false) }

// choosePluginRow tells the server row i was picked with key, and closes
// the list unless the key keeps it open. With no row there it does nothing.
func (m *Model) choosePluginRow(i int, key string, stay bool) {
	l := m.plist
	rows := m.visibleRows(l.id)
	if i < 0 || i >= len(rows) {
		return
	}
	if !stay {
		m.closePluginList()
	}
	m.send(protocol.Message{Type: protocol.TypeListChosen, List: l.id, Row: rows[i].ID, ListKey: key, Tab: m.listTab()})
}

// pluginListBox draws the list as the tab history is drawn, and where its
// top left goes. Each row has when (if any row has one), its text, its
// detail, muted, and its mark at the right edge (if any row has one). It
// is "" when the area has no room.
func (m *Model) pluginListBox() (box string, x, y int) {
	l := m.plist
	if l == nil {
		return "", 0, 0
	}
	def, ok := m.pluginListDef(l.id)
	if !ok {
		return "", 0, 0
	}
	t := m.theme
	inner, ok := m.dropInner()
	if !ok {
		return "", 0, 0
	}
	base := lipgloss.NewStyle().Background(t.Raised)
	all := m.visibleRows(l.id)
	end := min(l.top+m.dropShown(len(all)), len(all))
	timed := slices.ContainsFunc(all, func(r protocol.ListRow) bool { return r.When > 0 })
	rowW := inner
	if markedRows(all) {
		rowW = inner - markW
	}
	detailed := false
	textW := 0
	for _, r := range all[l.top:end] {
		textW = max(textW, ansi.StringWidth(cleanLine(r.Text)))
		detailed = detailed || r.Detail != ""
	}
	textW = min(textW, notesWho)
	const whenW = 9
	var rows []string
	for i := l.top; i < end; i++ {
		r := all[i]
		bg := base
		if i == l.sel {
			bg = lipgloss.NewStyle().Background(t.Highlight)
		}
		st := bg.Foreground(t.Text)
		if r.Style != "" {
			st = bg.Foreground(m.decorationColour(r.Style))
		}
		// The time and detail are muted, but a new row is in the text
		// colour whole, as the notifications list's new entries are.
		quiet := bg.Foreground(t.Muted)
		if r.New {
			quiet = bg.Foreground(t.Text)
		}
		lead := ""
		if timed {
			when := ""
			if r.When > 0 {
				when = m.noteWhen(r.When)
			}
			lead = when + strings.Repeat(" ", max(whenW-ansi.StringWidth(when), 0)) + "  "
		}
		var row string
		if detailed {
			text := ansi.Truncate(cleanLine(r.Text), textW, "…")
			text += strings.Repeat(" ", textW-ansi.StringWidth(text))
			row = quiet.Render(lead) + st.Render(text+"  ") + quiet.Render(cleanLine(r.Detail))
		} else {
			row = quiet.Render(lead) + st.Render(cleanLine(r.Text))
		}
		row = fitStyled(ansi.Truncate(row, rowW, "…"), rowW, bg)
		if rowW < inner {
			mark := bg.Foreground(t.Text)
			if r.MarkStyle != "" {
				mark = bg.Foreground(m.decorationColour(r.MarkStyle))
			}
			glyph := ansi.Truncate(cleanLine(r.Mark), markW-1, "") // cleaned again, as text and detail are
			row += bg.Render(" ") + mark.Render(glyph) + bg.Render(strings.Repeat(" ", max(markW-1-ansi.StringWidth(glyph), 0)))
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		rows = []string{fitStyled(base.Foreground(t.Muted).Render(cleanLine(def.Empty)), inner, base)}
	}
	footer := " enter open   "
	for _, k := range def.Keys {
		footer += k.Key + " " + cleanLine(k.Label) + "   "
	}
	footer += m.dropMoves() + " move   esc close "
	title := " " + cleanLine(def.Title)
	if note := cleanLine(m.listNotes[l.id]); note != "" {
		title += " · " + note // as the notifications list's "· 3 new"
	}
	return m.dropBox(title+" ", footer, " enter open   esc close ", inner, rows)
}
