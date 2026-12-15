package app

// This file is the Projects block, column 1 under Everything: the harness,
// the top level and the projects, to switch the screen between. 1C fills it.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
)

// projectsBlock is the Projects block.
type projectsBlock struct{ emptyBlock }

func newProjectsBlock() *projectsBlock { return &projectsBlock{} }

func (*projectsBlock) Title(m *Model) (left, right string) { return "PROJECTS", "n new" }

// Rows is 0: Projects takes what Everything and the foot leave.
func (*projectsBlock) Rows(m *Model, w, avail int) int { return 0 }

// Do takes enter on a project, which moves focus into column 2.
func (*projectsBlock) Do(m *Model, a keys.Action, n int) (bool, tea.Cmd) {
	if a == keys.ListOpen {
		m.Focus(BlockList)
		return true, nil
	}
	return false, nil
}
