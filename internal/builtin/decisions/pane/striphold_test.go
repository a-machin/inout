package pane

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// ticks is a test clock with the waits asked for, each run by the test.
type ticks struct {
	now   time.Time
	waits []func(time.Time) tea.Msg
}

func tickClock(t *testing.T) *ticks {
	t.Helper()
	c := &ticks{now: time.Date(2026, 12, 24, 8, 16, 41, 0, time.UTC)}
	wasLater, wasNow := later, timeNow
	timeNow = func() time.Time { return c.now }
	later = func(d time.Duration, f func(time.Time) tea.Msg) tea.Cmd {
		if d == undoStep {
			c.waits = append(c.waits, f)
		}
		return func() tea.Msg { return nil }
	}
	t.Cleanup(func() { later, timeNow = wasLater, wasNow })
	return c
}

// tick is one undoStep going by, with nothing else heard.
func (c *ticks) tick(m tea.Model) tea.Model {
	c.now = c.now.Add(undoStep)
	waits := c.waits
	c.waits = nil
	for _, f := range waits {
		m, _ = m.Update(f(c.now))
	}
	return m
}

func threeWaiting(t *testing.T) Snapshot {
	s := snapshot()
	dir := t.TempDir()
	s.Decisions = nil
	for i, title := range []string{"Where it lives", "What it is called", "Who can see it"} {
		n := i + 1
		d := mk()
		d.ID, d.Number, d.Title, d.Session, d.Folder = "d"+string(rune('0'+n)), n, title, s.Session, dir
		s.Decisions = append(s.Decisions, d)
	}
	return s
}

// held is s with decision i answered with option 1 and held until until.
func held(s Snapshot, i int, until time.Time) Snapshot {
	one := 1
	s.Decisions = append([]Decision(nil), s.Decisions...)
	d := &s.Decisions[i]
	d.State, d.Answer, d.Holding = "ready", &Answer{Option: &one}, true
	s.StripHolds = append([]Hold{{ID: "h" + d.ID, Session: s.Session, Decisions: []string{d.ID}, Keys: []string{tabKey(*d)}, Until: until}}, s.StripHolds...)
	return s
}

// The countdown runs with the keys in the strip and nothing else to redraw it,
// and the ticking stops when no hold runs.
func TestStripCountdownRunsWhileFocused(t *testing.T) {
	c := tickClock(t)
	s := held(threeWaiting(t), 0, c.now.Add(UndoWindow))
	m, _ := stripModel(t, s)
	m = resize(m, 140, 30)
	for i, want := range []string{"5s", "4s", "3s", "2s", "1s"} {
		if row := row0(m); !strings.Contains(row, "↺ d1 "+want) {
			t.Fatalf("after %ds: %q", i, row)
		}
		for range 5 {
			m = c.tick(m)
		}
	}
	if row := row0(m); !strings.Contains(row, "↺ d1 0s") || len(c.waits) != 0 {
		t.Errorf("at the end: %q, %d ticks to come", row, len(c.waits))
	}
	// The next one starts it again.
	m = stripStep(m, held(threeWaiting(t), 1, c.now.Add(UndoWindow)))
	if len(c.waits) != 1 {
		t.Errorf("%d ticks to come for a second hold", len(c.waits))
	}
}

// At rest it's the one line, whose bar runs down too.
func TestStripBarRunsDownAtRest(t *testing.T) {
	c := tickClock(t)
	m, _ := stripModel(t, held(threeWaiting(t), 0, c.now.Add(UndoWindow)))
	m = resize(stripStep(m, tea.BlurMsg{}), 140, 1)
	full := view(m)
	for range 10 {
		m = c.tick(m)
	}
	if v := view(m); !strings.HasPrefix(full, "▰▰▰▰▰▰▰▰▰▰") || !strings.HasPrefix(v, "▰▰▰▰▰▰▱▱▱▱") {
		t.Errorf("%q then, two seconds on, %q", full, v)
	}
}

func TestFloatCountdownRunsWhileFocused(t *testing.T) {
	c := tickClock(t)
	s := panelSnap()
	s.Overlay.Holds = []Hold{{ID: "h1", Session: "A", Decisions: []string{"d1"}, Until: c.now.Add(UndoWindow)}}
	o := NewOverlay(Config{Theme: Theme{}})
	o.now = timeNow
	m := ovSend(t, o, tea.WindowSizeMsg{Width: 100, Height: 30}, s, tea.FocusMsg{})
	for range 10 {
		m = c.tick(m)
	}
	if v := view(m); !strings.Contains(v, "▰▰▰▰▰▰▱▱▱▱") {
		t.Error(v)
	}
	if m = ovSend(t, m, motionRead{still: true}); !strings.Contains(view(m), "u undo 3s") {
		t.Errorf("with motion off:\n%s", view(m))
	}
}

