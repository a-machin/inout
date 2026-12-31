package pane

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// taken is s with decision i taken as the session's own call.
func taken(s Snapshot, i int) Snapshot {
	s.Decisions = append([]Decision(nil), s.Decisions...)
	d := &s.Decisions[i]
	one := 1
	d.State, d.Section, d.DecidedBy, d.Answer = "sent", "claudes-call", "claude", &Answer{Option: &one}
	return s
}

// answers is the strip's answers sent so far.
func answers(a *acts) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for _, x := range a.got {
		if x.Do == "strip-answer" {
			out = append(out, x.ID)
		}
	}
	return out
}

func click(x, y int) tea.Msg { return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft} }

// The one the user is on goes by itself, and the enter meant for it answers nothing
// until the user has paused.
func TestStripTakesNoAnswerOnOneThatHasJustComeUp(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = resize(m, 140, 30)
	c.now = c.now.Add(time.Minute) // however long the user has read it
	m = stripStep(m, taken(s, 0))
	if m.(Model).dv.dec.ID != "d2" {
		t.Fatalf("on %s", m.(Model).dv.dec.ID)
	}
	const why = "d1 was taken as the session's own call. Pause before you answer another."
	if v := view(m); !strings.Contains(v, why) {
		t.Errorf("no reason:\n%s", v)
	}
	// Every press starts the pause again.
	for _, k := range []string{"enter", "1", "l", "enter"} {
		c.now = c.now.Add(900 * time.Millisecond)
		m = stripStep(m, key(k))
	}
	x, y := -1, -1
	for i, l := range strings.Split(view(m), "\n") {
		if strings.Contains(l, "Send") {
			x, y = DisplayWidth(l[:strings.Index(l, "Send")]), i
		}
	}
	if y >= 0 {
		m = stripStep(m, click(x, y))
	}
	if got := answers(a); len(got) != 0 || m.(Model).dv.dec.ID != "d2" || m.(Model).dv.own != 0 {
		t.Errorf("answered %v, on %s with %d picked", got, m.(Model).dv.dec.ID, m.(Model).dv.own)
	}
	if !strings.Contains(view(m), why) {
		t.Errorf("the reason has gone while keys are dropped:\n%s", view(m))
	}
	c.now = c.now.Add(time.Second)
	m = stripStep(m, key("enter"))
	if got := answers(a); len(got) != 1 || got[0] != "d2" {
		t.Errorf("after a pause: %v", got)
	}
	if strings.Contains(view(m), "own call") {
		t.Error("the reason is still there")
	}
}

func TestStripSaysWhyOneWent(t *testing.T) {
	tickClock(t)
	s := threeWaiting(t)
	with := func(change func(*Decision)) Snapshot {
		n := s
		n.Decisions = append([]Decision(nil), s.Decisions...)
		change(&n.Decisions[0])
		return n
	}
	gone := s
	gone.Decisions = s.Decisions[1:]
	marked := held(s, 0, timeNow().Add(UndoWindow))
	marked.StripHolds[0].Kind = "withdraw"
	for _, x := range []struct {
		snap Snapshot
		want string
	}{
		{taken(s, 0), "d1 was taken as the session's own call."},
		{held(s, 0, timeNow().Add(UndoWindow)), "d1 was answered in another window."},
		{marked, "d1 was marked not needed in another window."},
		{with(func(d *Decision) { d.State = "withdrawn" }), "d1 was withdrawn."},
		{with(func(d *Decision) { d.State = "superseded" }), "d1 was replaced by another decision."},
		{with(func(d *Decision) { d.State = "parked" }), "d1 was put aside."},
		{with(func(d *Decision) { d.State = "clarity-check" }), "d1 is being checked again."},
		{gone, "d1 isn't waiting any more."},
	} {
		m, a := stripModel(t, s)
		m = stripStep(resize(m, 140, 30), x.snap)
		m = stripStep(m, key("enter"))
		if v := view(m); !strings.Contains(v, x.want) || len(answers(a)) != 0 {
			t.Errorf("want %q, answered %v:\n%s", x.want, answers(a), v)
		}
	}
}

// The user's own answers go one after another with no wait.
func TestStripGoesOnAtOnceAfterAnAnswer(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = stripStep(resize(m, 140, 30), key("enter"))
	s = held(s, 0, c.now.Add(UndoWindow))
	m = stripStep(stripStep(m, s), key("enter"))
	if got := strings.Join(answers(a), " "); got != "d1 d2" {
		t.Fatalf("answered %q", got)
	}
	// Its answer going off for good changes nothing under d3.
	sent := held(threeWaiting(t), 1, c.now.Add(UndoWindow))
	sent.Decisions[0].State, sent.Decisions[0].Folder = "sent", s.Decisions[0].Folder
	sent.Decisions[1].Folder, sent.Decisions[2].Folder = s.Decisions[1].Folder, s.Decisions[2].Folder
	m = stripStep(stripStep(m, sent), key("enter"))
	if got := strings.Join(answers(a), " "); got != "d1 d2 d3" {
		t.Errorf("answered %q", got)
	}
}

