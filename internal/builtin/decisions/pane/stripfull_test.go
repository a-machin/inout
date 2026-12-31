package pane

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// The strip opens every decision with its sections in full, and scrolls when
// they don't fit.

// allSections are the parts of a decision over its options.
var allSections = []string{"problem", "checked", "example", "nothing", "whom"}

// fullText is a section's text: its first and last words are in it once, so
// they can be counted however it wraps.
func fullText(name string, words int) string {
	return name + "-first " + strings.Repeat("some more words ", words) + name + "-last."
}

// fullSnap is n decisions with every section, each longer than one row.
func fullSnap(kind string, n int) Snapshot {
	s := openSnap(kind)
	d := s.Decisions[0]
	d.Impact = "changes-outcome"
	d.Problem, d.Checked, d.Scenario = fullText("problem", 9), fullText("checked", 30), fullText("example", 22)
	d.IfNothing, d.ForWhom = fullText("nothing", 14), fullText("whom", 3)
	s.Decisions = nil
	for i := range n {
		d.ID, d.Number, d.Folder = fmt.Sprintf("d%d", 70+i), 70+i, fmt.Sprintf("/full/%d", i)
		s.Decisions = append(s.Decisions, d)
	}
	return s
}

func wantSections(t *testing.T, when, v string, times int, names ...string) {
	t.Helper()
	for _, name := range names {
		for _, end := range []string{"-first", "-last"} {
			if n := strings.Count(v, name+end); n != times {
				t.Errorf("%s: %s%s is there %d times, want %d:\n%s", when, name, end, n, times, v)
			}
		}
	}
}

func hintsOf(m tea.Model) string { return hintLine(m.(Model).stripHints(), 300).Text() }

// Each section is there whole and once, with the card over the question,
// beside it or hidden.
func TestTheStripStartsWithEverySectionOnce(t *testing.T) {
	for _, kind := range []string{"choice", "go-ahead"} {
		for _, w := range []int{80, 120, 200} {
			m, a := stripModel(t, fullSnap(kind, 2))
			m = inOutWith(m, a, w, 90)
			at := fmt.Sprintf("%s at %d", kind, w)
			wantSections(t, at, view(m), 1, allSections...)
			wantSections(t, at+", next", view(inOutWith(press(t, m, "tab", "l"), a, w, 90)), 1, allSections...)
			wantSections(t, at+", m", view(inOutWith(press(t, m, "m"), a, w, 90)), 1, allSections...)
		}
	}
}

// A card that is cut, or has no room, doesn't take the text from the question.
func TestACutCardLeavesTheTextToTheQuestion(t *testing.T) {
	for _, kind := range []string{"choice", "go-ahead"} {
		s := fullSnap(kind, 1)
		s.Decisions[0].Scenario = fullText("example", 140)
		for _, w := range []int{80, 120, 200} {
			for _, most := range []int{12, 20, 90} {
				m, a := stripModel(t, s)
				m = inOutWith(m, a, w, most)
				var body []string
				for _, l := range m.(Model).out().Lines {
					body = append(body, l.Text())
				}
				if v := strings.Join(body, "\n"); !m.(Model).caseOnCard() {
					wantSections(t, fmt.Sprintf("%s at %dx%d", kind, w, most), v, 1, "problem", "example")
				} else {
					wantSections(t, fmt.Sprintf("%s at %dx%d", kind, w, most), view(m), 1, "problem", "example")
				}
			}
		}
	}
}

func TestTabShowsLessAndTheBarSaysSo(t *testing.T) {
	for _, n := range []int{1, 2} {
		m, a := stripModel(t, fullSnap("choice", n))
		m = inOutWith(m, a, 120, 90)
		if hs := hintsOf(m); !strings.Contains(hs, "tab less") || !strings.Contains(hs, "⏎ send") {
			t.Errorf("open: %s", hs)
		}
		place := m.(Model).cardPlace()
		m = inOutWith(press(t, m, "tab"), a, 120, 90)
		wantSections(t, "less", view(m), 0, "checked", "nothing", "whom")
		if hs := hintsOf(m); !strings.Contains(hs, "tab more") {
			t.Errorf("less: %s", hs)
		}
		eq(t, "the card", m.(Model).cardPlace(), place)
		m = inOutWith(press(t, m, "tab"), a, 120, 90)
		wantSections(t, "more", view(m), 1, allSections...)
	}
}

