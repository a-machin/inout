package pane

import (
	"strings"
	"testing"
)

func recordText(ls []Line) string {
	var b strings.Builder
	for _, l := range ls {
		b.WriteString(l.Text() + "\n")
	}
	return b.String()
}

// settledView is a decision as the Dashboard opens it, every row, with tab
// pressed.
func settledView(d DashDecision, all []DashDecision, width int) string {
	m := NewOverlay(Config{})
	m.width, m.height, m.have, m.snap = width, 40, true, Snapshot{Overlay: &Overlay{}}
	m = m.openGiven(d, all)
	v := *m.panel
	v.Expanded = true
	body, _ := m.panelBody(v)
	return recordText(body)
}

func fullDecision() DashDecision {
	one := 1
	return DashDecision{
		Decision: Decision{
			ID: "d4", Title: "Where the config lives", Problem: "One file or many", Scenario: "It runs from packages/api.",
			Group: "Config plan", State: "ready", CreatedAt: "2026-01-02T15:04:00Z",
			Options: []Option{
				{ID: 1, Label: "Project root", Changes: "one file", Pros: []string{"one place"}, Cons: []string{"big file"}},
				{ID: 2, Label: "Per package", Pros: []string{"local"}, Cons: []string{"drift"}, NotChosen: "no package needs its own"},
			},
			Recommendation: &Recommendation{Option: 1, Reason: "tools read the root"},
			Answer:         &Answer{Option: &one, Condition: "tests pass", AnsweredAt: "2026-01-02T16:00:00Z"},
			Thread:         []ThreadEntry{{Who: "person", Text: "what about monorepos?", At: "2026-01-02T15:30:00Z"}},
			ToldAt:         "2026-01-02T16:01:00Z", SentAt: "2026-01-02T16:02:00Z",
			Waiting: "blocked", Blocks: "the loader",
			Impact: "hard-to-undo", Clarity: "flagged", ClarityReason: "vague title",
			Context:  &Context{Title: "Loader work", Summary: "Building the loader", Now: "reading files"},
			Outcomes: []Outcome{{At: "2026-01-02T17:00:00Z", Did: "Moved config to the root", Commits: []string{"abc1234"}, Files: []string{"config.go"}}},
		},
		Repo: "r",
	}
}

func TestRecordShowsEveryPart(t *testing.T) {
	d := fullDecision()
	next := DashDecision{Decision: Decision{ID: "d5", Title: "Name of the file", DependsOn: []string{"d4"}}, Repo: "r"}
	got := settledView(d, []DashDecision{d, next}, 80)
	for _, w := range []string{"Session at the time", "Building the loader", "Blocked: the loader", "It runs from packages/api.",
		"one place", "big file", "drift", "Not picked: no package needs its own", "Suggested", "Why: tools read the root",
		"You: Project root", "tests pass", "what about monorepos?", "Asked", "Answered", "Handed to Claude", "Read by Claude",
		"Moved config to the root", "commit abc1234", "file config.go", "Led to", "d5 Name of the file", "flagged: vague title"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
}

func TestRecordWithoutContextOrOutcome(t *testing.T) {
	d := fullDecision()
	d.Context, d.Outcomes = nil, nil
	got := recordText(RecordLines(d, nil, 80))
	for _, w := range []string{"No session record when this was asked", "Nothing recorded yet"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q", w)
		}
	}
}

func isHeading(l Line) bool { return len(l.Segs) > 0 && l.Segs[0].Style.Label }

func TestRecordBareDecision(t *testing.T) {
	d := DashDecision{Decision: Decision{ID: "d1", Title: "Bare"}}
	ls := RecordLines(d, nil, 80)
	for i := 0; i+1 < len(ls); i++ {
		if isHeading(ls[i]) && isHeading(ls[i+1]) {
			t.Errorf("heading %q followed by heading %q", ls[i].Text(), ls[i+1].Text())
		}
	}
	got := recordText(ls)
	for _, w := range []string{"No session record when this was asked", "Nothing recorded yet"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q", w)
		}
	}
	for _, w := range []string{"Options", "Answer", "Conversation", "When", "Led to", "Clarity check"} {
		if strings.Contains(got, w) {
			t.Errorf("bare decision shows %q", w)
		}
	}
}

func TestRecordFitsWidth(t *testing.T) {
	d := fullDecision()
	d.Title = strings.Repeat("a very long title ", 10)
	for _, w := range []int{40, 80, 140} {
		for _, l := range RecordLines(d, nil, w) {
			if DisplayWidth(l.Text()) > w {
				t.Errorf("width %d: line %d wide: %q", w, DisplayWidth(l.Text()), l.Text())
			}
		}
	}
}

func TestRecordWithdrawnAndLedToKeepRepos(t *testing.T) {
	d := DashDecision{Decision: Decision{ID: "d1", Title: "A", State: "withdrawn", Folder: "/s/r-1"}, Repo: "r", WithdrawnBy: "check", WithdrawnReason: "unclear"}
	other := DashDecision{Decision: Decision{ID: "d2", Title: "Elsewhere", DependsOn: []string{"d1"}, Folder: "/s/other-2"}, Repo: "other"}
	got := settledView(d, []DashDecision{d, other}, 80)
	if !strings.Contains(got, "Withdrawn by the check: unclear") || strings.Contains(got, "Elsewhere") {
		t.Errorf("got:\n%s", got)
	}
}

func TestRecordShowsWaitingWithoutASessionRecord(t *testing.T) {
	d := DashDecision{Decision: Decision{ID: "d1", Title: "T", Waiting: "blocked", Blocks: "the loader"}, Repo: "r"}
	got := recordText(RecordLines(d, []DashDecision{d}, 80))
	for _, w := range []string{"No session record when this was asked", "Blocked: the loader"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
	d.Waiting, d.Blocks = "carrying-on", ""
	if got := recordText(RecordLines(d, []DashDecision{d}, 80)); !strings.Contains(got, "Carrying on") {
		t.Errorf("missing Carrying on in:\n%s", got)
	}
}

func TestRecordShowsEveryNewField(t *testing.T) {
	d := fullDecision()
	d.Checked, d.IfNothing, d.ForWhom = "Read the loader and its tests.", "The loader keeps reading two files.", "Anyone running the api"
	got := settledView(d, nil, 100)
	for _, want := range []string{"CHECKED     Read the loader and its tests.", "IF NOTHING  The loader keeps reading two files.", "FOR         Anyone running the api"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	old := settledView(fullDecision(), nil, 100)
	if strings.Contains(old, "IF NOTHING") {
		t.Error("old decision draws new lines")
	}
}

func TestRecordShowsWhatItFollowsUpAndWhyAWentAgainstThePick(t *testing.T) {
	d := fullDecision()
	d.FollowsUp = "d2"
	d.Answer.OverruleReason = "one file gets too big"
	got := settledView(d, nil, 100)
	for _, want := range []string{"Follows up d2\n", "Went against Claude's pick: one file gets too big\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	old := settledView(fullDecision(), nil, 100)
	if strings.Contains(old, "Follows up") || strings.Contains(old, "Went against") {
		t.Errorf("drawn with neither set:\n%s", old)
	}
}
