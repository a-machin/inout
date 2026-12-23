package app

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/theme"
)

// A diff's lines have a background the whole width, so what went and what
// came show at a glance.
func TestPatchLinesAreFilled(t *testing.T) {
	h := topWindow(t, 160, 44)
	for _, split := range []bool{false, true} {
		lines := patchOf("same\nold\n", "same\nnew\n").lines(h.m, 60, split)
		all := strings.Join(lines, "\n")
		for _, c := range []string{"− old", "+ new"} {
			if !strings.Contains(ansi.Strip(all), c+"   ") {
				t.Errorf("split %v: %q isn't filled:\n%s", split, c, ansi.Strip(all))
			}
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > 60 {
				t.Errorf("split %v: %d wide", split, ansi.StringWidth(l))
			}
		}
	}
}

func TestTimelineTrack(t *testing.T) {
	f := &activityFloat{matches: make([]activityRow, 9)}
	const w = 48 // forty cells of track, from column 4
	for x, want := range map[int]int{4: 8, 43: 0, 23: 4, 1: -1, 3: -1, 2: 1, 45: 0, 47: -1} {
		if got := f.trackAt(x, w); got != want {
			t.Errorf("column %d: %d, want %d", x, got, want)
		}
	}
	h := topWindow(t, 160, 44)
	for f.pick = range f.matches {
		row := ansi.Strip(f.track(h.m, w))
		if ansi.StringWidth(row) != w-3 {
			t.Fatalf("%d wide", ansi.StringWidth(row))
		}
		if got := f.trackAt(columnOf(row, "●")+1, w); got != f.pick {
			t.Errorf("a click on the mark of %d goes to %d", f.pick, got)
		}
	}
	f = &activityFloat{matches: make([]activityRow, 1000)}
	for x := 4; x < 44; x++ {
		f.pick = f.trackAt(x, w)
		if at := columnOf(ansi.Strip(f.track(h.m, w)), "●") + 1; at != x {
			t.Errorf("a click at %d puts the mark at %d", x, at)
		}
	}
}

// A line that wraps has its sign once, so it doesn't read as two.
func TestAWrappedPatchLineHasOneSign(t *testing.T) {
	h := topWindow(t, 160, 44)
	for _, split := range []bool{false, true} {
		lines := patchOf("", strings.Repeat("a long line ", 12)).lines(h.m, 60, split)
		if all := ansi.Strip(strings.Join(lines, "\n")); len(lines) < 3 || strings.Count(all, "+") != 1 {
			t.Errorf("split %v: %d lines:\n%s", split, len(lines), all)
		}
	}
	long := patchOf("", strings.Repeat("a", 26)+" + b").lines(h.m, 60, true)
	if last := ansi.Strip(long[len(long)-1]); strings.Contains(last, "│ +") {
		t.Errorf("the rest of a line reads as one of its own: %q", last)
	}
}

// The arrow keys go the way the track's arrows do, in the list too.
func TestTimelineArrowKeysInTheList(t *testing.T) {
	h := changesWindow(t)
	h.press("esc")
	h.m.SelectTab("f")
	loadActivity(h, h.press("ctrl+b", "Y"))
	f := h.m.shell.float.(*activityFloat)
	h.press("left")
	if f.pick != 1 {
		t.Errorf("left: on %d, want the one before", f.pick)
	}
	h.press("right")
	if f.pick != 0 || f.detail {
		t.Errorf("right: on %d", f.pick)
	}
}

func TestDropRowReads(t *testing.T) {
	for _, name := range []string{"dark", "light"} {
		h := topWindow(t, 160, 44)
		h.m.theme = map[string]theme.Theme{"dark": theme.Default(), "light": theme.Light()}[name]
		row := col1Line{name: seg{text: "x", fg: h.m.theme.Muted}, drop: true}.draw(h.m, 20)
		if want := lipgloss.NewStyle().Foreground(theme.Readable(h.m.theme.Muted, h.m.theme.Hover)).Background(h.m.theme.Hover).Render("x"); !strings.Contains(row, want) {
			t.Errorf("%s: %q", name, row)
		}
	}
}
