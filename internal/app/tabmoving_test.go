package app

import (
	"strings"
	"testing"
)

// A tab whose holder is slow after an update says it's still moving, not that
// it's being brought back, and the bottom bar says how many are.
func TestATabStillMovingSaysSo(t *testing.T) {
	h := listWindow(t, "a1")
	step := h.clock()
	moving := comingBack(fromList("a1"))
	moving.Moving = true
	relisted(h, moving)
	step(backSlow)
	if v := h.plain(); !strings.Contains(v, "Still moving this tab") || strings.Contains(v, tabComingBack) || !strings.Contains(v, "1 tab still moving") {
		t.Errorf("it doesn't say so:\n%s", v)
	}
	h.srv.take()
	typeText(h, "hi")
	relisted(h, fromList("a1"))
	if v := h.plain(); strings.Contains(v, "still moving") {
		t.Errorf("back, it still says so:\n%s", v)
	}
	if got := len(h.srv.take()); got < 2 {
		t.Errorf("%d messages sent once it was back, want what was typed", got)
	}
}