func TestMotionSetting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, x := range []struct {
		file          string
		reduced, want bool
	}{
		{`{"motion":"on"}`, true, false},
		{`{"motion":"off"}`, false, true},
		{`{"motion":"auto"}`, true, true},
		{`{"motion":"auto"}`, false, false},
		{`{}`, true, true},
	} {
		if err := os.WriteFile(path, []byte(x.file), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := (Config{Settings: path}).still(func() bool { return x.reduced }); got != x.want {
			t.Errorf("%s, Reduce motion %v: still %v", x.file, x.reduced, got)
		}
	}
}

// Each answer is sent to be held as it's given, and the strip goes on to the
// next one waiting.
func TestStripAnswerGoesByItselfAndMovesOn(t *testing.T) {
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = resize(m, 140, 30)
	m = press(t, m, "1", "enter")
	if act, ok := lastOf(a, "strip-answer"); !ok || act.ID != "d1" || act.Option != 1 {
		t.Fatalf("sent %+v", a.got)
	}
	if nm := m.(Model); nm.screen != screenDecision || nm.dv.dec.ID != "d2" {
		t.Fatalf("on %q\n%s", nm.dv.dec.ID, view(m))
	}
	if row := row0(m); !strings.Contains(row, "↺ d1") || !strings.Contains(row, "2 of 3") {
		t.Errorf("before serve answers: %q", row)
	}
	until := timeNow().Add(UndoWindow)
	s = held(s, 0, until)
	m = stripStep(m, s)
	if nm := m.(Model); nm.dv.dec.ID != "d2" {
		t.Errorf("serve's word moved it to %q", nm.dv.dec.ID)
	}
	// From the last one it goes round to the one still waiting.
	m = press(t, m, "l", "1", "enter")
	if nm := m.(Model); nm.dv.dec.ID != "d2" {
		t.Errorf("after d3 it's on %q", nm.dv.dec.ID)
	}
}

func TestGoingBackToAHeldAnswer(t *testing.T) {
	s := held(held(threeWaiting(t), 0, timeNow().Add(3*time.Second)), 1, timeNow().Add(5*time.Second))
	m, a := stripModel(t, s)
	m = resize(m, 140, 30)
	if nm := m.(Model); nm.dv.dec.ID != "d3" {
		t.Fatalf("stepping in is on %q", nm.dv.dec.ID)
	}
	if hs := m.(Model).stripHints(); hs[0].Label != "undo d2" {
		t.Errorf("hints on d3: %+v", hs)
	}
	m = press(t, m, "h", "h")
	v := view(m)
	wantInOrder(t, v, "d1 Where it lives", "You: ")
	if hs := m.(Model).stripHints(); hs[0].Key != "u" || hs[0].Label != "undo" {
		t.Errorf("hints on d1: %+v", hs)
	}
	if n := press(t, m, "2", "enter", "x", "t", "m", "c", "p", "j", "tab"); view(n) != v {
		t.Errorf("a key changed an answer on its way:\n%s", view(n))
	}
	clickOn(t, m, "undo")
	if act, _ := lastOf(a, "strip-undo"); act.ID != "hd1" {
		t.Errorf("a click took back %+v, not d1's", act)
	}
	m = press(t, m, "u")
	if act, _ := lastOf(a, "strip-undo"); act.ID != "hd1" {
		t.Errorf("u took back %+v, not d1's", act)
	}
	// Back, it's there to answer with what was picked.
	s.StripHolds = s.StripHolds[:1]
	s.Decisions = append([]Decision(nil), s.Decisions...)
	s.Decisions[0].Holding = false
	m = stripStep(m, s)
	if nm := m.(Model); nm.screen != screenDecision || nm.dv.dec.ID != "d1" || nm.dv.highlight != 1 {
		t.Errorf("after u: screen %d on %q", nm.screen, nm.dv.dec.ID)
	}
	m = press(t, m, "enter")
	if act, _ := lastOf(a, "strip-answer"); act.ID != "d1" {
		t.Errorf("enter sent %+v", act)
	}
}

// Taken back, the user's own words are in the box again.
// takenBack is s as serve has it once u has taken back the first one's answer.
func takenBack(s Snapshot) Snapshot {
	s.StripHolds, s.Decisions = nil, append([]Decision(nil), s.Decisions...)
	d := &s.Decisions[0]
	a, option := d.Answer, 0
	if a.Option != nil {
		option = *a.Option
	}
	KeepWords(d.Folder, d.ID, a.Text, a.OverruleReason, option)
	d.State, d.Holding, d.Drafted, d.Answer, d.TakenBack = "open", false, true, nil, a
	return s
}

