package tools

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/calls"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func TestOutcomeIsStored(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	h.answered("d1")
	before := h.one("d1")
	time.Sleep(5 * time.Millisecond)
	eq(t, "answer", h.ok("decisions_outcome", map[string]any{
		"id": "d1", "did": "Added the index", "commits": []string{"a1b2c3d"}, "files": []string{"db/schema.sql"},
	}), "Recorded what came of d1.")
	d := h.one("d1")
	if len(d.Outcomes) != 1 {
		t.Fatalf("outcomes %+v", d.Outcomes)
	}
	o := d.Outcomes[0]
	if o.At == "" || o.Did != "Added the index" || !reflect.DeepEqual(o.Commits, []string{"a1b2c3d"}) || !reflect.DeepEqual(o.Files, []string{"db/schema.sql"}) {
		t.Errorf("outcome %+v", o)
	}
	if d.UpdatedAt == before.UpdatedAt {
		t.Errorf("updatedAt did not move: %s", d.UpdatedAt)
	}
}

func TestOutcomeAddsNotReplaces(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	h.answered("d1")
	h.ok("decisions_outcome", map[string]any{"id": "d1", "did": "First", "commits": []string{"aaa"}})
	h.ok("decisions_outcome", map[string]any{"id": "d1", "did": "A fix", "commits": []string{"bbb"}})
	var dids []string
	for _, o := range h.one("d1").Outcomes {
		dids = append(dids, o.Did)
	}
	if !reflect.DeepEqual(dids, []string{"First", "A fix"}) {
		t.Errorf("outcomes %v", dids)
	}
}

func TestOutcomeNeedsDid(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	for _, did := range []any{"", "  \n", nil} {
		in := map[string]any{"id": "d1"}
		if did != nil {
			in["did"] = did
		}
		if got := h.denied("decisions_outcome", in); !strings.Contains(got, "did") {
			t.Errorf("refusal %q", got)
		}
	}
	if n := len(h.one("d1").Outcomes); n != 0 {
		t.Errorf("%d outcomes written", n)
	}
}

func TestOutcomeOnAnotherSessionsDecision(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	d := h.one("d1")
	d.Session = "other"
	h.write(d)
	before := h.one("d1")
	if got := h.denied("decisions_outcome", map[string]any{"id": "d1", "did": "x"}); !strings.Contains(got, "no such decision") {
		t.Errorf("refusal %q", got)
	}
	if !reflect.DeepEqual(h.one("d1"), before) || len(h.one("d1").Outcomes) != 0 {
		t.Errorf("the decision changed")
	}
}

func TestOutcomeTellsTheViews(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	h.answered("d1")
	h.changed = nil
	h.ok("decisions_outcome", map[string]any{"id": "d1", "did": "x"})
	if !reflect.DeepEqual(h.changed, []string{"d1"}) {
		t.Errorf("changed %v", h.changed)
	}
}

// answered is decision id as it is once the person's answer has been sent.
func (h *harness) answered(id string) {
	h.t.Helper()
	d := h.one(id)
	one := 1
	d.State, d.Answer = "sent", &store.Answer{Option: &one, AnsweredAt: now()}
	h.write(d)
}

func asCall(o map[string]any) map[string]any {
	o["section"] = "claudes-call"
	return o
}

// A check passed d1, but it still waits, as when the step changed meanwhile.
func TestOutcomeClosesACallTheCheckPassed(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", asCall(obj(t, goodJSON)))
	eq(t, "added as", h.one("d1").AddedAs, "claudes-call")
	for _, state := range []string{"open", "live"} {
		d := h.one("d1")
		d.State, d.Section, d.Impact, d.ImpactChecked, d.Checking = state, "needs-you", "changes-outcome", "changes-outcome", false
		d.DecidedBy, d.Answer, d.SentAt, d.Outcomes = "", nil, "", nil
		h.write(d)
		eq(t, "reply", h.ok("decisions_outcome", map[string]any{"id": "d1", "did": "Kept the text file", "commits": []string{"a1"}}),
			"Recorded what came of d1, and closed it as your call. The person can overrule it.")
		d = h.one("d1")
		if d.State != "sent" || d.Section != "claudes-call" || d.DecidedBy != "claude" || d.Answer == nil || *d.Answer.Option != 1 || d.Checking || d.SentAt == "" || len(d.Outcomes) != 1 {
			t.Errorf("%s: %+v", state, d)
		}
	}
	h.ok("decisions_outcome", map[string]any{"id": "d1", "did": "A fix"})
	if d := h.one("d1"); len(d.Outcomes) != 2 || d.DecidedBy != "claude" {
		t.Errorf("a second outcome: %+v", d)
	}
	if _, err := calls.Overrule(h.st, "d1", 2, "", "no"); err != nil {
		t.Errorf("the person can't overrule it: %v", err)
	}
}

