package app

// This file is the Projects block, column 1 under Everything: the harness,
// the top level and the projects, to switch the screen between. 1C fills
// it; until then it's a plain list.

import (
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/keys"
)

// projectsBlock is the Projects block.
type projectsBlock struct {
	emptyBlock
	list rowList
}

func newProjectsBlock() *projectsBlock { return &projectsBlock{} }

func (*projectsBlock) Title(m *Model) (left, right string) { return "PROJECTS", "n new" }

// Rows is 0: Projects takes what Everything and the foot leave.
func (*projectsBlock) Rows(m *Model, w, avail int) int { return 0 }

// Row keys of the rows that aren't projects.
const (
	harnessRow  = "harness"
	topLevelRow = "top"
)

// projectRow is the key of project id's row, the top level's for "".
func projectRow(id string) string {
	if id == "" {
		return topLevelRow
	}
	return "p:" + id
}

// rows is the block's rows: ✳ Harness (1), ⌂ Top level, then the projects
// that aren't archived in the server's order, numbered 2-9 as
// barorder.ProjectRows has them, each with how many of its sessions wait
// on A.
func (*projectsBlock) rows(m *Model) []row {
	rows := []row{
		{key: harnessRow, text: "✳ Harness", num: 1, state: shortKey(m.keymap.KeyFor(keys.TopHarness))},
		{key: topLevelRow, text: "⌂ Top level"},
	}
	for i, id := range barorder.ProjectRows(m.projects) {
		r := row{key: projectRow(id), text: m.projectName(id)}
		if i < 8 {
			r.num = i + 2
		}
		for _, p := range m.projects {
			if p.ID == id && p.Waiting > 0 {
				r.state = "● " + strconv.Itoa(p.Waiting)
			}
		}
		rows = append(rows, r)
	}
	return rows
}

// current is the key of the row the screen is on: the window's project,
// none while Everything is picked (the Everything block is current then).
func (*projectsBlock) current(m *Model) string {
	if m.shell.scope == ScopeEverything {
		return ""
	}
	return projectRow(m.project)
}

func (b *projectsBlock) View(m *Model, w, h int, focused bool) string {
	rows := b.rows(m)
	if focused {
		b.list.sync(rows, projectRow(m.project))
	} else {
		// Without focus the cursor follows the screen, so focus arriving
		// from anywhere finds it on the current project.
		b.list.sync(rows, "")
		b.list.find(rows, projectRow(m.project))
	}
	return b.list.view(m, rows, w, h, focused, b.current(m))
}

// Focused puts the cursor on the window's project, or ⌂ Top level at the
// top level.
func (b *projectsBlock) Focused(m *Model, from BlockID) {
	b.list.find(b.rows(m), projectRow(m.project))
}

// Do moves the cursor, switching the screen to a project it lands on;
// enter on a project moves focus into column 2 (the project is already
// open), and on ✳ Harness drops down the main harness; a number goes to
// that row as column 1 numbers it.
func (b *projectsBlock) Do(m *Model, a keys.Action, n int) (bool, tea.Cmd) {
	rows := b.rows(m)
	b.list.sync(rows, projectRow(m.project))
	switch a {
	case keys.ListDown, keys.ListUp, keys.ListTop, keys.ListBottom:
		if !b.list.move(rows, listStep(a, n, len(rows))) {
			return false, nil // at the end: the shell moves focus on
		}
		return true, b.land(m, rows)
	case keys.ListOpen:
		r, ok := b.list.row(rows)
		switch {
		case !ok:
		case r.key == harnessRow:
			return true, m.do(keys.TopHarness)
		default:
			m.Focus(BlockList)
		}
		return true, nil
	}
	if num := a.TabNumber(); num > 0 {
		return true, b.number(m, rows, num)
	}
	return false, nil
}

// number goes to row num as column 1 numbers it: 1 the main harness,
// 2-9 the projects.
func (b *projectsBlock) number(m *Model, rows []row, num int) tea.Cmd {
	if num == 1 {
		return m.do(keys.TopHarness)
	}
	ids := barorder.ProjectRows(m.projects)
	if num-2 >= len(ids) {
		return nil
	}
	b.list.find(rows, projectRow(ids[num-2]))
	return m.SelectProject(ids[num-2])
}

// land switches the screen to the project the cursor landed on; ✳ Harness
// opens nothing (j/k never opens a float).
func (b *projectsBlock) land(m *Model, rows []row) tea.Cmd {
	r, ok := b.list.row(rows)
	if !ok || r.key == harnessRow {
		return nil
	}
	if r.key == topLevelRow {
		return m.SelectProject("")
	}
	return m.SelectProject(r.key[len("p:"):])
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

// Mouse switches the screen to the project clicked and then does what
// enter does there: focus moves into column 2, and a click on ✳ Harness
// drops down the main harness.
func (b *projectsBlock) Mouse(m *Model, e BlockMouse) tea.Cmd {
	rows := b.rows(m)
	if !b.list.click(rows, e, e.Y) {
		return nil
	}
	cmd := b.land(m, rows)
	_, open := b.Do(m, keys.ListOpen, 1)
	return tea.Batch(cmd, open)
}

// Wheel scrolls the list, the cursor staying where it is.
func (b *projectsBlock) Wheel(m *Model, delta int) { b.list.wheel(b.rows(m), delta) }
