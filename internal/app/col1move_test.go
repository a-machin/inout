package app

import (
	"slices"
	"testing"
)

// m on a column 1 row that isn't about the open session opens no picker.
func TestMoveOnOtherColumn1RowsOpensNoPicker(t *testing.T) {
	for _, c := range []struct {
		what  string
		focus BlockID
		row   func(col1Row) bool
	}{
		{what: "All projects", focus: BlockEverything},
		{what: "a repo heading", focus: BlockProjects, row: func(r col1Row) bool { return r.Kind == col1Repo }},
		{what: "Archived", focus: BlockProjects, row: func(r col1Row) bool { return r.Kind == col1Archived }},
	} {
		h := moveWindow(t, "5K1")
		h.m.Focus(c.focus)
		if c.focus == BlockEverything {
			h.m.shell.everything.list.key = allProjectsRow
		} else {
			h.plain()
			rows := h.m.col1Rows()
			i := slices.IndexFunc(rows, c.row)
			if i < 0 {
				t.Fatalf("no row for %s", c.what)
			}
			h.m.shell.projects.list.find(cursorRows(rows), rows[i].key())
		}
		h.press("m")
		if pickerUp(h) {
			t.Errorf("m on %s opened the move picker", c.what)
		}
	}
}
