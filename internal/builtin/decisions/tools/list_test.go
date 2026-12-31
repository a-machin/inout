package tools

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
)

const step2 = "This project is on step 2, The easy ones. You can take your own calls on what's easy to undo."

func lines(s ...string) string { return strings.Join(s, "\n") }

func TestAddThenListReturnsIt(t *testing.T) {
	h := newHarness(t)
	eq(t, "empty", h.ok("decisions_list", map[string]any{}), lines(step2, "No open decisions in the pane."))
	h.ok("decisions_add", obj(t, goodJSON))
	eq(t, "one", h.ok("decisions_list", map[string]any{}), lines(
		step2,
		"Decisions in the pane: 1 waiting for the person.",
		"d1 [Config file plan] open: Where the config file lives. Options: 1 Project root, 2 Per package. Recommended: 1.",
	))
}

func TestListIncludesReadyAndParkedAndLeavesOutSent(t *testing.T) {
	h := newHarness(t)
	for _, title := range []string{"A", "B", "C", "D"} {
		h.ok("decisions_add", with(without(obj(t, goodJSON), "group"), "title", title))
	}
	d2 := h.one("d2")
	ready(2)(d2)
	h.write(d2)
	d3 := h.one("d3")
	d3.State, d3.ParkedReason = "parked", "waiting on the design review"
	h.write(d3)
	d4 := h.one("d4")
	d4.State = "sent"
	h.write(d4)
	eq(t, "list", h.ok("decisions_list", map[string]any{}), lines(
		step2,
		"Decisions in the pane: 1 waiting for the person, 1 answered but not sent, 1 parked.",
		"d1 [Other] open: A. Options: 1 Project root, 2 Per package. Recommended: 1.",
		"d2 [Other] answered, read it with decisions_get: B.",
		"d3 [Other] parked (waiting on the design review): C.",
	))
}

func TestListCountsOnlyNeedsYouAsWaitingAndNamesTheFoldedOnes(t *testing.T) {
	h := newHarness(t)
	finding := obj(t, findingJSON)
	h.ok("decisions_add", finding)
	h.ok("decisions_add", with(finding, "title", "Search ranking: two", "section", "claudes-call"))
	h.ok("decisions_add", with(finding, "title", "Search ranking: three", "section", "claudes-call"))
	h.ok("decisions_add", with(finding, "title", "Search ranking: four", "section", "already-decided"))
	h.ok("decisions_add", obj(t, `{"kind":"go-ahead","isTask":true,"impact":"easy-to-undo","title":"Sign in","scenario":"s","checked":"Read the login flow and ran it twice."}`))
	want := lines(
		step2,
		"Decisions in the pane: 2 waiting for the person.",
		"d1 [Search review] open finding: Search ranking: exact matches sort low. Options: 1 Fix it, 2 Leave it, 3 Not sure, explain more. Recommended: 1.",
		"d5 [Other] open for the person to do: Sign in. Options: 1 Done, 2 Can't do it.",
		"Claude's call (2, not waiting for the person, they can overrule): d2, d3.",
		"Already decided (1, not waiting for the person, they can overrule): d4.",
	)
	eq(t, "list", h.ok("decisions_list", map[string]any{}), want)
	d1 := h.one("d1")
	d1.ReopenedBy = &store.ReopenedBy{ID: "d9", At: "t"}
	h.write(d1)
	if got := h.ok("decisions_list", map[string]any{}); !strings.Contains(got, "d1 [Search review] open finding: Search ranking: exact matches sort low. Options: 1 Fix it, 2 Leave it, 3 Not sure, explain more. Recommended: 1. Reopened because d9 changed.") {
		t.Errorf("no reopened line in:\n%s", got)
	}
}

func TestListWithOnlyFoldedDecisions(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", with(obj(t, findingJSON), "section", "claudes-call"))
	eq(t, "list", h.ok("decisions_list", map[string]any{}), lines(
		step2,
		"Nothing is waiting for the person.",
		"Claude's call (1, not waiting for the person, they can overrule): d1.",
	))
}

func TestListShowsStep(t *testing.T) {
	h := newHarness(t)
	h.project = "pantry"
	want := map[int]string{
		1: "This project is on step 1, Nothing. Ask about every decision.",
		2: step2,
		3: "This project is on step 3, All but what's hard to undo. You can take your own calls on anything else.",
		4: "This project is on step 4, Everything it can. You can take your own calls on everything that stays on this Mac.",
	}
	for step := 1; step <= 4; step++ {
		if err := h.steps.SetProject("pantry", threshold.Step(step)); err != nil {
			t.Fatal(err)
		}
		eq(t, "step", h.ok("decisions_list", map[string]any{}), lines(want[step], "No open decisions in the pane."))
	}
	// One being checked waits for the person until the check takes it.
	h.ok("decisions_add", with(obj(t, goodJSON), "impact", "easy-to-undo"))
	if !strings.Contains(h.ok("decisions_list", map[string]any{}), "1 waiting for the person") {
		t.Error("a decision being checked isn't listed as waiting")
	}
	// Taken as Claude's call, it is sent, so it isn't listed.
	d := h.one("d1")
	Take(d, 4)
	if err := h.st.Write(d); err != nil {
		t.Fatal(err)
	}
	eq(t, "taken", h.ok("decisions_list", map[string]any{}), lines(want[4], "No open decisions in the pane."))
}

func TestListShowsOnlyThisSessions(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	h.session = "session-2"
	eq(t, "other", h.ok("decisions_list", map[string]any{}), lines(step2, "No open decisions in the pane."))
}

func TestListDoesNotCountToldOrHeldAsNotSent(t *testing.T) {
	h := newHarness(t)
	for _, title := range []string{"A", "B", "C"} {
		h.ok("decisions_add", with(without(obj(t, goodJSON), "group"), "title", title))
	}
	d1 := h.one("d1")
	ready(1)(d1)
	h.write(d1)
	d2 := h.one("d2")
	ready(2)(d2)
	d2.ToldAt = "t"
	h.write(d2)
	d3 := h.one("d3")
	ready(1)(d3)
	d3.HeldFor = &store.HeldFor{Tab: "tab-1", Session: "s"}
	h.write(d3)
	eq(t, "list", h.ok("decisions_list", map[string]any{}), lines(
		step2,
		"Decisions in the pane: 1 answered but not sent.",
		"d1 [Other] answered, read it with decisions_get: A.",
	))
}

func TestListSkipsClarityCheckAndWithdrawn(t *testing.T) {
	h := newHarness(t)
	for _, title := range []string{"A", "B", "C"} {
		h.ok("decisions_add", with(without(obj(t, goodJSON), "group"), "title", title))
	}
	d1 := h.one("d1")
	d1.State = store.StateClarityCheck
	h.write(d1)
	d2 := h.one("d2")
	d2.State, d2.WithdrawnBy = "withdrawn", "check"
	h.write(d2)
	eq(t, "list", h.ok("decisions_list", map[string]any{}), lines(
		step2,
		"Decisions in the pane: 1 waiting for the person.",
		"d3 [Other] open: C. Options: 1 Project root, 2 Per package. Recommended: 1.",
	))
}
