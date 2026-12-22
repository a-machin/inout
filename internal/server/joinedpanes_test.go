package server

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/layout"
)

// joinSplit is a 200x50 window on a2 in project pa, with b1 of pb in a pane to
// its right, and another tab of pa that isn't in the split.
func joinSplit(t *testing.T) (j *joined, other string) {
	t.Helper()
	j = join(t, false)
	j.size(200, 50)
	other = j.extra("pa")
	j.put(false)
	j.do(func() tea.Cmd {
		if why := j.m.SplitBeside(j.ids["b1"], j.ids["a2"], layout.SideRight); why != "" {
			t.Error(why)
		}
		return nil
	})
	j.wantSizes("split", map[string][2]int{"a2": {63, 47}, "b1": {64, 47}})
	return j, other
}

func (j *joined) wantSizes(when string, want map[string][2]int) {
	j.t.Helper()
	for tab, size := range want {
		eventually(j.t, 5*time.Second, when+": "+tab+"'s program to have its pane's size", func() bool {
			w, h := j.programSize(j.ids[tab])
			return [2]int{w, h} == size
		})
	}
}

// The keys go to a pane in another project, and column 2 with them. Neither
// program changes size.
func TestMovingBetweenPanesOfTwoProjects(t *testing.T) {
	j, _ := joinSplit(t)
	for _, s := range []struct {
		key  rune
		want standing
	}{
		{'l', standing{tab: j.ids["b1"], project: "pb"}},
		{'h', standing{tab: j.ids["a2"], project: "pa"}},
	} {
		j.give(tea.KeyPressMsg{Code: s.key, Mod: tea.ModCtrl | tea.ModShift})
		j.wantOnBoth(s.want)
		j.wantSizes("after a move", map[string][2]int{"a2": {63, 47}, "b1": {64, 47}})
	}
}

func TestGotoAPaneOfTheSplit(t *testing.T) {
	j, _ := joinSplit(t)
	j.goTo(j.ids["b1"])
	j.wantOnBoth(standing{tab: j.ids["b1"], project: "pb"})
	j.wantSizes("after a goto", map[string][2]int{"a2": {63, 47}, "b1": {64, 47}})
}

// The window and the server each pick what's next, and pick the same: the other
// pane, not the next tab of the project.
func TestThePaneWithTheKeysClosesOnBothSides(t *testing.T) {
	j, other := joinSplit(t)
	j.ts.Close(j.ids["a2"])
	j.wantOnBoth(standing{tab: j.ids["b1"], project: "pb"})
	j.wantSizes("alone", map[string][2]int{"b1": {129, 47}})
	if j.srv.shownInWindow(other) {
		t.Error("a tab that's in no split is on screen")
	}
}

// A second window has b1 at its own size. The split draws it inside its pane,
// and has its size back once the keys go there.
func TestAPaneShownInASecondWindow(t *testing.T) {
	j, _ := joinSplit(t)
	b1 := j.ids["b1"]
	c := pipeClient(t, j.srv)
	c.hello()
	c.pick(b1, 150, 60, b1)
	j.wantSizes("in the second window", map[string][2]int{"b1": {150, 60}, "a2": {63, 47}})
	j.settle(100 * time.Millisecond)
	for y, l := range strings.Split(j.drawn(), "\n") {
		if w := ansi.StringWidth(l); w > 200 {
			t.Fatalf("row %d is %d wide", y, w)
		}
	}
	j.give(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl | tea.ModShift})
	j.wantSizes("back in the split", map[string][2]int{"b1": {64, 47}, "a2": {63, 47}})
	c.took() // still being served
}
