package pane

import (
	"testing"
)

func everyFixture() []Project {
	counter = 30
	return []Project{
		{Name: "InOut", Step: 2, Decides: "decides the easy ones", Tabs: []EveryTab{
			{ID: "t2", Number: 2, Name: "🗳 Decisions plugin", ProjectID: "p1", Session: "s2", Decisions: []Decision{mk(title("Pane layout")), mk(title("Tab badge"))}},
			{ID: "t3", Number: 3, Name: "🎛 Top bar", Session: "s3", Calls: 2},
		}},
		{Name: "invoice-tools", Tabs: []EveryTab{
			{Name: "Checkout page plan", Session: "s9", Closed: true, Decisions: []Decision{mk(title("Gift notes: leave out for now?"), func(d *Decision) { d.Folder = "/f/cp" })}},
		}},
	}
}

func TestEveryDrawsProjectsThenTabsThenClosedSessions(t *testing.T) {
	out := everyLines(everyFixture(), "", 60, true)
	want := []string{
		"■ InOut · decides the easy ones",
		"  2 🗳 Decisions plugin · 2 waiting",
		"▌    d31  Pane layout",
		"▌    d32  Tab badge",
		"  3 🎛 Top bar · nothing waiting · 2 calls",
		"■ invoice-tools",
		"  closed Checkout page plan · 1 waiting",
		"▌    d33  Gift notes: leave out for now?",
	}
	var got []string
	for _, l := range out.Lines {
		got = append(got, l.Text())
	}
	eq(t, "lines", got, want)
	eq(t, "stops", out.Stops, []string{"tab:t2", "row:/d31", "row:/d32", "tab:t3", "closed:s9", "row:/f/cp/d33"})
	eq(t, "first", out.First, "row:/d31")
	eq(t, "a row's target", out.Targets["row:/d32"], target{Project: "InOut", ProjectID: "p1", Step: 2, Tab: "t2", Session: "s2"})
	eq(t, "a closed row's target", out.Targets["row:/f/cp/d33"], target{Project: "invoice-tools", Closed: true, Session: "s9"})
	if s := seg(out, "■ InOut · decides the easy ones"); s == nil || !s.Style.Bold {
		t.Errorf("project heading %+v", s)
	}
	if n := len(out.Foot); n != 2 || out.Foot[1].Text() != "enter open · g go to tab · t step · h hide · tab this tab" {
		t.Errorf("foot:\n%s", out)
	}
}

// A session on a step of its own says what it decides, in the project's words. None
// gives a step's number, which reads as a plan's progress.
func TestEverySaysWhatASessionOnItsOwnStepDecides(t *testing.T) {
	every := []Project{{Name: "InOut", Step: 4, Decides: "decides everything it can", Tabs: []EveryTab{{ID: "t2", Number: 2, Name: "Top bar", Step: 1, Decides: "decides nothing"}}}}
	out := everyLines(every, "", 80, true)
	for _, want := range []string{"■ InOut · decides everything it can", "  2 Top bar · nothing waiting · decides nothing"} {
		if !hasText(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}

func TestEveryWithNothingWaiting(t *testing.T) {
	out := everyLines(nil, "", 60, true)
	if !hasText(out, "Nothing waits for you in any session.") {
		t.Errorf("empty:\n%s", out)
	}
}

func TestEveryShowsAClosedSessionsReadyAnswers(t *testing.T) {
	every := []Project{{Name: "invoice-tools", Tabs: []EveryTab{
		{Name: "Checkout page plan", Session: "s9", Closed: true, Ready: 2},
	}}}
	out := everyLines(every, "", 80, true)
	var got []string
	for _, l := range out.Lines {
		got = append(got, l.Text())
	}
	eq(t, "lines", got, []string{"■ invoice-tools", "  closed Checkout page plan · nothing waiting · 2 ready, s sends"})
	eq(t, "target", out.Targets["closed:s9"], target{Project: "invoice-tools", Closed: true, Session: "s9"})
}

func TestEveryShowsAnOpenTabsReadyAnswersAndTargetsItsSession(t *testing.T) {
	every := []Project{{Name: "InOut", Tabs: []EveryTab{
		{ID: "t2", Number: 2, Name: "Decisions plugin", Session: "s2", Ready: 2},
	}}}
	out := everyLines(every, "", 80, true)
	var got []string
	for _, l := range out.Lines {
		got = append(got, l.Text())
	}
	eq(t, "lines", got, []string{"■ InOut", "  2 Decisions plugin · nothing waiting · 2 ready, s sends"})
	eq(t, "target", out.Targets["tab:t2"], target{Project: "InOut", Tab: "t2", Session: "s2"})
}
