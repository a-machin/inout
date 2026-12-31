package tools

import (
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

var dupeNow = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

func dupeDecision(id, title, state string) *store.Decision {
	return &store.Decision{ID: id, Title: title, State: state}
}

func answeredAgo(d *store.Decision, ago time.Duration, option *int, text string) *store.Decision {
	d.State = "answered"
	d.Answer = &store.Answer{Option: option, Text: text, AnsweredAt: dupeNow.Add(-ago).Format(time.RFC3339Nano)}
	return d
}

func TestDuplicateOfAnOpenOneIsRefused(t *testing.T) {
	all := []*store.Decision{dupeDecision("d31", "Whether staging keeps the API docs", "open")}
	eq(t, "refusal", duplicateRefusal(all, "", "Whether staging keeps API docs", nil, dupeNow),
		`decisions_add refused: this looks like d31 "Whether staging keeps the API docs", still open. If the question has changed, add it again with supersedes: d31 and say in the example what changed.`)
	for _, state := range []string{"clarity-check", "ready", "parked", "live"} {
		all[0].State = state
		if duplicateRefusal(all, "", "Whether staging keeps API docs", nil, dupeNow) == "" {
			t.Errorf("%s should count as open", state)
		}
	}
}

func TestDuplicateOfAnAnsweredOneGivesTheAnswer(t *testing.T) {
	d := dupeDecision("d31", "Whether staging keeps the API docs", "open")
	d.Options = []store.Option{{ID: 1, Label: "Drop them"}, {ID: 2, Label: "Keep them, behind sign-in"}}
	answeredAgo(d, 3*time.Hour, intp(2), "")
	eq(t, "refusal", duplicateRefusal([]*store.Decision{d}, "", "Whether staging keeps API docs", nil, dupeNow),
		`decisions_add refused: this looks like d31 "Whether staging keeps the API docs", answered 3h ago: option 2 "Keep them, behind sign-in". Act on that answer; if this moves on from it, name it in followsUp and say in the example what changed.`)
}

func TestAnsweredAgeAndTypedAnswer(t *testing.T) {
	long := "Keep them but only for the support team and only until the next release goes out, then review"
	cases := []struct {
		ago  time.Duration
		want string
	}{
		{20 * time.Minute, "20m ago"},
		{5 * time.Hour, "5h ago"},
		{47 * time.Hour, "47h ago"},
		{50 * time.Hour, "2d ago"},
	}
	for _, c := range cases {
		d := answeredAgo(dupeDecision("d1", "Whether staging keeps the API docs", "answered"), c.ago, nil, long)
		got := duplicateRefusal([]*store.Decision{d}, "", "Whether staging keeps API docs", nil, dupeNow)
		want := `decisions_add refused: this looks like d1 "Whether staging keeps the API docs", answered ` + c.want + `: "Keep them but only for the support team and only until the n". Act on that answer; if this moves on from it, name it in followsUp and say in the example what changed.`
		eq(t, c.want, got, want)
	}
}

func TestFollowsUpAndSupersedesSkipThatOne(t *testing.T) {
	all := []*store.Decision{dupeDecision("d31", "Whether staging keeps the API docs", "open")}
	eq(t, "skipped", duplicateRefusal(all, "", "Whether staging keeps API docs", []string{"d31"}, dupeNow), "")

	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	first := h.mine()[0]
	again := with(obj(t, goodJSON), "title", "Where the config file lives")
	if got := h.denied("decisions_add", again); got == "" {
		t.Fatal("expected refusal")
	}
	h.ok("decisions_add", with(again, "followsUp", "Moves on from "+first.ID+": the file is now per package"))
	eq(t, "stored", len(h.mine()), 2)

	h = newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	h.ok("decisions_add", with(again, "supersedes", h.mine()[0].ID))
	eq(t, "stored", len(h.mine()), 2)
}

func TestMalformedAddGetsItsShapeRefusalFirst(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	got := h.denied("decisions_add", without(obj(t, goodJSON), "scenario"))
	eq(t, "shape", got, "decisions_add refused: scenario is required. Write one concrete example of what someone sees or does today, such as \"run from a subfolder, it takes eight seconds walking up to the root\", and call again.")
}

func TestWithdrawnAndSupersededAreSkipped(t *testing.T) {
	for _, state := range []string{"withdrawn", "superseded"} {
		all := []*store.Decision{dupeDecision("d31", "Whether staging keeps the API docs", state)}
		eq(t, state, duplicateRefusal(all, "", "Whether staging keeps API docs", nil, dupeNow), "")
	}
}

func TestAnsweredOver14DaysAgoIsSkipped(t *testing.T) {
	old := answeredAgo(dupeDecision("d31", "Whether staging keeps the API docs", "answered"), 15*24*time.Hour, intp(1), "")
	eq(t, "old", duplicateRefusal([]*store.Decision{old}, "", "Whether staging keeps API docs", nil, dupeNow), "")
	recent := answeredAgo(dupeDecision("d32", "Whether staging keeps the API docs", "answered"), 13*24*time.Hour, intp(1), "")
	if duplicateRefusal([]*store.Decision{recent}, "", "Whether staging keeps API docs", nil, dupeNow) == "" {
		t.Error("13 days ago should still count")
	}
}

func TestClaudesCallCountsLikeAnyOther(t *testing.T) {
	d := answeredAgo(dupeDecision("d31", "Whether staging keeps the API docs", "sent"), time.Hour, intp(1), "")
	d.DecidedBy, d.Section = "claude", "claudes-call"
	if duplicateRefusal([]*store.Decision{d}, "", "Whether staging keeps API docs", nil, dupeNow) == "" {
		t.Error("a call Claude took should count")
	}
}

// "Approve the inbox build plan" vs "Approve the build plan": words
// {approve, inbox, build, plan} and {approve, build, plan}, overlap 3/4 = 0.75.
func TestDifferentQuestionsBelowTheBarPass(t *testing.T) {
	a, b := titleWords("Approve the inbox build plan"), titleWords("Approve the build plan")
	got := overlap(a, b)
	eq(t, "overlap", got, 0.75)
	all := []*store.Decision{dupeDecision("d1", "Approve the build plan", "open")}
	eq(t, "passes", duplicateRefusal(all, "", "Approve the inbox build plan", nil, dupeNow), "")
}

// titled is a good add with its own title, for tests that add several
// decisions and aren't about repeats.
func titled(t *testing.T, base string, title string) map[string]any {
	t.Helper()
	return with(obj(t, base), "title", title)
}

// Only this session's decisions can be superseded, so a repeat of another
// session's open one is told to use followsUp, and following that works.
func TestARepeatOfAnotherSessionsOpenOneSaysFollowsUp(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	eq(t, "own session", h.denied("decisions_add", obj(t, goodJSON)),
		`decisions_add refused: this looks like d1 "Where the config file lives", still open. If the question has changed, add it again with supersedes: d1 and say in the example what changed.`)
	h.session = "session-2"
	eq(t, "other session", h.denied("decisions_add", obj(t, goodJSON)),
		`decisions_add refused: this looks like d1 "Where the config file lives", still open in another session. If this moves on from it, add it again with followsUp: d1 and say in the example what changed.`)
	h.ok("decisions_add", with(obj(t, goodJSON), "followsUp", "d1"))
}

// One that can't be replaced isn't offered to be: the add would only be refused.
func TestARepeatOfOneThatCantBeReplaced(t *testing.T) {
	const title = "Whether staging keeps the API docs"
	acted := &store.Decision{ID: "d31", Title: title, State: "open", Section: "needs-you", Impact: "easy-to-undo", Outcomes: []store.Outcome{{Did: "Kept them."}}}
	eq(t, "acted on", duplicateRefusal([]*store.Decision{acted}, "", title, nil, dupeNow),
		`decisions_add refused: this looks like d31 "`+title+`", still open and can't be replaced: you have done something on d31 and no check passed its impact, so it stays with the person until they answer. Don't ask it again. If this moves on from it, add it again with followsUp: d31 and say in the example what changed.`)
	checking := &store.Decision{ID: "d31", Title: title, State: store.StateClarityCheck}
	eq(t, "being checked", duplicateRefusal([]*store.Decision{checking}, "", title, nil, dupeNow),
		`decisions_add refused: this looks like d31 "`+title+`", still being checked for clarity. Wait for it to settle (at most 20 seconds). If the question has changed, then add it again with supersedes: d31 and say in the example what changed.`)
	for _, d := range []*store.Decision{acted, checking} {
		if supersedesRefusal(input{"supersedes": "d31"}, []*store.Decision{d}) == "" {
			t.Errorf("%s can be replaced", d.State)
		}
	}
}
