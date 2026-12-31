package pane

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// v in the strip has a model check the open decision when none did, and InOut's
// bottom bar names it, however many other keys there are.
func TestStripVChecksOneNoModelDid(t *testing.T) {
	unchecked := func(clarity string) Snapshot {
		s := snapshot()
		for i := range s.Decisions {
			s.Decisions[i].Clarity = clarity
		}
		return s
	}
	named := func(m Model) bool {
		for _, h := range m.stripHints() {
			if h.Press == "v" {
				return h.Label == "check it once"
			}
		}
		return false
	}
	m, a := stripModel(t, unchecked("no-model"))
	d := m.(Model).dv.dec
	for _, wide := range []int{60, 100, 200} {
		sized := stripStep(m, tea.WindowSizeMsg{Width: wide, Height: 30}).(Model)
		if hs := sized.stripHints(); !named(sized) || len(hs) > maxHints {
			t.Errorf("%d wide, the bar has %+v", wide, hs)
		}
	}
	m, cmd := m.Update(keyPress("v"))
	run(cmd)
	got, ok := lastOf(a, "check")
	eq(t, "sent", got, Action{Do: "check", Folder: d.Folder, ID: d.ID})
	if !ok {
		t.Error("v sent nothing")
	}
	if m.(Model).screen != screenDecision {
		t.Error("v closed the decision")
	}
	for _, clarity := range []string{"", "not-checked", "flagged"} {
		m, a := stripModel(t, unchecked(clarity))
		if named(m.(Model)) {
			t.Errorf("%q: the bar offers it", clarity)
		}
		_, cmd := m.Update(keyPress("v"))
		run(cmd)
		if got, ok := lastOf(a, "check"); ok {
			t.Errorf("%q: sent %+v", clarity, got)
		}
	}
}
