package pane

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Everything in the Decisions float works by keyboard and by mouse.

// lit is the text drawn with the full highlight and the faded one.
func lit(ls []Line) (on, faded string) {
	for _, l := range ls {
		for _, s := range l.Segs {
			if s.Style.Selected {
				on += s.Text
			}
			if s.Style.Faded {
				faded += s.Text
			}
		}
	}
	return on, faded
}

func TestDashKeysMoveBetweenTheSides(t *testing.T) {
	for _, size := range [][2]int{{100, 30}, {60, 20}} {
		for _, right := range []string{"tab", "right", "l"} {
			for _, left := range []string{"tab", "left", "h"} {
				m := dashAt(t, size[0], size[1], dashFixture())
				if size[0] < 80 {
					m = press(t, m, "h")
				}
				m = press(t, m, right)
				if m.(DashModel).focusLeft {
					t.Errorf("%v: %s left the keys on the work", size, right)
				}
				m = press(t, m, "j")
				if got := m.(DashModel).selKey; got != "alpha/d2" {
					t.Errorf("%v: j went to %q", size, got)
				}
				m = press(t, m, "k")
				if got := m.(DashModel).selKey; got != "alpha/d1" {
					t.Errorf("%v: k went to %q", size, got)
				}
				m = press(t, m, left)
				if !m.(DashModel).focusLeft {
					t.Errorf("%v: %s left the keys on the decisions", size, left)
				}
				was := m.(DashModel).cursor
				if m = press(t, m, "j"); m.(DashModel).cursor == was {
					t.Errorf("%v: j didn't move the work", size)
				}
				if m = press(t, m, "k"); m.(DashModel).cursor != was {
					t.Errorf("%v: k didn't move the work back", size)
				}
			}
		}
	}
}

func TestDashVimLettersFollowTheSetting(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"vim":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	d := NewDash(Theme{}, dashNow)
	d.cfg.Settings = file
	var m tea.Model = d
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m, _ = m.Update(DashLoaded{Decisions: dashFixture()})
	if m = press(t, m, "l"); !m.(DashModel).focusLeft {
		t.Error("l moved with vim off")
	}
	for _, h := range m.(DashModel).Hints() {
		if strings.Contains(h.Key, "j/k") || strings.Contains(h.Key, "/l") {
			t.Errorf("hint %+v with vim off", h)
		}
	}
	if m = press(t, m, "right"); m.(DashModel).focusLeft {
		t.Error("→ didn't move")
	}
}

// The side with the keys is highlighted, and the other one's selection faded.
func TestDashShowsWhichSideHasTheKeys(t *testing.T) {
	m := dashAt(t, 100, 30, dashFixture())
	on, faded := lit(m.(DashModel).lines())
	if !strings.Contains(on, "Dashboard") || strings.Contains(on, "What the dashboard lists") || !strings.Contains(faded, "What the dashboard lists") {
		t.Errorf("on the work: on %q, faded %q", on, faded)
	}
	head := func(m tea.Model) (work, title Style) {
		s := m.(DashModel).lines()[0].Segs
		return s[0].Style, s[1].Style
	}
	if w, d := head(m); w.Colour != "suggestion" || d.Colour == "suggestion" {
		t.Errorf("on the work, headings %+v and %+v", w, d)
	}
	m = press(t, m, "tab")
	on, faded = lit(m.(DashModel).lines())
	if !strings.Contains(on, "What the dashboard lists") || strings.Contains(on, "  Dashboard") || !strings.Contains(faded, "Dashboard") || strings.Contains(faded, "What the dashboard") {
		t.Errorf("on the decisions: on %q, faded %q", on, faded)
	}
	if w, d := head(m); w.Colour == "suggestion" || d.Colour != "suggestion" {
		t.Errorf("on the decisions, headings %+v and %+v", w, d)
	}
	th := lookTheme
	if th.render(Seg{Text: "x", Style: Style{Faded: true}}) == th.render(Seg{Text: "x", Style: Style{Selected: true}}) {
		t.Error("faded is drawn as selected")
	}
}

// The keys of a settled decision: j and k read it, h and l go to its session's
// others, and b and esc go back to its card.
func TestEscGoesBackFromASettledDecision(t *testing.T) {
	for _, k := range []string{"b", "esc"} {
		r := waitingOn(t, 137, 40, twoSnap())
		r.press("g", "g", "l", "enter")
		if p := r.tab().waiting.panel; p == nil || !p.Done && r.tab().waiting.given == nil {
			t.Fatal("not open")
		}
		r.press(k)
		if d := r.tab().dash; r.tab().answering || d.focusLeft || r.in.count("esc-unused") != 0 {
			t.Errorf("%s: open %v, left %v, %d esc-unused", k, r.tab().answering, d.focusLeft, r.in.count("esc-unused"))
		}
	}
}

