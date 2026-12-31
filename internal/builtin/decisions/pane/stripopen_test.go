package pane

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// h and l on the tab row, every option open, and Claude's calls opening like a
// decision.

func rowsOf(m tea.Model) []string { return strings.Split(view(m), "\n") }

func rowWith(t *testing.T, m tea.Model, text string) (int, string) {
	t.Helper()
	for i, l := range rowsOf(m) {
		if strings.Contains(l, text) {
			return i, l
		}
	}
	t.Fatalf("no row with %q:\n%s", text, view(m))
	return 0, ""
}

func TestTheTabRowShowsHAndL(t *testing.T) {
	m, _ := stripModel(t, twoTabs())
	y, row := rowWith(t, m, "First")
	left, _, _ := strings.Cut(row, "First")
	if !strings.Contains(left, "h") || !strings.Contains(left, "‹") {
		t.Errorf("no h at the start: %q", row)
	}
	_, right, _ := strings.Cut(row, "›")
	if !strings.Contains(right, "l") || !strings.Contains(right, "1 of 2") {
		t.Errorf("no l and 1 of 2 at the end: %q", row)
	}
	// Both are clicked as the keys are pressed.
	click := func(m tea.Model, before string, by int) tea.Model {
		cut, _, _ := strings.Cut(rowsOf(m)[y], before)
		return stripStep(m, tea.MouseClickMsg{X: DisplayWidth(cut) + by, Y: y, Button: tea.MouseLeft})
	}
	m = click(m, "›", 2)
	if m.(Model).dv.dec.Title != "Second" {
		t.Fatalf("a click on l left it on %q", m.(Model).dv.dec.Title)
	}
	if _, row := rowWith(t, m, "2 of 2"); !strings.Contains(row, "Second") {
		t.Errorf("row %q", row)
	}
	m = click(m, "‹", -2)
	if m.(Model).dv.dec.Title != "First" {
		t.Errorf("a click on h left it on %q", m.(Model).dv.dec.Title)
	}
	// The tabs themselves are still where they are drawn.
	m = click(m, "Second", 1)
	if m.(Model).dv.dec.Title != "Second" {
		t.Error("a click on the second tab missed it")
	}
}

func TestOneDecisionHasNoHAndL(t *testing.T) {
	s := twoTabs()
	s.Decisions = s.Decisions[:1]
	m, _ := stripModel(t, s)
	if row := rowsOf(m)[0]; strings.Contains(row, "‹") || strings.Contains(row, "1 of") {
		t.Errorf("row %q", row)
	}
}

// With a box open h and l are typed, so they aren't named, but the arrows still
// go where the tabs beside them do.
func TestTheTabRowArrowsWorkWithABoxOpen(t *testing.T) {
	m, _ := stripModel(t, twoTabs())
	m = press(t, m, "3", "h", "i")
	row := rowsOf(m)[0]
	if left, _, _ := strings.Cut(row, "‹"); strings.TrimSpace(left) != "" {
		t.Errorf("names h: %q", row)
	}
	cut, _, _ := strings.Cut(row, "›")
	m = stripStep(m, tea.MouseClickMsg{X: DisplayWidth(cut), Y: 0, Button: tea.MouseLeft})
	eq(t, "on", m.(Model).dv.dec.Title, "Second")
}

func TestAnOpenCallHasButtonsForWhatItTakes(t *testing.T) {
	m, a, _ := callsStrip(t)
	m = press(t, m, "enter")
	rowWith(t, m, "Agree")
	if strings.Contains(view(m), "Send") {
		t.Errorf("offers to send it:\n%s", view(m))
	}
	m = press(t, m, "2")
	y, row := rowWith(t, m, "Overrule with 2")
	cut, _, _ := strings.Cut(row, "Agree")
	stripStep(m, tea.MouseClickMsg{X: DisplayWidth(cut), Y: y, Button: tea.MouseLeft})
	if _, ok := lastOf(a, "agree"); !ok {
		t.Error("a click on Agree didn't")
	}
}

