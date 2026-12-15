package app

// This file is the Projects block, column 1 under Everything: the harness,
// the top level and the projects, to switch the screen between. 1C fills it.

// projectsBlock is the Projects block.
type projectsBlock struct{ emptyBlock }

func newProjectsBlock() *projectsBlock { return &projectsBlock{} }

func (*projectsBlock) Title(m *Model) (left, right string) { return "PROJECTS", "n new" }

// Rows is 0: Projects takes what Everything and the foot leave.
func (*projectsBlock) Rows(m *Model, w, avail int) int { return 0 }
