package tools

import "testing"

func TestRefusesNoChecked(t *testing.T) {
	good := obj(t, goodJSON)
	eq(t, "missing", validateAdd(without(good, "checked"), nil),
		"decisions_add refused: checked is required. Say what you looked at before asking (the code, other branches, earlier decisions, the running thing) and call again. If checking settled it, don't ask.")
	eq(t, "short", validateAdd(with(good, "checked", "looked"), nil),
		"decisions_add refused: checked is too short to say what you looked at. Name what you read or ran and what it showed, and call again.")
}

func TestRefusesNoIfNothing(t *testing.T) {
	good := obj(t, goodJSON)
	eq(t, "missing", validateAdd(without(good, "ifNothing"), nil),
		"decisions_add refused: ifNothing is required. Say what breaks or stays broken if nobody acts, in the person's terms, and call again.")
	eq(t, "short", validateAdd(with(good, "ifNothing", "it breaks"), nil),
		"decisions_add refused: ifNothing is too short to say what happens if nothing is done. Say what breaks or stays broken if nobody acts, in the person's terms, and call again.")
	task := obj(t, `{"kind":"go-ahead","isTask":true,"impact":"easy-to-undo","title":"Sign in","scenario":"s","checked":"Read the login flow and ran it twice."}`)
	eq(t, "task", validateAdd(task, nil), "")
}

func TestRefusesAnOptionWithoutNext(t *testing.T) {
	good := obj(t, goodJSON)
	options := []any{
		map[string]any{"label": "Project root", "changes": "one file, shared by every package"},
		map[string]any{"label": "Per package", "changes": ""},
	}
	eq(t, "option 2", validateAdd(with(good, "options", options), nil),
		"decisions_add refused: option 2 has no changes. Say what you will do next if it's picked, and the command where you'd run one, such as \"I fix the install path on this branch before merging\", and call again.")
}

func TestRefusesNoRecommendationOnEveryKindButQuestionAndTask(t *testing.T) {
	for _, kind := range []string{"go-ahead", "finding", "assumption"} {
		in := map[string]any{"kind": kind, "impact": "easy-to-undo", "title": "Search ranking: exact matches sort low", "scenario": "s",
			"checked": "Read the ranking code and ran a search.", "ifNothing": "Exact matches keep sorting below partial ones.",
			"options": []any{map[string]any{"label": "A", "changes": "a"}, map[string]any{"label": "B", "changes": "b"}}}
		eq(t, kind, validateAdd(in, nil),
			"decisions_add refused: recommendation is required for a "+kind+". Give the number of the option you'd pick and why, and call again.")
	}
	q := obj(t, `{"kind":"question","impact":"easy-to-undo","title":"Which account","scenario":"s","checked":"Read the config and the earlier answers.","ifNothing":"The deploy keeps using the wrong account."}`)
	eq(t, "question", validateAdd(q, nil), "")
	task := obj(t, `{"kind":"go-ahead","isTask":true,"impact":"easy-to-undo","title":"Sign in","scenario":"s","checked":"Read the login flow and ran it twice."}`)
	eq(t, "task", validateAdd(task, nil), "")
}

func TestRefusesATicketInTheTitle(t *testing.T) {
	good := obj(t, goodJSON)
	for _, title := range []string{"Close AB-642 as covered", "Post the review on PR 12", "Not #12", "ADR-7 approver", "Revisit d39",
		// An accepted false positive: a review label is just as opaque to a cold reader.
		"CR-1 wording"} {
		match := ticketIn(title)
		if match == "" {
			t.Errorf("%q: no ticket found", title)
			continue
		}
		eq(t, title, validateAdd(with(good, "title", title), nil),
			`decisions_add refused: title has "`+match+`". Say what it is in plain words (put the number in sources) and call again.`)
	}
	eq(t, "match", ticketIn("Close AB-642 as covered"), "AB-642")
	eq(t, "match", ticketIn("Post the review on PR 12"), "PR 12")
	eq(t, "match", ticketIn("Not #12"), "#12")
	eq(t, "match", ticketIn("Revisit d39"), "d39")
	for _, title := range []string{"Move us-east-1 to eu-west-2", "Turn on 2FA", "S3 bucket name", "Ship 0.8.0", "UTF-8 handling", "SHA-256 of the file", "ISO-8601 dates"} {
		eq(t, title, validateAdd(with(good, "title", title), nil), "")
	}
}

func TestRefusesTwoQuestionsInOneTitle(t *testing.T) {
	good := obj(t, goodJSON)
	eq(t, "two", validateAdd(with(good, "title", "Push it? And tag it?"), nil),
		"decisions_add refused: title asks more than one question. Add one decision per question.")
	eq(t, "one", validateAdd(with(good, "title", "Push it and tag it?"), nil), "")
}