// Marked not needed by the user, it goes on at once too, though serve says so first.
func TestStripGoesOnAtOnceAfterNotNeeded(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = stripStep(press(t, resize(m, 140, 30), "x"), key("enter"))
	if _, ok := lastOf(a, "withdraw"); !ok {
		t.Fatal("not marked")
	}
	next := held(s, 0, c.now.Add(UndoWindow))
	next.StripHolds[0].Kind = "withdraw"
	m = stripStep(stripStep(m, next), key("enter"))
	if got := strings.Join(answers(a), " "); got != "d2" {
		t.Errorf("answered %q", got)
	}
}

// With none left there is no wait here: InOut has the keys back and holds them.
func TestStripLeavesTheWaitToInOutWhenNoneIsLeft(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	s.Decisions = s.Decisions[:1]
	m, a := stripModel(t, s)
	m = stripStep(m, taken(s, 0))
	if act, ok := lastOf(a, "dock-leave"); !ok || act.Reason != "d1 was taken as the session's own call" {
		t.Errorf("sent %v, why %q", ok, act.Reason)
	}
	if u := m.(Model).unseen; c.now.Before(u.until) {
		t.Errorf("a second wait: %q", u.text)
	}
}

// The user's own answer going off leaves for the user's next words, so it gives no reason.
func TestStripGivesNoReasonAfterTheLastAnswer(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	s.Decisions = s.Decisions[:1]
	m, a := stripModel(t, s)
	m = stripStep(stripStep(m, key("enter")), held(s, 0, c.now.Add(UndoWindow)))
	c.now = c.now.Add(UndoWindow)
	sent := held(s, 0, c.now)
	sent.StripHolds = nil
	sent.Decisions[0].State, sent.Decisions[0].Holding = "sent", false
	stripStep(m, sent)
	if act, ok := lastOf(a, "dock-leave"); !ok || act.Reason != "" {
		t.Errorf("sent %v, why %q", ok, act.Reason)
	}
}

// Stepping in as it changes is held too, but the line isn't kept for later.
func TestStripHoldsAStepInAsItChanges(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = resize(stripStep(m, tea.BlurMsg{}), 140, 30)
	m = stripStep(m, taken(s, 0))
	m = stripStep(stripStep(m, tea.FocusMsg{}), key("enter"))
	if len(answers(a)) != 0 || !strings.Contains(view(m), "own call") {
		t.Errorf("answered %v:\n%s", answers(a), view(m))
	}
	m = stripStep(m, tea.BlurMsg{})
	c.now = c.now.Add(time.Hour)
	if m = stripStep(m, tea.FocusMsg{}); strings.Contains(view(m), "own call") {
		t.Errorf("an hour on:\n%s", view(m))
	}
}

// Esc gives the keys back whatever has just changed.
func TestStripEscWorksWhileKeysWait(t *testing.T) {
	tickClock(t)
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	press(t, stripStep(m, taken(s, 0)), "esc")
	if _, ok := lastOf(a, "dock-leave"); !ok {
		t.Error("esc did nothing")
	}
}

// In Waiting, a number opens the row in its place and enter would send it.
func TestWaitingTakesNoAnswerOnARowThatHasJustComeUp(t *testing.T) {
	for _, open := range []bool{false, true} {
		c := tickClock(t)
		s := shopAt(t, [2]int{200, 50}, "t1", shop())
		s.press("g")
		if open {
			c.now = c.now.Add(time.Minute)
			s.press("enter")
			if s.panel() != "d5" {
				t.Fatalf("on %q", s.panel())
			}
		}
		c.now = c.now.Add(time.Minute)
		// serve lists it with Claude's calls now.
		ov := *s.tab().waiting.snap.Overlay
		ov.Groups = append([]OverlayGroup(nil), ov.Groups...)
		for i, g := range ov.Groups {
			var left []Decision
			for _, d := range g.Decisions {
				if d.ID != "d5" {
					left = append(left, d)
				} else {
					d.State, d.Section, d.DecidedBy = "sent", "claudes-call", "claude"
					ov.Calls = []Call{{Decision: d}}
				}
			}
			ov.Groups[i].Decisions = left
		}
		s.snap(Snapshot{Overlay: &ov})
		s.press("1", "enter")
		if got := s.acted(); len(got) != 0 || s.panel() != "" {
			t.Errorf("open %v: %v, on %q", open, got, s.panel())
		}
		if v := view(s.m); !strings.Contains(v, "d5 was taken as the session's own call. Pause") {
			t.Errorf("open %v: no reason:\n%s", open, v)
		}
		c.now = c.now.Add(time.Second)
		s.press("1")
		if s.panel() == "" {
			t.Errorf("open %v: still held after a pause", open)
		}
	}
}