func TestUndoPutsTheWordsBack(t *testing.T) {
	s := held(threeWaiting(t), 0, timeNow().Add(5*time.Second))
	s.Decisions[0].Answer = &Answer{Text: "neither, wait"}
	m, _ := stripModel(t, s)
	m = resize(m, 140, 30)
	m = press(t, m, "u")
	m = stripStep(m, takenBack(s))
	if row := row0(m); !strings.Contains(row, "d1 Where it lives · draft") {
		t.Errorf("%q", row)
	}
	m = press(t, m, "enter")
	if v := view(m); m.(Model).dv.box == nil || !strings.Contains(v, "neither, wait") {
		t.Error(v)
	}
}

// Over the Dashboard the newest answer's countdown runs too. u takes that one
// back, and the older one is there with its own time left, then goes.
func TestDashboardCountsDownEachAnswer(t *testing.T) {
	for _, size := range dashSizes {
		c := tickClock(t)
		s := shopAt(t, size, "t1", shop())
		m := s.m.(TabModel)
		m.waiting.now = timeNow
		s.m = m
		hold := func(id string, until time.Time) Hold {
			return Hold{ID: "h" + id, Decisions: []string{id}, Keys: []string{bakery + "/" + id}, Tab: Tab{ID: "t1", Number: 1}, Until: until}
		}
		older := hold("d5", c.now.Add(3*time.Second))
		s.holds = []Hold{hold("d6", c.now.Add(5*time.Second)), older}
		s.serve()
		eq(t, "view", s.tab().view, viewDash)
		s.find("Sent d6 to tab 1 · u undo ▰▰▰▰▰▰▰▰▰▰")
		for range 5 {
			s.m = c.tick(s.m)
		}
		s.find("Sent d6 to tab 1 · u undo ▰▰▰▰▰▰▰▰▱▱")
		s.press("u")
		eq(t, "u", s.acted(), []string{"undo  0"})
		s.holds = []Hold{older}
		s.serve()
		s.find("Sent d5 to tab 1 · u undo ▰▰▰▰▱▱▱▱▱▱")
		if d, _ := s.tab().dash.decision("bakery-1111/d5"); d.Waits() {
			t.Error("d5 is waiting again, and only d6 was taken back")
		}
		if d, _ := s.tab().dash.decision("bakery-1111/d6"); !d.Waits() {
			t.Error("d6 was taken back and isn't waiting")
		}
		for range 10 {
			s.m = c.tick(s.m)
		}
		if v := view(s.m); strings.Contains(v, "u undo") || len(c.waits) != 0 {
			t.Errorf("%v: d5's time is up, %d ticks to come:\n%s", size, len(c.waits), v)
		}
	}
}

// u straight after enter, before serve has said it holds the answer, takes it
// back once it does.
func TestUndoBeforeServeHoldsIt(t *testing.T) {
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = stripStep(resize(m, 140, 30), key("enter"))
	m = stripStep(m, key("u"))
	if _, ok := lastOf(a, "strip-undo"); ok {
		t.Fatal("there was no hold to take back yet")
	}
	m = stripStep(m, held(s, 0, timeNow().Add(UndoWindow)))
	if act, ok := lastOf(a, "strip-undo"); !ok || act.ID != "hd1" {
		t.Errorf("sent %+v", a.got)
	}
	m = stripStep(m, s)
	if nm := m.(Model); nm.undoOwed != "" || nm.dv.dec.ID != "d1" {
		t.Errorf("on %q, still owing %q", nm.dv.dec.ID, nm.undoOwed)
	}

	// One that serve does hold is taken back at once, whatever came after it.
	m, a = stripModel(t, held(s, 0, timeNow().Add(UndoWindow)))
	m = stripStep(resize(m, 140, 30), key("enter")) // d2
	m = press(t, m, "h", "h")
	if m.(Model).stripSel != tabKey(s.Decisions[0]) {
		t.Fatalf("on %q", m.(Model).stripSel)
	}
	stripStep(m, key("u"))
	if act, _ := lastOf(a, "strip-undo"); act.ID != "hd1" {
		t.Errorf("u on d1 sent %+v", act)
	}
}

