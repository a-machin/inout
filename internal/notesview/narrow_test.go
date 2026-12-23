package notesview

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The smallest pane of a split is 42 by 8 with its border.
func TestInTheSmallestPane(t *testing.T) {
	f := newFakeFiles()
	long := strings.Repeat("a line that's a good deal longer than the pane is wide\n", 20)
	f.text["project"], f.text["mine"] = long, long
	m := editor(t, f, 40, 6)
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	if len(lines) > 6 {
		t.Errorf("it's %d rows", len(lines))
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > 40 {
			t.Errorf("a row is %d wide: %q", w, l)
		}
	}
}
