package boardview

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The smallest pane of a split is 42 by 8 with its border.
func TestInTheSmallestPane(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 40, 6)
	for _, k := range []string{"", "j", "l", "enter"} {
		if k != "" {
			press(m, k)
		}
		lines := strings.Split(plain(m), "\n")
		if len(lines) > 6 {
			t.Errorf("after %q it's %d rows", k, len(lines))
		}
		for _, l := range lines {
			if w := ansi.StringWidth(l); w > 40 {
				t.Errorf("after %q a row is %d wide: %q", k, w, l)
			}
		}
	}
}
