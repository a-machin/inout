package pane

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Hard to undo and leaves machine need a pick of the person's own: Claude's
// recommendation is shown selected, and enter on it alone does nothing.

func answersSent(a *acts) []Action {
	var out []Action
	for _, x := range a.got {
		if x.Do == "choose" || x.Do == "condition" || x.Do == "answer-send" || x.Do == "strip-answer" {
			out = append(out, x)
		}
	}
	return out
}

func guardedSnap(kind, imp string) Snapshot {
	s := snapshot()
	counter = 300
	s.Decisions = []Decision{mk(func(d *Decision) {
		d.Kind, d.Impact, d.Folder, d.Session = kind, imp, "/f", s.Session
		d.Options = []Option{{ID: 1, Label: "Delete it"}, {ID: 2, Label: "Keep it"}}
		d.Recommendation = &Recommendation{Option: 1, Reason: "unused"}
	})}
	return s
}

func TestStripEnterNeedsAPick(t *testing.T) {
	for _, imp := range []string{"hard-to-undo", "leaves-machine"} {
		for _, kind := range []string{"go-ahead", "choice"} {
			m, a := stripModel(t, guardedSnap(kind, imp))
			m = resize(m, 100, 30)
			m = press(t, m, "enter", "enter")
			if got := answersSent(a); len(got) != 0 || m.(Model).dv.box != nil {
				t.Fatalf("%s %s: enter alone answered: %+v\n%s", kind, imp, got, view(m))
			}
			v := view(m)
			if !strings.Contains(v, "› 1 Delete it") || !strings.Contains(v, recommended) || !strings.Contains(v, "press 1 to pick") {
				t.Fatalf("%s %s: the recommendation isn't shown selected with how to pick:\n%s", kind, imp, v)
			}
			m = press(t, m, "1")
			if strings.Contains(view(m), "to pick") {
				t.Errorf("%s %s: still asks for a pick:\n%s", kind, imp, view(m))
			}
			m = stripStep(m, key("enter"))
			if len(answersSent(a)) == 0 {
				t.Errorf("%s %s: a picked option wasn't sent: %+v", kind, imp, a.got)
			}
		}
	}
}

func TestStripMovingOrClickingIsAPick(t *testing.T) {
	for name, pick := range map[string]func(tea.Model) tea.Model{
		"j k": func(m tea.Model) tea.Model { return press(t, m, "j", "k") },
		"click": func(m tea.Model) tea.Model {
			y := indexOf(strings.Split(view(m), "\n"), func(l string) bool { return strings.Contains(l, "1 Delete it") })
			return stripStep(m, tea.MouseClickMsg{X: 6, Y: y, Button: tea.MouseLeft})
		},
	} {
		m, a := stripModel(t, guardedSnap("choice", "hard-to-undo"))
		m = pick(resize(m, 100, 30))
		m = stripStep(m, key("enter"))
		if len(answersSent(a)) == 0 {
			t.Errorf("%s: not sent:\n%s", name, view(m))
		}
	}
}

// A condition is added to an option, so it needs the pick too.
func TestStripConditionNeedsAPick(t *testing.T) {
	m, a := stripModel(t, guardedSnap("choice", "hard-to-undo"))
	m = press(t, m, "c", "x", "enter", "enter")
	if got := answersSent(a); len(got) != 0 {
		t.Fatalf("answered without a pick: %+v", got)
	}
	if b := m.(Model).dv.box; b != nil && b.kind == "condition" {
		t.Error("a condition box opened on an option nobody picked")
	}
}

// The docked pane's digit used to send when the ring was already there.
func TestPaneFirstDigitOnlyPicks(t *testing.T) {
	a := &acts{}
	m := New(Config{Act: a.act})
	d := guardedSnap("choice", "hard-to-undo").Decisions[0]
	m = m.openDecision(d)
	next, cmd := m.decisionKey("enter")
	run(cmd)
	next, cmd = next.(Model).decisionKey("1")
	run(cmd)
	if got := answersSent(a); len(got) != 0 {
		t.Fatalf("answered before a pick: %+v", got)
	}
	_, cmd = next.(Model).decisionKey("enter")
	run(cmd)
	if len(answersSent(a)) != 1 {
		t.Errorf("picked then enter sent %+v", answersSent(a))
	}
}

func TestOpenDecisionEnterNeedsAPick(t *testing.T) {
	for _, imp := range []string{"hard-to-undo", "leaves-machine"} {
		m, a := inPanel(t, panelSnap(impact(imp)))
		m, _ = ovPress(t, m, "enter", "c", "x", "enter", "enter")
		if got := answersSent(a); len(got) != 0 {
			t.Fatalf("%s: answered without a pick: %+v", imp, got)
		}
		m, _ = ovPress(t, m, "esc")
		if om := m.(OverlayModel); om.panel == nil {
			m, _ = ovPress(t, m, "enter")
		}
		if v := view(m); !strings.Contains(v, "› 2 Wait") || !strings.Contains(v, "press 2 to pick") {
			t.Fatalf("%s:\n%s", imp, v)
		}
		for _, h := range m.(OverlayModel).Hints() {
			if h.Label == "send" {
				t.Errorf("%s: the bar says enter sends before a pick", imp)
			}
		}
		_, _ = ovPress(t, m, "2", "enter")
		if len(answersSent(a)) != 1 {
			t.Errorf("%s: picked then enter sent %+v", imp, answersSent(a))
		}
	}
}

// From the list a number opens the decision with that option picked.
func TestListNumberIsAPick(t *testing.T) {
	m, a := overlay(t, 100, panelSnap(impact("hard-to-undo")))
	_, _ = ovPress(t, m, "2", "enter")
	if len(answersSent(a)) != 1 {
		t.Errorf("sent %+v", answersSent(a))
	}
}