func hintLabels(hs []Hint) string {
	var out []string
	for _, h := range hs {
		out = append(out, h.Key+" "+h.Label)
	}
	return strings.Join(out, " · ")
}

func TestDashHintsNameTheKeys(t *testing.T) {
	m := dashAt(t, 100, 30, dashFixture())
	eq(t, "work", hintLabels(m.(DashModel).Hints()), "j/k ↑/↓ move · tab/→/l decisions · a answers · c Claude's calls · s superseded · g next view · esc close")
	week := press(t, m, "j", "j")
	eq(t, "week", hintLabels(week.(DashModel).Hints()), "j/k ↑/↓ move · ⏎ open the week · tab/→/l decisions · a answers · c Claude's calls · s superseded · g next view · esc close")
	m = press(t, m, "l")
	eq(t, "decisions", hintLabels(m.(DashModel).Hints()), "j/k ↑/↓ move · ⏎ open · h/← work · a answers · c Claude's calls · s superseded · g next view · esc close")
}

// longWork is one work of n decisions, each with an outcome of rows lines.
func longWork(n, rows int) []DashDecision {
	var ds []DashDecision
	for i := 1; i <= n; i++ {
		d := dd("alpha", "Long", fmt.Sprintf("d%d", i), i, at(12, 9, 9, i))
		d.Title, d.State = fmt.Sprintf("Decision number %d.", i), "sent"
		for j := 1; j <= rows; j++ {
			d.Outcomes = append(d.Outcomes, Outcome{Did: fmt.Sprintf("d%d step %d.", i, j)})
		}
		ds = append(ds, d)
	}
	return ds
}

// The wheel scrolls what it is over, and moves neither the selection nor the
// keys. A new look at the files leaves it there.
func TestDashWheelScrollsTheSideItIsOver(t *testing.T) {
	m := dashAt(t, 100, 20, longWork(20, 2)).(DashModel)
	d := m.wheel(60, 1)
	if d.flowTop != wheelRows || d.selKey != m.selKey || !d.focusLeft || d.cursor != m.cursor {
		t.Errorf("top %d, on %q, left %v", d.flowTop, d.selKey, d.focusLeft)
	}
	for range 200 {
		d = d.wheel(60, 1)
	}
	if !strings.Contains(view(d), "Decision number 20.") {
		t.Errorf("the end isn't in view:\n%s", view(d))
	}
	was := d.flowTop
	next, _ := d.Update(DashLoaded{Decisions: longWork(20, 2)})
	if got := next.(DashModel).flowTop; got != was {
		t.Errorf("a look at the files scrolled it from %d to %d", was, got)
	}
	// A key brings the selection back into view.
	if v := view(press(t, d, "l", "j")); !strings.Contains(v, "Decision number 2.") {
		t.Errorf("after j:\n%s", v)
	}

	var ds []DashDecision
	for i := range 30 {
		ds = append(ds, dd("alpha", fmt.Sprintf("Work %02d.", i), fmt.Sprintf("d%d", i), i, at(12, 9, 9, i)))
	}
	w := dashAt(t, 100, 20, ds).(DashModel)
	was2, cursor := w.leftTop, w.cursor
	w = w.wheel(5, 1)
	if w.leftTop != was2+wheelRows || w.cursor != cursor {
		t.Errorf("the work list is at %d on %q", w.leftTop, w.cursor)
	}
	for range 50 {
		w = w.wheel(5, 1)
	}
	if !strings.Contains(view(w), "Work 00.") {
		t.Errorf("the last work isn't in view:\n%s", view(w))
	}
	r := &tabRig{t: t, m: w}
	_, y := r.find("Work 00.")
	w = w.click(5, y)
	if w.workKey != "alpha/Work 00." {
		t.Errorf("a click on the scrolled list was on %q", w.workKey)
	}
}

// A decision taller than the view can be read by keyboard too.
func TestDashPageKeysScroll(t *testing.T) {
	m := press(t, dashAt(t, 100, 20, longWork(3, 40)), "l")
	if strings.Contains(view(m), "d1 step 39.") {
		t.Fatal("it isn't taller than the view")
	}
	m = press(t, m, "pgdown", "pgdown")
	if v := view(m); !strings.Contains(v, "d1 step 30.") {
		t.Errorf("after two pages:\n%s", v)
	}
	for range 5 {
		m = press(t, m, "pgdown")
	}
	// What is selected stays in view.
	if got := m.(DashModel).selKey; got == "" || got == "alpha/d1" {
		t.Errorf("still on %q", got)
	}
	for range 10 {
		m = press(t, m, "pgup")
	}
	if got := m.(DashModel).selKey; got != "alpha/d1" || m.(DashModel).flowTop != 0 {
		t.Errorf("back on %q at %d", got, m.(DashModel).flowTop)
	}
}

