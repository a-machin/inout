package app

// This file is the project picker: a list dropped from the top centre of
// the tab area with "Top level" first, then each project in column 1's order
// (archived ones left out), each with how many of its tabs need A. A repo's own
// project looks like its heading there, with the repo's others in under it.
// Prefix then o opens it, and it switches the window's project. Moving a
// session to another project is movepicker.go.

import (
	"cmp"
	"image/color"
	"strconv"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/keys"
)

// pickRow is one row of the picker: a project, or "" the top level.
type pickRow struct {
	project string
	name    string
	waiting int
	home    bool        // a repo's own project
	under   bool        // one of a repo that has its own, just over it
	colour  color.Color // a home's, nil when unknown
}

// projectPicker is the open picker.
type projectPicker struct {
	list dropList
	rows []pickRow
}

// pickerRows is the rows to list: the top level, then the projects that
// aren't archived, as column 1 has them.
func (m *Model) pickerRows() []pickRow {
	rows := []pickRow{{name: topLevelHeading}}
	colours, homeRepo := m.repoColours(), ""
	for _, id := range barorder.ProjectRows(m.projects) {
		p := m.projectInfo(id)
		if isHome(p) {
			homeRepo = p.Home
		}
		rows = append(rows, pickRow{project: p.ID, name: projectLabel(m.projects, p), waiting: p.Waiting,
			home: isHome(p), under: !isHome(p) && homeRepo != "" && p.Repo == homeRepo, colour: colours[p.Home]})
	}
	return rows
}

// openProjectPicker drops the picker, the highlight on the project the
// window is in.
func (m *Model) openProjectPicker() {
	if m.mode == modeProjectPicker {
		return
	}
	pk := &projectPicker{list: newDropList(m.set.Vim), rows: m.pickerRows()}
	for i, r := range pk.rows {
		if r.project == m.viewed() {
			pk.list.sel = i
		}
	}
	m.picker = pk
	m.mode, m.popupShown = modeProjectPicker, false
	m.pickerClamp()
}

// closeProjectPicker takes the picker down.
func (m *Model) closeProjectPicker() {
	if m.picker == nil {
		return
	}
	m.mode, m.picker = modeTab, nil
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

// pickProject switches the window to row i's project, as its row in column 1
// does: the window is on the tab at once, so what A types next is for that
// one. In the project already, A stays on the tab they're on.
func (m *Model) pickProject(i int) {
	pk := m.picker
	if pk == nil || i < 0 || i >= len(pk.rows) {
		return
	}
	row := pk.rows[i]
	m.closeProjectPicker()
	on := func() bool { return m.isTab(m.focused) && cmp.Or(m.viewing(), m.projectOf(m.focused)) == row.project }
	if on() {
		m.shell.scope = ScopeProject
		m.SelectTab(m.focused)
	} else {
		m.SelectProject(row.project)
	}
	if m.searching() == nil { // else its query has the keys
		m.keysInto(row.project)
	}
	tab := "" // for a project with nothing open
	if on() {
		tab = m.focused
	}
	m.searchBackTo(row.project, tab)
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
	var rows []string
	for i := pk.list.top; i < end; i++ {
		r := pk.rows[i]
		bg := base
		if i == pk.list.sel {
			bg = lipgloss.NewStyle().Background(t.Selected)
		}
		fg, indent := t.Text, " "
		if r.colour != nil {
			fg = r.colour
		}
		if r.under {
			indent = "   "
		}
		row := bg.Foreground(fg).Bold(r.project == "" || r.home).Render(indent + r.name)
		if r.waiting > 0 {
			row += bg.Foreground(t.NeedsYou).Render(" ● " + strconv.Itoa(r.waiting))
		}
		if r.project == m.viewed() {
			row += bg.Foreground(t.Muted).Render("  here")
		}
		if about, _ := m.projectAbout(r.project); r.project != "" && about != "" {
			row += bg.Foreground(t.Muted).Render("  " + about)
		}
		rows = append(rows, fitStyled(ansi.Truncate(row, inner, "…"), inner, bg))
	}
	return m.dropBox(" Switch project ", inner, rows)
}