func TestTicketInNegatives(t *testing.T) {
	for _, title := range []string{"Escape &#39; in names", "C#1 support", "PRO 4 plan"} {
		eq(t, title, ticketIn(title), "")
	}
}

func TestRefusalOrderRecommendationBeforeTitle(t *testing.T) {
	in := obj(t, `{"kind":"finding","impact":"easy-to-undo","title":"Close AB-642 as covered","scenario":"s","checked":"Read the code and ran it twice.","ifNothing":"The bug stays in the pane for everyone.","options":[{"label":"A","changes":"a"},{"label":"B","changes":"b"}]}`)
	eq(t, "order", validateAdd(in, nil),
		"decisions_add refused: recommendation is required for a finding. Give the number of the option you'd pick and why, and call again.")
}

func TestAnOptionWithBlankOrMissingChangesIsRefused(t *testing.T) {
	good := obj(t, goodJSON)
	want := "decisions_add refused: option 2 has no changes. Say what you will do next if it's picked, and the command where you'd run one, such as \"I fix the install path on this branch before merging\", and call again."
	blank := []any{map[string]any{"label": "A", "changes": "a"}, map[string]any{"label": "B", "changes": ""}}
	missing := []any{map[string]any{"label": "A", "changes": "a"}, map[string]any{"label": "B"}}
	eq(t, "blank", validateAdd(with(good, "options", blank), nil), want)
	eq(t, "missing", validateAdd(with(good, "options", missing), nil), want)
}

func TestForWhomAndFollowsUpAreStored(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", with(obj(t, goodJSON), "forWhom", "  the support team ", "followsUp", " Support re-runs the import "))
	d := h.mine()[0]
	eq(t, "forWhom", d.ForWhom, "the support team")
	eq(t, "followsUp", d.FollowsUp, "Support re-runs the import")
	eq(t, "checked", d.Checked, "Read how every other tool finds its config and ran the api package.")
}

// An old-shaped add is told everything it's missing at once, so it needs one
// retry.
func TestOneRefusalNamesEveryMissingField(t *testing.T) {
	old := without(obj(t, findingJSON), "checked", "ifNothing", "options", "recommendation")
	eq(t, "all four", validateAdd(old, nil), "decisions_add refused: "+
		"checked is required. Say what you looked at before asking (the code, other branches, earlier decisions, the running thing) and call again. If checking settled it, don't ask. "+
		"ifNothing is required. Say what breaks or stays broken if nobody acts, in the person's terms, and call again. "+
		"a finding needs 2 to 11 options, each saying what happens next. "+
		"recommendation is required for a finding. Give the number of the option you'd pick and why, and call again.")
	bare := []any{map[string]any{"label": "A"}, map[string]any{"label": "B", "changes": "b"}, map[string]any{"label": "C"}}
	eq(t, "two options", validateAdd(with(obj(t, goodJSON), "options", bare), nil),
		"decisions_add refused: options 1 and 3 have no changes. Say what you will do next if each is picked, and the command where you'd run one, such as \"I fix the install path on this branch before merging\", and call again.")
	eq(t, "with scenario and impact", validateAdd(without(obj(t, goodJSON), "scenario", "impact"), nil), "decisions_add refused: "+
		"scenario is required. Write one concrete example of what someone sees or does today, such as \"run from a subfolder, it takes eight seconds walking up to the root\", and call again. "+
		"impact must be one of easy-to-undo (can be changed later without anyone noticing), changes-outcome (changes what gets built or how it behaves), hard-to-undo (deleting, spending, a migration on real data), leaves-machine (a push, a PR, a deploy, a message or a ticket update). Give the one that says what it would take to undo, and call again.")
}

// A task's scenario is its steps, so that is what a task without one is asked for.
func TestATaskWithNoScenarioIsAskedForItsSteps(t *testing.T) {
	task := obj(t, `{"kind":"go-ahead","isTask":true,"impact":"easy-to-undo","title":"Sign in to the test account","checked":"Opened the app: it asks for a sign-in."}`)
	eq(t, "steps", validateAdd(task, nil), "decisions_add refused: scenario is required. Write the steps the person takes, and call again.")
}

// An outcome is mostly for a decision that's settled, which decisions_list leaves out.
func TestOutcomeOnAnUnknownDecisionSaysHowToFindIt(t *testing.T) {
	eq(t, "unknown", newHarness(t).denied("decisions_outcome", map[string]any{"id": "d9", "did": "x"}),
		"decisions_outcome refused: d9: no such decision in this session. decisions_get reads one by its id.")
}