func TestTheTabSaysACallWasTaken(t *testing.T) {
	tickClock(t)
	s := panelSnap()
	m, _ := inPanel(t, s)
	d := s.Overlay.Groups[0].Decisions[0]
	d.State, d.Section, d.DecidedBy = "sent", "claudes-call", "claude"
	m = ovSend(t, m, Snapshot{Overlay: &Overlay{Calls: []Call{{Decision: d}}}})
	if v := view(m); !strings.Contains(v, "d1 was taken as the session's own call.") {
		t.Error(v)
	}
}

// Back on the cards from one that went, the keys wait as well.
func TestTheDashboardWaitsAfterAnOpenOneGoes(t *testing.T) {
	c := tickClock(t)
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	s.press("enter")
	c.now = c.now.Add(time.Minute)
	s.files(func(d *DashDecision) {
		if d.ID == "d5" {
			d.State, d.WithdrawnBy = "withdrawn", "claude"
		}
	})
	s.press("down", "enter")
	if s.panel() != "" || !strings.Contains(view(s.m), "Pause before you answer another.") {
		t.Errorf("on %q:\n%s", s.panel(), view(s.m))
	}
	c.now = c.now.Add(time.Second)
	s.press("enter")
	if s.panel() == "" {
		t.Error("still held after a pause")
	}
}

// A card that goes from under the keys, with none open.
func TestTheDashboardWaitsAfterACardGoes(t *testing.T) {
	c := tickClock(t)
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	c.now = c.now.Add(time.Minute)
	s.files(func(d *DashDecision) {
		if d.ID == "d5" {
			d.State, d.WithdrawnBy = "withdrawn", "claude"
		}
	})
	s.press("enter")
	if s.panel() != "" || !strings.Contains(view(s.m), "d5 was withdrawn. Pause") {
		t.Errorf("on %q:\n%s", s.panel(), view(s.m))
	}
}

// The pane's list parks and opens the row the ring is on.
func TestThePanesListWaitsAfterARowGoes(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m, _ = m.Update(s)
	mm := m.(Model)
	mm.list.Ring = "row:d1"
	m, _ = mm.Update(tea.FocusMsg{})
	gone := s
	gone.Decisions = s.Decisions[1:]
	m, _ = m.Update(gone)
	mm = m.(Model)
	if _, on := mm.under(); !on {
		t.Skip("the ring is on a heading, where p and enter answer nothing")
	}
	m = press(t, m, "p")
	if _, ok := lastOf(a, "park"); ok {
		t.Error("parked one the user wasn't on")
	}
	c.now = c.now.Add(time.Second)
	press(t, m, "p")
	if _, ok := lastOf(a, "park"); !ok {
		t.Error("still held after a pause")
	}
}

// One that goes while its box is open stays till the box closes, and the wait
// starts there.
func TestStripWaitsOnceTheBoxOfOneThatWentCloses(t *testing.T) {
	for _, closes := range []string{"esc", "enter"} {
		c := tickClock(t)
		s := threeWaiting(t)
		m, a := stripModel(t, s)
		m = press(t, resize(m, 140, 30), "t", "h", "m")
		m = stripStep(m, taken(s, 0))
		m = press(t, m, "u")
		if m.(Model).dv.dec.ID != "d1" || !strings.Contains(view(m), "hmu") {
			t.Fatalf("typing was stopped:\n%s", view(m))
		}
		c.now = c.now.Add(time.Minute)
		m = stripStep(stripStep(m, key(closes)), key("enter"))
		if got := answers(a); len(got) != 0 || !strings.Contains(view(m), "d1 was taken as the session's own call.") {
			t.Errorf("%s: answered %v:\n%s", closes, got, view(m))
		}
	}
}

// Taken back, it's the user's to answer again, so its going later isn't their doing.
func TestStripWaitsWhenOneTakenBackGoes(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = stripStep(resize(m, 140, 30), key("enter"))
	m = stripStep(m, held(s, 0, c.now.Add(UndoWindow)))
	m = stripStep(stripStep(m, key("u")), s)
	if m.(Model).dv.dec.ID != "d1" {
		t.Fatalf("on %s", m.(Model).dv.dec.ID)
	}
	c.now = c.now.Add(2 * time.Second)
	m = stripStep(stripStep(m, taken(s, 0)), key("enter"))
	if got := answers(a); len(got) != 1 {
		t.Errorf("answered %v", got)
	}
}

// With only an answer on its way left, the reason still shows, and goes to InOut
// if the user hasn't paused by the time that has gone too.
func TestStripPassesOnAWaitThatIsntOver(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	s.Decisions = s.Decisions[:2]
	m, a := stripModel(t, s)
	m = stripStep(resize(m, 140, 30), key("enter"))
	s = held(s, 0, c.now.Add(UndoWindow))
	m = stripStep(stripStep(m, s), taken(s, 1))
	if v := view(m); !strings.Contains(v, "d2 was taken as the session's own call.") {
		t.Errorf("no reason:\n%s", v)
	}
	last := taken(s, 1)
	last.StripHolds = nil
	last.Decisions[0].State, last.Decisions[0].Holding = "sent", false
	stripStep(m, last)
	if act, ok := lastOf(a, "dock-leave"); !ok || act.Reason != "d2 was taken as the session's own call" {
		t.Errorf("sent %v, why %q", ok, act.Reason)
	}
}

