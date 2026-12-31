package tools

import (
	"reflect"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func make1(n int, over func(d *store.Decision)) *store.Decision {
	d := &store.Decision{
		Version:  1,
		ID:       "d" + string(rune('0'+n)),
		Number:   n,
		Section:  "needs-you",
		Kind:     "choice",
		Title:    "Decision",
		Scenario: "s",
		Options:  []store.Option{{ID: 1, Label: "One"}, {ID: 2, Label: "Two"}},
		State:    "open",
		Session:  "session-1",
	}
	if over != nil {
		over(d)
	}
	return d
}

func ready(answer int) func(d *store.Decision) {
	return func(d *store.Decision) {
		d.State = "ready"
		d.Answer = &store.Answer{Option: intp(answer), AnsweredAt: "t"}
	}
}

func TestOnlyReadyDependentsReopen(t *testing.T) {
	h := newHarness(t)
	changed := make1(1, ready(1))
	for _, d := range []*store.Decision{
		changed,
		make1(2, func(d *store.Decision) { d.DependsOn = []string{"d1"}; ready(2)(d); d.Section = "claudes-call" }),
		make1(3, func(d *store.Decision) { d.DependsOn = []string{"d1"} }),
		make1(4, func(d *store.Decision) { d.DependsOn = []string{"d1"}; d.State = "live" }),
		make1(5, func(d *store.Decision) { d.DependsOn = []string{"d1"}; d.State = "parked"; d.ParkedReason = "later" }),
		make1(6, func(d *store.Decision) { d.DependsOn = []string{"d1"}; ready(2)(d); d.State = "sent" }),
		make1(7, func(d *store.Decision) { d.DependsOn = []string{"d9"}; ready(2)(d) }),
	} {
		h.write(d)
	}
	var written []string
	r, err := reopenDependents(h.st, "session-1", changed, &store.Answer{Option: intp(2), AnsweredAt: "t"}, func(d *store.Decision) { written = append(written, d.ID) })
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r, Reopened{Reopened: []string{"d2"}, Sent: []string{"d6"}}) {
		t.Errorf("reopened %+v", r)
	}
	if !reflect.DeepEqual(written, []string{"d2"}) {
		t.Errorf("changed %v", written)
	}
	d2 := h.one("d2")
	eq(t, "d2 state", d2.State, "open")
	eq(t, "d2 section", d2.Section, "needs-you")
	if d2.Answer != nil {
		t.Errorf("d2 kept its answer")
	}
	if d2.ReopenedBy == nil || d2.ReopenedBy.ID != "d1" || d2.ReopenedBy.Was == nil || *d2.ReopenedBy.Was.Option != 2 || d2.ReopenedBy.At == "" {
		t.Errorf("d2 reopenedBy %+v", d2.ReopenedBy)
	}
	eq(t, "d3 state", h.one("d3").State, "open")
	if h.one("d3").ReopenedBy != nil {
		t.Errorf("d3 reopened")
	}
	eq(t, "d4", h.one("d4").State, "live")
	eq(t, "d5", h.one("d5").State, "parked")
	eq(t, "d6", h.one("d6").State, "sent")
	eq(t, "d7", h.one("d7").State, "ready")
}

func TestReopeningGoesOneLevelDeepOnly(t *testing.T) {
	h := newHarness(t)
	a := make1(1, ready(2))
	h.write(a)
	h.write(make1(2, func(d *store.Decision) { d.DependsOn = []string{"d1"}; ready(2)(d) }))
	h.write(make1(3, func(d *store.Decision) { d.DependsOn = []string{"d2"}; ready(2)(d) }))
	if _, err := reopenDependents(h.st, "session-1", a, nil, nil); err != nil {
		t.Fatal(err)
	}
	eq(t, "d2", h.one("d2").State, "open")
	eq(t, "d3", h.one("d3").State, "ready")
}

func TestReopeningLeavesAnotherSessionsDecisions(t *testing.T) {
	h := newHarness(t)
	a := make1(1, ready(2))
	h.write(a)
	h.write(make1(2, func(d *store.Decision) { d.DependsOn = []string{"d1"}; ready(2)(d); d.Session = "session-2" }))
	if _, err := reopenDependents(h.st, "session-1", a, nil, nil); err != nil {
		t.Fatal(err)
	}
	eq(t, "d2", h.one("d2").State, "ready")
}

func TestTheNoticeNamesWhatReopenedAndWhatWasAlreadySent(t *testing.T) {
	eq(t, "one", reopenNotice("d3", Reopened{Reopened: []string{"d5"}}), "d3 changed. Reopened d5.")
	eq(t, "two and sent", reopenNotice("d3", Reopened{Reopened: []string{"d5", "d6"}, Sent: []string{"d7"}}), "d3 changed. Reopened d5 and d6. d7 was already sent.")
	eq(t, "three", reopenNotice("d3", Reopened{Reopened: []string{"d5", "d6", "d8"}}), "d3 changed. Reopened d5, d6 and d8.")
	eq(t, "sent only", reopenNotice("d3", Reopened{Sent: []string{"d7", "d8"}}), "d3 changed. d7 and d8 were already sent.")
	eq(t, "nothing", reopenNotice("d3", Reopened{}), "")
}