func TestOutcomeOnACallWithNoRecommendation(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", asCall(obj(t, goodJSON)))
	d := h.one("d1")
	d.Recommendation, d.ImpactChecked = nil, d.Impact
	h.write(d)
	h.ok("decisions_outcome", map[string]any{"id": "d1", "did": "Kept it"})
	if d = h.one("d1"); d.Answer == nil || d.Answer.Text != "Kept it" || d.DecidedBy != "claude" {
		t.Errorf("%+v", d)
	}
}

func TestOutcomeOnThePersonsIsRefused(t *testing.T) {
	for name, change := range map[string]func(*store.Decision){
		"as added":            func(*store.Decision) {},
		"being asked about":   func(d *store.Decision) { d.State = "live" },
		"moved to Claude's":   func(d *store.Decision) { d.Section = "claudes-call" },
		"from before AddedAs": func(d *store.Decision) { d.AddedAs, d.ImpactRaisedFrom = "", "easy-to-undo" },
		"overruled, reopened": func(d *store.Decision) { d.AddedAs, d.Overruled = "claudes-call", true },
		"answered, reopened":  func(d *store.Decision) { d.AddedAs, d.ReopenedBy = "claudes-call", &store.ReopenedBy{ID: "d9"} },
		"a task":              func(d *store.Decision) { d.IsTask, d.Kind, d.Recommendation = true, "go-ahead", nil },
	} {
		h := newHarness(t)
		h.ok("decisions_add", obj(t, goodJSON))
		d := h.one("d1")
		change(d)
		h.write(d)
		before := h.one("d1")
		got := h.denied("decisions_outcome", map[string]any{"id": "d1", "did": "x"})
		if !strings.Contains(got, "Wait for their answer") || !strings.Contains(got, "withdraw") {
			t.Errorf("%s: %q", name, got)
		}
		if !reflect.DeepEqual(h.one("d1"), before) {
			t.Errorf("%s: it changed", name)
		}
	}
}

func TestOutcomeWhileCheckedForClarity(t *testing.T) {
	h := newHarness(t)
	h.withClarity = true
	h.ok("decisions_add", asCall(obj(t, goodJSON)))
	if got := h.denied("decisions_outcome", map[string]any{"id": "d1", "did": "x"}); !strings.Contains(got, "still being checked") {
		t.Errorf("%q", got)
	}
}

func TestWithdraw(t *testing.T) {
	for _, task := range []bool{false, true} {
		h := newHarness(t)
		h.ok("decisions_add", obj(t, goodJSON))
		d := h.one("d1")
		if d.IsTask = task; task {
			d.Kind, d.Recommendation = "go-ahead", nil
		}
		h.write(d)
		h.changed = nil
		eq(t, "reply", h.ok("decisions_update", map[string]any{"id": "d1", "withdraw": " The branch\n is gone "}), "Withdrew d1: The branch is gone. The person isn't asked about it any more.")
		d = h.one("d1")
		if d.State != "withdrawn" || d.WithdrawnBy != "claude" || d.WithdrawnReason != "The branch is gone" || !reflect.DeepEqual(h.changed, []string{"d1"}) {
			t.Errorf("task %v: %+v", task, d)
		}
		if got := h.ok("decisions_list", map[string]any{}); strings.Contains(got, "Where the config file lives") {
			t.Errorf("still listed: %s", got)
		}
		h.denied("decisions_update", map[string]any{"id": "d1", "withdraw": "again"})
	}
}

func TestWithdrawRefusals(t *testing.T) {
	for want, in := range map[string]map[string]any{
		"withdraw is the reason": {"withdraw": " "},
		"no other change":        {"withdraw": "gone", "blocks": "x"},
	} {
		h := newHarness(t)
		h.ok("decisions_add", obj(t, goodJSON))
		in["id"] = "d1"
		if got := h.denied("decisions_update", in); !strings.Contains(got, want) {
			t.Errorf("%q", got)
		}
	}
	for state, want := range map[string]string{"ready": "has answered", "parked": "parked"} {
		h := newHarness(t)
		h.ok("decisions_add", obj(t, goodJSON))
		d := h.one("d1")
		d.State = state
		h.write(d)
		if got := h.denied("decisions_update", map[string]any{"id": "d1", "withdraw": "gone"}); !strings.Contains(got, want) || h.one("d1").State != state {
			t.Errorf("%s: %q", state, got)
		}
	}
}

