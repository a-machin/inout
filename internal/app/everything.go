package app

// This file is the Everything block, at the top of column 1: picking it
// shows every project's sessions in column 2. 1C fills it; until then it's
// one row, All projects.

import (
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
)

// everythingBlock is the Everything block.
type everythingBlock struct {
	emptyBlock
	list rowList
}

func newEverythingBlock() *everythingBlock { return &everythingBlock{} }

func (*everythingBlock) Title(m *Model) (left, right string) {
	return "EVERYTHING", "^⇧g what needs you"
}

// Rows is two rows inside the border: the block is a summary, not a list.
func (*everythingBlock) Rows(m *Model, w, avail int) int { return 4 }

// allProjectsRow is the key of the All projects row.
const allProjectsRow = "all"

// rows is the one row, All projects, with how many sessions anywhere wait
// on A.
func (*everythingBlock) rows(m *Model) []row {
	r := row{key: allProjectsRow, text: "All projects"}
	waiting := 0
	for _, t := range m.allTabs {
		if t.State == "needs_you" || t.NeedsYou != "" {
			waiting++
		}
	}
	if waiting > 0 {
		r.state = "● " + strconv.Itoa(waiting)
	}
	return []row{r}
}

func (b *everythingBlock) View(m *Model, w, h int, focused bool) string {
	rows := b.rows(m)
	b.list.sync(rows, allProjectsRow)
	current := ""
	if m.shell.scope == ScopeEverything {
		current = allProjectsRow
	}
	return b.list.view(m, rows, w, h, focused, current)
}

// Do picks Everything for column 2 on enter. A number goes to Projects'
// row of that number, column 1's numbers being one list. j and k have
// nowhere to go in one row, so the shell moves focus on.
func (b *everythingBlock) Do(m *Model, a keys.Action, n int) (bool, tea.Cmd) {
	switch {
	case a == keys.ListOpen:
		return true, m.SelectEverything()
	case a.TabNumber() > 0:
		return m.shell.projects.Do(m, a, n)
	}
	return false, nil
}

// Mouse picks Everything on a click on All projects, as enter does.
func (b *everythingBlock) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if !b.list.click(b.rows(m), e, e.Y) {
		return nil
	}
	_, cmd := b.Do(m, keys.ListOpen, 1)
	return cmd
}

// Wheel scrolls the list, the cursor staying where it is.
func (b *everythingBlock) Wheel(m *Model, delta int) { b.list.wheel(b.rows(m), delta) }