func TestDashFiltersCanBeClicked(t *testing.T) {
	m := dashAt(t, 100, 30, dashFixture()).(DashModel)
	for _, c := range []struct {
		text string
		on   func(DashModel) bool
	}{
		{"answers ✓", func(m DashModel) bool { return m.filters.Answers }},
		{"Claude's calls", func(m DashModel) bool { return m.filters.Calls }},
		{"superseded", func(m DashModel) bool { return m.filters.Superseded }},
	} {
		r := &tabRig{t: t, m: m}
		x, y := r.find(c.text)
		if m = m.click(x, y); c.on(m) {
			t.Errorf("a click on %s left it on", c.text)
		}
		if m = m.click(x, y); !c.on(m) {
			t.Errorf("a second click on %s left it off", c.text)
		}
	}
}

// Beside the decisions, a click still moves the keys to them.
func TestDashAClickOnTheRightGivesItTheKeys(t *testing.T) {
	m := dashAt(t, 100, 30, dashFixture()).(DashModel)
	if m = m.click(60, dashTop); m.focusLeft || m.open != "" {
		t.Errorf("left %v, opened %q", m.focusLeft, m.open)
	}
}

// keyShown is a key and what it does as the panel draws them: on a cap, or as
// words where there's no room.
func keyShown(r *tabRig, key, label string) string {
	if cap := " " + key + "  " + label; strings.Contains(view(r.m), cap) {
		return cap
	}
	return key + " " + label
}

// What the bottom bar has no room to name is on the open decision, and can be
// clicked.
func TestTheOpenDecisionsOtherKeysCanBeClicked(t *testing.T) {
	for _, size := range append([][2]int{{60, 20}}, sizes...) {
		open := func() *tabRig {
			r := waitingOn(t, size[0], size[1], panelSnap())
			r.press("enter")
			return r
		}
		r := open()
		r.click(r.find(keyShown(r, "tab", "more")))
		if !r.tab().waiting.panel.Expanded {
			t.Errorf("%v: tab more", size)
		}
		r.click(r.find(keyShown(r, "tab", "less")))
		if r.tab().waiting.panel.Expanded {
			t.Errorf("%v: tab less", size)
		}
		r.press("1")
		r.click(r.find(keyShown(r, "c", "condition")))
		if p := r.tab().waiting.panel; p.Box != "condition" {
			t.Errorf("%v: c opened %q", size, p.Box)
		}
		if strings.Contains(view(r.m), "not needed") {
			t.Errorf("%v: a box is open, and x would be typed in it", size)
		}
		r = open()
		r.click(r.find(keyShown(r, "p", "pane")))
		eq(t, "p", lastAct(t, r.waiting).Do, "open")
		r.click(r.find(keyShown(r, "x", "not needed")))
		if p := r.tab().waiting.panel; p == nil || p.Box != "withdraw" {
			t.Fatalf("%v: x didn't ask why:\n%s", size, view(r.m))
		}
		r.press("enter")
		eq(t, "x", lastAct(t, r.waiting).Do, "withdraw")
	}
	// Where the bar has no room, what it drops is there too.
	r := waitingOn(t, 60, 20, panelSnap(impact("hard-to-undo")))
	r.press("enter")
	if v := view(r.m); strings.Contains(v, "Send ") {
		t.Errorf("⏎ sends nothing yet:\n%s", v)
	}
	r.click(r.find(keyShown(r, "m", "details")))
	if len(r.tab().waiting.hideCard) != 1 {
		t.Error("m did nothing")
	}
	r.press("2")
	r.click(r.find("Send 2"))
	eq(t, "⏎", lastAct(t, r.waiting).Do, "answer-send")
	for _, l := range lines(r.m) {
		if DisplayWidth(l) > 60 {
			t.Errorf("%q is too wide", l)
		}
	}
	// The question's own buttons name t, and c for a short decision.
	for _, kind := range []string{"go-ahead", "choice", "question"} {
		r := waitingOn(t, 137, 40, panelSnap(func(d *Decision) { d.Kind = kind }))
		r.press("enter")
		if kind == "go-ahead" {
			r.click(r.find("Your own answer"))
			if p := r.tab().waiting.panel; p.Box != "answer" {
				t.Errorf("c opened %q", p.Box)
			}
			r.press("esc")
		}
		r.click(r.find("Talk it through with"))
		if p := r.tab().waiting.panel; p.Box != "ask" {
			t.Errorf("%s: t opened %q", kind, p.Box)
		}
	}
	// Only what would do something is there.
	r = waitingOn(t, 137, 40, panelSnap(state("ready"), answered(1)))
	r.press("enter")
	if v := view(r.m); strings.Contains(v, "not needed") || !strings.Contains(v, " p  pane") {
		t.Errorf("answered already:\n%s", v)
	}
}