func TestTheTabRowFitsWithItsKeys(t *testing.T) {
	s := twoTabs()
	s.Decisions[0].Title, s.Decisions[1].Title = strings.Repeat("long ", 30), strings.Repeat("name ", 30)
	m, _ := stripModel(t, s)
	for _, w := range []int{20, 40, 60, 100, 200} {
		m = resize(m, w, 12)
		if row := rowsOf(m)[0]; DisplayWidth(row) > w {
			t.Errorf("at %d the row is %d wide: %q", w, DisplayWidth(row), row)
		}
	}
	m = resize(m, 100, 12)
	if _, row := rowWith(t, m, "1 of 2"); !strings.Contains(row, "‹") {
		t.Errorf("row %q", row)
	}
}

func openOptions() []Option {
	return []Option{
		{ID: 1, Label: "Ask first", Changes: "A box opens", Pros: []string{"says why"}, Cons: []string{"two presses"}, NotChosen: "it adds up"},
		{ID: 2, Label: "Do it at once", Changes: "One press", Pros: []string{"quick"}, Cons: []string{"one more key"}},
		{ID: 3, Label: "Leave it", Changes: "Nothing changes", Pros: []string{"no work"}, Cons: []string{"stays slow"}, NotChosen: "it is slow"},
	}
}

func openSnap(kind string) Snapshot {
	s := twoTabs()
	s.Decisions = s.Decisions[:1]
	s.Decisions[0].Kind, s.Decisions[0].Options = kind, openOptions()
	s.Decisions[0].Recommendation = &Recommendation{Option: 2, Reason: "the common case"}
	return s
}

func TestEveryOptionIsOpen(t *testing.T) {
	for _, kind := range []string{"choice", "go-ahead"} {
		m, _ := stripModel(t, openSnap(kind))
		m = resize(m, 100, 60)
		for _, on := range []string{"1", "2", "3"} {
			m = press(t, m, on)
			for _, want := range []string{"A box opens", "+ says why", "- two presses", "Not picked: it adds up",
				"One press", "+ quick", "- one more key", "Why: the common case",
				"Nothing changes", "+ no work", "- stays slow", "Not picked: it is slow"} {
				if n := strings.Count(view(m), want); n != 1 {
					t.Errorf("%s on %s: %q is there %d times:\n%s", kind, on, want, n, view(m))
				}
			}
		}
	}
}

func TestTheOptionAIsOnIsABand(t *testing.T) {
	d := openSnap("choice").Decisions[0]
	v := openPanel(d)
	for _, l := range questionLines(d, v, 60) {
		on := l.Key == optKey(2)
		if l.selected() != on {
			t.Errorf("selected is %v: %q", l.selected(), l.Text())
		}
		if on && DisplayWidth(l.Text()) != 60 {
			t.Errorf("the band is %d columns", DisplayWidth(l.Text()))
		}
	}
}

// With less room than it needs the question scrolls: the option the user is on is in
// view with all that's under it, and the last row says how much more there is.
func TestALongQuestionScrollsWithTheSelection(t *testing.T) {
	s := openSnap("choice")
	m, a := stripModel(t, s)
	m = press(t, m, "m")
	size, _ := lastOf(a, "dock-size")
	if size.Rows < 18 {
		t.Fatalf("asks for %d rows, want enough for every option", size.Rows)
	}
	m = resize(m, 100, 10)
	last := func() string { ls := rowsOf(m); return ls[len(ls)-1] }
	m = press(t, m, "1")
	rowWith(t, m, "› 1 Ask first")
	if !strings.Contains(last(), "↓") || !strings.Contains(last(), "more") {
		t.Errorf("last row %q", last())
	}
	m = press(t, m, "j", "j")
	for _, want := range []string{"› 3 Leave it", "Nothing changes", "+ no work", "- stays slow", "Not picked: it is slow"} {
		rowWith(t, m, want)
	}
	if n := len(rowsOf(m)); n > 10 {
		t.Errorf("%d rows drawn in 10", n)
	}
	m = press(t, m, "j")
	rowWith(t, m, "› 4 Something else")
	if strings.Contains(view(m), "↓") {
		t.Errorf("says there's more at the end:\n%s", view(m))
	}
	// A click on the row that counts them picks nothing, and one on an option
	// picks the one drawn there.
	m = press(t, m, "1")
	m = stripStep(m, tea.MouseClickMsg{X: 3, Y: 9, Button: tea.MouseLeft})
	eq(t, "still on", m.(Model).dv.highlight, 1)
	m = press(t, m, "3")
	m = clickText(t, m, "Why: the common case")
	eq(t, "clicked", m.(Model).dv.highlight, 2)
}