// u just after the answer the user was reading went isn't taken for another's.
func TestUndoJustTooLateLeavesTheOthers(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	both := held(held(s, 0, c.now.Add(time.Second)), 2, c.now.Add(5*time.Second))
	m, a := stripModel(t, both)
	m = press(t, resize(m, 140, 30), "h")
	if m.(Model).screen != screenHeld {
		t.Fatal(view(m))
	}
	gone := both
	gone.Decisions = append([]Decision(nil), both.Decisions...)
	gone.Decisions[0].State, gone.Decisions[0].Holding = "sent", false
	gone.StripHolds = both.StripHolds[:1]
	m = stripStep(m, gone)
	m = stripStep(m, key("u"))
	if _, ok := lastOf(a, "strip-undo"); ok || !strings.Contains(view(m), "Too late: d1 has gone.") {
		t.Errorf("sent %+v\n%s", a.got, view(m))
	}
	c.now = c.now.Add(2 * time.Second)
	stripStep(m, key("u"))
	if act, _ := lastOf(a, "strip-undo"); act.ID != "hd3" {
		t.Errorf("later, u sent %+v", act)
	}
}

func TestUndoPutsTheReasonBack(t *testing.T) {
	s := threeWaiting(t)
	s.Decisions[0].Recommendation = &Recommendation{Option: 2}
	out := held(s, 0, timeNow().Add(UndoWindow))
	out.Decisions[0].Answer.OverruleReason = "too slow"
	m, a := stripModel(t, out)
	m = press(t, resize(m, 140, 30), "u")
	m = stripStep(m, takenBack(out))
	m = stripStep(m, key("enter"))
	if !strings.Contains(view(m), "too slow") {
		t.Fatal(view(m))
	}
	stripStep(m, key("enter"))
	if act, _ := lastOf(a, "strip-answer"); act.Reason != "too slow" {
		t.Errorf("sent %+v", act)
	}
}

// Sent again after u, serve's word from before it saved doesn't bring it back.
func TestSendingAgainDoesNotFlicker(t *testing.T) {
	s := threeWaiting(t)
	saved := held(s, 0, timeNow())
	saved.Decisions[0].Holding, saved.StripHolds = false, nil
	m, a := stripModel(t, saved)
	m = press(t, resize(m, 140, 30), "h")
	m = stripStep(m, key("enter"))
	if act, _ := lastOf(a, "strip-answer"); act.ID != "d1" {
		t.Fatalf("sent %+v", act)
	}
	m = stripStep(m, saved)
	if row := row0(m); !strings.Contains(row, "↺ d1") {
		t.Errorf("%q", row)
	}
}

func TestALongHeldAnswerScrolls(t *testing.T) {
	s := held(threeWaiting(t), 0, timeNow().Add(UndoWindow))
	s.Decisions[0].Problem = strings.Repeat("A long line about where it could live. ", 30) + "The end."
	m, _ := stripModel(t, s)
	m = press(t, resize(m, 80, 10), "h")
	if v := view(m); !strings.Contains(v, "more lines") || strings.Contains(v, "end.") {
		t.Fatal(v)
	}
	for range 30 {
		m = press(t, m, "j")
	}
	if v := view(m); !strings.Contains(v, "end.") {
		t.Error(v)
	}
}

// With a hold running, InOut's row still has esc, and the calls say u.
func TestHintsDuringAHoldFit(t *testing.T) {
	s := held(threeWaiting(t), 0, timeNow().Add(UndoWindow))
	s.Decisions[1].Problem = strings.Repeat("A long line about where it could live. ", 12)
	s.Decisions[1].Scenario = s.Decisions[1].Problem
	s.Calls = []Call{{Decision: od("d90", "Cache it", state("sent"), func(d *Decision) { d.Session = s.Session })}}
	for _, w := range []int{70, 80, 100, 140, 200} {
		m, _ := stripModel(t, s)
		m = resize(m, w, 14)
		hs := m.(Model).stripHints()
		if len(hs) > maxHints || hs[0].Press != "u" || hs[len(hs)-1].Press != "esc" {
			t.Errorf("%d: %+v", w, hs)
		}
		for _, keys := range [][]string{{"C"}, {"C", "enter"}} {
			hs = press(t, m, keys...).(Model).stripHints()
			if len(hs) > maxHints || hs[0].Press != "u" {
				t.Errorf("%d after %v: %+v", w, keys, hs)
			}
		}
	}
}

// Sent to a held answer from the float, the strip asks for the keys.
func TestGoingToAHeldAnswerTakesTheKeys(t *testing.T) {
	s := held(threeWaiting(t), 0, timeNow().Add(UndoWindow))
	m, a := stripModel(t, s)
	m = stripStep(m, tea.BlurMsg{})
	s.View = "decision:" + tabKey(s.Decisions[0])
	stripStep(m, s)
	if act, _ := lastOf(a, "dock-size"); !act.Focus {
		t.Errorf("asked %+v", act)
	}
}

