package tools

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func copyOf(d *store.Decision) *store.Decision {
	c := *d
	return &c
}

func TestUpdateRefusesEachBadShape(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	d := h.mine()[0]
	sent := copyOf(d)
	sent.State = "sent"
	many := []any{}
	for i := 0; i < 11; i++ {
		many = append(many, map[string]any{"label": "o", "changes": "c"})
	}
	x := []any{map[string]any{"label": "x"}}
	eq(t, "unknown", validateUpdate(obj(t, `{"id":"d9"}`), nil, nil), "decisions_update refused: d9: no such decision in this session. decisions_list shows its open ones.")
	eq(t, "sent", validateUpdate(map[string]any{"id": "d1", "summary": "s", "addOptions": x}, sent, nil), "decisions_update refused: d1 is already sent; add a new decision instead.")
	eq(t, "summary", validateUpdate(map[string]any{"id": "d1", "summary": " ", "addOptions": x}, d, nil), "decisions_update refused: summary is required. Say what changed in one line.")
	eq(t, "nothing", validateUpdate(obj(t, `{"id":"d1","summary":"s"}`), d, nil), "decisions_update refused: nothing to change. Give addOptions, recommendation, dependsOn, blocks, section or problem, or withdraw on its own.")
	eq(t, "no label", validateUpdate(obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":" "}]}`), d, nil), "decisions_update refused: option 3 has no label.")
	eq(t, "multi-line run", validateUpdate(map[string]any{"id": "d1", "summary": "s", "addOptions": []any{map[string]any{"label": "x", "changes": "c", "run": "a\nb"}}}, d, nil), "decisions_update refused: run is one line. Put the command on one line.")
	eq(t, "too many", validateUpdate(map[string]any{"id": "d1", "summary": "s", "addOptions": many}, d, nil), "decisions_update refused: a decision has at most 12 options.")
	eq(t, "rec", validateUpdate(obj(t, `{"id":"d1","summary":"s","recommendation":{"option":3,"reason":"r"}}`), d, nil), "decisions_update refused: recommendation.option must be a number from 1 to 2, counting any you add in this call.")
	eq(t, "fine", validateUpdate(obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":"x","changes":"c"}],"recommendation":{"option":3,"reason":"r"}}`), d, nil), "")
	eq(t, "blank reason", validateUpdate(obj(t, `{"id":"d1","summary":"s","recommendation":{"option":2,"reason":" "}}`), d, nil), "decisions_update refused: recommendation.reason is required. Say why in a sentence and call again.")
}

func TestUpdateAddsAnOptionMovesTheRecommendationAndKeepsTheEarlierVersion(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	text := h.ok("decisions_update", obj(t, `{"id":"d1","summary":"Added option 3, Per workspace","addOptions":[{"label":"Per workspace","changes":"one file per workspace"}],"recommendation":{"option":3,"reason":"fits a monorepo"}}`))
	eq(t, "answer", text, "Updated d1: Added option 3, Per workspace. The earlier version is kept in the thread.")
	d := h.one("d1")
	o := d.Options[2]
	eq(t, "id", o.ID, 3)
	eq(t, "label", o.Label, "Per workspace")
	eq(t, "changes", o.Changes, "one file per workspace")
	eq(t, "fromDiscussion", o.FromDiscussion, true)
	if o.Pros != nil || o.Cons != nil || o.NotChosen != "" {
		t.Errorf("option 3 has more than it was given: %+v", o)
	}
	eq(t, "rec option", d.Recommendation.Option, 3)
	eq(t, "rec reason", d.Recommendation.Reason, "fits a monorepo")
	eq(t, "revisions", len(d.Revisions), 1)
	var before map[string]json.RawMessage
	if err := json.Unmarshal(d.Revisions[0].Before, &before); err != nil {
		t.Fatal(err)
	}
	var beforeOptions []any
	json.Unmarshal(before["options"], &beforeOptions)
	eq(t, "before options", len(beforeOptions), 2)
	var beforeRec struct{ Option int }
	json.Unmarshal(before["recommendation"], &beforeRec)
	eq(t, "before rec", beforeRec.Option, 1)
	if _, ok := before["thread"]; ok {
		t.Errorf("before keeps the thread")
	}
	if _, ok := before["revisions"]; ok {
		t.Errorf("before keeps the revisions")
	}
	eq(t, "revision summary", d.Revisions[0].Summary, "Added option 3, Per workspace")
	eq(t, "thread", len(d.Thread), 1)
	eq(t, "who", d.Thread[0].Who, "claude")
	eq(t, "text", d.Thread[0].Text, "↻ Added option 3, Per workspace")
	if d.Thread[0].Revision == nil || *d.Thread[0].Revision != 0 {
		t.Errorf("thread revision %v, want 0", d.Thread[0].Revision)
	}
	eq(t, "seenByMain", d.Thread[0].SeenByMain, true)
	eq(t, "changed", len(h.changed), 2)
}

func TestUpdateKeepsAReadyDecisionsAnswerAndARefusalChangesNothing(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	d := h.one("d1")
	d.State = "ready"
	d.Answer = &store.Answer{Option: intp(2), AnsweredAt: "now"}
	h.write(d)
	h.ok("decisions_update", obj(t, `{"id":"d1","summary":"Recommendation moved to 2","recommendation":{"option":2,"reason":"simpler"}}`))
	after := h.one("d1")
	eq(t, "answer", *after.Answer.Option, 2)
	eq(t, "state", after.State, "ready")
	h.denied("decisions_update", obj(t, `{"id":"d1","summary":"x"}`))
	eq(t, "revisions", len(h.one("d1").Revisions), 1)
}

func TestUpdateReplacesDependsOnAndBlocksAndRefusesUnknownSelfAndLoop(t *testing.T) {
	h := newHarness(t)
	good := obj(t, goodJSON)
	h.ok("decisions_add", good)
	h.ok("decisions_add", with(good, "title", "Second"))
	h.ok("decisions_add", with(good, "title", "Third"))
	all := h.mine()
	eq(t, "unknown", validateUpdate(obj(t, `{"id":"d2","summary":"s","dependsOn":["d9"]}`), all[1], all), "decisions_update refused: dependsOn d9: no such decision in this session. decisions_list shows its open ones.")
	eq(t, "itself", validateUpdate(obj(t, `{"id":"d2","summary":"s","dependsOn":["d2"]}`), all[1], all), "decisions_update refused: dependsOn d2: a decision cannot depend on itself.")
	eq(t, "answer", h.ok("decisions_update", obj(t, `{"id":"d2","summary":"Now depends on d1","dependsOn":["d1"],"blocks":" the plan "}`)),
		"Updated d2: Now depends on d1. The earlier version is kept in the thread.")
	next := h.mine()
	eq(t, "dependsOn", len(next[1].DependsOn), 1)
	eq(t, "dependsOn d1", next[1].DependsOn[0], "d1")
	eq(t, "blocks", next[1].Blocks, "the plan")
	eq(t, "revisions", len(next[1].Revisions), 1)
	eq(t, "thread", next[1].Thread[0].Text, "↻ Now depends on d1")
	eq(t, "loop", validateUpdate(obj(t, `{"id":"d1","summary":"s","dependsOn":["d2"]}`), next[0], next), "decisions_update refused: dependsOn d2: that would make a loop, d2 already depends on d1.")
	eq(t, "no loop", validateUpdate(obj(t, `{"id":"d1","summary":"s","dependsOn":["d3"]}`), next[0], next), "")
	h.ok("decisions_update", obj(t, `{"id":"d2","summary":"No longer blocks","blocks":""}`))
	eq(t, "cleared", h.one("d2").Blocks, "")
}

func TestUpdateMovesADecisionBetweenSectionsButNotAnAnsweredOne(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", with(obj(t, findingJSON), "section", "claudes-call"))
	h.ok("decisions_update", obj(t, `{"id":"d1","summary":"Moved to Needs you","section":"needs-you"}`))
	d := h.one("d1")
	eq(t, "section", d.Section, "needs-you")
	var before struct{ Section string }
	json.Unmarshal(d.Revisions[0].Before, &before)
	eq(t, "before section", before.Section, "claudes-call")
	all := []*store.Decision{d}
	eq(t, "bad", validateUpdate(obj(t, `{"id":"d1","summary":"s","section":"x"}`), d, all), "decisions_update refused: section must be one of needs-you (the person decides), claudes-call (you would), already-decided (an earlier answer or the code settles it).")
	ready := copyOf(d)
	ready.State = "ready"
	eq(t, "ready", validateUpdate(obj(t, `{"id":"d1","summary":"s","section":"claudes-call"}`), ready, all), "decisions_update refused: d1 is already answered, so it has left its section.")
	eq(t, "nothing", validateUpdate(obj(t, `{"id":"d1","summary":"s"}`), d, all), "decisions_update refused: nothing to change. Give addOptions, recommendation, dependsOn, blocks, section or problem, or withdraw on its own.")
}

func TestUpdateRefusesOptionsOnFixedKindsAndARecommendationOnAQuestionOrTask(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, findingJSON))
	h.ok("decisions_add", obj(t, `{"kind":"question","impact":"easy-to-undo","title":"Which account","scenario":"s","checked":"Read the config and the earlier answers.","ifNothing":"The deploy keeps using the wrong account."}`))
	h.ok("decisions_add", obj(t, `{"kind":"go-ahead","isTask":true,"impact":"easy-to-undo","title":"Sign in","scenario":"s","checked":"Read the login flow and ran it twice."}`))
	all := h.mine()
	q, tk := all[1], all[2]
	eq(t, "go-ahead", validateUpdate(obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":"x","changes":"c"}]}`), &store.Decision{ID: "d1", Kind: "go-ahead", Options: []store.Option{{ID: 1}, {ID: 2}}}, nil), "decisions_update refused: addOptions: a go-ahead stays at exactly 2 options.")
	eq(t, "assumption", validateUpdate(obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":"x","changes":"c"}]}`), &store.Decision{ID: "d1", Kind: "assumption", Options: []store.Option{{ID: 1}, {ID: 2}}}, nil), "decisions_update refused: addOptions: an assumption stays at exactly 2 options.")
	eq(t, "question", validateUpdate(obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":"x","changes":"c"}]}`), q, nil), "decisions_update refused: addOptions: the options of a question are fixed.")
	eq(t, "task", validateUpdate(obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":"x","changes":"c"}]}`), tk, nil), "decisions_update refused: addOptions: the options of a task are fixed.")
	eq(t, "question", validateUpdate(obj(t, `{"id":"d2","summary":"s","recommendation":{"option":1,"reason":"r"}}`), q, nil), "decisions_update refused: recommendation: a question has none.")
	eq(t, "task", validateUpdate(obj(t, `{"id":"d3","summary":"s","recommendation":{"option":1,"reason":"r"}}`), tk, nil), "decisions_update refused: recommendation: a task has none.")
	eq(t, "task section", validateUpdate(obj(t, `{"id":"d3","summary":"s","section":"claudes-call"}`), tk, nil), "decisions_update refused: a task is always in needs-you.")
}

func TestUpdateRefusalsNameTheirField(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, findingJSON))
	d := h.one("d1")
	all := []*store.Decision{d}
	eq(t, "blocks", validateUpdate(obj(t, `{"id":"d1","summary":"s","blocks":5}`), d, all), "decisions_update refused: blocks must be a sentence, or an empty string to clear it.")
	eq(t, "dependsOn", validateUpdate(obj(t, `{"id":"d1","summary":"s","dependsOn":"d2"}`), d, all), "decisions_update refused: dependsOn must be a list of decision ids.")
	withdrawn := copyOf(d)
	withdrawn.State = "withdrawn"
	eq(t, "withdrawn", validateUpdate(obj(t, `{"id":"d1","summary":"s","section":"claudes-call"}`), withdrawn, all), "decisions_update refused: d1 is already withdrawn; add a new decision instead.")
}

func TestUpdateProblem(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	d := h.one("d1")
	eq(t, "not text", validateUpdate(obj(t, `{"id":"d1","summary":"s","problem":3}`), d, nil), "decisions_update refused: problem must be one line of text.")
	eq(t, "blank is nothing", validateUpdate(obj(t, `{"id":"d1","summary":"s","problem":"  "}`), d, nil), "decisions_update refused: nothing to change. Give addOptions, recommendation, dependsOn, blocks, section or problem, or withdraw on its own.")
	h.ok("decisions_update", obj(t, `{"id":"d1","summary":"Problem written","problem":" Where settings live "}`))
	d = h.one("d1")
	eq(t, "problem", d.Problem, "Where settings live")
	eq(t, "problemBy", d.ProblemBy, "claude")
}

func TestUpdateRefusesAnotherSessionsDecision(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	h.session = "session-2"
	eq(t, "other", h.denied("decisions_update", obj(t, `{"id":"d1","summary":"s","blocks":"x"}`)), "decisions_update refused: d1: no such decision in this session. decisions_list shows its open ones.")
}

// Claude changing a decision being checked ends the check: it waits for
// the person in needs-you, whatever section the update gives.
func TestUpdatingACheckingDecisionLeavesItForThePerson(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", with(obj(t, goodJSON), "impact", "easy-to-undo"))
	h.ok("decisions_update", obj(t, `{"id":"d1","summary":"moved","section":"claudes-call"}`))
	d := h.one("d1")
	if d.Checking || d.Section != "needs-you" || d.State != "open" {
		t.Errorf("checking %v section %s state %s", d.Checking, d.Section, d.State)
	}
	h.ok("decisions_add", with(titled(t, goodJSON, "Which logger to use"), "impact", "easy-to-undo"))
	h.ok("decisions_update", obj(t, `{"id":"d2","summary":"one more","addOptions":[{"label":"x","changes":"c"}]}`))
	if d := h.one("d2"); d.Checking || d.Section != "needs-you" {
		t.Errorf("d2 checking %v section %s", d.Checking, d.Section)
	}
	// One not being checked keeps Claude's section, as the mod has it.
	h.ok("decisions_add", titled(t, goodJSON, "Ship the build to staging"))
	h.ok("decisions_update", obj(t, `{"id":"d3","summary":"mine","section":"claudes-call"}`))
	eq(t, "d3", h.one("d3").Section, "claudes-call")
}

func TestUpdateRefusesClarityCheck(t *testing.T) {
	h := newHarness(t)
	h.write(make1(1, func(d *store.Decision) { d.State = store.StateClarityCheck }))
	eq(t, "refused", validateUpdate(obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":"x"}]}`), h.one("d1"), nil), "decisions_update refused: d1 is still being checked for clarity; add a new decision instead.")
}

func TestUpdateOnAnOldDecisionIsNotRefusedForMissingFields(t *testing.T) {
	h := newHarness(t)
	h.write(&store.Decision{ID: "d1", Kind: "finding", Title: "Search ranking: exact matches sort low", Scenario: "s", Session: "session-1", State: "open", Section: "needs-you", Impact: "changes-outcome",
		Options: []store.Option{{ID: 1, Label: "Agree"}, {ID: 2, Label: "Already decided"}, {ID: 3, Label: "Disagree"}, {ID: 4, Label: "Not sure"}}})
	h.ok("decisions_update", obj(t, `{"id":"d1","summary":"Say what it blocks","blocks":"x"}`))
	text, isErr := h.call("decisions_update", obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":"x","changes":"c"}]}`))
	eq(t, "add refused", isErr, true)
	eq(t, "text", text, "decisions_update refused: addOptions: the options of a finding are fixed.")
}

func TestUpdateAddsAnOptionToANewFindingBeforeNotSure(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", with(obj(t, findingJSON), "options", optionsOf(2)))
	eq(t, "needs changes", validateUpdate(obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":"x"}]}`), h.one("d1"), nil),
		"decisions_update refused: option 3 has no changes. Say what you will do next if it's picked, and call again.")
	h.ok("decisions_update", obj(t, `{"id":"d1","summary":"Added one","addOptions":[{"label":"Third","changes":"Claude does the third"}],"recommendation":{"option":3,"reason":"r"}}`))
	d := h.one("d1")
	eq(t, "count", len(d.Options), 4)
	eq(t, "third", d.Options[2].Label, "Third")
	eq(t, "last", d.Options[3].Label, "Not sure, explain more")
	eq(t, "last id", d.Options[3].ID, 4)
	eq(t, "rec on Not sure", validateUpdate(obj(t, `{"id":"d1","summary":"s","recommendation":{"option":4,"reason":"r"}}`), d, nil),
		"decisions_update refused: recommendation.option must be a number from 1 to 3, counting any you add in this call. \"Not sure, explain more\" stays last and can't be recommended.")
}

func TestUpdateNumbersAddedOptionsAsTheyWillBeStored(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", with(obj(t, findingJSON), "options", optionsOf(2)))
	d := h.one("d1")
	eq(t, "no label", validateUpdate(obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":" ","changes":"c"}]}`), d, nil),
		"decisions_update refused: option 3 has no label.")
	eq(t, "recommended has notChosen", validateUpdate(obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":"x","changes":"c","notChosen":"n"}],"recommendation":{"option":3,"reason":"r"}}`), d, nil),
		"decisions_update refused: option 3 is the recommended one, so it has no notChosen. Leave it out, or give it to the options you didn't recommend.")
}

func TestUpdateNeedsChangesOnAnOptionAddedToANewChoice(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	in := obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":"x"}]}`)
	eq(t, "new", validateUpdate(in, h.one("d1"), nil),
		"decisions_update refused: option 3 has no changes. Say what you will do next if it's picked, and call again.")
	old := h.one("d1")
	old.Checked = ""
	eq(t, "old", validateUpdate(in, old, nil), "")
}

// Adding an option moves Not sure down one, so an answer that picked it, not
// yet sent, moves with it.
func TestAnAnswerOfNotSureMovesWithItWhenAnOptionIsAdded(t *testing.T) {
	add := obj(t, `{"id":"d1","summary":"Added one","addOptions":[{"label":"Third","changes":"Claude does the third"}]}`)
	for _, c := range []struct{ picked, want int }{{3, 4}, {2, 2}} {
		h := newHarness(t)
		h.ok("decisions_add", obj(t, findingJSON))
		d := h.one("d1")
		d.State, d.Answer = "ready", &store.Answer{Option: intp(c.picked), AnsweredAt: "now"}
		d.Recommendation.Option = c.picked
		label := d.Options[c.picked-1].Label
		h.write(d)
		h.ok("decisions_update", add)
		d = h.one("d1")
		eq(t, "answer", *d.Answer.Option, c.want)
		eq(t, "label", d.Options[*d.Answer.Option-1].Label, label)
		eq(t, "recommendation", d.Recommendation.Option, c.want)
	}
}

// Several options added in one call are numbered in a row, so an answer of
// Not sure still points at Not sure.
func TestUpdateAddingTwoOptionsNumbersThemInARow(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, findingJSON))
	d := h.one("d1")
	d.State, d.Answer = "ready", &store.Answer{Option: intp(3), AnsweredAt: "now"}
	h.write(d)
	h.ok("decisions_update", obj(t, `{"id":"d1","summary":"Added two","addOptions":[{"label":"Third","changes":"Claude does the third"},{"label":"Fourth","changes":"Claude does the fourth"}]}`))
	d = h.one("d1")
	eq(t, "count", len(d.Options), 5)
	for i, o := range d.Options {
		eq(t, o.Label, o.ID, i+1)
	}
	eq(t, "answer", *d.Answer.Option, 5)
	eq(t, "label", d.Options[4].Label, "Not sure, explain more")
}

// "Not sure" stays last and can't be picked, so on a finding the numbers an
// update can recommend stop before it, and the refusal gives them.
func TestUpdateSaysWhichNumbersAFindingCanRecommend(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, findingJSON))
	add := `{"id":"d1","summary":"s","addOptions":[{"label":"Later","changes":"I do it next week"}],"recommendation":{"option":%d,"reason":"r"}}`
	eq(t, "not sure", h.denied("decisions_update", obj(t, fmt.Sprintf(add, 4))),
		"decisions_update refused: recommendation.option must be a number from 1 to 3, counting any you add in this call. \"Not sure, explain more\" stays last and can't be recommended.")
	h.ok("decisions_update", obj(t, fmt.Sprintf(add, 3)))
	eq(t, "the added one", h.one("d1").Options[2].Label, "Later")
}
