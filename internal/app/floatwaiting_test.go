package app

import (
	"slices"
	"strings"
	"testing"
)

// floatAsks is harnessTabs with a Claude in a global float shell asking too.
func floatAsks(t *testing.T) *harness {
	t.Helper()
	tabs, projects := harnessTabs()
	sh := globalShell("fsh", 9)
	sh.State, sh.Since = "needs_you", sec(colNow)
	h := colWindow(t, append(tabs, sh), projects, "p1")
	h.m.SelectEverything()
	return h
}

// The bottom bar counts a Claude asking in a float shell, as column 1 lists it.
func TestBarCountsAFloatShellWaiting(t *testing.T) {
	h := floatAsks(t)
	if n, want := h.m.waiting(), len(h.m.waitingOrder()); n != want || want != 3 {
		t.Errorf("waiting is %d, waitingOrder has %d, want 3", n, want)
	}
	if row := shellBarText(h); !strings.Contains(row, "● 3 waiting") {
		t.Errorf("the bar says %q", row)
	}
}

// Everything's list has it too, under WAITING ON YOU, and counts it.
func TestEverythingListsAFloatShellWaiting(t *testing.T) {
	h := floatAsks(t)
	rows := colRows(h)
	r := rowWith(t, rows, "sh")
	if r.Kind != lrSession || r.Tab != "fsh" || r.Group != "waiting" || r.Symbol != "●" {
		t.Errorf("the float shell's row is %+v", r)
	}
	if counts := rowWith(t, rows, "◌"); counts.Kind != lrCounts || !strings.Contains(counts.Left, "●3") {
		t.Errorf("counts %q, want ●3", counts.Left)
	}
}

// Enter on its row opens its float, and leaves the window's tab as it was.
func TestEnterOnAFloatShellRowOpensItsFloat(t *testing.T) {
	h := floatAsks(t)
	h.m.Focus(BlockList)
	cursorTo(t, h, "sh")
	was := h.m.Selection().Tab
	h.press("enter")
	if !shellUp(h) || shellShows(h) != "fsh" {
		t.Errorf("the float shows %q", shellShows(h))
	}
	if got := h.m.Selection().Tab; got != was {
		t.Errorf("the window went to %q from %q", got, was)
	}
}

// A float's shell isn't a session: x, r, m and o do nothing on its row, and
// aren't offered.
func TestAFloatShellRowIsNoSession(t *testing.T) {
	h := floatAsks(t)
	h.m.Focus(BlockList)
	cursorTo(t, h, "sh")
	for _, hint := range h.m.shell.list.Hints(h.m) {
		switch hint.Key {
		case "x", "r", "m", "o":
			t.Errorf("the row offers %q", hint.Key)
		}
	}
	for _, key := range []string{"x", "r", "m", "o"} {
		h.press(key)
		if h.m.shell.list.edit != nil || h.m.shell.float != nil {
			t.Errorf("%s did something", key)
		}
	}
}

// Next and previous go past it, as they open in the terminal, from its row too.
func TestWalkSkipsFloatShellRows(t *testing.T) {
	h := floatAsks(t)
	h.m.Focus(BlockList)
	var stops []string
	for _, r := range h.m.shell.list.stops(h.m) {
		if !r.global() { // Overview and Catch me up are pages
			stops = append(stops, r.Tab)
		}
	}
	if want := []string{"th", "mn", "mw", "s1", "md"}; !slices.Equal(stops, want) {
		t.Fatalf("stops %v, want %v", stops, want)
	}
	for _, delta := range []int{1, -1} {
		cursorTo(t, h, "sh")
		h.m.walk(delta)
		if on := h.m.shell.list.on.id; h.m.shell.float != nil || on == "fsh" {
			t.Errorf("walking by %d from the float's row: on %q, float %v", delta, on, h.m.shell.float != nil)
		}
	}
}
