package pane

import (
	"strings"
	"testing"
	"time"
)

func TestDockedEscOnListUnfocuses(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m, _ = m.Update(reviewSnapshot())
	before := view(m)
	m = press(t, m, "esc")
	eq(t, "acts", a.got, []Action{{Do: "unfocus"}})
	eq(t, "screen", view(m), before)
}

func TestDockedEscOnDecisionUnfocuses(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	before := view(m)
	m = press(t, m, "esc")
	eq(t, "acts", a.got, []Action{{Do: "unfocus"}})
	eq(t, "screen", view(m), before)
	eq(t, "still a decision", m.(Model).screen, screenDecision)
}

func TestDockedEscInAnswerBoxKeepsIt(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "c")
	m = typeKeys(t, m, "abc")
	m = press(t, m, "esc")
	eq(t, "acts", a.got, []Action(nil))
	if m.(Model).dv.box != nil || !strings.Contains(view(m), "Your draft: abc") && !strings.Contains(view(m), "abc") {
		t.Errorf("first esc:\n%s", view(m))
	}
	press(t, m, "esc")
	eq(t, "acts", a.got, []Action{{Do: "unfocus"}})
}

func TestDockedEscInAskBoxKeepsIt(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "t")
	m = typeKeys(t, m, "abc")
	m = press(t, m, "esc")
	eq(t, "acts", a.got, []Action(nil))
	if isAskKey(m.(Model).dv.ring) || !strings.Contains(view(m), "abc") {
		t.Errorf("first esc:\n%s", view(m))
	}
	press(t, m, "esc")
	eq(t, "acts", a.got, []Action{{Do: "unfocus"}})
}

func TestDockedEscInOverruleBoxKeepsIt(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m, _ = m.Update(callsSnapshot(time.Now()))
	m = press(t, m, "C", "e")
	m = typeKeys(t, m, "abc")
	n := len(a.got)
	m = press(t, m, "esc")
	eq(t, "first esc", len(a.got[n:]), 0)
	eq(t, "box closed", m.(Model).overruling == nil, true)
	m = press(t, m, "e")
	if !strings.Contains(view(m), "abc") {
		t.Errorf("the draft went:\n%s", view(m))
	}
	press(t, m, "esc", "esc")
	eq(t, "acts", a.got[n:], []Action{{Do: "unfocus"}})
}

func TestDockedEmptyEnterClosesTheBox(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "1", "c")
	m = press(t, m, "enter")
	eq(t, "box closed", m.(Model).dv.box == nil, true)
	eq(t, "option highlighted", m.(Model).dv.highlight, 1)
	eq(t, "nothing sent", a.got, []Action(nil))
	// The ask box closes the same way.
	m = press(t, m, "t", " ", "enter")
	eq(t, "ask closed", isAskKey(m.(Model).dv.ring), false)
	eq(t, "still nothing", len(a.got), 0)
}

func TestDockedBoxHintReadsEscBackToYourTab(t *testing.T) {
	m := opened(t, &acts{}, 40, reviewSnapshot(), "d1")
	m = press(t, m, "c")
	if v := view(m); !strings.Contains(v, "esc leaves the box") || !strings.Contains(v, "enter on empty closes") {
		t.Errorf("hint:\n%s", v)
	}
}

func TestDockedEmptyEnterClosesTheOverruleBox(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m, _ = m.Update(callsSnapshot(time.Now()))
	m = press(t, m, "C", "e")
	if v := view(m); !strings.Contains(v, "esc leaves the box") || !strings.Contains(v, "enter on empty closes") {
		t.Errorf("hint:\n%s", v)
	}
	n := len(a.got)
	m = press(t, m, " ", "enter")
	eq(t, "closed", m.(Model).overruling == nil, true)
	eq(t, "no act", len(a.got), n)
}

func TestDockedEscBeforeSnapshotUnfocuses(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	press(t, m, "esc")
	eq(t, "acts", a.got, []Action{{Do: "unfocus"}})
}
