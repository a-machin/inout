package app

// This file is the list block, column 2's top: the project the window is
// in, the top level's loose tabs, or Everything's lists. 1D fills it.

// listBlock is column 2's list.
type listBlock struct{ emptyBlock }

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
