package tools

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func TestAddRefusesAMissingScenarioNamingIt(t *testing.T) {
	good := obj(t, goodJSON)
	eq(t, "scenario", validateAdd(with(good, "scenario", "  "), nil), "decisions_add refused: scenario is required. Write one concrete example of what someone sees or does today, such as \"run from a subfolder, it takes eight seconds walking up to the root\", and call again.")
	eq(t, "title", validateAdd(without(good, "title"), nil), "decisions_add refused: title is required. Write it in plain words and call again.")
	eq(t, "kind", validateAdd(without(good, "kind"), nil), "decisions_add refused: kind must be one of choice (a pick between options), go-ahead (yes or no to an action), assumption (something you're carrying on with), finding (one problem from a review), question (something only the person knows, with no options), edit (text you've drafted for the person to correct), order (2 to 9 items for the person to rank). For something only the person can do, give go-ahead with isTask true. Fix it and call again.")
}

func TestAddRefusesEveryOtherMalformedShape(t *testing.T) {
	good := obj(t, goodJSON)
	thirteen := []any{}
	for i := 0; i < 13; i++ {
		thirteen = append(thirteen, map[string]any{"label": "o"})
	}
	cases := []struct {
		input    map[string]any
		existing []string
		want     string
	}{
		{with(good, "kind", "riddle"), nil, "decisions_add refused: kind must be one of choice (a pick between options), go-ahead (yes or no to an action), assumption (something you're carrying on with), finding (one problem from a review), question (something only the person knows, with no options), edit (text you've drafted for the person to correct), order (2 to 9 items for the person to rank). For something only the person can do, give go-ahead with isTask true. Fix it and call again."},
		{with(good, "options", []any{}), nil, "decisions_add refused: options needs 1 to 12. Split a bigger choice into two decisions."},
		{with(good, "options", thirteen), nil, "decisions_add refused: options needs 1 to 12. Split a bigger choice into two decisions."},
		{with(good, "options", []any{map[string]any{"label": "a"}, map[string]any{"label": " "}}), nil, "decisions_add refused: option 2 has no label."},
		{without(good, "recommendation"), nil, "decisions_add refused: recommendation.option must be the number of one of the options, from 1. Give the one you'd pick, even when it's close, and why in reason."},
		{with(good, "recommendation", map[string]any{"option": 3, "reason": "x"}), nil, "decisions_add refused: recommendation.option must be the number of one of the options, from 1. Give the one you'd pick, even when it's close, and why in reason."},
		{with(good, "recommendation", map[string]any{"option": 1, "reason": ""}), nil, "decisions_add refused: recommendation.reason is required. Say why in a sentence and call again."},
		{with(good, "dependsOn", []any{"d9"}), []string{"d1"}, "decisions_add refused: dependsOn d9: no such decision in this session. decisions_list shows its open ones."},
		{with(good, "dependsOn", []any{"d1"}), []string{"d1"}, ""},
		{good, nil, ""},
	}
	for i, c := range cases {
		eq(t, "case "+string(rune('a'+i)), validateAdd(c.input, c.existing), c.want)
	}
}

func TestAddRefusesMissingImpact(t *testing.T) {
	want := "decisions_add refused: impact must be one of easy-to-undo (can be changed later without anyone noticing), changes-outcome (changes what gets built or how it behaves), hard-to-undo (deleting, spending, a migration on real data), leaves-machine (a push, a PR, a deploy, a message or a ticket update). Give the one that says what it would take to undo, and call again."
	good := obj(t, goodJSON)
	eq(t, "missing", validateAdd(without(good, "impact"), nil), want)
	eq(t, "unknown", validateAdd(with(good, "impact", "medium"), nil), want)
	eq(t, "not a string", validateAdd(with(good, "impact", 2), nil), want)
	for _, impact := range []string{"easy-to-undo", "changes-outcome", "hard-to-undo", "leaves-machine"} {
		eq(t, impact, validateAdd(with(good, "impact", impact), nil), "")
	}
	h := newHarness(t)
	eq(t, "through the tool", h.denied("decisions_add", without(good, "impact")), want)
	eq(t, "stored", len(h.mine()), 0)
}

func TestAddStoresAnOpenDecisionAndSaysHowManyAreOpen(t *testing.T) {
	h := newHarness(t)
	good := obj(t, goodJSON)
	eq(t, "first", h.ok("decisions_add", good), "Added d1 to the pane. 1 open.")
	eq(t, "second", h.ok("decisions_add", with(good, "title", "Second")), "Added d2 to the pane. 2 open.")
	first := h.mine()[0]
	eq(t, "option ids", len(first.Options), 2)
	eq(t, "option 1", first.Options[0].ID, 1)
	eq(t, "option 2", first.Options[1].ID, 2)
	if first.Recommendation == nil || first.Recommendation.Option != 1 || first.Recommendation.Reason != "Every other tool reads from the root." {
		t.Errorf("recommendation %+v", first.Recommendation)
	}
	eq(t, "state", first.State, "open")
	eq(t, "session", first.Session, "session-1")
	eq(t, "tab", first.Tab, "t1")
	eq(t, "impact", first.Impact, "changes-outcome")
	eq(t, "changed", strings.Join(h.changed, ","), "d1,d2")
}

func TestAddStoresTheProject(t *testing.T) {
	h := newHarness(t)
	h.project = "pantry"
	h.ok("decisions_add", obj(t, goodJSON))
	eq(t, "project", h.mine()[0].Project, "pantry")
}