// Claude moving its own call to the person is asking them.
func TestOutcomeAfterClaudeHandsItOver(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", asCall(obj(t, goodJSON)))
	d := h.one("d1")
	d.State, d.DecidedBy, d.Answer, d.SentAt, d.Checking = "open", "", nil, "", false
	h.write(d)
	h.ok("decisions_update", map[string]any{"id": "d1", "section": "needs-you", "summary": "Yours to pick"})
	h.denied("decisions_outcome", map[string]any{"id": "d1", "did": "x"})
}

func TestACallWithNoOptionSaysWhatWasDone(t *testing.T) {
	d := &store.Decision{ID: "d1", Title: "T", DecidedBy: "claude", Answer: &store.Answer{Text: "Kept it"}}
	if got := callLine(store.Located{Repo: "r", Decision: d}, false); !strings.Contains(got, "Kept it") {
		t.Errorf("%q", got)
	}
}

// movedToThePerson is d1, added as Claude's call and moved to the person by the
// check, with impact.
func movedToThePerson(t *testing.T, impact string) *harness {
	h := newHarness(t)
	h.ok("decisions_add", asCall(obj(t, goodJSON)))
	d := h.one("d1")
	d.State, d.Section, d.Impact, d.ImpactRaisedFrom = "open", "needs-you", impact, "easy-to-undo"
	d.Checking, d.DecidedBy, d.Answer, d.SentAt = false, "", nil, ""
	h.write(d)
	return h
}

func TestOutcomeByImpactOnACallMovedToThePerson(t *testing.T) {
	did := map[string]any{"id": "d1", "did": "x"}
	for impact, recorded := range map[string]bool{"easy-to-undo": true, "changes-outcome": true, "hard-to-undo": false, "leaves-machine": false} {
		h := movedToThePerson(t, impact)
		if recorded {
			h.ok("decisions_outcome", did)
			eq(t, impact, h.one("d1").DecidedBy, "")
			continue
		}
		before := h.one("d1")
		if got := h.denied("decisions_outcome", did); !strings.Contains(got, "person's to answer") || !reflect.DeepEqual(h.one("d1"), before) {
			t.Errorf("%s: %q", impact, got)
		}
		h.ok("decisions_update", map[string]any{"id": "d1", "withdraw": "gone"})
	}
}

// decisions_update can't make it Claude's again first.
func TestAnUpdateDoesNotGetRoundTheOutcomeRefusal(t *testing.T) {
	did := map[string]any{"id": "d1", "did": "x"}
	for _, impact := range []string{"hard-to-undo", "leaves-machine"} {
		for _, section := range []string{"claudes-call", "already-decided"} {
			h := movedToThePerson(t, impact)
			h.denied("decisions_update", map[string]any{"id": "d1", "section": section, "summary": "s"})
			h.ok("decisions_update", map[string]any{"id": "d1", "impact": "easy-to-undo", "blocks": "b", "summary": "s"})
			eq(t, "impact", h.one("d1").Impact, impact)
			h.denied("decisions_outcome", did)
		}
	}
	// One added as the person's, whatever its impact, with addedAs or without.
	for _, addedAs := range []string{"needs-you", ""} {
		for _, section := range []string{"claudes-call", "already-decided"} {
			h := newHarness(t)
			h.ok("decisions_add", obj(t, goodJSON))
			d := h.one("d1")
			d.AddedAs = addedAs
			h.write(d)
			h.ok("decisions_update", map[string]any{"id": "d1", "section": section, "summary": "s"})
			h.denied("decisions_outcome", did)
		}
	}
	// Claude's own claim that it's easy to undo, before the check has run.
	h := movedToThePerson(t, "easy-to-undo")
	d := h.one("d1")
	d.Checking = true
	h.write(d)
	if got := h.denied("decisions_outcome", did); !strings.Contains(got, "still being checked") {
		t.Errorf("%q", got)
	}
	h.ok("decisions_update", map[string]any{"id": "d1", "blocks": "b", "summary": "s"})
	h.denied("decisions_outcome", did)
}