// The count is of the rows below, so nothing is hidden uncounted.
func TestTheCountOfRowsBelowIsRight(t *testing.T) {
	m, _ := stripModel(t, openSnap("choice"))
	m = press(t, m, "m", "1")
	m = resize(m, 100, 10)
	nm := m.(Model)
	body, all := nm.visibleBody(nm.out()), nm.out().Lines
	want := fmt.Sprintf("↓ %d more lines", len(all)-(len(body)-1))
	eq(t, "the title stays", body[0].Text(), all[0].Text())
	eq(t, "last row", strings.TrimSpace(body[len(body)-1].Text()), want)
}

func callsStrip(t *testing.T) (tea.Model, *acts, Call) {
	t.Helper()
	s := twoTabs()
	s.Decisions = nil
	one := 1
	c := Call{Decision: od("d449", "Which colour the edge is", state("sent"), func(d *Decision) {
		d.Session, d.Section, d.DecidedBy, d.Answer = s.Session, "claudes-call", "claude", &Answer{Option: &one}
		d.Folder, d.CreatedAt = t.TempDir(), time.Now().Add(-3*time.Minute).UTC().Format(time.RFC3339)
		d.Recommendation = &Recommendation{Option: 1, Reason: "it's Claude's colour"}
		d.Options = []Option{
			{ID: 1, Label: "Keep purple", Pros: []string{"matches Claude"}, Cons: []string{"close to blocked"}},
			{ID: 2, Label: "Blue", Pros: []string{"same as the rest"}, Cons: []string{"loses the link"}, NotChosen: "less clear"},
		}
	})}
	s.Calls = []Call{c}
	m, a := stripModel(t, s)
	return press(t, resize(m, 100, 40), "C"), a, c
}

func TestEnterOpensACallLikeADecision(t *testing.T) {
	m, a, _ := callsStrip(t)
	m = press(t, m, "enter")
	v := view(m)
	for _, want := range []string{"Which colour the edge is", "Claude took option 1 as its call 3m ago", "press enter to overrule it",
		"+ matches Claude", "- close to blocked", "+ same as the rest", "- loses the link", "3 Something else"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q:\n%s", want, v)
		}
	}
	if _, row := rowWith(t, m, "› 1 Keep purple"); !strings.Contains(row, "Claude's call") {
		t.Errorf("Claude's option isn't tagged: %q", row)
	}
	if strings.Contains(v, "Overrule") || strings.Contains(v, "your answer") && !strings.Contains(v, "type your own answer") {
		t.Errorf("an overrule box is open:\n%s", v)
	}
	// enter on what Claude chose changes nothing.
	n := len(a.got)
	m = press(t, m, "enter")
	for _, x := range a.got[n:] {
		if x.Do == "overrule" || x.Do == "strip-answer" {
			t.Errorf("enter on Claude's own option sent %+v", x)
		}
	}
	// b goes back to the list.
	m = press(t, m, "b")
	eq(t, "screen", m.(Model).screen, screenCalls)
	if _, ok := lastOf(a, "leftCalls"); ok {
		t.Error("b on an open call left Claude's calls")
	}
}