// At rest the line counts every answer on its way, with the soonest's time.
func TestRestLineSaysHowManyAreGoing(t *testing.T) {
	c := tickClock(t)
	s := held(threeWaiting(t), 0, c.now.Add(2*time.Second))
	s = held(s, 1, c.now.Add(5*time.Second))
	m, _ := stripModel(t, s)
	m = stripStep(resize(m, 140, 1), tea.BlurMsg{})
	m = stripStep(m, motionRead{still: true})
	if v := view(m); !strings.Contains(v, "2s sending 2 answers") || !strings.Contains(v, "u to undo d2") {
		t.Errorf("%q", v)
	}
	s.StripHolds[1].Kind = "withdraw"
	if v := view(stripStep(m, s)); !strings.Contains(v, "sending 1 answer, marking not needed") {
		t.Errorf("%q", v)
	}
}

// The float opens on the pick and condition taken back, not on Claude's.
func TestPanelOpensOnTheAnswerTakenBack(t *testing.T) {
	two := 2
	d := mk()
	d.Recommendation = &Recommendation{Option: 1}
	d.State, d.Answer, d.TakenBack = "open", nil, &Answer{Option: &two, Condition: "it's small"}
	if v := openPanel(d); v.Picked != 2 || v.Own != 2 || storedCondition(d, 2) != "it's small" {
		t.Errorf("%+v", v)
	}
}

// In the session's list, and once the strip has moved on, u just after its
// answer went takes back no other. Once another key is pressed it's for what's
// there now.
func TestUndoJustTooLateElsewhere(t *testing.T) {
	c := tickClock(t)
	s := held(threeWaiting(t), 0, c.now.Add(time.Second))
	gone := s
	gone.Decisions = append([]Decision(nil), s.Decisions...)
	gone.Decisions[0].State, gone.Decisions[0].Holding, gone.StripHolds = "sent", false, nil
	m, a := stripModel(t, s)
	m = stripStep(resize(m, 140, 30), gone)
	if m = stripStep(m, key("u")); !strings.Contains(view(m), "Too late: d1 has gone.") {
		t.Error(view(m))
	}

	both := held(s, 2, c.now.Add(5*time.Second))
	m, a = stripModel(t, both)
	m = press(t, resize(m, 140, 30), "S")
	for i := 0; i < 5 && m.(Model).listRing() != tabKey(s.Decisions[0]); i++ {
		m = press(t, m, "j")
	}
	if h := m.(Model).undoable(); h == nil || h.ID != "hd1" {
		t.Fatalf("u is for %+v", h)
	}
	left := both
	left.Decisions, left.StripHolds = append([]Decision(nil), both.Decisions...), both.StripHolds[:1]
	left.Decisions[0].State, left.Decisions[0].Holding = "sent", false
	m = stripStep(m, left)
	m = stripStep(m, key("u"))
	if act, ok := lastOf(a, "strip-undo"); ok {
		t.Errorf("sent %+v", act)
	}
	m = stripStep(m, key("j"))
	stripStep(m, key("u"))
	if act, _ := lastOf(a, "strip-undo"); act.ID != "hd3" {
		t.Errorf("after another key, sent %+v", act)
	}
}

// Taken back while serve still has it as open, it isn't drawn as going again.
func TestUndoDropsThePick(t *testing.T) {
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = stripStep(resize(m, 140, 30), key("enter"))
	early := held(s, 0, timeNow().Add(UndoWindow))
	early.Decisions = append([]Decision(nil), s.Decisions...) // the hold, before the answer
	m = stripStep(m, key("u"))
	m = stripStep(m, early)
	if _, ok := lastOf(a, "strip-undo"); !ok {
		t.Fatalf("sent %+v", a.got)
	}
	if m = stripStep(m, s); strings.Contains(row0(m), "↺") {
		t.Errorf("%q", row0(m))
	}
}

// s leaves out an overruled call, which serve would refuse the lot for.
func TestStripSendLeavesOutAnOverrule(t *testing.T) {
	s := threeWaiting(t)
	one := 1
	for i := range 2 {
		s.Decisions[i].State, s.Decisions[i].Answer = "ready", &Answer{Option: &one}
	}
	s.Decisions[1].Overruled = true
	m, a := stripModel(t, s)
	stripStep(resize(m, 140, 30), key("s"))
	if act, _ := lastOf(a, "strip-send"); len(act.Decisions) != 1 || act.Decisions[0].ID != "d1" {
		t.Errorf("%+v", a.got)
	}
}