// A new decision over a list the user hasn't moved in changes nothing for the keys.
func TestTheSessionsListDoesntWaitForANewOne(t *testing.T) {
	tickClock(t)
	s := threeWaiting(t)
	later := s
	for i := range 2 {
		s.Decisions[i].State = "sent"
	}
	s.Decisions = s.Decisions[:2] // nothing waits, and the newest is on top
	m, _ := stripModel(t, s)
	if m.(Model).screen != screenSession {
		t.Fatal("not on the list")
	}
	if m = stripStep(m, later); m.(Model).unseen.waits() {
		t.Errorf("held: %q", m.(Model).unseen.text)
	}
}

// Answered from another window, the first card settles before the files say so.
func TestTheDashboardWaitsAfterServeMovesTheCards(t *testing.T) {
	c := tickClock(t)
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	c.now = c.now.Add(time.Minute)
	s.hold("", "d5")
	s.press("enter")
	if s.panel() != "" || !strings.Contains(view(s.m), "d5 was answered in another window. Pause") {
		t.Errorf("on %q:\n%s", s.panel(), view(s.m))
	}
}

// What changed while the user was away isn't news as they come back.
func TestTheDashboardDoesntWaitAsACardWentWhileAway(t *testing.T) {
	c := tickClock(t)
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	s.send(tea.BlurMsg{})
	c.now = c.now.Add(time.Hour)
	s.ds[4].State, s.ds[4].WithdrawnBy, s.changed = "withdrawn", "claude", true
	s.send(tea.FocusMsg{})
	if u := s.tab().waiting.unseen; u.waits() {
		t.Errorf("held: %q", u.text)
	}
}

// Sent with s, the row goes because the user sent it.
func TestWaitingDoesntWaitAfterASend(t *testing.T) {
	tickClock(t)
	ds := shop()
	ds[4].State, ds[4].Answer = "ready", &Answer{Option: flowInt(1)}
	s := shopAt(t, [2]int{200, 50}, "t1", ds)
	s.press("g")
	mm := s.tab()
	mm.waiting.ring = "row:" + bakery + "/d5"
	s.m = mm
	s.press("s")
	s.hold("", "d5")
	if u := s.tab().waiting.unseen; u.waits() {
		t.Errorf("held: %q", u.text)
	}
}

// The user's last answer goes off as another arrives: that one hasn't been read.
func TestStripWaitsWhenOneComesUpAfterTheLastAnswer(t *testing.T) {
	c := tickClock(t)
	all := threeWaiting(t)
	s := all
	s.Decisions = all.Decisions[:1]
	m, a := stripModel(t, s)
	m = stripStep(resize(m, 140, 30), key("enter"))
	m = stripStep(m, held(s, 0, c.now.Add(UndoWindow)))
	c.now = c.now.Add(UndoWindow)
	sent := held(all, 0, c.now)
	sent.StripHolds = nil
	sent.Decisions = sent.Decisions[:2]
	sent.Decisions[0].State, sent.Decisions[0].Holding = "sent", false
	m = stripStep(stripStep(m, sent), key("enter"))
	if got := strings.Join(answers(a), " "); got != "d1" || !strings.Contains(view(m), "Your answer to d1 has gone.") {
		t.Errorf("answered %q:\n%s", got, view(m))
	}
}

// One that went while serve was away is still one the user was on.
func TestStripWaitsWhenOneWentWhileServeWasAway(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = stripStep(resize(m, 140, 30), Disconnected{})
	c.now = c.now.Add(time.Minute)
	m = stripStep(stripStep(m, taken(s, 0)), key("enter"))
	if got := answers(a); len(got) != 0 || !strings.Contains(view(m), "own call. Pause") {
		t.Errorf("answered %v:\n%s", got, view(m))
	}
}

// InOut is told too, as the pause can pass under a float of its own.
func TestStripTellsInOutWhyItChanged(t *testing.T) {
	tickClock(t)
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = stripStep(resize(m, 140, 30), taken(s, 0))
	if act, _ := lastOf(a, "dock-size"); act.Reason != "d1 was taken as the session's own call" || act.Focus {
		t.Errorf("sent %+v", act)
	}
	stripStep(m, key("enter")) // which only starts the pause again
	n := 0
	for _, x := range a.got {
		if x.Do == "dock-size" && x.Reason != "" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("told %d times", n)
	}
}

// Going to another session, what changed in the last one is no matter there.
func TestStripsWaitStaysInItsSession(t *testing.T) {
	tickClock(t)
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = stripStep(resize(m, 140, 30), taken(s, 0))
	other := threeWaiting(t)
	other.Session, other.Tab.ID = "s9", "t9"
	m = stripStep(stripStep(m, other), key("enter"))
	if got := answers(a); len(got) != 1 {
		t.Errorf("answered %v:\n%s", got, view(m))
	}
}