func TestPickingAnotherOptionOverrulesACall(t *testing.T) {
	m, a, c := callsStrip(t)
	m = press(t, m, "enter", "2")
	if _, ok := lastOf(a, "overrule"); ok {
		t.Fatal("the digit alone overruled it")
	}
	m = press(t, m, "enter")
	if !strings.Contains(view(m), reasonPrompt) {
		t.Fatalf("doesn't ask why:\n%s", view(m))
	}
	m = typeKeys(t, m, "too close")
	m = stripStep(m, key("enter"))
	act, _ := lastOf(a, "overrule")
	eq(t, "overrule", act, Action{Do: "overrule", Folder: c.Folder, ID: c.ID, Option: 2, Reason: "too close"})
	eq(t, "back on the list", m.(Model).screen, screenCalls)
	if _, ok := lastOf(a, "strip-answer"); ok {
		t.Error("it went as an answer too")
	}
}

func TestAAgreesWithAnOpenCall(t *testing.T) {
	m, a, c := callsStrip(t)
	m = press(t, m, "enter")
	m = stripStep(m, key("a"))
	act, _ := lastOf(a, "agree")
	eq(t, "agree", act, Action{Do: "agree", Folder: c.Folder, ID: c.ID})
	eq(t, "back on the list", m.(Model).screen, screenCalls)
}

// The box for the user's own words opens from Something else and nowhere else.
func TestTheOverruleBoxOpensFromSomethingElse(t *testing.T) {
	m, a, c := callsStrip(t)
	m = press(t, m, "e", "2")
	if _, typing := m.(Model).activeField(); typing || m.(Model).screen != screenCalls {
		t.Fatalf("a key on the list opened a box:\n%s", view(m))
	}
	m = press(t, m, "enter", "j", "j", "enter")
	if !strings.Contains(view(m), "Overrule with") {
		t.Fatalf("no box:\n%s", view(m))
	}
	m = typeKeys(t, m, "green")
	// esc keeps the words, and the draft shows.
	m = press(t, m, "esc")
	rowWith(t, m, "Your draft: green")
	m = press(t, m, "enter", "enter")
	m = stripStep(m, key("enter")) // no reason
	act, _ := lastOf(a, "overrule")
	eq(t, "overrule", act, Action{Do: "overrule", Folder: c.Folder, ID: c.ID, Text: "green"})
	if len(m.(Model).drafts) != 0 {
		t.Errorf("drafts left: %v", m.(Model).drafts)
	}
}

func TestAnOpenCallStaysOpenAndClosesWhenItGoes(t *testing.T) {
	m, _, c := callsStrip(t)
	s := m.(Model).snap
	s.Decisions = twoTabs().Decisions
	m = stripStep(m, s)
	m = press(t, m, "enter", "2")
	m = stripStep(m, s)
	nm := m.(Model)
	if nm.screen != screenDecision || !sameDecision(nm.dv.dec, c.Decision) || nm.dv.highlight != 2 {
		t.Fatalf("a snapshot moved it: screen %d on %s, option %d", nm.screen, nm.dv.dec.ID, nm.dv.highlight)
	}
	m = press(t, m, "b", "b")
	eq(t, "b twice", m.(Model).dv.dec.Title, "First")
	m = press(t, m, "C")
	// Gone from the calls, it closes.
	m = press(t, m, "enter")
	s.Calls = nil
	m = stripStep(m, s)
	if nm := m.(Model); sameDecision(nm.dv.dec, c.Decision) {
		t.Error("still open after it went")
	}
}

