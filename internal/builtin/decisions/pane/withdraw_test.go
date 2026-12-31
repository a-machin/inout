package pane

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func task(d *Decision) {
	d.Kind, d.IsTask, d.Recommendation = "go-ahead", true, nil
	d.Options = []Option{{ID: 1, Label: "Done"}, {ID: 2, Label: "Can't do it"}}
}

// x takes off a task as it does any other kind, with a reason, in both places.
func TestXWithAReason(t *testing.T) {
	for name, kind := range map[string]func(*Decision){"a task": task, "a choice": func(*Decision) {}, "a question": func(d *Decision) { d.Kind, d.Options, d.Recommendation = "question", nil, nil }} {
		dir := t.TempDir()
		s := panelSnap(kind, func(d *Decision) { d.Session, d.Folder = "A", dir })
		d := s.Overlay.Groups[0].Decisions[0]
		want := Action{Do: "withdraw", Folder: dir, ID: "d1", Reason: "did it"}

		m, a := inPanel(t, s)
		m, _ = ovPress(t, m, "x")
		m = typeText(t, m, "did it")
		ovPress(t, m, "enter")
		if got := lastAct(t, a); !reflect.DeepEqual(got, want) {
			t.Errorf("%s in the float: %+v", name, got)
		}

		n, b := stripModel(t, Snapshot{Tab: s.Overlay.Groups[0].Tab, Session: "A", Decisions: []Decision{d}})
		n = press(t, n, "x")
		if !strings.Contains(view(n), withdrawPrompt) {
			t.Fatalf("%s: the strip doesn't ask why:\n%s", name, view(n))
		}
		if back := press(t, n, "n", "esc"); back.(Model).dv.box != nil || strings.Contains(view(back), withdrawPrompt) {
			t.Errorf("%s: esc left the box", name)
		}
		if _, sent := lastOf(b, "withdraw"); sent {
			t.Errorf("%s: sent before enter", name)
		}
		n = typeKeys(t, n, "did it")
		stripStep(n, key("enter"))
		if got, _ := lastOf(b, "withdraw"); !reflect.DeepEqual(got, want) {
			t.Errorf("%s in the strip: %+v", name, got)
		}
	}
}

func TestXOnAnAnsweredOneInTheStrip(t *testing.T) {
	one := 1
	s := panelSnap(func(d *Decision) { d.Session, d.State, d.Answer = "A", "ready", &Answer{Option: &one} })
	m, a := stripModel(t, Snapshot{Tab: s.Overlay.Groups[0].Tab, Session: "A", Decisions: s.Overlay.Groups[0].Decisions})
	m = press(t, m, "x")
	if _, sent := lastOf(a, "withdraw"); sent || m.(Model).dv.box != nil || !strings.Contains(view(m), "answered already") {
		t.Errorf("sent %v\n%s", sent, view(m))
	}
}

func TestWithdrawnSaysWhoAndWhy(t *testing.T) {
	for want, d := range map[string]DashDecision{
		"Withdrawn by you: did it":  {WithdrawnBy: "person", WithdrawnReason: "did it"},
		"Withdrawn by you":          {WithdrawnBy: "person"},
		"Withdrawn by Claude: gone": {WithdrawnBy: "claude", WithdrawnReason: "gone"},
	} {
		d.State = "withdrawn"
		eq(t, "row", answerRows(d)[0].text, want)
	}
}

// x in the strip moves on to the next decision, as an answer does, and the one
// marked not needed can be gone back to and put back.
func TestXInTheStripMovesOn(t *testing.T) {
	s := threeWaiting(t)
	m, a := stripModel(t, s)
	m = resize(m, 140, 30)
	m = stripStep(press(t, m, "x"), key("enter"))
	if act, ok := lastOf(a, "withdraw"); !ok || act.ID != "d1" {
		t.Fatalf("sent %+v", a.got)
	}
	s.Decisions = append([]Decision(nil), s.Decisions...)
	s.Decisions[0].Holding = true
	s.StripHolds = []Hold{{ID: "h1", Kind: "withdraw", Session: s.Session, Decisions: []string{"d1"}, Keys: []string{tabKey(s.Decisions[0])}, Until: timeNow().Add(5 * time.Second)}}
	m = stripStep(m, s)
	if nm := m.(Model); nm.dv.dec.ID != "d2" || !strings.Contains(row0(m), "↺ d1 5s") {
		t.Fatalf("on %q: %q", nm.dv.dec.ID, row0(m))
	}
	m = press(t, m, "h")
	wantInOrder(t, view(m), "d1 Where it lives", "You: not needed")
	press(t, m, "u")
	if act, _ := lastOf(a, "strip-undo"); act.ID != "h1" {
		t.Errorf("u sent %+v", act)
	}
}