// Serve refusing leaves it the user's to answer, so its going later isn't their doing.
func TestStripWaitsWhenOneServeRefusedGoes(t *testing.T) {
	tickClock(t)
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = stripStep(press(t, resize(m, 140, 30), "x"), key("enter"))
	s.Notice = "d1 can't be marked not needed."
	m = stripStep(m, s)
	m = stripStep(stripStep(m, taken(s, 0)), key("enter"))
	if got := answers(a); len(got) != 0 {
		t.Errorf("answered %v", got)
	}
}

// Answered in another window with a box open, the box closes: a u after it is
// more of what the user was typing, not the undo.
func TestStripTakesNoUndoOutOfAWord(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = press(t, resize(m, 140, 30), "t", "y", "o")
	m = stripStep(m, held(s, 0, c.now.Add(UndoWindow)))
	m = stripStep(m, key("u"))
	if _, ok := lastOf(a, "strip-undo"); ok {
		t.Errorf("took it back:\n%s", view(m))
	}
	c.now = c.now.Add(time.Second)
	stripStep(m, key("u"))
	if _, ok := lastOf(a, "strip-undo"); !ok {
		t.Error("u does nothing after a pause")
	}
}

// takenIn is what the user did in a place that takes a decision away: the last thing
// it sent to serve.
func takenIn(t *testing.T, a *acts) Action {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, x := range slices.Backward(a.got) {
		if x.TakesAway() {
			return x
		}
	}
	t.Fatalf("nothing answered: %+v", a.got)
	return Action{}
}

// did is s with what x did, as serve says it to every pane: held to be taken
// back, or gone at once from the pane beside the session.
func did(s Snapshot, x Action, now time.Time) Snapshot {
	key := pendingKey(x.Folder, x.ID)
	i := slices.IndexFunc(s.Decisions, func(d Decision) bool { return tabKey(d) == key })
	if x.Do == "choose" {
		s.Decisions = slices.Clone(s.Decisions)
		s.Decisions[i].State = "sent"
	} else {
		s = held(s, i, now.Add(UndoWindow))
		if x.Do == "withdraw" {
			s.StripHolds[0].Kind = "withdraw"
		}
	}
	s.Did = map[string]Done{key: {At: now}}
	return s
}

// everyPlace is each place the user can answer from, as its own program: what it sends
// once the user has answered the first decision there.
var everyPlace = []struct {
	name   string
	answer func(t *testing.T, c *ticks) Action
}{
	{"the strip", func(t *testing.T, c *ticks) Action {
		m, a := stripModel(t, threeWaiting(t))
		stripStep(resize(m, 140, 30), key("enter"))
		return takenIn(t, a)
	}},
	{"the pane", func(t *testing.T, c *ticks) Action {
		a := &acts{}
		press(t, opened(t, a, 40, reviewSnapshot(), "d1"), "1", "1", "enter")
		return takenIn(t, a)
	}},
	{"the Dashboard", func(t *testing.T, c *ticks) Action {
		s := shopAt(t, [2]int{200, 50}, "t1", shop())
		return s.answerOpen(c, "enter")
	}},
	{"Waiting", func(t *testing.T, c *ticks) Action {
		s := shopAt(t, [2]int{200, 50}, "t1", shop())
		s.press("g")
		return s.answerOpen(c, "enter")
	}},
	{"the big picture", func(t *testing.T, c *ticks) Action {
		s := shopAt(t, [2]int{200, 50}, "t1", shop())
		s.press("g", "g")
		return s.answerOpen(c, "enter")
	}},
	{"a box in the popup", func(t *testing.T, c *ticks) Action {
		s := shopAt(t, [2]int{200, 50}, "t1", shop())
		s.press("g")
		x := s.answerOpen(c, "x", "o", "l", "d", "enter")
		if x.Do != "withdraw" {
			t.Fatalf("sent %+v", x)
		}
		return x
	}},
}

// answerOpen opens the row or card the keys are on, and presses keys there.
func (s *shopRig) answerOpen(c *ticks, keys ...string) Action {
	s.t.Helper()
	s.press("enter")
	c.now = c.now.Add(time.Second) // or the next enter is the first pressed twice
	s.press(keys...)
	if s.tab().view == viewBoard {
		return takenIn(s.t, s.board)
	}
	return takenIn(s.t, s.waiting)
}

