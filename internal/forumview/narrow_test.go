package forumview

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/work"
)

// The smallest pane of a split is 42 by 8 with its border.
func TestInTheSmallestPane(t *testing.T) {
	m := view(t, &fakeServer{posts: []work.Post{{ID: "p1", At: 1, Kind: "note", Text: strings.Repeat("words that go on ", 12)}}}, 40, 6)
	press(m, "h", "e", "y")
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	if !strings.Contains(lines[len(lines)-1], "hey") {
		t.Errorf("what's typed isn't in view: %q", lines)
	}
	if len(lines) > 6 {
		t.Errorf("it's %d rows", len(lines))
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > 40 {
			t.Errorf("a row is %d wide: %q", w, l)
		}
	}
}
