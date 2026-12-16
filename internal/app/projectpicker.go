package app

// This file is the project picker: a list dropped from the top centre of
// the tab area with "Top level" first, then each project in the order it
// was made (archived ones left out), each with how many of its tabs need A.
// Opened from prefix then o it switches the window's project; opened with m
// on a tab (in the tab bar, on the home page, or from prefix then m) it
// moves that tab, and every tab under it, to the project picked.

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// pickRow is one row of the picker: a project, or "" the top level.
type pickRow struct {
	project string
	name    string
	waiting int
}

// projectPicker is the open picker. move is the tab being moved, or ""
// when the picker switches the window's project; back is the mode it was
// opened from, which closing it returns to.
type projectPicker struct {
	list dropList
	rows []pickRow
	move string
	back mode
}

// pickerRows is the rows to list: the top level, then the projects that
// aren't archived, in creation order.
func (m *Model) pickerRows() []pickRow {
	rows := []pickRow{{name: topLevelHeading}}
	for _, p := range m.projects {
		if !p.Archived {
			rows = append(rows, pickRow{project: p.ID, name: p.Name, waiting: p.Waiting})
		}
	}
	return rows
}

// openProjectPicker drops the picker. With tab set it moves that tab,
// otherwise it switches the window's project. The highlight starts on the
// project the window is in (or the tab is in, when moving).
func (m *Model) openProjectPicker(tab string) {
	if m.mode == modeProjectPicker {
		return
	}
	pk := &projectPicker{list: newDropList(m.set.Vim), rows: m.pickerRows(), move: tab, back: m.mode}
	at := m.pickerHere(pk)
	for i, r := range pk.rows {
		if r.project == at {
			pk.list.sel = i
		}
	}
	m.picker = pk
	m.mode, m.popupShown = modeProjectPicker, false
	m.pickerClamp()
}

// pickerHere is the project the picker marks "here": the window's, or the
// tab's when moving one.
func (m *Model) pickerHere(pk *projectPicker) string {
	if pk.move != "" {
		if i := m.allTabIndex(pk.move); i >= 0 {
			return m.allTabs[i].ProjectID
		}
	}
	return m.project
}

// allTabIndex is tab id's place among every tab of every project, or -1.
func (m *Model) allTabIndex(id string) int {
	for i, t := range m.allTabs {
		if t.ID == id {
			return i
		}
	}
	return -1
}

// closeProjectPicker takes the picker down, back to where it came from.
func (m *Model) closeProjectPicker() {
	if m.picker == nil {
		return
	}
	m.mode, m.picker = m.picker.back, nil
}

// pickerClamp keeps the highlight on a row and in view.
func (m *Model) pickerClamp() {
	if pk := m.picker; pk != nil {
		pk.list.clamp(len(pk.rows), m.dropShown(len(pk.rows)))
	}
}

// pickerKey is a key while the picker shows.
func (m *Model) pickerKey(k string) {
	pk := m.picker
	m.dropKey(&pk.list, k, len(pk.rows), keys.ProjectPicker, m.pickProject, m.closeProjectPicker)
	m.pickerClamp()
}

// pickerClick is a click while the picker shows: a row picks it, and
// anywhere outside the box closes the picker.
func (m *Model) pickerClick(x, y int) {
	box, bx, by := m.pickerBox()
	m.dropClick(&m.picker.list, box, bx, by, x, y, len(m.picker.rows), m.pickProject, m.closeProjectPicker)
}

// pickProject acts on row i: moving a tab sends move-tab (nothing, when the
// tab is in that project already), and switching sends project and, from
// the home page, takes it down. A refusal comes back in the notice line.
func (m *Model) pickProject(i int) {
	pk := m.picker
	if pk == nil || i < 0 || i >= len(pk.rows) {
		return
	}
	row, move, back := pk.rows[i], pk.move, pk.back
	m.closeProjectPicker()
	if move != "" {
		if at := m.allTabIndex(move); at >= 0 && m.allTabs[at].ProjectID != row.project {
			m.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: move, Project: row.project})
		}
		return
	}
	if back == modeHome {
		m.closeHome()
	}
	// Here, not when the server answers: it names no tab for a project with
	// nothing open, nor when the window is on one of the project's already,
	// which is then the tab to go back to.
	tab := ""
	if m.isTab(m.focused) && m.projectOf(m.focused) == row.project {
		tab = m.focused
	}
	m.searchBackTo(row.project, tab)
	m.dropFloats() // the window is leaving the tab under them
	m.askProject(row.project)
}

// pickerBox draws the picker, and where its top left goes: as the other
// dropped lists.
func (m *Model) pickerBox() (box string, x, y int) {
	pk := m.picker
	if pk == nil {
		return "", 0, 0
	}
	t := m.theme
	inner, ok := m.dropInner()
	if !ok {
		return "", 0, 0
	}
	base := lipgloss.NewStyle().Background(t.Raised)
	end := min(pk.list.top+m.dropShown(len(pk.rows)), len(pk.rows))
	here := m.pickerHere(pk)
	var rows []string
	for i := pk.list.top; i < end; i++ {
		r := pk.rows[i]
		bg := base
		if i == pk.list.sel {
			bg = lipgloss.NewStyle().Background(t.Highlight)
		}
		row := bg.Foreground(t.Text).Bold(r.project == "").Render(" " + cleanLine(r.name))
		if r.waiting > 0 {
			row += bg.Foreground(t.NeedsYou).Render(" ● " + strconv.Itoa(r.waiting))
		}
		if r.project == here {
			row += bg.Foreground(t.Muted).Render("  here")
		}
		rows = append(rows, fitStyled(ansi.Truncate(row, inner, "…"), inner, bg))
	}
	title, accept := " Switch project ", "switch"
	if pk.move != "" {
		accept = "move"
		name := ""
		if i := m.allTabIndex(pk.move); i >= 0 {
			name = cleanLine(m.allTabs[i].Name)
		}
		title = " Move " + strings.TrimSpace(ansi.Truncate(name, max(inner-12, 4), "…")) + " to "
	}
	return m.dropBox(title, " enter "+accept+"   "+m.dropMoves()+" move   esc close ", " enter "+accept+"   esc close ", inner, rows)
}