// Wherever the user answers, it was the user: back in the strip the next key counts at once,
// and InOut is given nothing to hold their typing for.
func TestStripTakesKeysAtOnceAfterAnAnswerGivenAnywhere(t *testing.T) {
	for _, p := range everyPlace {
		t.Run(p.name, func(t *testing.T) {
			for _, left := range []int{1, 0} {
				c := tickClock(t)
				x := p.answer(t, c)
				s := threeWaiting(t)
				s.Decisions = s.Decisions[:1+left]
				s.Decisions[0].Folder, s.Decisions[0].ID = x.Folder, x.ID
				m, a := stripModel(t, s)
				m = stripStep(resize(m, 140, 30), did(s, x, c.now))
				if left > 0 {
					stripStep(m, key("enter"))
					if got := strings.Join(answers(a), " "); got != "d2" {
						t.Errorf("%d left: answered %q:\n%s", left, got, view(m))
					}
				} else {
					c.now = c.now.Add(UndoWindow)
					gone := did(s, x, c.now.Add(-UndoWindow))
					gone.StripHolds = nil
					gone.Decisions[0].State, gone.Decisions[0].Holding = "sent", false
					stripStep(m, gone)
					if _, ok := lastOf(a, "dock-leave"); !ok {
						t.Error("the keys weren't given back")
					}
				}
				for _, y := range a.got {
					if y.Reason != "" {
						t.Errorf("%d left: %s says why: %q", left, y.Do, y.Reason)
					}
				}
			}
		})
	}
}

// The other way round: answered in the strip, the tab's three views go on at
// once too.
func TestTheTabTakesKeysAtOnceAfterAnAnswerGivenInTheStrip(t *testing.T) {
	for views, name := range []string{"the Dashboard", "Waiting", "the big picture"} {
		c := tickClock(t)
		s := shopAt(t, [2]int{200, 50}, "t1", shop())
		for range views {
			s.press("g")
		}
		s.did = map[string]Done{bakery + "/d5": {At: c.now}}
		s.hold("", "d5")
		s.press("enter")
		p := s.tab().waiting.panel
		if s.tab().view == viewBoard {
			p = s.tab().board.panel
		}
		if p == nil || p.ID == "d5" {
			t.Errorf("%s: enter did nothing:\n%s", name, view(s.m))
		}
	}
}

// What the user did a while ago with one that has waited again since is no reason.
func TestStripWaitsWhenWhatAWasDoingIsLongAgo(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	gone := taken(s, 0)
	gone.Did = map[string]Done{tabKey(s.Decisions[0]): {At: c.now.Add(-ownFor)}}
	stripStep(stripStep(resize(m, 140, 30), gone), key("enter"))
	if got := answers(a); len(got) != 0 {
		t.Errorf("answered %v", got)
	}
}

// ctrl+shift+d straight after one went by itself is no look at the next.
func TestStripStillWaitsAsAStepsIn(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = resize(stripStep(m, tea.BlurMsg{}), 140, 30)
	s = taken(s, 0)
	m = stripStep(m, s)
	s.View = "open"
	m = stripStep(stripStep(stripStep(m, s), tea.FocusMsg{}), key("enter"))
	if got := answers(a); len(got) != 0 || !strings.Contains(view(m), "own call. Pause") {
		t.Errorf("answered %v:\n%s", got, view(m))
	}
	c.now = c.now.Add(time.Second)
	stripStep(m, key("enter"))
	if got := strings.Join(answers(a), " "); got != "d2" {
		t.Errorf("after a pause: %q", got)
	}
}

// Back on the first of two on their way, its going puts the user on the other, which
// takes no answer either, so nothing waits and nothing typed after is held.
func TestStripDoesntWaitBetweenTwoOnTheirWay(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	s.Decisions = s.Decisions[:2]
	both := held(held(s, 0, c.now.Add(UndoWindow)), 1, c.now.Add(UndoWindow+500*time.Millisecond))
	m, a := stripModel(t, both)
	m = press(t, resize(m, 140, 30), "h")
	if d, _ := m.(Model).under(); d.ID != "d1" {
		t.Fatalf("on %q", d.ID)
	}
	c.now = c.now.Add(UndoWindow)
	one := both
	one.Decisions = slices.Clone(both.Decisions)
	one.Decisions[0].State, one.Decisions[0].Holding = "sent", false
	one.StripHolds = both.StripHolds[:1]
	if m = stripStep(m, one); m.(Model).unseen.waits() {
		t.Errorf("held: %q", m.(Model).unseen.text)
	}
	c.now = c.now.Add(500 * time.Millisecond)
	none := one
	none.Decisions = slices.Clone(one.Decisions)
	none.Decisions[1].State, none.Decisions[1].Holding = "sent", false
	none.StripHolds = nil
	stripStep(m, none)
	if act, ok := lastOf(a, "dock-leave"); !ok || act.Reason != "" {
		t.Errorf("sent %v, why %q", ok, act.Reason)
	}
}

