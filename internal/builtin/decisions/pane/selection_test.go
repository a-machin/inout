package pane

import (
	"testing"
)

// The strip's selection is a decision, not a place in the row.

func twoTabs() Snapshot {
	s := snapshot()
	counter = 400
	s.Decisions = []Decision{
		mk(func(d *Decision) { d.Title, d.Folder, d.Session = "First", "/f", s.Session }),
		mk(func(d *Decision) { d.Title, d.Folder, d.Session = "Second", "/f", s.Session }),
	}
	return s
}

// blocked is s with a blocked decision arrived, which sorts first.
func blocked(s Snapshot) Snapshot {
	d := s.Decisions[0]
	d.ID, d.Title, d.Waiting, d.Number = "d999", "Urgent", "blocked", 999
	s.Decisions = append([]Decision{d}, s.Decisions...)
	return s
}

func shown(t *testing.T, got any, want string) {
	t.Helper()
	m := got.(Model)
	if m.screen != screenDecision || m.dv.dec.Title != want {
		t.Fatalf("screen %d shows %q, want %q", m.screen, m.dv.dec.Title, want)
	}
}

func TestStripKeepsItsDecisionWhenTheListChanges(t *testing.T) {
	s := twoTabs()
	m, _ := stripModel(t, s)
	m = stripStep(m, key("l"))
	shown(t, m, "Second")
	m = stripStep(m, blocked(s))
	shown(t, m, "Second")
	m = stripStep(m, key("h"))
	shown(t, m, "First")
}

func TestStripKeepsAnOpenBoxWhenADecisionArrives(t *testing.T) {
	s := twoTabs()
	m, _ := stripModel(t, s)
	m = press(t, m, "t", "a", "b")
	m = stripStep(m, blocked(s))
	m = press(t, m, "c")
	shown(t, m, "First")
	nm := m.(Model)
	k, ok := nm.activeField()
	if !ok || nm.openField(k).text() != "abc" {
		t.Fatalf("the box lost what was typed (%v)", ok)
	}
}

// The open one going while the user types puts no other under the keys.
func TestStripPutsNothingElseUnderAnOpenBox(t *testing.T) {
	s := twoTabs()
	m, a := stripModel(t, s)
	m = press(t, m, "t", "a")
	gone := s
	gone.Decisions = s.Decisions[1:]
	m = stripStep(m, gone)
	m = press(t, m, "l", "1")
	shown(t, m, "First")
	nm := m.(Model)
	if k, ok := nm.activeField(); !ok || nm.openField(k).text() != "al1" {
		t.Fatalf("typed keys ran as commands: %+v", a.got)
	}
	m = press(t, m, "esc")
	shown(t, m, "Second")
}

func TestStripStaysOnClaudesCalls(t *testing.T) {
	s := twoTabs()
	s.Decisions = s.Decisions[:1]
	c := od("d90", "Cache it", state("sent"))
	c.Session = s.Session
	s.Calls = []Call{{Decision: c}}
	m, _ := stripModel(t, s)
	m = stripStep(m, key("C"))
	if m.(Model).screen != screenCalls {
		t.Fatal("not on the calls")
	}
	m = stripStep(m, blocked(s))
	if m.(Model).screen != screenCalls {
		t.Fatal("a new decision took the calls' place")
	}
}

// Sent again after an undo, a saved answer keeps its condition.
func TestStripEnterKeepsASavedCondition(t *testing.T) {
	s := twoTabs()
	one := 1
	for i := range s.Decisions {
		s.Decisions[i].State = "ready"
		s.Decisions[i].Answer = &Answer{Option: &one, Condition: "on Fridays"}
	}
	m, a := stripModel(t, s)
	m = press(t, m, "c")
	nm := m.(Model)
	if k, ok := nm.activeField(); !ok || nm.openField(k).text() != "on Fridays" {
		t.Fatalf("c didn't start on the saved condition:\n%s", view(m))
	}
	m = press(t, m, "esc")
	stripStep(m, key("enter"))
	got := answersSent(a)
	if len(got) == 0 || got[0].Do != "strip-answer" || got[0].Option != 1 || got[0].Condition != "on Fridays" {
		t.Errorf("sent %+v", got)
	}
}