func TestOutcomeOnAHighImpactCallNeverMoved(t *testing.T) {
	h := movedToThePerson(t, "leaves-machine")
	d := h.one("d1")
	d.Section, d.ImpactRaisedFrom = "claudes-call", ""
	h.write(d)
	if got := h.denied("decisions_outcome", map[string]any{"id": "d1", "did": "x"}); !strings.Contains(got, "section needs-you") {
		t.Errorf("%q", got)
	}
}

// No check has passed d1's impact: it failed, found it higher, or never ran.
// Claude having done it doesn't make it Claude's to settle.
func TestOutcomeOnACallNoCheckPassedLeavesItWithThePerson(t *testing.T) {
	for name, change := range map[string]func(*store.Decision){
		"the check failed": func(d *store.Decision) { d.Impact, d.Section = "easy-to-undo", "needs-you" },
		"it was raised": func(d *store.Decision) {
			d.Impact, d.ImpactRaisedFrom, d.Section = "changes-outcome", "easy-to-undo", "needs-you"
		},
		"never checked":              func(d *store.Decision) {},
		"never checked, being asked": func(d *store.Decision) { d.State = "live" },
		"from before AddedAs":        func(d *store.Decision) { d.AddedAs = "" },
		"passed for a lower one":     func(d *store.Decision) { d.ImpactChecked = "easy-to-undo" },
	} {
		h := newHarness(t)
		h.ok("decisions_add", asCall(obj(t, goodJSON)))
		d := h.one("d1")
		d.State, d.Section, d.Checking = "open", "claudes-call", false
		change(d)
		h.write(d)
		state := d.State
		// A second one later is recorded too, and settles it no more than the first.
		for n, did := range []string{"Kept the text file", "A fix"} {
			eq(t, name, h.ok("decisions_outcome", map[string]any{"id": "d1", "did": did}),
				"Recorded what came of d1. No check has passed the impact you gave it, so it isn't closed as your call and waits for the person.")
			d = h.one("d1")
			if d.State != state || d.Section != "needs-you" || d.DecidedBy != "" || d.Answer != nil || d.SentAt != "" || len(d.Outcomes) != n+1 {
				t.Errorf("%s: %+v", name, d)
			}
		}
	}
}

// What a check passed is what it read: a new option or another pick undoes it.
func TestAnUpdateOfWhatItWouldDoUndoesThePassedCheck(t *testing.T) {
	for name, in := range map[string]map[string]any{
		"another pick": {"recommendation": map[string]any{"option": 2, "reason": "r"}},
		"an option":    {"addOptions": []any{map[string]any{"label": "Neither", "changes": "I leave it out"}}},
		"":             {"blocks": "b"},
	} {
		h := newHarness(t)
		h.ok("decisions_add", asCall(obj(t, goodJSON)))
		d := h.one("d1")
		d.State, d.Checking, d.ImpactChecked = "open", false, d.Impact
		h.write(d)
		in["id"], in["summary"] = "d1", "s"
		h.ok("decisions_update", in)
		h.ok("decisions_outcome", map[string]any{"id": "d1", "did": "x"})
		if got := h.one("d1").DecidedBy; (got == "claude") != (name == "") {
			t.Errorf("%q: decided by %q", name, got)
		}
	}
}