// Saved in the pane and not sent, it's in the strip still, so its going from
// there by itself is news. Its going because the user sent it isn't.
func TestStripWaitsWhenASavedAnswerGoesUnsent(t *testing.T) {
	for _, sent := range []bool{false, true} {
		c := tickClock(t)
		s := threeWaiting(t)
		s.Decisions[0].State, s.Decisions[0].Answer = "ready", &Answer{Option: flowInt(1)}
		s.Did = map[string]Done{tabKey(s.Decisions[0]): {At: c.now, Saved: true}}
		m, a := stripModel(t, s)
		m = press(t, resize(m, 140, 30), "h") // it rests on one that waits
		if d, _ := m.(Model).under(); d.ID != "d1" {
			t.Fatalf("on %q", d.ID)
		}
		gone := s
		gone.Decisions = slices.Clone(s.Decisions)
		gone.Decisions[0].State = "superseded"
		if sent {
			gone.Decisions[0].State = "sent"
			gone.Did = map[string]Done{tabKey(s.Decisions[0]): {At: c.now}}
		}
		m = stripStep(stripStep(m, gone), key("enter"))
		if got := answers(a); (len(got) == 1) != sent || !sent && !strings.Contains(view(m), "d1 was replaced by another decision.") {
			t.Errorf("sent %v: answered %v", sent, got)
		}
	}
}

// Stepping in where a jump left the strip on a later one goes back to the first,
// and nothing has gone, so nothing waits.
func TestStripDoesntWaitAsAStepsInAfterAJump(t *testing.T) {
	tickClock(t)
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = resize(stripStep(m, tea.BlurMsg{}), 140, 30)
	to := s
	to.View = "decision:" + tabKey(s.Decisions[2])
	m = stripStep(m, to)
	if d, _ := m.(Model).under(); d.ID != "d3" {
		t.Fatalf("on %q", d.ID)
	}
	s.View = "open"
	m = stripStep(stripStep(stripStep(m, s), tea.FocusMsg{}), key("enter"))
	if got := answers(a); len(got) != 1 {
		t.Errorf("answered %v:\n%s", got, view(m))
	}
}

// Serve refusing to overrule a call leaves it Claude's, so its going later is
// news to the pane it was tried in too.
func TestARefusedOverruleIsNotTheirDoing(t *testing.T) {
	tickClock(t)
	d := mk()
	d.State, d.Section, d.DecidedBy = "sent", "claudes-call", "claude"
	own := ownNow(d.Folder, d.ID)
	calls := decisionsOf([]Call{{Decision: d}})
	if !own.refused("", "Couldn't overrule "+d.ID+".", calls) {
		t.Error("still counts as done")
	}
	if own.refused("", "", calls) {
		t.Error("refused with nothing said")
	}
	d.AgreedAt = "2026-12-31T10:00:00Z"
	if own.refused("", "Agreed with "+d.ID+".", []Decision{d}) {
		t.Error("agreed, and counted as refused")
	}
}

// And in the views: with the refused one gone by itself, a doesn't agree with
// the call that takes its place.
func TestTheCallsWaitWhenOneNotAgreedWithGoes(t *testing.T) {
	tickClock(t)
	s := capsSnap(t, 1, 2)
	s.Decisions = s.Decisions[:1] // the calls are another session's
	m, a := stripModel(t, s)
	m = press(t, resize(m, 140, 30), "C", "a")
	if x, _ := lastOf(a, "agree"); x.ID != "d81" {
		t.Fatalf("agreed with %q", x.ID)
	}
	s.Notice = "Couldn't agree: d81 can't be read."
	m = stripStep(m, s)
	s.Calls = s.Calls[1:]
	stripStep(stripStep(m, s), key("a"))
	if x, _ := lastOf(a, "agree"); x.ID != "d81" {
		t.Errorf("then with %q", x.ID)
	}

	s = capsSnap(t, 0, 2)
	list := func(calls []Call, notice string) Snapshot {
		return Snapshot{Notice: notice, Overlay: &Overlay{Calls: calls}}
	}
	o := NewOverlay(Config{Act: a.act})
	o = ovSend(t, o, list(s.Calls, "")).(OverlayModel)
	o.ring, o.own = callStop(s.Calls[0].Decision), ownNow(s.Calls[0].Folder, s.Calls[0].ID)
	o = ovSend(t, o, list(s.Calls, "Couldn't overrule.")).(OverlayModel)
	if d, on := o.ringed(); !on || d.ID != "d81" {
		t.Fatalf("on %q", d.ID)
	}
	if o = ovSend(t, o, list(s.Calls[1:], "Couldn't overrule.")).(OverlayModel); !o.unseen.waits() {
		t.Error("the tab's list doesn't wait")
	}
}

