package barorder

import (
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A repo's home is the first of its repo, as its heading is the home, and
// doesn't move the repo among the others.
func TestProjectRowsHomeFirst(t *testing.T) {
	projects := []protocol.ProjectInfo{
		{ID: "a", Repo: "/cp"}, {ID: "b", Repo: "/inout"}, {ID: "home", Repo: "/cp", Home: "/cp"}, {ID: "c", Repo: "/cp"},
	}
	if got := ProjectRows(projects); !slices.Equal(got, []string{"home", "a", "c", "b"}) {
		t.Errorf("ProjectRows = %v", got)
	}
}
