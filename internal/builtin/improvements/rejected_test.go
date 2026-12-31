package improvements

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// A change to lines where the user rejected one before is only accepted on its own.
func TestRejectedBeforeIsLeftOut(t *testing.T) {
	x := open(t, 137, 40)
	x.im.diffs[week].Files[0].Hunks[1].RejectedBefore = true
	x.send(tea.FocusMsg{})
	x.shows(t, "You rejected a change to these lines before.")
	for _, k := range []string{"A", "E"} {
		x.press(k)
		x.shows(t, "1 change is to lines where you rejected one before")
		if got := x.marked(); got[claudeMD+" c1"] != accepted || got[claudeMD+" c2"] != "" {
			t.Errorf("%s: marks %v", k, got)
		}
	}
	x.press("j", "a")
	if got := x.marked(); got[claudeMD+" c2"] != accepted {
		t.Errorf("a: marks %v", got)
	}
}

func TestRejectingTheRestTakesIt(t *testing.T) {
	x := open(t, 137, 40)
	x.im.diffs[week].Files[0].Hunks[1].RejectedBefore = true
	x.send(tea.FocusMsg{})
	x.press("R")
	if got := x.marked(); got[claudeMD+" c2"] != rejected {
		t.Errorf("marks %v", got)
	}
}