func TestARefusedAddStoresNothing(t *testing.T) {
	h := newHarness(t)
	text, isError := h.call("decisions_add", with(obj(t, goodJSON), "scenario", ""))
	eq(t, "is an error", isError, true)
	eq(t, "text", text, "decisions_add refused: scenario is required. Write one concrete example of what someone sees or does today, such as \"run from a subfolder, it takes eight seconds walking up to the root\", and call again.")
	eq(t, "stored", len(h.mine()), 0)
	eq(t, "changed", len(h.changed), 0)
}

func TestEachKindIsStoredWithTheOptionsTheToolFillsIn(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, findingJSON))
	h.ok("decisions_add", obj(t, `{"kind":"go-ahead","impact":"changes-outcome","title":"Push the branch","scenario":"s","options":[{"label":"Push","changes":"Claude pushes it"},{"label":"Hold","changes":"Claude waits"}],"checked":"Read the code and ran it to see what it does.","ifNothing":"The person keeps hitting the same problem every day.","recommendation":{"option":1,"reason":"r"}}`))
	h.ok("decisions_add", obj(t, `{"kind":"assumption","impact":"changes-outcome","title":"Settings are YAML","scenario":"s","options":[{"label":"Carry on","changes":"Claude uses YAML"},{"label":"Change","changes":"Claude asks"}],"checked":"Read the code and ran it to see what it does.","ifNothing":"The person keeps hitting the same problem every day.","recommendation":{"option":1,"reason":"r"}}`))
	h.ok("decisions_add", obj(t, `{"kind":"question","impact":"easy-to-undo","title":"Which staging account","scenario":"s","checked":"Read the code and ran it to see what it does.","ifNothing":"The person keeps hitting the same problem every day."}`))
	all := h.mine()
	labels := func(d *store.Decision) []string {
		var out []string
		for _, o := range d.Options {
			out = append(out, o.Label)
		}
		return out
	}
	kinds := []string{}
	for _, d := range all {
		kinds = append(kinds, d.Kind)
	}
	check := func(what string, got, want []string) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %q, want %q", what, got, want)
		}
	}
	check("kinds", kinds, []string{"finding", "go-ahead", "assumption", "question"})
	check("finding", labels(all[0]), []string{"Fix it", "Leave it", "Not sure, explain more"})
	for _, o := range all[0].Options {
		if o.Changes == "" {
			t.Errorf("finding option %d has no changes", o.ID)
		}
	}
	check("go-ahead", labels(all[1]), []string{"Push", "Hold"})
	check("assumption", labels(all[2]), []string{"Carry on", "Change"})
	eq(t, "question options", len(all[3].Options), 0)
	if all[3].Recommendation != nil {
		t.Errorf("question has a recommendation")
	}
	for _, d := range all {
		eq(t, d.ID+" section", d.Section, "needs-you")
	}
}

func TestQuestionAndTaskOptionsAndRecommendationsAreRefusedNamingTheField(t *testing.T) {
	finding := obj(t, findingJSON)
	question := obj(t, `{"kind":"question","impact":"easy-to-undo","title":"t","scenario":"s","checked":"Read the code and ran it to see what it does.","ifNothing":"The person keeps hitting the same problem every day."}`)
	eq(t, "finding rec", validateAdd(with(finding, "recommendation", map[string]any{"option": 3, "reason": "r"}), nil),
		"decisions_add refused: recommendation.option must be the number of one of the options, from 1. Give the one you'd pick, even when it's close, and why in reason.")
	eq(t, "question options", validateAdd(with(question, "options", []any{map[string]any{"label": "x"}}), nil),
		"decisions_add refused: options: a question has no options. Leave options out and call again.")
	eq(t, "question rec", validateAdd(with(question, "recommendation", map[string]any{"option": 1, "reason": "r"}), nil),
		"decisions_add refused: recommendation: a question has none. Leave it out and call again.")
	eq(t, "question", validateAdd(question, nil), "")
}

func TestATaskIsAGoAheadWithDoneAndCannotDoIt(t *testing.T) {
	task := obj(t, `{"kind":"go-ahead","impact":"leaves-machine","isTask":true,"title":"Sign in to staging","scenario":"Run the login command.","checked":"Read the login flow and ran it twice."}`)
	eq(t, "kind", validateAdd(with(task, "kind", "finding"), nil), "decisions_add refused: isTask needs kind go-ahead. The options are Done and Can't do it, filled in for you.")
	eq(t, "options", validateAdd(with(task, "options", []any{map[string]any{"label": "x"}}), nil),
		"decisions_add refused: options: the options of a task are fixed (1 Done, 2 Can't do it). Leave options out and call again.")
	eq(t, "rec", validateAdd(with(task, "recommendation", map[string]any{"option": 1, "reason": "r"}), nil),
		"decisions_add refused: recommendation: a task has none. Leave it out and call again.")
	eq(t, "section", validateAdd(with(task, "section", "claudes-call"), nil), "decisions_add refused: a task is always in needs-you. Leave section out.")
	h := newHarness(t)
	h.ok("decisions_add", task)
	d := h.mine()[0]
	eq(t, "isTask", d.IsTask, true)
	eq(t, "labels", d.Options[0].Label+","+d.Options[1].Label, "Done,Can't do it")
}