func TestAnOverruledCallOpensToReadOnly(t *testing.T) {
	m, a, _ := callsStrip(t)
	s := m.(Model).snap
	two := 2
	c := s.Calls[0]
	c.Overruled, c.State, c.DecidedBy, c.Answer = true, "ready", "", &Answer{Option: &two}
	s.Calls = []Call{c}
	m = stripStep(m, s)
	m = press(t, m, "enter")
	if v := view(m); !strings.Contains(v, "You overruled") || strings.Contains(v, "to overrule it") {
		t.Errorf("head:\n%s", v)
	}
	m = press(t, m, "1", "enter")
	rowWith(t, m, "is already overruled")
	m = press(t, m, "a")
	if _, ok := lastOf(a, "overrule"); ok {
		t.Error("overruled twice")
	}
	if _, ok := lastOf(a, "agree"); ok {
		t.Error("agreed with one already overruled")
	}
	rowWith(t, m, "is already overruled")
}

func TestCallHints(t *testing.T) {
	m, _, _ := callsStrip(t)
	labels := func() string {
		var out []string
		for _, h := range m.(Model).stripHints() {
			out = append(out, h.Key+" "+h.Label)
		}
		return strings.Join(out, " · ")
	}
	for _, want := range []string{"⏎ open", "a agree"} {
		if !strings.Contains(labels(), want) {
			t.Errorf("list: no %q in %q", want, labels())
		}
	}
	m = press(t, m, "enter", "2")
	for _, want := range []string{"⏎ overrule", "a agree", "b back to the list", "1-3 pick"} {
		if !strings.Contains(labels(), want) {
			t.Errorf("open: no %q in %q", want, labels())
		}
	}
	if n := len(m.(Model).stripHints()); n > maxHints {
		t.Errorf("%d hints, InOut takes %d", n, maxHints)
	}
}

func manyRows(id string, n int) []string {
	var out []string
	for i := range n {
		out = append(out, fmt.Sprintf("%s point %d.", id, i))
	}
	return out
}

// Everything can be read with j and k alone, going down and back up, however
// tall an option or the talk is, and the title never leaves.
func TestJAndKReachEveryRow(t *testing.T) {
	s := openSnap("choice")
	d := &s.Decisions[0]
	d.Scenario = "The case."
	d.Options[1].Pros = manyRows("second", 14)
	for i := range 8 {
		d.Thread = append(d.Thread, ThreadEntry{Who: "claude", Text: fmt.Sprintf("reply %d.", i)})
	}
	for _, h := range []int{6, 10, 14} {
		m, _ := stripModel(t, s)
		m = press(t, m, "m", "1")
		m = resize(m, 80, h)
		var want []string
		for _, l := range m.(Model).out().Lines {
			if s := strings.TrimSpace(strings.TrimLeft(l.Text(), "› ")); s != "" && l.Name != actsRow {
				want = append(want, s)
			}
		}
		for _, k := range []string{"j", "k"} {
			seen := ""
			for range 40 {
				v := view(m)
				if h > 6 && !strings.Contains(v, "First   pick one") {
					t.Fatalf("at %d the title went:\n%s", h, v)
				}
				if n := len(strings.Split(v, "\n")); n > h {
					t.Fatalf("%d rows in %d", n, h)
				}
				seen += v + "\n"
				m = press(t, m, k)
			}
			for _, w := range want {
				if !strings.Contains(seen, w) {
					t.Errorf("at %d %s never showed %q", h, k, w)
				}
			}
		}
	}
}

func TestAGoAheadOpensOnItsQuestion(t *testing.T) {
	s := openSnap("go-ahead")
	d := &s.Decisions[0]
	d.Impact, d.Scenario = "leaves-machine", strings.Repeat("a line of the case that says why ", 9)
	d.Recommendation.Option = 1
	m, _ := stripModel(t, s)
	m = resize(m, 80, 10)
	rowWith(t, m, "press 1 to pick")
	rowWith(t, m, "› 1 Ask first")
	if n := strings.Count(view(m), "a line of the case"); n < 6 {
		t.Errorf("the case is cut:\n%s", view(m))
	}
}