func TestWaitingNamesThePane(t *testing.T) {
	r := waitingOn(t, 137, 40, twoSnap())
	if h := r.in.lastHints(); !strings.Contains(h, "p pane") {
		t.Errorf("hints %q", h)
	}
}

func TestTheBigPicturesCountsCanBeClicked(t *testing.T) {
	r := waitingOn(t, 84, 23, twoSnap())
	r.press("g")
	r.click(r.find("BY PROJECT"))
	r.click(r.find("BY KIND"))
	r.find("BY PROJECT")
}

// Whatever was scrolled before, a key that moves the selection or gives a side
// the keys leaves that side's selection in view.
func TestDashKeysKeepTheSelectionInView(t *testing.T) {
	seen := func(what string, m tea.Model) {
		t.Helper()
		if on, _ := lit(m.(DashModel).lines()); strings.TrimSpace(on) == "" {
			t.Errorf("%s: nothing is highlighted:\n%s", what, view(m))
		}
	}
	start := dashAt(t, 100, 20, longWork(20, 2)).(DashModel)

	var m DashModel
	m = start
	for range 8 {
		m = m.wheel(60, 1)
	}
	seen("the right side after the wheel", press(t, m, "l"))

	ds := longWork(20, 2)
	for i := range ds[10:] {
		ds[10+i].DecidedBy, ds[10+i].Section = "claude", "claudes-call"
	}
	f := press(t, dashAt(t, 100, 20, ds), "l", "pgdown", "pgdown", "pgdown", "pgdown", "pgdown")
	seen("a filter that hides the selection", press(t, f, "c"))

	var works []DashDecision
	for i := range 30 {
		works = append(works, dd("alpha", fmt.Sprintf("Work %02d.", i), fmt.Sprintf("d%d", i), i, at(12, 9, 9, i)))
	}
	w := dashAt(t, 100, 20, works).(DashModel)
	for range 8 {
		w = w.wheel(5, 1)
	}
	seen("the left side after the wheel", press(t, w, "tab", "tab"))
	// Short of rows, the row goes before the heading over it.
	seen("three rows", dashAt(t, 100, 3, works))
}

func TestAnyOptionCanBeClicked(t *testing.T) {
	many := func(n int) Snapshot {
		return panelSnap(func(d *Decision) {
			d.Kind, d.Options, d.Recommendation = "choice", nil, nil
			for i := 1; i <= n; i++ {
				d.Options = append(d.Options, Option{ID: i, Label: fmt.Sprintf("Opt%d.", i)})
			}
		})
	}
	r := waitingOn(t, 137, 40, many(12))
	r.press("enter")
	r.click(r.find("Opt11."))
	if p := r.tab().waiting.panel; p.Picked != 11 {
		t.Errorf("picked %d", p.Picked)
	}
	r = waitingOn(t, 137, 40, many(9))
	r.press("enter")
	r.click(r.find("Something else"))
	if p := r.tab().waiting.panel; p.Picked != 10 || p.Box != "answer" {
		t.Errorf("picked %d, box %q", p.Picked, p.Box)
	}
	r = waitingOn(t, 137, 40, panelSnap(func(d *Decision) { d.Kind, d.Options, d.Recommendation = "question", nil, nil }))
	r.press("enter")
	r.click(r.find("Your answer"))
	if p := r.tab().waiting.panel; p.Box != "answer" {
		t.Errorf("a question's answer: box %q", p.Box)
	}
}

func TestAClickedKeyClearsTheStatus(t *testing.T) {
	r := waitingOn(t, 137, 40, panelSnap())
	r.press("enter")
	r.send(viewMsg{viewWaiting, done{Err: fmt.Errorf("went wrong")}})
	r.click(r.find(keyShown(r, "tab", "more")))
	if strings.Contains(view(r.m), "went wrong") {
		t.Error("the error is still up")
	}
}