func TestSectionIsCheckedStoredAndDefaultsToNeedsYou(t *testing.T) {
	finding := obj(t, findingJSON)
	eq(t, "bad", validateAdd(with(finding, "section", "elsewhere"), nil), "decisions_add refused: section must be one of needs-you (the person decides), claudes-call (you would), already-decided (an earlier answer or the code settles it).")
	h := newHarness(t)
	h.ok("decisions_add", with(finding, "section", "claudes-call"))
	h.ok("decisions_add", with(finding, "section", "already-decided", "title", "A different finding"))
	all := h.mine()
	eq(t, "first", all[0].Section, "claudes-call")
	eq(t, "second", all[1].Section, "already-decided")
}

func TestAGoAheadAssumptionOrFindingTakesARecommendation(t *testing.T) {
	for _, kind := range []string{"go-ahead", "assumption", "finding"} {
		in := map[string]any{"group": "Recipe sharing", "kind": kind, "impact": "changes-outcome", "title": "Push the share-link branch", "scenario": "s",
			"checked": "Read the share-link code and ran it.", "options": []any{map[string]any{"label": "A", "changes": "a"}, map[string]any{"label": "B", "changes": "b"}}, "ifNothing": "Shared links keep opening the wrong recipe.", "recommendation": map[string]any{"option": 1, "reason": "r"}}
		eq(t, kind, validateAdd(with(in), nil), "")
	}
	finding := obj(t, findingJSON)
	eq(t, "past the last of Claude's options", validateAdd(with(finding, "recommendation", map[string]any{"option": 3, "reason": "r"}), nil),
		"decisions_add refused: recommendation.option must be the number of one of the options, from 1. Give the one you'd pick, even when it's close, and why in reason.")
	eq(t, "blank reason", validateAdd(with(finding, "recommendation", map[string]any{"option": 1, "reason": " "}), nil),
		"decisions_add refused: recommendation.reason is required. Say why in a sentence and call again.")
	eq(t, "choice", validateAdd(without(obj(t, goodJSON), "recommendation"), nil),
		"decisions_add refused: recommendation.option must be the number of one of the options, from 1. Give the one you'd pick, even when it's close, and why in reason.")
}

func TestAnOptionCarriesProsConsAndNotChosenTrimmed(t *testing.T) {
	h := newHarness(t)
	options := obj(t, `{"o":[
		{"label":"Project root","changes":"one file","pros":["  every tool reads it  ",""],"cons":["a monorepo wants one per package"]},
		{"label":"Per package","changes":"one file each","pros":[],"cons":"  a copy to keep in step  ","notChosen":"  nothing needs settings that differ "}
	]}`)["o"]
	h.ok("decisions_add", with(obj(t, goodJSON), "options", options, "recommendation", map[string]any{"option": 1, "reason": "one place"}))
	d := h.mine()[0]
	if !reflect.DeepEqual(d.Options[0].Pros, []string{"every tool reads it"}) || !reflect.DeepEqual(d.Options[0].Cons, []string{"a monorepo wants one per package"}) {
		t.Errorf("option 1 %+v", d.Options[0])
	}
	eq(t, "option 1 notChosen", d.Options[0].NotChosen, "")
	if !reflect.DeepEqual(d.Options[1].Cons, []string{"a copy to keep in step"}) || d.Options[1].NotChosen != "nothing needs settings that differ" {
		t.Errorf("option 2 %+v", d.Options[1])
	}
	if d.Options[1].Pros != nil {
		t.Errorf("option 2 kept empty pros %q", d.Options[1].Pros)
	}
	h.ok("decisions_update", obj(t, `{"id":"d1","summary":"Added option 3, Both","addOptions":[{"label":"Both","changes":"c","pros":"no move needed","cons":["two places to look"],"notChosen":"more to explain"}]}`))
	o := h.one("d1").Options[2]
	if !reflect.DeepEqual(o.Pros, []string{"no move needed"}) || !reflect.DeepEqual(o.Cons, []string{"two places to look"}) || o.NotChosen != "more to explain" {
		t.Errorf("option 3 %+v", o)
	}
}

func TestAnOlderCallersWhyAndWhyNotAreAProAndACon(t *testing.T) {
	h := newHarness(t)
	options := obj(t, `{"o":[
		{"label":"Project root","changes":"one file","why":"  every tool reads it  ","whyNot":"a monorepo wants one per package","pros":["one place to look"]},
		{"label":"Per package","changes":"one file each","why":"","whyNot":"   "}
	]}`)["o"]
	h.ok("decisions_add", with(obj(t, goodJSON), "options", options, "recommendation", map[string]any{"option": 1, "reason": "one place"}))
	d := h.mine()[0]
	if !reflect.DeepEqual(d.Options[0].Pros, []string{"every tool reads it", "one place to look"}) || !reflect.DeepEqual(d.Options[0].Cons, []string{"a monorepo wants one per package"}) {
		t.Errorf("option 1 %+v", d.Options[0])
	}
	eq(t, "why kept", d.Options[0].Why, "")
	if d.Options[1].Pros != nil || d.Options[1].Cons != nil {
		t.Errorf("option 2 %+v", d.Options[1])
	}
	h.ok("decisions_update", obj(t, `{"id":"d1","summary":"Added option 3, Both","addOptions":[{"label":"Both","changes":"c","why":"no move needed","whyNot":"two places to look"}]}`))
	o := h.one("d1").Options[2]
	if !reflect.DeepEqual(o.Pros, []string{"no move needed"}) || !reflect.DeepEqual(o.Cons, []string{"two places to look"}) {
		t.Errorf("option 3 %+v", o)
	}
}

