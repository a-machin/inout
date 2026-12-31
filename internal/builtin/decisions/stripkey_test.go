package decisions

import (
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
)

// A strip is told which tabs Claude runs in, so it has its line there from the
// start and none in a shell.
func TestATabSaysWhetherClaudeRunsInIt(t *testing.T) {
	for _, c := range []struct {
		tab  tabRecord
		want bool
	}{
		{tabRecord{ID: "t1", Kind: "claude"}, true},
		{tabRecord{ID: "t1", Kind: "shell", State: "working"}, true},
		{tabRecord{ID: "t1", Kind: "shell"}, false},
	} {
		s := snapshotFor(world{tabs: map[string]tabRecord{"t1": c.tab}}, "t1", nil)
		eq(t, c.tab.Kind+" "+c.tab.State, s.Tab, pane.Tab{ID: "t1", Claude: c.want})
	}
}
