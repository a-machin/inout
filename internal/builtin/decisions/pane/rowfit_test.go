package pane

import (
	"fmt"
	"strings"
	"testing"
)

// blockedRow is a decision with every tag a row can have.
func blockedRow(title string) Decision {
	return od("d391", title, impact("hard-to-undo"), func(d *Decision) { d.Waiting, d.Clarity = "blocked", "not-checked" })
}

// The title is the last thing cut: "not checked" goes first, then what comes
// after "waits", then the tags, and only then the title, at a word.
func TestARowKeepsItsTitleLongest(t *testing.T) {
	title := "Merge it into local main and install"
	d := blockedRow(title)
	mark, st := rowMarker(d)
	waiting := func(w int) string { return strings.TrimRight(overlayRow("k", "", false, d, mark, st, w).Text(), " ") }
	board := func(w int) string {
		return strings.TrimRight(boardRow("k", "", false, d, "", "inout · 1B1", w).Text(), " ")
	}
	for _, c := range []struct {
		name string
		row  func(int) string
		// full is the narrowest width that holds everything, and each step
		// the text a row has just under the one before.
		steps []string
	}{
		{"Waiting", waiting, []string{
			"  ◆ d391 " + title + " · not checked  waits · hard to undo",
			"  ◆ d391 " + title + "  waits · hard to undo",
			"  ◆ d391 " + title + "  waits",
			"  ◆ d391 " + title,
			"  ◆ d391 Merge it into local main and…",
		}},
		{"Big picture", board, []string{
			"  ✕ d391 " + title + " · not checked waits  inout · 1B1",
			"  ✕ d391 " + title + " waits  inout · 1B1",
			"  ✕ d391 " + title + " waits",
			"  ✕ d391 " + title,
			"  ✕ d391 Merge it into local main and…",
		}},
	} {
		for i, want := range c.steps {
			if i == len(c.steps)-1 {
				// One short of the whole title.
				if got := c.row(DisplayWidth(c.steps[i-1]) - 1); got != want {
					t.Errorf("%s: %q, want %q", c.name, got, want)
				}
				continue
			}
			if got := c.row(DisplayWidth(want)); got != want {
				t.Errorf("%s at %d: %q, want %q", c.name, DisplayWidth(want), got, want)
			}
		}
		for w := 1; w < 100; w++ {
			if got := c.row(w); DisplayWidth(got) > w {
				t.Errorf("%s at %d: %q is too wide", c.name, w, got)
			}
		}
	}
}

func TestCutWords(t *testing.T) {
	for _, c := range []struct {
		text string
		w    int
		want string
	}{
		{"one two three", 13, "one two three"},
		{"one two three", 12, "one two…"},
		{"one two three", 8, "one two…"},
		{"one two three", 7, "one…"},
		{"abcdefghij", 5, "abcd…"},
		{"one · two three", 7, "one…"},
		{"長長長長", 1, "…"},
		{"長長長長", 2, "…"},
		// No spaces to cut at, or only one far back.
		{"API 設計を今すぐ変更するかどうかを決める", 20, "API 設計を今すぐ変…"},
		{"Rename /a/very/long/path/of/a/file", 20, "Rename /a/very/long…"},
	} {
		if got := cutWords(c.text, c.w); got != c.want {
			t.Errorf("%q in %d: %q, want %q", c.text, c.w, got, c.want)
		}
	}
}

// One decision named after its repository, as another has the same id, doesn't
// push every title across, and its repository is cut before its title.
func TestALongIDTakesNoRoomFromTheOtherTitles(t *testing.T) {
	title := "Whether to install the new build"
	mk := func(id, folder string) Decision {
		return od(id, title, func(d *Decision) { d.Folder = folder })
	}
	s := Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{{Tab: Tab{ID: "t3", Number: 3}, Session: "A", Name: "x", Decisions: []Decision{
		mk("d1", "/f/stock-control-and-order-decisions-1a2b3c4d"), mk("d2", "/f/inout-5e6f7a8b"), mk("d1", "/f/inout-5e6f7a8b"),
	}}}}}
	for _, l := range lines(first(overlay(t, 54, s))) {
		if strings.Contains(l, "◇") && !strings.Contains(l, title) {
			t.Errorf("row %q", l)
		}
	}
}