func TestProsAndConsMustBeStringsAndWhyASentence(t *testing.T) {
	good := obj(t, goodJSON)
	opts := func(s string) any { return obj(t, `{"o":`+s+`}`)["o"] }
	eq(t, "pros", validateAdd(with(good, "options", opts(`[{"label":"A","pros":["fine",3]}]`)), nil), "decisions_add refused: option 1 pros must be a list of short phrases (strings), or left out.")
	eq(t, "cons", validateAdd(with(good, "options", opts(`[{"label":"A","cons":{"a":1}}]`)), nil), "decisions_add refused: option 1 cons must be a list of short phrases (strings), or left out.")
	eq(t, "why", validateAdd(with(good, "options", opts(`[{"label":"A","why":3}]`)), nil), "decisions_add refused: option 1 why must be a sentence (a string), or left out.")
	eq(t, "whyNot", validateAdd(with(good, "options", opts(`[{"label":"A","whyNot":["x"]}]`)), nil), "decisions_add refused: option 1 whyNot must be a sentence (a string), or left out.")
	eq(t, "notChosen", validateAdd(with(good, "options", opts(`[{"label":"A","notChosen":["x"]}]`)), nil), "decisions_add refused: option 1 notChosen must be a sentence (a string), or left out.")
	h := newHarness(t)
	h.ok("decisions_add", good)
	eq(t, "update why", h.denied("decisions_update", obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":"B","changes":"c","why":true}]}`)), "decisions_update refused: option 3 why must be a sentence (a string), or left out.")
	eq(t, "update pros", h.denied("decisions_update", obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":"B","changes":"c","pros":[null]}]}`)), "decisions_update refused: option 3 pros must be a list of short phrases (strings), or left out.")
}

func TestTheRecommendedOptionHasNoNotChosen(t *testing.T) {
	good := obj(t, goodJSON)
	options := obj(t, `{"o":[{"label":"A","changes":"a","notChosen":"why not"},{"label":"B","changes":"b"}]}`)["o"]
	eq(t, "recommended", validateAdd(with(good, "options", options, "recommendation", map[string]any{"option": 1, "reason": "r"}), nil),
		"decisions_add refused: option 1 is the recommended one, so it has no notChosen. Leave it out, or give it to the options you didn't recommend.")
	eq(t, "not recommended", validateAdd(with(good, "options", options, "recommendation", map[string]any{"option": 2, "reason": "r"}), nil), "")
	h := newHarness(t)
	h.ok("decisions_add", with(good, "options", obj(t, `{"o":[{"label":"A","changes":"a"},{"label":"B","changes":"b"}]}`)["o"]))
	eq(t, "update recommends it", h.denied("decisions_update", obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":"C","changes":"c","notChosen":"x"}],"recommendation":{"option":3,"reason":"r"}}`)),
		"decisions_update refused: option 3 is the recommended one, so it has no notChosen. Leave it out, or give it to the options you didn't recommend.")
	h.ok("decisions_update", obj(t, `{"id":"d1","summary":"s","addOptions":[{"label":"C","changes":"c","notChosen":"x"}]}`))
}

func TestSupersedesMarksTheEarlierDecision(t *testing.T) {
	h := newHarness(t)
	good := obj(t, goodJSON)
	h.ok("decisions_add", good)
	eq(t, "result", h.ok("decisions_add", with(good, "title", "Where the config file lives now", "supersedes", "d1")), "Added d2 to the pane. 1 open.")
	old := h.one("d1")
	eq(t, "state", old.State, "superseded")
	eq(t, "supersededBy", old.SupersededBy, "d2")
	eq(t, "thread", old.Thread[len(old.Thread)-1].Text, "Replaced by d2, Where the config file lives now.")
	eq(t, "supersedes", h.one("d2").Supersedes, "d1")
	eq(t, "changed", strings.Join(h.changed, ","), "d1,d1,d2")
}

func TestSupersedesIsRefusedForUnknownStandingAndOtherSessions(t *testing.T) {
	h := newHarness(t)
	good := obj(t, goodJSON)
	eq(t, "unknown", h.denied("decisions_add", with(good, "supersedes", "d9")), "decisions_add refused: supersedes d9: no such decision in this session. decisions_list shows its open ones.")
	first := &store.Decision{Kind: "choice", Title: "t", Scenario: "s", Options: []store.Option{{ID: 1, Label: "a"}}, Session: "session-1"}
	if err := h.st.Add(first); err != nil {
		t.Fatal(err)
	}
	first.State = "withdrawn"
	h.write(first)
	eq(t, "withdrawn", h.denied("decisions_add", with(good, "supersedes", first.ID)), "decisions_add refused: supersedes "+first.ID+": it is already withdrawn.")
	replaced := &store.Decision{Kind: "choice", Title: "t", Scenario: "s", Options: []store.Option{{ID: 1, Label: "a"}}, Session: "session-1"}
	if err := h.st.Add(replaced); err != nil {
		t.Fatal(err)
	}
	replaced.State = "superseded"
	h.write(replaced)
	eq(t, "superseded", h.denied("decisions_add", with(good, "supersedes", replaced.ID)), "decisions_add refused: supersedes "+replaced.ID+": it is already superseded.")
	other := &store.Decision{Kind: "choice", Title: "t", Scenario: "s", Options: []store.Option{{ID: 1, Label: "a"}}, Session: "session-2"}
	if err := h.st.Add(other); err != nil {
		t.Fatal(err)
	}
	eq(t, "other session", h.denied("decisions_add", with(good, "supersedes", other.ID)), "decisions_add refused: supersedes "+other.ID+": no such decision in this session. decisions_list shows its open ones.")
	eq(t, "stored", len(h.mine()), 2)
}

func TestAddProblemIsCheckedAndStoredAsClaudes(t *testing.T) {
	good := obj(t, goodJSON)
	eq(t, "not text", validateAdd(with(good, "problem", 3), nil), "decisions_add refused: problem must be one line of text.")
	eq(t, "too long", validateAdd(with(good, "problem", strings.Repeat("x", 141)), nil), "decisions_add refused: problem is at most 140 characters. Say what the decision is about in one shorter line.")
	h := newHarness(t)
	h.ok("decisions_add", with(good, "problem", "  Where settings are read from  "))
	d := h.mine()[0]
	eq(t, "problem", d.Problem, "Where settings are read from")
	eq(t, "problemBy", d.ProblemBy, "claude")
}

// The threshold: under the project's step a decision is Claude's call.

func TestAddUnderStepIsCheckedBeforeItIsTaken(t *testing.T) {
	h := newHarness(t)
	h.project = "pantry"
	text := h.ok("decisions_add", with(obj(t, goodJSON), "impact", "easy-to-undo"))
	eq(t, "answer", text, "Added d1. It's being checked before it's taken as your call; carry on with other work, and the result arrives with a hook.")
	d := h.one("d1")
	eq(t, "state", d.State, "open")
	eq(t, "section", d.Section, "needs-you")
	eq(t, "decidedBy", d.DecidedBy, "")
	if !d.Checking {
		t.Error("not marked checking")
	}
	if d.Step != nil || d.Answer != nil || d.SentAt != "" {
		t.Errorf("taken before the check: step %v answer %+v sentAt %q", d.Step, d.Answer, d.SentAt)
	}
	eq(t, "checks", strings.Join(h.checks, ","), "pantry-0123abcd d1")
	eq(t, "changed", strings.Join(h.changed, ","), "d1")

	// It waits for the user in needs-you, whatever section Claude gave.
	h.ok("decisions_add", with(titled(t, goodJSON, "Which logger to use"), "impact", "easy-to-undo", "section", "claudes-call"))
	if d := h.one("d2"); !d.Checking || d.Section != "needs-you" {
		t.Errorf("d2 checking %v in %s", d.Checking, d.Section)
	}
	h.checks = nil

	// Above the step there's nothing to check.
	h.ok("decisions_add", titled(t, goodJSON, "Ship the build to staging"))
	if h.one("d3").Checking || len(h.checks) != 0 {
		t.Errorf("d3 checking %v, checks %v", h.one("d3").Checking, h.checks)
	}
}

// With nothing to check it, a decision under the step waits for the user.
func TestAddUnderStepWithNoCheckWaitsForA(t *testing.T) {
	h := newHarness(t)
	h.noCheck = true
	eq(t, "answer", h.ok("decisions_add", with(obj(t, goodJSON), "impact", "easy-to-undo")), "Added d1 to the pane. 1 open.")
	d := h.one("d1")
	if d.Checking || d.State != "open" || d.DecidedBy != "" {
		t.Errorf("checking %v state %s decidedBy %q", d.Checking, d.State, d.DecidedBy)
	}
}

// Take is what a passed check does: the recommended option, sent, as
// Claude's call under the step.
func TestTake(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", with(obj(t, goodJSON), "impact", "easy-to-undo"))
	d := h.one("d1")
	text := Take(d, 3)
	eq(t, "text", text, "option 1, Project root")
	eq(t, "state", d.State, "sent")
	eq(t, "section", d.Section, "claudes-call")
	eq(t, "decidedBy", d.DecidedBy, "claude")
	if d.Checking {
		t.Error("still checking")
	}
	if d.Step == nil || *d.Step != 3 {
		t.Errorf("step %v, want 3", d.Step)
	}
	if d.Answer == nil || d.Answer.Option == nil || *d.Answer.Option != 1 || d.Answer.AnsweredAt == "" || d.SentAt == "" {
		t.Errorf("answer %+v sentAt %q", d.Answer, d.SentAt)
	}
}

func TestAddNotTakenAboveStep(t *testing.T) {
	h := newHarness(t)
	h.project = "pantry"
	eq(t, "changes outcome on step 2", h.ok("decisions_add", obj(t, goodJSON)), "Added d1 to the pane. 1 open.")
	d := h.one("d1")
	eq(t, "state", d.State, "open")
	eq(t, "section", d.Section, "needs-you")
	eq(t, "decidedBy", d.DecidedBy, "")
	if d.Step != nil || d.Answer != nil {
		t.Errorf("not taken but has step %v answer %+v", d.Step, d.Answer)
	}

	if err := h.steps.SetProject("pantry", 4); err != nil {
		t.Fatal(err)
	}
	eq(t, "leaves the machine on step 4", h.ok("decisions_add", with(titled(t, goodJSON, "Ship the build to staging"), "impact", "leaves-machine")), "Added d2 to the pane. 2 open.")
	eq(t, "question on step 4", h.ok("decisions_add", obj(t, `{"kind":"question","impact":"easy-to-undo","title":"Which account","scenario":"s","checked":"Read the code and ran it to see what it does.","ifNothing":"The person keeps hitting the same problem every day."}`)), "Added d3 to the pane. 3 open.")
	eq(t, "task on step 4", h.ok("decisions_add", obj(t, `{"kind":"go-ahead","isTask":true,"impact":"easy-to-undo","title":"Sign in","scenario":"s","checked":"Read the login flow and ran it twice."}`)), "Added d4 to the pane. 4 open.")

	if err := h.steps.SetProject("pantry", 1); err != nil {
		t.Fatal(err)
	}
	eq(t, "easy to undo on step 1", h.ok("decisions_add", with(titled(t, goodJSON, "Which colour the banner uses"), "impact", "easy-to-undo")), "Added d5 to the pane. 5 open.")
}

// Step 4 on the session alone asks before anything leaves the machine too.
func TestASessionOnAutoStillAsksBeforeAnythingLeaves(t *testing.T) {
	h := newHarness(t)
	h.project = "pantry"
	if err := h.steps.SetTab("t1", 4); err != nil {
		t.Fatal(err)
	}
	eq(t, "leaves the machine", h.ok("decisions_add", with(obj(t, goodJSON), "impact", "leaves-machine")), "Added d1 to the pane. 1 open.")
	eq(t, "changes the outcome", h.ok("decisions_add", with(titled(t, goodJSON, "Which logger to use"), "impact", "changes-outcome")), "Added d2. It's being checked before it's taken as your call; carry on with other work, and the result arrives with a hook.")
}

func TestAddJudgedAgainstItsOwnProject(t *testing.T) {
	h := newHarness(t)
	if err := h.steps.SetProject("garden", 3); err != nil {
		t.Fatal(err)
	}
	h.project = "pantry"
	eq(t, "pantry is on step 2", h.ok("decisions_add", obj(t, goodJSON)), "Added d1 to the pane. 1 open.")
	h.project = "garden"
	eq(t, "garden is on step 3", h.ok("decisions_add", titled(t, goodJSON, "Which logger to use")), "Added d2. It's being checked before it's taken as your call; carry on with other work, and the result arrives with a hook.")
	h.project = ""
	eq(t, "no project is step 2", h.ok("decisions_add", titled(t, goodJSON, "Ship the build to staging")), "Added d3 to the pane. 3 open.")
}

func TestAddStoresWaiting(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", with(obj(t, goodJSON), "waiting", "carrying-on"))
	eq(t, "waiting", h.mine()[0].Waiting, "carrying-on")
}

func TestAddRefusesBlockedWithoutBlocks(t *testing.T) {
	h := newHarness(t)
	eq(t, "refusal", h.denied("decisions_add", with(obj(t, goodJSON), "waiting", "blocked")), "decisions_add refused: waiting is blocked, so say what can't go on in blocks")
	eq(t, "stored", len(h.mine()), 0)
	h.ok("decisions_add", with(with(obj(t, goodJSON), "waiting", "blocked"), "blocks", "The migration"))
	eq(t, "stored with blocks", h.mine()[0].Waiting, "blocked")
}

func TestAddRefusesUnknownWaiting(t *testing.T) {
	h := newHarness(t)
	eq(t, "refusal", h.denied("decisions_add", with(obj(t, goodJSON), "waiting", "soon")), "decisions_add refused: waiting must be one of blocked (say what can't go on in blocks), carrying-on (with your recommendation meanwhile).")
	eq(t, "stored", len(h.mine()), 0)
}

func TestAddLeavesWaitingOutWhenNotGiven(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	eq(t, "waiting", h.mine()[0].Waiting, "")
}

func (h *harness) writeRecord(summary string) {
	h.t.Helper()
	err := store.WriteSession(h.st.Dir(), &store.SessionRecord{
		Version: 1, Session: h.session, Title: "Expired sign-in", Summary: summary,
		Now: &store.SessionNow{Text: "Writing the redirect"},
		Plan: []store.PlanItem{
			{Text: "Spec", Status: "done"},
			{Text: "Build", Status: "active", Steps: []store.PlanItem{{Text: "Store fields", Status: "active"}}},
		},
		Links: []store.SessionLink{},
	})
	if err != nil {
		h.t.Fatal(err)
	}
}

func TestAddCopiesTheSessionContext(t *testing.T) {
	h := newHarness(t)
	h.writeRecord("Two sentences.")
	h.ok("decisions_add", obj(t, goodJSON))
	want := &store.Context{Title: "Expired sign-in", Summary: "Two sentences.", Now: "Writing the redirect", Step: "Store fields"}
	if got := h.mine()[0].Context; !reflect.DeepEqual(got, want) {
		t.Errorf("context %+v", got)
	}
}

func TestAddContextIsAsItWas(t *testing.T) {
	h := newHarness(t)
	h.writeRecord("Before.")
	h.ok("decisions_add", obj(t, goodJSON))
	h.writeRecord("After.")
	eq(t, "summary", h.mine()[0].Context.Summary, "Before.")
}

func TestContextFromLeavesEmptyOut(t *testing.T) {
	if contextFrom(nil) != nil || contextFrom(&store.SessionRecord{}) != nil {
		t.Error("expected nil")
	}
	c := contextFrom(&store.SessionRecord{Plan: []store.PlanItem{{Text: "Build", Status: "active"}}})
	if c == nil || c.Step != "Build" {
		t.Errorf("context %+v", c)
	}
}

const wantNoRecord = "decisions_add refused: this session has no record, so the person would see no context beside the decision. Call decisions_session first, then add it again."

func TestAddWithoutARecordIsRefusedAndStoresNothing(t *testing.T) {
	h := newHarness(t)
	h.noRecord = true
	h.withClarity = true
	eq(t, "refusal", h.denied("decisions_add", obj(t, goodJSON)), wantNoRecord)
	eq(t, "stored", len(h.mine()), 0)
	eq(t, "clarity checks", len(h.clarity), 0)
	eq(t, "checks", len(h.checks), 0)
}

func TestAddWithABrokenRecordIsRefused(t *testing.T) {
	h := newHarness(t)
	h.withClarity = true
	if err := os.MkdirAll(h.st.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.SessionFile(h.st.Dir(), h.session), []byte(`{`), 0o644); err != nil {
		t.Fatal(err)
	}
	eq(t, "refusal", h.denied("decisions_add", obj(t, goodJSON)), wantNoRecord)
	eq(t, "stored", len(h.mine()), 0)
	eq(t, "clarity checks", len(h.clarity), 0)
}

func TestAddStoresClarityCheckAndAsksForTheCheck(t *testing.T) {
	h := newHarness(t)
	h.withClarity = true
	eq(t, "reply", h.ok("decisions_add", obj(t, goodJSON)), ClarityWaitText("d1"))
	if h.wait == nil {
		t.Fatal("no wait handed back")
	}
	d := h.one("d1")
	eq(t, "state", d.State, store.StateClarityCheck)
	if d.Checking {
		t.Error("marked checking before the clarity check passed")
	}
	eq(t, "clarity checks", strings.Join(h.clarity, ","), "pantry-0123abcd d1")
	eq(t, "changed", strings.Join(h.changed, ","), "d1")

	// One the step would take isn't sent to the impact check yet.
	h.project = "pantry"
	if err := h.steps.SetProject("pantry", 3); err != nil {
		t.Fatal(err)
	}
	eq(t, "reply under step", h.ok("decisions_add", with(titled(t, goodJSON, "Which logger to use"), "impact", "easy-to-undo")), ClarityWaitText("d2"))
	if d := h.one("d2"); d.Checking || d.State != store.StateClarityCheck {
		t.Errorf("d2 checking %v state %s", d.Checking, d.State)
	}
	eq(t, "checks", len(h.checks), 0)
	eq(t, "clarity checks", strings.Join(h.clarity, ","), "pantry-0123abcd d1,pantry-0123abcd d2")
}

func TestAddWithClarityLeavesTheReplacedOneStanding(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	h.withClarity = true
	h.ok("decisions_add", with(obj(t, goodJSON), "title", "Where the config file lives now", "supersedes", "d1"))
	eq(t, "d1 state", h.one("d1").State, "open")
	eq(t, "d1 supersededBy", h.one("d1").SupersededBy, "")
	eq(t, "d2 supersedes", h.one("d2").Supersedes, "d1")
}

func TestAddWithoutClarityHandsBackNoWait(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	if h.wait != nil {
		t.Error("a wait with no clarity check")
	}
}

func TestReplyTexts(t *testing.T) {
	eq(t, "added", AddedText("d3", 2), "Added d3 to the pane. 2 open.")
	eq(t, "checking", CheckingText("d3"), "Added d3. It's being checked before it's taken as your call; carry on with other work, and the result arrives with a hook.")
	eq(t, "clarity", ClarityWaitText("d3"), "Added d3. It's being checked for clarity; if it's sent back you'll hear why in a note.")
}

func TestWaitingIsOpenOrLive(t *testing.T) {
	for _, s := range []string{"open", "live"} {
		if !Waiting(s) {
			t.Errorf("%s not waiting", s)
		}
	}
	for _, s := range []string{"clarity-check", "sent", "withdrawn", "superseded", "parked"} {
		if Waiting(s) {
			t.Errorf("%s waiting", s)
		}
	}
}

func TestSupersedeMarksTheReplacedOne(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	h.withClarity = true
	h.ok("decisions_add", with(obj(t, goodJSON), "title", "Newer", "supersedes", "d1"))
	got, err := Supersede(h.st, h.one("d2"))
	if err != nil || got == nil {
		t.Fatalf("supersede %v %v", got, err)
	}
	d1 := h.one("d1")
	eq(t, "state", d1.State, "superseded")
	eq(t, "supersededBy", d1.SupersededBy, "d2")
	eq(t, "thread", d1.Thread[len(d1.Thread)-1].Text, "Replaced by d2, Newer.")
	if again, err := Supersede(h.st, h.one("d2")); err != nil || again != nil {
		t.Errorf("second supersede %v %v", again, err)
	}
	if none, err := Supersede(h.st, h.one("d1")); err != nil || none != nil {
		t.Errorf("nothing to supersede %v %v", none, err)
	}
}

func TestSupersedesIsRefusedWhileTheTargetIsBeingChecked(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	d1 := h.one("d1")
	d1.State = store.StateClarityCheck
	h.write(d1)
	eq(t, "checking", h.denied("decisions_add", with(obj(t, goodJSON), "supersedes", "d1")), "decisions_add refused: d1 is still being checked for clarity. Wait for it to settle (at most 20 seconds), then add again.")
}

func TestAddKeepsAnOptionsRun(t *testing.T) {
	h := newHarness(t)
	good := with(obj(t, goodJSON), "options", []any{
		map[string]any{"label": "Push", "changes": "pushes the branch", "run": "git push origin side-bar"},
		map[string]any{"label": "Wait", "changes": "nothing is pushed"},
	})
	h.ok("decisions_add", good)
	opts := h.mine()[0].Options
	eq(t, "option 1 run", opts[0].Run, "git push origin side-bar")
	eq(t, "option 2 run", opts[1].Run, "")
}

func TestAddRefusesAMultiLineRun(t *testing.T) {
	good := with(obj(t, goodJSON), "options", []any{
		map[string]any{"label": "Push", "run": "a\nb"},
	})
	got := validateAdd(good, nil)
	if !strings.Contains(got, "run is one line") {
		t.Errorf("got %q", got)
	}
}

func TestAddRefusesACarriageReturnOrNonStringRun(t *testing.T) {
	good := obj(t, goodJSON)
	cr := with(good, "options", []any{map[string]any{"label": "Push", "run": "a\rb"}})
	eq(t, "cr", validateAdd(cr, nil), "decisions_add refused: run is one line. Put the command on one line.")
	num := with(good, "options", []any{map[string]any{"label": "Push", "run": 5}})
	eq(t, "non-string", validateAdd(num, nil), "decisions_add refused: option 1 run must be a string, or left out.")
}

func optionsOf(n int) []any {
	var out []any
	for i := 0; i < n; i++ {
		out = append(out, map[string]any{"label": fmt.Sprintf("Option %d", i+1), "changes": "Claude does something"})
	}
	return out
}

func TestFindingTakesClaudesOptionsAndAddsNotSure(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", with(obj(t, findingJSON), "options", optionsOf(2)))
	d := h.mine()[0]
	eq(t, "count", len(d.Options), 3)
	eq(t, "last", d.Options[2].Label, "Not sure, explain more")
	eq(t, "last changes", d.Options[2].Changes, "Claude explains in the pane and asks again")
	for i, o := range d.Options {
		eq(t, "id", o.ID, i+1)
	}
	eq(t, "rec", d.Recommendation.Option, 1)
	eq(t, "rec past Claude's options", validateAdd(with(obj(t, findingJSON), "options", optionsOf(2), "recommendation", map[string]any{"option": 3, "reason": "r"}), nil),
		"decisions_add refused: recommendation.option must be the number of one of the options, from 1. Give the one you'd pick, even when it's close, and why in reason.")
}

func TestFindingRefusesOneOrTwelveOptions(t *testing.T) {
	want := "decisions_add refused: a finding needs 2 to 11 options, each saying what happens next."
	eq(t, "one", validateAdd(with(obj(t, findingJSON), "options", optionsOf(1)), nil), want)
	eq(t, "twelve", validateAdd(with(obj(t, findingJSON), "options", optionsOf(12)), nil), want)
	eq(t, "none", validateAdd(without(obj(t, findingJSON), "options"), nil), want)
	eq(t, "eleven", validateAdd(with(obj(t, findingJSON), "options", optionsOf(11)), nil), "")
}

func TestGoAheadAndAssumptionTakeExactlyTwo(t *testing.T) {
	goAhead := with(obj(t, findingJSON), "kind", "go-ahead")
	assumption := with(obj(t, findingJSON), "kind", "assumption")
	wantGo := "decisions_add refused: a go-ahead needs exactly 2 options: going ahead first, holding off second."
	wantAs := "decisions_add refused: an assumption needs exactly 2 options: carrying on as assumed first, changing course second."
	for _, n := range []int{1, 3} {
		eq(t, "go-ahead", validateAdd(with(goAhead, "options", optionsOf(n)), nil), wantGo)
		eq(t, "assumption", validateAdd(with(assumption, "options", optionsOf(n)), nil), wantAs)
	}
	eq(t, "go-ahead two", validateAdd(goAhead, nil), "")
	h := newHarness(t)
	h.ok("decisions_add", goAhead)
	eq(t, "stored two", len(h.mine()[0].Options), 2)
}

func TestOldShapedGoAheadIsRefusedNamingCheckedFirst(t *testing.T) {
	old := obj(t, `{"kind":"go-ahead","impact":"changes-outcome","title":"Push the branch","scenario":"s","recommendation":{"option":1,"reason":"r"}}`)
	needs := "a go-ahead needs exactly 2 options: going ahead first, holding off second."
	eq(t, "all at once, checked first", validateAdd(old, nil), "decisions_add refused: checked is required. Say what you looked at before asking (the code, other branches, earlier decisions, the running thing) and call again. If checking settled it, don't ask. "+
		"ifNothing is required. Say what breaks or stays broken if nobody acts, in the person's terms, and call again. "+needs)
	eq(t, "only options", validateAdd(with(old, "checked", "Read the code and ran it to see what it does.", "ifNothing", "The branch stays on this machine only."), nil),
		"decisions_add refused: "+needs)
}

func TestTaskKeepsDoneAndCantDoIt(t *testing.T) {
	task := obj(t, `{"kind":"go-ahead","impact":"leaves-machine","isTask":true,"title":"Sign in to staging","scenario":"Run the login command.","checked":"Read the login flow and ran it twice."}`)
	eq(t, "from Claude", validateAdd(with(task, "options", optionsOf(2)), nil),
		"decisions_add refused: options: the options of a task are fixed (1 Done, 2 Can't do it). Leave options out and call again.")
	h := newHarness(t)
	h.ok("decisions_add", task)
	d := h.mine()[0]
	eq(t, "labels", d.Options[0].Label+","+d.Options[1].Label, "Done,Can't do it")
}

func TestAddStoresAShortTitleForTheTabs(t *testing.T) {
	h := newHarness(t)
	good := obj(t, goodJSON)
	h.ok("decisions_add", with(good, "short", "  Push to main "))
	eq(t, "short", h.mine()[0].Short, "Push to main")
	eq(t, "too long", h.denied("decisions_add", with(with(good, "title", "Another"), "short", strings.Repeat("long ", 9))), "decisions_add refused: short is the title in at most 28 characters, such as \"Toast length\".")
}