// The only one goes while its box is open. What the user goes on typing is more of a
// sentence: answered elsewhere, none of it takes the answer back; gone for good,
// the keys go to InOut with the reason.
func TestStripStopsTypingAsItsOnlyOneGoes(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	s.Decisions = s.Decisions[:1]
	m, a := stripModel(t, s)
	m = press(t, resize(m, 140, 30), "t", "h", "m")
	m = stripStep(m, held(s, 0, c.now.Add(UndoWindow)))
	for _, k := range []string{"u", "u", "D"} {
		m = stripStep(m, key(k))
	}
	if _, ok := lastOf(a, "strip-undo"); ok || !strings.Contains(view(m), "d1 was answered in another window. Pause before you press anything else.") {
		t.Errorf("taken back %v:\n%s", ok, view(m))
	}
	c.now = c.now.Add(time.Second)
	stripStep(m, key("u"))
	if _, ok := lastOf(a, "strip-undo"); !ok {
		t.Error("u does nothing after a pause")
	}

	m, a = stripModel(t, s)
	m = press(t, resize(m, 140, 30), "t", "h", "m")
	m = stripStep(m, taken(s, 0))
	if act, ok := lastOf(a, "dock-leave"); !ok || act.Reason != "d1 was taken as the session's own call" {
		t.Errorf("sent %v, why %q", ok, act.Reason)
	}
	// Until InOut has the keys, what comes here does nothing.
	if m = stripStep(m, key("S")); m.(Model).onStripList() {
		t.Error("S opened the list out of a word")
	}
}

// In the session's list, a new one on top doesn't take the row the user is on.
func TestTheSessionsListKeepsItsRow(t *testing.T) {
	tickClock(t)
	later := threeWaiting(t)
	s := later
	s.Decisions = s.Decisions[:2]
	m, _ := stripModel(t, s)
	m = press(t, resize(m, 140, 30), "S")
	was := m.(Model).listRing()
	m = stripStep(m, later)
	if first := tabKey(m.(Model).listed()[0]); first == was {
		t.Fatal("the new one isn't on top")
	}
	if got := m.(Model).listRing(); got != was {
		t.Errorf("on %q, was on %q", got, was)
	}
	// Away from it, the keys come back to what waits.
	m = stripStep(stripStep(m, tea.BlurMsg{}), later)
	if ring := m.(Model).all.ring; ring != "" {
		t.Errorf("still on %q", ring)
	}
}

// Once the wait is over the notice says what happened, and asks for no pause.
func TestTheNoticeStopsAskingForAPause(t *testing.T) {
	c := tickClock(t)
	s := threeWaiting(t)
	m, _ := stripModel(t, s)
	m = stripStep(resize(m, 140, 30), taken(s, 0))
	shop := shopAt(t, [2]int{200, 50}, "t1", shop())
	shop.files(func(d *DashDecision) {
		if d.ID == "d5" {
			d.State, d.WithdrawnBy = "withdrawn", "claude"
		}
	})
	for _, over := range []bool{false, true} {
		if over {
			c.now = c.now.Add(time.Second)
		}
		m = stripStep(m, unseenOver{})
		shop.m, _ = shop.m.Update(unseenOver{})
		for name, x := range map[string]struct{ v, why string }{
			"strip":     {view(m), "d1 was taken as the session's own call."},
			"Dashboard": {view(shop.m), "d5 was withdrawn."},
		} {
			if !strings.Contains(x.v, x.why) || strings.Contains(x.v, "Pause before") == over {
				t.Errorf("%s, over %v:\n%s", name, over, x.v)
			}
		}
	}
}

// unseenOver is asked for at each wait, and again as a key makes it longer.
func TestAWaitSaysWhenItsOver(t *testing.T) {
	c := tickClock(t)
	var waits []time.Duration
	tick := later
	later = func(d time.Duration, f func(time.Time) tea.Msg) tea.Cmd {
		if _, ok := f(c.now).(unseenOver); ok {
			waits = append(waits, d)
		}
		return tick(d, f)
	}
	s := threeWaiting(t)
	m, _ := stripModel(t, s)
	m = stripStep(resize(m, 140, 30), taken(s, 0))
	c.now = c.now.Add(time.Second / 2)
	stripStep(m, key("enter"))
	shop := shopAt(t, [2]int{200, 50}, "t1", shop())
	shop.files(func(d *DashDecision) {
		if d.ID == "d5" {
			d.State, d.WithdrawnBy = "withdrawn", "claude"
		}
	})
	if want := []time.Duration{lookFirst, lookFirst, lookFirst}; !slices.Equal(waits, want) {
		t.Errorf("%v, want %v", waits, want)
	}
}

// Serve says what became of one that has left the list.
func TestTheTabSaysWhyOneWent(t *testing.T) {
	for want, change := range map[string]func(*Decision){
		"d1 was withdrawn.":                    func(d *Decision) { d.State = "withdrawn" },
		"d1 was replaced by another decision.": func(d *Decision) { d.State = "superseded" },
		"d1 was put aside.":                    func(d *Decision) { d.State = "parked" },
		"d1 was answered.":                     func(d *Decision) { d.State, d.Answer = "sent", &Answer{} },
	} {
		tickClock(t)
		s := panelSnap()
		m, _ := inPanel(t, s)
		d := s.Overlay.Groups[0].Decisions[0]
		change(&d)
		if v := view(ovSend(t, m, Snapshot{Overlay: &Overlay{Gone: []Decision{d}}})); !strings.Contains(v, want) {
			t.Errorf("want %q:\n%s", want, v)
		}
	}
}