// A repeated id's repository name is cut before any tag goes, keeps the end
// that tells it from another's, and leaves the states in line.
func TestARepeatedIDsRow(t *testing.T) {
	mk := func(id, folder, title string) Decision {
		return od(id, title, impact("hard-to-undo"), func(d *Decision) { d.Folder, d.Waiting = folder, "blocked" })
	}
	s := Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{{Tab: Tab{ID: "t3", Number: 3}, Session: "A", Name: "x", Decisions: []Decision{
		mk("d7", "/f/inout-5e6f7a8b", "Whether to put the new build in now or wait for the next one"),
		mk("d1", "/f/stock-control-and-order-decisions-1a2b3c4d", "Short"),
		mk("d1", "/f/stock-control-and-order-harness-2b3c4d5e", "Short"),
		mk("d1", "/f/inout-5e6f7a8b", "Short"),
	}}}}}
	at := map[int]bool{}
	for _, l := range lines(first(overlay(t, 130, s))) {
		if i := strings.Index(l, "waits"); i >= 0 {
			at[DisplayWidth(l[:i])] = true
		}
	}
	if len(at) != 1 {
		t.Errorf("states start at columns %v", at)
	}

	d := mk("d1", "", "Whether to install the new build now")
	d.repo = "stock-control-and-order-decisions"
	mark, st := rowMarker(d)
	last := 0
	for w := 30; w < 130; w++ {
		for name, text := range map[string]string{
			"Waiting":     overlayRow("k", "", false, d, mark, st, w).Text(),
			"Big picture": boardRow("k", "", false, d, "", "inout", w).Text(),
		} {
			if strings.Contains(text, d.repo) && !strings.Contains(text, "waits") {
				t.Errorf("%s at %d keeps the name and not the tags: %q", name, w, text)
			}
			if name == "Waiting" {
				n := strings.Count(text, "waits") + strings.Count(text, "hard to undo")
				if n < last {
					t.Errorf("%s at %d has fewer tags than at %d: %q", name, w, w-1, text)
				}
				last = n
			}
		}
	}
	other := d
	other.repo = "stock-control-and-order-harness"
	if d.shortID() == other.shortID() {
		t.Errorf("both are %q", d.shortID())
	}
}

// Where a decision stands stays after its place has gone.
func TestABigPictureRowKeepsAnsweredLongerThanItsPlace(t *testing.T) {
	d := od("d1", "Whether to install it now", impact("hard-to-undo"))
	if got := strings.TrimRight(boardRow("k", "", false, d, "answered", "Decisions revamp · 5K1", 50).Text(), " "); !strings.HasSuffix(got, "answered") || !strings.Contains(got, d.Title) {
		t.Errorf("row %q", got)
	}
}

// The impact goes from beside a title only when that keeps a word whole.
func TestADashboardImpactStaysWhenAWordIsTooLongAnyway(t *testing.T) {
	d := dd("alpha", "W", "d1", 1, at(12, 9, 9, 0))
	d.Title, d.State, d.Impact = "See "+strings.Repeat("abcdefghij", 9), "open", "hard-to-undo"
	ls, _ := FlowLines([]FlowItem{{D: d}}, 60)
	for _, l := range ls {
		if strings.Contains(l.Text(), "hard to undo") {
			return
		}
	}
	t.Error("no impact")
}

func TestTitlesInTheFloatOnASmallScreen(t *testing.T) {
	// The float's inside in a window of 80x24 and of 60x20.
	for _, size := range [][2]int{{68, 20}, {48, 16}} {
		title := "Whether to merge now"
		s := panelSnap(func(d *Decision) {
			*d = blockedRow(title)
		})
		r := waitingOn(t, size[0], size[1], s)
		for _, view := range []string{"Waiting", "Big picture"} {
			found := false
			for _, l := range lines(r.m) {
				found = found || strings.Contains(l, title)
			}
			if !found {
				t.Errorf("%v %s:\n%s", size, view, strings.Join(lines(r.m), "\n"))
			}
			r.press("g")
		}
	}
}

// The Dashboard wraps a title and never cuts it, and what is beside it goes
// when it would break a word.
func TestADashboardTitleIsWhole(t *testing.T) {
	d := dd("alpha", "W", "d1", 1, at(12, 9, 9, 0))
	d.Title, d.State, d.Impact = "Whether transcripts are searchable everywhere", "open", "changes-outcome"
	for w := 20; w < 80; w++ {
		for depth := range 4 {
			ls, _ := FlowLines([]FlowItem{{D: d, Depth: depth}}, w)
			text := ""
			for _, l := range ls {
				text += " " + strings.Trim(l.Text(), " │")
				if DisplayWidth(l.Text()) > w {
					t.Errorf("%d wide, depth %d: %q", w, depth, l.Text())
				}
			}
			text = strings.ReplaceAll(text, "changes outcome", "")
			for _, word := range strings.Fields(d.Title) {
				if !strings.Contains(text, word) {
					t.Errorf("%d wide, depth %d: %q is broken in\n%s", w, depth, word, fmt.Sprint(text))
				}
			}
		}
	}
}

func first[A, B any](a A, _ B) A { return a }