// Having done it unchecked, Claude can't take it off the person's list either.
func TestOneDoneUncheckedStaysWithThePerson(t *testing.T) {
	for name, try := range map[string]func(h *harness) string{
		"its own again": func(h *harness) string {
			return h.denied("decisions_update", map[string]any{"id": "d1", "section": "claudes-call", "summary": "s"})
		},
		"already decided": func(h *harness) string {
			return h.denied("decisions_update", map[string]any{"id": "d1", "section": "already-decided", "summary": "s"})
		},
		"withdrawn": func(h *harness) string {
			return h.denied("decisions_update", map[string]any{"id": "d1", "withdraw": "done"})
		},
		"replaced": func(h *harness) string {
			in := obj(t, goodJSON)
			in["title"], in["supersedes"] = "Which port the tool listens on", "d1"
			return h.denied("decisions_add", in)
		},
	} {
		for _, handedOver := range []bool{false, true} {
			h := movedToThePerson(t, "changes-outcome")
			h.ok("decisions_outcome", map[string]any{"id": "d1", "did": "x"})
			if handedOver {
				h.ok("decisions_update", map[string]any{"id": "d1", "section": "needs-you", "summary": "Yours"})
			}
			before := h.one("d1")
			if got := try(h); !strings.Contains(got, "stays with the person until they answer") {
				t.Errorf("%s: %q", name, got)
			}
			if !reflect.DeepEqual(h.one("d1"), before) {
				t.Errorf("%s: it changed", name)
			}
		}
	}
	// Claude acts on it while the one to replace it is still being checked.
	h := movedToThePerson(t, "changes-outcome")
	h.ok("decisions_outcome", map[string]any{"id": "d1", "did": "x"})
	h.write(make1(2, func(d *store.Decision) { d.Supersedes = "d1" }))
	if got, err := Supersede(h.st, h.one("d2")); got != nil || err != nil || h.one("d1").State != "open" {
		t.Errorf("replaced: %+v %v, d1 is %s", got, err, h.one("d1").State)
	}
	// It isn't told to withdraw one it can't.
	h.ok("decisions_update", map[string]any{"id": "d1", "section": "needs-you", "summary": "Yours"})
	if got := h.denied("decisions_outcome", map[string]any{"id": "d1", "did": "y"}); strings.Contains(got, "withdraw") {
		t.Errorf("%q", got)
	}
	// With nothing done on it, it can still be withdrawn.
	movedToThePerson(t, "changes-outcome").ok("decisions_update", map[string]any{"id": "d1", "withdraw": "gone"})
}

// Done while the person has it parked, it's theirs when they unpark it, not in
// the folded list of Claude's calls.
func TestOutcomeWhileParkedLeavesItWithThePerson(t *testing.T) {
	for _, passed := range []bool{false, true} {
		h := newHarness(t)
		h.ok("decisions_add", asCall(obj(t, goodJSON)))
		d := h.one("d1")
		d.State, d.Section, d.Checking = "parked", "claudes-call", false
		if passed {
			d.ImpactChecked = d.Impact
		}
		h.write(d)
		want, section := "Recorded what came of d1. No check has passed the impact you gave it, so it isn't closed as your call. The person has it parked, and it's theirs to answer.", "needs-you"
		if passed {
			want, section = "Recorded what came of d1.", "claudes-call"
		}
		eq(t, "reply", h.ok("decisions_outcome", map[string]any{"id": "d1", "did": "x"}), want)
		if !passed {
			for _, to := range []string{"claudes-call", "already-decided"} {
				h.denied("decisions_update", map[string]any{"id": "d1", "section": to, "summary": "s"})
			}
		}
		if d = h.one("d1"); d.State != "parked" || d.Section != section || len(d.Outcomes) != 1 {
			t.Errorf("parked, passed %v: %+v", passed, d)
		}
		if _, _, err := Park(h.st, "d1"); err != nil {
			t.Fatal(err)
		}
		if d = h.one("d1"); d.State != "open" || d.Section != section {
			t.Errorf("unparked, passed %v: %+v", passed, d)
		}
	}
}

// The same for one that was the person's all along, which Claude had moved to
// its own list before they parked it. One added as settled already stays put.
func TestOutcomeWhileParkedOnThePersonsThatClaudeMoved(t *testing.T) {
	for name, x := range map[string]struct {
		over func(d *store.Decision)
		want string
	}{
		"to Claude's":        {func(d *store.Decision) { d.Section = "claudes-call" }, "needs-you"},
		"to already decided": {func(d *store.Decision) { d.Section = "already-decided" }, "needs-you"},
		"reopened": {func(d *store.Decision) {
			d.Section, d.AddedAs, d.ReopenedBy = "claudes-call", "claudes-call", &store.ReopenedBy{ID: "d9"}
		}, "needs-you"},
		"added as settled": {func(d *store.Decision) { d.Section, d.AddedAs = "already-decided", "already-decided" }, "already-decided"},
	} {
		h := newHarness(t)
		h.ok("decisions_add", obj(t, goodJSON))
		d := h.one("d1")
		d.State = "parked"
		x.over(d)
		h.write(d)
		h.ok("decisions_outcome", map[string]any{"id": "d1", "did": "x"})
		if _, _, err := Park(h.st, "d1"); err != nil {
			t.Fatal(err)
		}
		if d = h.one("d1"); d.State != "open" || d.Section != x.want {
			t.Errorf("%s: %s in %s", name, d.State, d.Section)
		}
	}
}