func TestNoTabInTheBarWithNothingToShow(t *testing.T) {
	s := openSnap("choice")
	d := &s.Decisions[0]
	d.Problem, d.Scenario, d.Checked, d.IfNothing, d.ForWhom = "", "", "", "", ""
	m, _ := stripModel(t, s)
	if hs := hintsOf(m); strings.Contains(hs, "tab ") {
		t.Errorf("tab does nothing: %s", hs)
	}
}

// The bar takes eight, tab is one of them, and it is among the first, as a
// narrow bar drops the last.
func TestTheBarKeepsTabAmongItsEight(t *testing.T) {
	check := func(name string, m tea.Model) {
		t.Helper()
		hs := m.(Model).stripHints()
		at := slices.IndexFunc(hs, func(h Hint) bool { return h.Press == "tab" })
		if len(hs) > maxHints || at < 0 || at > 5 || name != "a call" && hs[len(hs)-1].Press != "esc" {
			t.Errorf("%s: tab is %d of %d: %s", name, at, len(hs), hintsOf(m))
		}
	}
	for _, kind := range []string{"choice", "go-ahead"} {
		for _, n := range []int{1, 3} {
			m, _ := stripModel(t, fullSnap(kind, n))
			check(kind, press(t, m, "1"))
		}
	}
	m, _, _ := callsStrip(t)
	s := m.(Model).snap
	s.Calls[0].Decision.Checked = "Looked."
	check("a call", press(t, stripStep(m, s), "enter", "j"))
}

// When it doesn't fit, j and k and the wheel each reach every row, every
// option and what sends it, and the option the user is on is in view as it opens.
func TestALongDecisionCanBeReadAndAnswered(t *testing.T) {
	s := fullSnap("choice", 2)
	s.Decisions[0].Scenario = fullText("example", 60)
	for _, size := range [][2]int{{200, 14}, {120, 14}, {80, 8}} {
		for _, by := range []string{"keys", "wheel"} {
			at := fmt.Sprintf("%v by %s", size, by)
			m, a := stripModel(t, s)
			m = resize(m, size[0], size[1])
			rowWith(t, m, "› 2 Do it at once")
			seen := ""
			step := func(k string, wheel tea.MouseButton) {
				for range 60 {
					seen += view(m) + "\n"
					if n := len(rowsOf(m)); n > size[1] {
						t.Fatalf("%s: %d rows", at, n)
					}
					if by == "keys" {
						m = press(t, m, k)
					} else {
						m = stripStep(m, tea.MouseWheelMsg{X: 3, Y: 5, Button: wheel})
					}
				}
			}
			step("k", tea.MouseWheelUp)
			step("j", tea.MouseWheelDown)
			for _, want := range []string{"checked-first", "checked-last", "example-first", "example-last", "nothing-last", "whom-last",
				"1 Ask first", "2 Do it at once", "3 Leave it", "4 Something else", "Talk it through"} {
				if !strings.Contains(seen, want) {
					t.Errorf("%s never showed %q", at, want)
				}
			}
			_, cmd := press(t, m, "2").Update(key("enter"))
			run(cmd)
			if got, ok := lastOf(a, "strip-answer"); !ok || got.Option != 2 {
				t.Errorf("%s: 2 and enter gave %+v", at, got)
			}
		}
	}
}

// On the pane, which starts cut, the bar has tab and the text doesn't.
func TestThePaneSaysTabInItsBar(t *testing.T) {
	d := shapedForPane()
	s := reviewSnapshot()
	s.Decisions[0].Checked, s.Decisions[0].Scenario, s.Decisions[0].IfNothing = d.Checked, d.Scenario, d.IfNothing
	m := opened(t, &acts{}, 40, s, "d1")
	bar := func() string { return hintLine(m.(Model).paneHints(), 300).Text() }
	if hs := bar(); !strings.Contains(hs, "tab more") || strings.Contains(view(m), "(tab") {
		t.Errorf("cut: %s\n%s", hs, view(m))
	}
	m = press(t, m, "tab")
	if hs := bar(); !strings.Contains(hs, "tab talk") { // and back from there it's cut again
		t.Errorf("full: %s", hs)
	}
	m = opened(t, &acts{}, 40, reviewSnapshot(), "d1")
	if hs := bar(); !strings.Contains(hs, "tab talk") || strings.Contains(hs, "tab more") {
		t.Errorf("nothing's cut: %s", hs)
	}
}