func TestTheWheelScrollsTheStrip(t *testing.T) {
	m, _ := stripModel(t, openSnap("choice"))
	m = press(t, m, "m", "1")
	m = resize(m, 100, 10)
	for range 9 {
		m = stripStep(m, tea.MouseWheelMsg{X: 3, Y: 5, Button: tea.MouseWheelDown})
	}
	rowWith(t, m, "Something else")
	rowWith(t, m, "↑")
	eq(t, "still on", m.(Model).dv.highlight, 1)
	for range 9 {
		m = stripStep(m, tea.MouseWheelMsg{X: 3, Y: 5, Button: tea.MouseWheelUp})
	}
	rowWith(t, m, "› 1 Ask first")
}

func clickText(t *testing.T, m tea.Model, text string) tea.Model {
	t.Helper()
	y, row := rowWith(t, m, text)
	cut, _, _ := strings.Cut(row, text)
	return stripStep(m, tea.MouseClickMsg{X: DisplayWidth(cut), Y: y, Button: tea.MouseLeft})
}

func TestClickingSomethingElseOnACall(t *testing.T) {
	m, _, _ := callsStrip(t)
	m = clickText(t, press(t, m, "enter"), "Something else")
	rowWith(t, m, "Overrule with")

	// One already overruled opens no box, and nothing answers it.
	m, a, _ := callsStrip(t)
	s := m.(Model).snap
	c := s.Calls[0]
	c.Overruled, c.State, c.DecidedBy = true, "ready", ""
	s.Calls = []Call{c}
	m = clickText(t, press(t, stripStep(m, s), "enter"), "Something else")
	if _, typing := m.(Model).activeField(); typing {
		t.Errorf("a box opened:\n%s", view(m))
	}
	m = press(t, m, "g", "enter", "enter")
	for _, x := range a.got {
		if x.Do == "strip-answer" || x.Do == "overrule" {
			t.Errorf("sent %+v", x)
		}
	}
}

func TestSettlingACallForgetsWhatWasTyped(t *testing.T) {
	for _, end := range [][]string{{"2", "enter", "x", "enter"}, {"a"}} {
		m, a, _ := callsStrip(t)
		m = press(t, m, "enter", "3", "g", "esc", "2", "enter", "w", "esc")
		if len(m.(Model).drafts) == 0 {
			t.Fatal("nothing kept to forget")
		}
		m = press(t, m, end...)
		if len(m.(Model).drafts) != 0 {
			t.Errorf("after %v: %v, %+v", end, m.(Model).drafts, a.got)
		}
	}
}

func TestACallOverruledElsewhereIsNotOverruledAgain(t *testing.T) {
	m, a, _ := callsStrip(t)
	m = press(t, m, "enter", "2", "enter")
	s := m.(Model).snap
	c := s.Calls[0]
	c.Overruled, c.State = true, "ready"
	s.Calls = []Call{c}
	m = press(t, stripStep(m, s), "enter")
	if _, ok := lastOf(a, "overrule"); ok {
		t.Error("overruled twice")
	}
	rowWith(t, m, "is already overruled")
}

func TestAnOpenCallComesBackAfterAHeldSend(t *testing.T) {
	m, _, _ := callsStrip(t)
	m = press(t, m, "enter", "2")
	s := m.(Model).snap
	s.StripHolds = []Hold{{ID: "h", Decisions: []string{"d1"}, Until: time.Now().Add(time.Second)}}
	m = stripStep(m, s)
	s.StripHolds = nil
	m = stripStep(m, s)
	rowWith(t, m, "› 2 Blue")
}

func TestNoCountWhenTheOpenOneHasGone(t *testing.T) {
	m, _, _ := callsStrip(t)
	s := m.(Model).snap
	s.Decisions = twoTabs().Decisions
	m = press(t, stripStep(m, s), "enter", "2", "enter")
	s.Calls = nil
	m = stripStep(m, s)
	if strings.Contains(view(m), "0 of") {
		t.Errorf("row %q", rowsOf(m)[0])
	}
}
