package pane

import (
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func ms(n int) time.Time { return time.UnixMilli(int64(n)) }

func TestADigitHighlightsItsOptionAndZeroIsTen(t *testing.T) {
	o, _ := highlightFor("3", ms(1000), nil, 5)
	eq(t, "3", o, 3)
	o, _ = highlightFor("0", ms(1000), nil, 10)
	eq(t, "0", o, 10)
}

func TestASecondDigitWithinTheGapExtendsTheNumber(t *testing.T) {
	o, one := highlightFor("1", ms(1000), nil, 12)
	eq(t, "1", o, 1)
	for _, c := range []struct {
		digit string
		at    int
		want  int
	}{{"0", 1400, 10}, {"1", 1400, 11}, {"2", 1400, 12}, {"0", 2001, 10}, {"1", 2001, 1}, {"2", 2001, 2}} {
		o, _ := highlightFor(c.digit, ms(c.at), one, 12)
		eq(t, c.digit+" at "+strconv.Itoa(c.at), o, c.want)
	}
}

func TestAJoinedNumberNeedsTheOptionToExist(t *testing.T) {
	_, one := highlightFor("1", ms(1000), nil, 5)
	o, _ := highlightFor("2", ms(1100), one, 5)
	eq(t, "2", o, 2)
	o, _ = highlightFor("0", ms(1100), one, 5)
	eq(t, "no 10", o, 0)
	o, _ = highlightFor("5", ms(1000), nil, 3)
	eq(t, "past the options", o, 0)
}

func TestSomethingElseIsNumberedAfterTheLastOptionAndAQuestionHasOnlyIt(t *testing.T) {
	d := mk()
	eq(t, "choice", somethingElseNumber(d), 3)
	q := mk(kind("question"), func(d *Decision) { d.Options = nil })
	eq(t, "question", somethingElseNumber(q), 1)
	eq(t, "drawn", len(drawnOptions(q)), 1)
}

func TestAReopenedDecisionSaysWhyAndWhatWasAnswered(t *testing.T) {
	d := Decision{State: "open", Options: []Option{{ID: 1, Label: "One"}, {ID: 2, Label: "Per package"}},
		ReopenedBy: &ReopenedBy{ID: "d3", At: "t", Was: &Answer{Option: intp(2)}}}
	eq(t, "open", reopenedLine(d), "Reopened because d3 changed. You had answered 2 Per package.")
	d.State = "ready"
	eq(t, "ready", reopenedLine(d), "")
	d.State, d.ReopenedBy = "open", nil
	eq(t, "none", reopenedLine(d), "")
}

func TestWhatADecisionWaitsOnAndHoldsUp(t *testing.T) {
	dep := mk(title("Where the config file lives"), state("ready"), answered(1))
	waiting := mk(title("Cache place"))
	d := mk(func(d *Decision) { d.Blocks = "merging the branch"; d.DependsOn = []string{dep.ID, waiting.ID, "d99"} })
	after := mk(title("Book the weekend"), func(x *Decision) { x.DependsOn = []string{d.ID} })
	var got []string
	for _, r := range relationLines(d, []Decision{dep, waiting, d, after}) {
		got = append(got, r.Lead+" "+r.Text+" "+r.Mark)
	}
	eq(t, "relations", got, []string{
		"waits on " + dep.ID + " Where the config file lives ✓",
		"waits on " + waiting.ID + " Cache place ◆",
		"holds up " + after.ID + " Book the weekend ◆",
		"holds up merging the branch ",
	})
}

func TestTheCrumbNamesTheIDTheGroupAndHowManyAreAnswered(t *testing.T) {
	now := time.Now()
	a := mk(group("Code review"), func(d *Decision) { d.CreatedAt = now.Add(-30 * time.Second).UTC().Format(time.RFC3339) })
	b := mk(group("Code review"), state("ready"), answered(2))
	eq(t, "two", crumbFor(a, []Decision{a, b}, now), a.ID+" · Code review · asked just now · ●○ 1 of 2 answered")
	var six []Decision
	for range 6 {
		six = append(six, mk(group("Big")))
	}
	eq(t, "six", crumbFor(six[0], six, now), six[0].ID+" · Big · 0 of 6 answered")
	eq(t, "alone", crumbFor(mk(func(d *Decision) { d.Group = "" }), nil, now), "d"+strconv.Itoa(counter)+" · Other")
}

func TestEveryProAndConGetsItsOwnLineAndWhyNotPicked(t *testing.T) {
	d := mk(func(d *Decision) {
		d.Options = []Option{
			{ID: 1, Label: "Root", Changes: "one file", Pros: []string{"one place"}, Cons: []string{"monorepos"}, NotChosen: "too plain"},
			{ID: 2, Label: "Per package", Why: "an old pro", WhyNot: "an old con", NotChosen: "never shown"},
		}
		d.Recommendation = &Recommendation{Option: 2, Reason: "each package owns its own"}
	})
	var got []string
	for _, p := range detailParts(d, 1) {
		got = append(got, p.Colour+"|"+p.Text)
	}
	eq(t, "option 1", got, []string{"|one file", "success|+ one place", "warning|− monorepos", "|Not picked: too plain"})
	got = nil
	for _, p := range detailParts(d, 2) {
		got = append(got, p.Colour+"|"+p.Text)
	}
	eq(t, "the recommended one", got, []string{"success|+ an old pro", "warning|− an old con", "success|Why: each package owns its own"})
}

func TestTheAnswerNoteAndTheReceipt(t *testing.T) {
	d := mk(state("ready"), func(d *Decision) { d.Answer = &Answer{Option: intp(1), Condition: "it is cheap"} })
	eq(t, "condition", answerNote(d), "⤷ only if it is cheap")
	d.Answer = &Answer{Text: "after CI is green"}
	eq(t, "typed", answerNote(d), "⤷ after CI is green")
	now := time.Date(2026, 12, 4, 15, 0, 0, 0, time.Local)
	d.State, d.SentAt = "sent", now.Add(-time.Hour).Format(time.RFC3339)
	d.Thread = []ThreadEntry{{Who: "receipt", Text: "Moved the config to the root."}}
	eq(t, "receipt", receiptLines(d, now), []string{"↗ sent 14:00", "claude: Moved the config to the root."})
}

func TestTheConversationShowsTheReplyThenAQuestionWithNoReplyYet(t *testing.T) {
	now := time.Now()
	ago := func(s int) string { return now.Add(-time.Duration(s) * time.Second).UTC().Format(time.RFC3339) }
	d := mk(func(d *Decision) {
		d.Thread = []ThreadEntry{
			{Who: "person", Text: "Would PR comments spam the author?", At: ago(500)},
			{Who: "claude", Text: "No, one comment per finding.", At: ago(400)},
			{Who: "person", Text: "could we just save it against the session id?", At: ago(60)},
		}
	})
	c := conversationFor(d)
	eq(t, "heading", c.Heading, "Talk it through with Claude · 3 messages")
	eq(t, "reply", c.Reply.Text, "No, one comment per finding.")
	eq(t, "asked", c.Asked.Text, "could we just save it against the session id?")
	eq(t, "earlier", c.Earlier, "1 earlier message")
	eq(t, "chat line", chatPrefix(*c.Asked, now), "you · 1m  ")
	first := mk(func(d *Decision) {
		d.Thread = []ThreadEntry{{Who: "person", Text: "why not just reload it?", At: ago(60)}}
	})
	c = conversationFor(first)
	if c.Asked == nil || c.Reply != nil || c.Earlier != "" {
		t.Errorf("a first question: %+v", c)
	}
	empty := conversationFor(mk())
	eq(t, "empty", empty.Empty, askEmpty)
}

// The decision screen through the model.

func reviewSnapshot() Snapshot {
	counter = 0
	asked := time.Now().Add(-5 * time.Minute).UTC().Format(time.RFC3339)
	in := func(d *Decision) {
		d.Folder = "/f/inout"
		d.Session = "s2"
		d.Group = "Code review"
		d.CreatedAt = asked
	}
	choice := mk(in, title("Where the review comments go"), func(d *Decision) {
		d.Scenario = "The review found three problems in the recipe importer."
		d.Options = []Option{
			{ID: 1, Label: "In the chat", Changes: "the comments stay in this session and nobody else sees them unless you copy them out by hand afterwards"},
			{ID: 2, Label: "As PR comments", Changes: "each finding becomes a comment on the line it is about"},
		}
		d.Recommendation = &Recommendation{Option: 2, Reason: "The author reads PR comments already."}
	})
	question := mk(in, kind("question"), title("Which staging account"), func(d *Decision) { d.Options = nil; d.Scenario = "Two accounts exist." })
	return Snapshot{Tab: Tab{ID: "t2", Number: 2, Name: "Decisions plugin"}, Session: "s2", Project: "InOut",
		Decisions: []Decision{choice, question, mk(in, state("ready"), answered(1), title("Already answered"))}}
}

func opened(t *testing.T, a *acts, rows int, s Snapshot, id string) tea.Model {
	t.Helper()
	var m tea.Model = New(Config{Act: a.act})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: rows})
	m, _ = m.Update(s)
	mm := m.(Model)
	mm.list.Ring = "row:" + id
	m = press(t, mm, "enter")
	if m.(Model).screen != screenDecision {
		t.Fatalf("enter on %s didn't open it:\n%s", id, view(m))
	}
	return m
}

func TestOpeningPutsTheRingOnTheRecommendationTheAnswerOrOne(t *testing.T) {
	a := &acts{}
	s := reviewSnapshot()
	m := opened(t, a, 40, s, "d1")
	eq(t, "recommendation", m.(Model).dv.ring, "opt:2")
	if !strings.Contains(view(m), "›") {
		t.Errorf("no ring drawn:\n%s", view(m))
	}
	s.Decisions[0].State, s.Decisions[0].Answer = "ready", &Answer{Option: intp(1)}
	m = opened(t, a, 40, s, "d1")
	eq(t, "answer", m.(Model).dv.ring, "opt:1")
	s.Decisions[0].Answer, s.Decisions[0].Recommendation = nil, nil
	m = opened(t, a, 40, s, "d1")
	eq(t, "one", m.(Model).dv.ring, "opt:1")
}

func TestBGoesBackToTheList(t *testing.T) {
	m := opened(t, &acts{}, 40, reviewSnapshot(), "d1")
	m = press(t, m, "1", "b")
	eq(t, "screen", m.(Model).screen, screenList)
	if !strings.Contains(view(m), "Decisions · this tab") {
		t.Errorf("view:\n%s", view(m))
	}
}

func TestTheHeaderAndTheOptionsAreDrawn(t *testing.T) {
	m := opened(t, &acts{}, 40, reviewSnapshot(), "d1")
	v := view(m)
	for _, want := range []string{
		" CHOICE  Where the review comments go",
		"d1 · Code review · asked 5m ago · ●○○ 1 of 3 answered",
		"The review found three problems in the recipe importer.",
		"1 In the chat",
		"2 As PR comments  Suggested",
		"3 Something else",
		"Type your own answer. It's saved without asking Claude",
		"Why: The author reads PR comments already.",
		"Talk it through with Claude",
		askPlaceholder,
	} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q in:\n%s", want, v)
		}
	}
}

func TestATallPaneShowsEveryOptionsDetailAndMHidesAllButTheHighlighted(t *testing.T) {
	m := opened(t, &acts{}, 40, reviewSnapshot(), "d1")
	if v := view(m); !strings.Contains(v, "by hand afterwards") || !strings.Contains(v, "hide detail") {
		t.Errorf("full:\n%s", v)
	}
	m = press(t, m, "m")
	v := view(m)
	if strings.Contains(v, "by hand afterwards") || !strings.Contains(v, "each finding becomes a comment") || !strings.Contains(v, "show detail") {
		t.Errorf("hidden:\n%s", v)
	}
}

func TestADigitHighlightsThenTheSameDigitChooses(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "1")
	eq(t, "highlight", m.(Model).dv.highlight, 1)
	eq(t, "nothing sent yet", len(a.got), 0)
	m = press(t, m, "1", "enter")
	eq(t, "chosen", a.got, []Action{{Do: "choose", Folder: "/f/inout", ID: "d1", Option: 1}})
	eq(t, "back on the list", m.(Model).screen, screenList)
}

func TestEnterChoosesTheRingedOptionAndADigitPastTheOptionsDoesNothing(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "9")
	eq(t, "still on 2", m.(Model).dv.highlight, 2)
	press(t, m, "enter")
	eq(t, "chosen", a.got, []Action{{Do: "choose", Folder: "/f/inout", ID: "d1", Option: 2}})
}

func TestAHighlightsTheRecommendationAndDoesNothingWithoutOne(t *testing.T) {
	s := reviewSnapshot()
	m := opened(t, &acts{}, 40, s, "d1")
	m = press(t, m, "1", "a")
	eq(t, "recommended", m.(Model).dv.highlight, 2)
	if !strings.Contains(view(m), "a recommended") {
		t.Errorf("no a hint:\n%s", view(m))
	}
	s.Decisions[0].Recommendation = nil
	m = opened(t, &acts{}, 40, s, "d1")
	m = press(t, m, "a")
	eq(t, "still 1", m.(Model).dv.highlight, 1)
	if strings.Contains(view(m), "a recommended") {
		t.Errorf("a offered:\n%s", view(m))
	}
}

func TestSomethingElseOpensYourAnswerAndATypedAnswerIsSaved(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "3")
	if v := view(m); !strings.Contains(v, "Your answer") || !strings.Contains(v, "enter saves it, Claude isn't asked") {
		t.Errorf("box:\n%s", v)
	}
	m = typeKeys(t, m, "after CI is green")
	m = press(t, m, "enter", "enter")
	eq(t, "saved", a.got, []Action{{Do: "text", Folder: "/f/inout", ID: "d1", Option: 3, Text: "after CI is green"}})
	eq(t, "back on the list", m.(Model).screen, screenList)
}

func TestAnEmptyEnterInTheAnswerBoxClosesItAndSavesNothing(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "3", "enter")
	eq(t, "nothing sent", len(a.got), 0)
	eq(t, "box closed", m.(Model).dv.box == nil, true)
	eq(t, "ring back on 3", m.(Model).dv.ring, "opt:3")
}

func TestCOpensOnlyIfAndSavesTheOptionWithItsCondition(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "1", "2", "c")
	if !strings.Contains(view(m), "Only if") {
		t.Errorf("box:\n%s", view(m))
	}
	m = typeKeys(t, m, "after CI is green")
	press(t, m, "enter")
	eq(t, "saved", a.got, []Action{{Do: "condition", Folder: "/f/inout", ID: "d1", Option: 2, Text: "after CI is green"}})
}

func TestTheAnswerBoxKeepsItsDraftWhenLeftAndOpenedAgain(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "c")
	m = typeKeys(t, m, "only on stag")
	mm := m.(Model)
	mm.dv.box = nil
	m = press(t, mm, "b")
	mm = m.(Model)
	mm.list.Ring = "row:d1"
	m = press(t, mm, "enter", "c")
	if !strings.Contains(view(m), "only on stag") {
		t.Errorf("draft gone:\n%s", view(m))
	}
}

func TestAQuestionOpensAsYourAnswerOverAClosedBox(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d2")
	v := view(m)
	if strings.Contains(v, "Something else") || !strings.Contains(v, "Your answer") || !strings.Contains(v, questionEmpty) || !strings.Contains(v, questionNote) {
		t.Errorf("question:\n%s", v)
	}
	m = press(t, m, "enter")
	if strings.Contains(view(m), questionEmpty) {
		t.Errorf("box still closed:\n%s", view(m))
	}
	m = typeKeys(t, m, "warp")
	press(t, m, "enter")
	eq(t, "saved", a.got, []Action{{Do: "text", Folder: "/f/inout", ID: "d2", Option: 1, Text: "warp"}})
}

func TestTwelveOptionsOneThenThreeReachesThirteenAndOneAloneWaits(t *testing.T) {
	s := reviewSnapshot()
	s.Decisions[0].Options = nil
	for i := 1; i <= 12; i++ {
		s.Decisions[0].Options = append(s.Decisions[0].Options, Option{ID: i, Label: "Place " + strconv.Itoa(i)})
	}
	s.Decisions[0].Recommendation = &Recommendation{Option: 1, Reason: "in use"}
	was := heldWait
	heldWait = 10 * time.Millisecond
	defer func() { heldWait = was }()
	a := &acts{}
	m := opened(t, a, 9, s, "d1")
	eq(t, "ring", m.(Model).dv.ring, "opt:1")
	// 1 on the ringed 1 waits for a second digit.
	m, cmd := m.Update(key("1"))
	if cmd == nil {
		t.Fatal("no wait for a second digit")
	}
	eq(t, "nothing chosen yet", len(a.got), 0)
	m, _ = m.Update(key("3"))
	eq(t, "13", m.(Model).dv.highlight, 13)
	if !strings.Contains(view(m), "13: Something else") {
		t.Errorf("view:\n%s", view(m))
	}
	// The held 1's time running out after that answers nothing.
	if msg := cmd(); msg != nil {
		m, _ = m.Update(msg)
	}
	eq(t, "still nothing", len(a.got), 0)
}

func TestAHeldOneIsCancelledByAnyOtherKeyAndOtherwiseAnswersOne(t *testing.T) {
	s := reviewSnapshot()
	s.Decisions[0].Options = nil
	for i := 1; i <= 12; i++ {
		s.Decisions[0].Options = append(s.Decisions[0].Options, Option{ID: i, Label: "Place " + strconv.Itoa(i)})
	}
	s.Decisions[0].Recommendation = nil
	was := heldWait
	heldWait = 10 * time.Millisecond
	defer func() { heldWait = was }()
	a := &acts{}
	m := opened(t, a, 30, s, "d1")
	m, cmd := m.Update(key("1"))
	m, _ = m.Update(key("m"))
	if msg := cmd(); msg != nil {
		m, _ = m.Update(msg)
	}
	eq(t, "cancelled", len(a.got), 0)
	m, cmd = m.Update(key("1"))
	m, run := m.Update(cmd())
	if run != nil {
		m, _ = m.Update(run())
	}
	eq(t, "answered", a.got, []Action{{Do: "choose", Folder: "/f/inout", ID: "d1", Option: 1}})
}

func TestTPutsTheRingInTheAskBoxAndASentQuestionGoesToServe(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "t")
	if !isAskKey(m.(Model).dv.ring) {
		t.Fatalf("ring %q", m.(Model).dv.ring)
	}
	if v := view(m); !strings.Contains(v, "enter send to Claude") || !strings.Contains(v, "↑ back to the options") {
		t.Errorf("keys in the ask box:\n%s", v)
	}
	// A blank question sends nothing and closes the box.
	m = press(t, m, " ", "enter")
	eq(t, "nothing", len(a.got), 0)
	eq(t, "closed", isAskKey(m.(Model).dv.ring), false)
	m = press(t, m, "t")
	m = typeKeys(t, m, "Does the author read them?")
	m = press(t, m, "enter")
	eq(t, "asked", a.got, []Action{{Do: "ask", Folder: "/f/inout", ID: "d1", Text: "Does the author read them?", Tab: "t2", Session: "s2"}})
	eq(t, "ring back on the option", m.(Model).dv.ring, "opt:2")
	m = press(t, m, "t")
	if strings.Contains(view(m), "Does the author") {
		t.Errorf("the sent question stayed in the box:\n%s", view(m))
	}
}

func TestTheAskBoxIsOnlyForTheTabsOwnSession(t *testing.T) {
	s := reviewSnapshot()
	s.Session = "s-other"
	m := opened(t, &acts{}, 40, s, "d1")
	v := view(m)
	if strings.Contains(v, askPlaceholder) || strings.Contains(v, "t talk") {
		t.Errorf("ask offered:\n%s", v)
	}
	m = press(t, m, "t")
	if isAskKey(m.(Model).dv.ring) {
		t.Error("t went into an ask box")
	}
}

func TestTheAskBoxTypedInOnOneDecisionIsNotTheNextOnes(t *testing.T) {
	s := reviewSnapshot()
	s.Decisions[2].State, s.Decisions[2].Answer = "open", nil
	m := opened(t, &acts{}, 40, s, "d1")
	m = press(t, m, "t")
	m = typeKeys(t, m, "hello from d1")
	m = press(t, m, "up", "b")
	mm := m.(Model)
	mm.list.Ring = "row:d3"
	m = press(t, mm, "enter", "t")
	if strings.Contains(view(m), "hello from d1") {
		t.Errorf("d1's draft on d3:\n%s", view(m))
	}
}

func TestSSendsThisTabsReadyAnswersAndHHides(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	if !strings.Contains(view(m), "s send 1") {
		t.Errorf("no s:\n%s", view(m))
	}
	press(t, m, "s", "h")
	eq(t, "actions", a.got, []Action{
		{Do: "send", Tab: "t2", Session: "s2", Decisions: []Ref{{Folder: "/f/inout", ID: "d3"}}},
		{Do: "hide"},
	})
}

func TestADecisionFromEverySessionOpensAndBGoesBackThere(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m = press(t, m, "tab", "j")
	eq(t, "ring", m.(Model).everyRing, "row:/d32")
	m = press(t, m, "enter")
	if !strings.Contains(view(m), "Tab badge") {
		t.Errorf("view:\n%s", view(m))
	}
	m = press(t, m, "b")
	eq(t, "every", m.(Model).every, true)
	eq(t, "screen", m.(Model).screen, screenList)
}

func TestASentDecisionOffersNoChoosing(t *testing.T) {
	s := reviewSnapshot()
	s.Decisions[0].State, s.Decisions[0].Answer = "sent", &Answer{Option: intp(1)}
	a := &acts{}
	m := opened(t, a, 40, s, "d1")
	m = press(t, m, "2", "2", "enter", "c")
	eq(t, "nothing", len(a.got), 0)
	if v := view(m); strings.Contains(v, "enter choose") || strings.Contains(v, "c condition") || !strings.Contains(v, "✓ your answer") {
		t.Errorf("view:\n%s", v)
	}
}

func TestACompactPaneCutsTheTitleAndKeepsTheKeyLineUnderTheHeader(t *testing.T) {
	s := reviewSnapshot()
	s.Decisions[0].Title = strings.Repeat("A very long title ", 8)
	m := opened(t, &acts{}, 9, s, "d1")
	lines := strings.Split(view(m), "\n")
	if len(lines) > 9 {
		t.Errorf("%d lines on a 9-row pane", len(lines))
	}
	if !strings.Contains(view(m), "b back") {
		t.Errorf("no key line:\n%s", view(m))
	}
}

func typeKeys(t *testing.T, m tea.Model, text string) tea.Model {
	t.Helper()
	for _, k := range letters(text) {
		m, _ = m.Update(k)
	}
	return m
}

// p parks the decision and goes back to the list, as the mod does; on a
// parked one it unparks and stays; a sent one has no p.
func TestPParksAndUnparksOnTheDecisionScreen(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	if !strings.Contains(view(m), "p park") {
		t.Errorf("no p:\n%s", view(m))
	}
	m = press(t, m, "p")
	eq(t, "screen", m.(Model).screen, screenList)
	eq(t, "actions", a.got, []Action{{Do: "park", Folder: "/f/inout", ID: "d1"}})

	s := reviewSnapshot()
	s.Decisions[0].State, s.Decisions[0].ParkedReason = "parked", "Not needed"
	a = &acts{}
	m = opened(t, a, 40, s, "d1")
	if !strings.Contains(view(m), "p unpark") {
		t.Errorf("no unpark:\n%s", view(m))
	}
	m = press(t, m, "p")
	eq(t, "screen", m.(Model).screen, screenDecision)
	eq(t, "actions", a.got, []Action{{Do: "park", Folder: "/f/inout", ID: "d1"}})

	s = reviewSnapshot()
	s.Decisions[0].State, s.Decisions[0].Answer = "sent", &Answer{Option: intp(1)}
	a = &acts{}
	m = opened(t, a, 40, s, "d1")
	m = press(t, m, "p")
	if strings.Contains(view(m), "p park") || len(a.got) != 0 {
		t.Errorf("sent: actions %v\n%s", a.got, view(m))
	}
}

// p on a highlighted row parks it, in this tab's list and in every
// session; on a heading it does nothing.
func TestPParksTheHighlightedRow(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	mm := m.(Model)
	mm.list.Ring = "row:d1"
	m = press(t, mm, "p")
	eq(t, "list", a.got, []Action{{Do: "park", Folder: "/f/inout", ID: "d1"}})
	mm = m.(Model)
	mm.list.Ring = "group:other"
	press(t, mm, "p")
	eq(t, "heading", len(a.got), 1)

	a = &acts{}
	m = started(t, Config{Act: a.act})
	m = press(t, m, "tab", "j", "p")
	eq(t, "every", a.got, []Action{{Do: "park", Folder: "", ID: "d32"}})
	mm = m.(Model)
	mm.everyRing = "tab:t2"
	press(t, mm, "p")
	eq(t, "every heading", len(a.got), 1)
}

func TestPickShowsAtOnce(t *testing.T) {
	a := &acts{}
	s := reviewSnapshot()
	m := opened(t, a, 40, s, "d1")
	m = press(t, m, "1", "1", "enter")
	eq(t, "chosen", a.got, []Action{{Do: "choose", Folder: "/f/inout", ID: "d1", Option: 1}})
	answered := func(m tea.Model) bool {
		d, ok := m.(Model).findDecision("/f/inout", "d1")
		return ok && d.State == "ready" && d.Answer != nil && d.Answer.Option != nil && *d.Answer.Option == 1
	}
	if !answered(m) {
		t.Errorf("not answered before any snapshot")
	}
	if v := view(m); !strings.Contains(v, "1 In the chat") || !strings.Contains(v, "s send 2") {
		t.Errorf("list not drawn answered:\n%s", v)
	}
	eq(t, "the snapshot sent is untouched", s.Decisions[0].State, "open")

	m, _ = m.Update(reviewSnapshot())
	if !answered(m) {
		t.Errorf("a snapshot still showing it open put it back")
	}
	if v := view(m); !strings.Contains(v, "1 In the chat") || !strings.Contains(v, "s send 2") {
		t.Errorf("list after a stale snapshot:\n%s", v)
	}

	failed := reviewSnapshot()
	failed.Notice = "Couldn't save that: d1 is already sent."
	m, _ = m.Update(failed)
	if answered(m) || !strings.Contains(view(m), "s send 1") {
		t.Errorf("still answered after Couldn't save:\n%s", view(m))
	}
	m, _ = m.Update(reviewSnapshot())
	if answered(m) {
		t.Errorf("came back after Couldn't save")
	}
}

// Only a Couldn't save that came after the pick drops it: one already
// showing when it was made is about something else.
func TestPickKeptThroughAnOlderCouldntSave(t *testing.T) {
	a := &acts{}
	s := reviewSnapshot()
	s.Notice = "Couldn't save that: d9 is already sent."
	m := opened(t, a, 40, s, "d1")
	m = press(t, m, "1", "1", "enter")
	answered := func(m tea.Model) bool {
		d, ok := m.(Model).findDecision("/f/inout", "d1")
		return ok && d.State == "ready" && d.Answer != nil && d.Answer.Option != nil && *d.Answer.Option == 1
	}
	stale := reviewSnapshot()
	stale.Notice = "Couldn't save that: d9 is already sent."
	m, _ = m.Update(stale)
	if !answered(m) {
		t.Errorf("an older Couldn't save dropped the pick")
	}
	failed := reviewSnapshot()
	failed.Notice = "Couldn't save that: d1 is already sent."
	m, _ = m.Update(failed)
	if answered(m) {
		t.Errorf("a new Couldn't save kept the pick")
	}
}

// Once serve's copy is no longer open, serve has caught up: the pick is
// dropped and the snapshot's own copy shows.
func TestPickDroppedOnceServeCatchesUp(t *testing.T) {
	for _, st := range []string{"ready", "sent"} {
		a := &acts{}
		m := opened(t, a, 40, reviewSnapshot(), "d1")
		m = press(t, m, "1", "1")
		caught := reviewSnapshot()
		two := 2
		caught.Decisions[0].State, caught.Decisions[0].Answer = st, &Answer{Option: &two}
		m, _ = m.Update(caught)
		if n := len(m.(Model).pending); n != 0 {
			t.Errorf("%s: %d picks still pending", st, n)
		}
		d, _ := m.(Model).findDecision("/f/inout", "d1")
		if d.State != st || d.Answer == nil || d.Answer.Option == nil || *d.Answer.Option != 2 {
			t.Errorf("%s: shows %q %+v, want serve's copy", st, d.State, d.Answer)
		}
	}
}

// The docked pane's boxes are text boxes: a cursor to move, new lines,
// pastes and ctrl+v images, sent with each image's path.

func update(m tea.Model, msg tea.Msg) tea.Model {
	m, _ = m.Update(msg)
	return m
}

// boxRows is the drawn rows of the box keyed key, as text, without its
// border.
func boxRows(m tea.Model, key string) []string {
	var rows []string
	in := false
	for _, l := range m.(Model).out().Lines {
		if l.Key == key {
			in = true
		}
		if !in {
			continue
		}
		t := l.Text()
		if strings.Contains(t, "╰") {
			break
		}
		if i := strings.Index(t, "│ "); i >= 0 {
			rows = append(rows, strings.TrimRight(strings.TrimSuffix(strings.TrimRight(t[i+len("│ "):], " "), "│"), " "))
		}
	}
	return rows
}

func TestPaneAnswerBoxCursorEdit(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "3")
	m = typeKeys(t, m, "hllo")
	m = update(m, kMetaLeft)
	m = update(m, kRight)
	m = typeKeys(t, m, "e")
	m = press(t, m, "enter", "enter")
	eq(t, "saved", a.got, []Action{{Do: "text", Folder: "/f/inout", ID: "d1", Option: 3, Text: "hello"}})
}

func TestPaneAnswerBoxShiftEnter(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "3")
	m = typeKeys(t, m, "a")
	m = update(m, kShiftEnter)
	m = typeKeys(t, m, "b")
	m = press(t, m, "enter", "enter")
	eq(t, "saved", a.got, []Action{{Do: "text", Folder: "/f/inout", ID: "d1", Option: 3, Text: "a\nb"}})
}

func TestPanePasteGoesIntoBox(t *testing.T) {
	m := opened(t, &acts{}, 40, reviewSnapshot(), "d1")
	before := view(m)
	m = update(m, tea.PasteMsg{Content: "pasted"})
	eq(t, "no box, no drafts", len(m.(Model).drafts), 0)
	eq(t, "no box, no boxes", len(m.(Model).boxes), 0)
	eq(t, "no box, same view", view(m), before)
	m = press(t, m, "t")
	m = update(m, tea.PasteMsg{Content: "pasted"})
	d := m.(Model).dv.dec
	eq(t, "draft", m.(Model).drafts[askKey(d)], "pasted")
}

func TestPaneCtrlVImageThenSend(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "3")
	m, cmd := m.Update(kCtrlV)
	if cmd == nil {
		t.Fatal("ctrl+v returned no command")
	}
	d := m.(Model).dv.dec
	m = update(m, clipboardRead{Box: answerKey(d), Image: "/x/a.png"})
	if !strings.Contains(view(m), "[Image #1]") {
		t.Errorf("no label:\n%s", view(m))
	}
	press(t, m, "enter", "enter")
	eq(t, "saved", a.got, []Action{{Do: "text", Folder: "/f/inout", ID: "d1", Option: 3, Text: "[Image #1: /x/a.png]"}})
}

func TestPaneImageSurvivesLeavingTheBox(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "t")
	d := m.(Model).dv.dec
	m = update(m, clipboardRead{Box: askKey(d), Image: "/x/a.png"})
	m = press(t, m, "up")
	if isAskKey(m.(Model).dv.ring) {
		t.Fatal("up stayed in the ask box")
	}
	// ↓ stays on the options, and tab goes back into the ask box.
	m = press(t, m, "down", "down", "down", "down", "down")
	if isAskKey(m.(Model).dv.ring) {
		t.Fatal("↓ went into the ask box")
	}
	for i := 0; i < 2 && !isAskKey(m.(Model).dv.ring); i++ {
		m = press(t, m, "tab")
	}
	if !isAskKey(m.(Model).dv.ring) {
		t.Fatalf("tab never reached the ask box: ring %q", m.(Model).dv.ring)
	}
	m = press(t, m, "enter")
	eq(t, "asked", a.got, []Action{{Do: "ask", Folder: "/f/inout", ID: "d1", Text: "[Image #1: /x/a.png]", Tab: "t2", Session: "s2"}})
	m = press(t, m, "t")
	if strings.Contains(view(m), "[Image #1]") {
		t.Errorf("the sent box kept its text:\n%s", view(m))
	}
}

// An answer box keeps its image through esc (which closes it) and
// through being left and opened again.
func TestPaneAnswerBoxImageSurvivesLeaving(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "3")
	d := m.(Model).dv.dec
	m = update(m, clipboardRead{Box: answerKey(d), Image: "/x/a.png"})
	m = press(t, m, "esc")
	if m.(Model).dv.box != nil || m.(Model).screen != screenDecision {
		t.Fatalf("the first esc didn't just close the box:\n%s", view(m))
	}
	m = press(t, m, "3")
	if m.(Model).dv.box == nil || !strings.Contains(view(m), "[Image #1]") {
		t.Fatalf("3 didn't reopen the answer box with its image:\n%s", view(m))
	}
	press(t, m, "enter", "enter")
	eq(t, "saved", a.got[len(a.got)-1], Action{Do: "text", Folder: "/f/inout", ID: "d1", Option: 3, Text: "[Image #1: /x/a.png]"})
}

func TestPaneClipboardForAnotherBoxDropped(t *testing.T) {
	m := opened(t, &acts{}, 40, reviewSnapshot(), "d1")
	m = press(t, m, "t")
	before := view(m)
	m = update(m, clipboardRead{Box: "ask:other/d9", Text: "x"})
	eq(t, "drafts", len(m.(Model).drafts), 0)
	eq(t, "view", view(m), before)
}

func TestPaneBoxGrowsWithLines(t *testing.T) {
	m := opened(t, &acts{}, 40, reviewSnapshot(), "d1")
	m = press(t, m, "3")
	m = typeKeys(t, m, "one")
	m = update(m, kShiftEnter)
	m = typeKeys(t, m, "two")
	m = update(m, kShiftEnter)
	m = typeKeys(t, m, "three")
	d := m.(Model).dv.dec
	rows := boxRows(m, answerKey(d))
	if len(rows) < 3 {
		t.Fatalf("rows %q", rows)
	}
	eq(t, "text rows", rows[:3], []string{"Your answer one", "            two", "            three█"})
}

// A box whose image label was deleted is blank but still holds the image.
// An empty enter closes it and forgets the image, so the next image in that
// box is #1 again and the old one is never sent.
func TestPaneBlankEnterForgetsImages(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "t")
	d := m.(Model).dv.dec
	m = update(m, clipboardRead{Box: askKey(d), Image: "/x/a.png"})
	m = press(t, m, "ctrl+u", "enter")
	eq(t, "nothing sent", len(a.got), 0)
	m = press(t, m, "t")
	m = update(m, clipboardRead{Box: askKey(d), Image: "/x/b.png"})
	press(t, m, "enter")
	eq(t, "asked", a.got[len(a.got)-1].Text, "[Image #1: /x/b.png]")
}

func shapedForPane() Decision {
	return mk(func(d *Decision) {
		d.Checked = "Read pane/text.go and the palette's box; neither grows today, and the answer box is drawn as one fixed row."
		d.Scenario = "The box sits under the question. Long answers are rare but happen, and today they scroll out of sight sideways, so nobody can check them before they go, and the mistake is only found once Claude has acted on the wrong thing."
		d.IfNothing = "Long answers keep scrolling sideways out of view, so what is sent cannot be read back before it goes."
		d.Options = []Option{{ID: 1, Label: "One line", Changes: "I leave the box as it is."}, {ID: 2, Label: "Grows", Changes: "I change the box to grow."}}
	})
}

func paneText(d Decision, v decisionView, width, rows int) []string {
	var out []string
	for _, l := range decisionLines(d, v, decisionCtx{width: width, rows: rows, now: time.Now()}).Lines {
		out = append(out, l.Text())
	}
	return out
}

func TestPaneDecisionShowsTheNewSectionsAndExpandsOnTab(t *testing.T) {
	d := shapedForPane()
	short := paneText(d, decisionView{dec: d}, 100, 40)
	at := func(p string) int {
		return indexOf(short, func(l string) bool { return strings.HasPrefix(l, "▌ "+p) })
	}
	c, e, n, o := at("CHECKED"), at("EXAMPLE"), at("IF NOTHING"), at("OPTIONS")
	if c < 0 || !(c < e && e < n && n < o) || e-c != 1 || n-e != 2 {
		t.Fatalf("shape wrong:\n%s", strings.Join(short, "\n"))
	}
	if !strings.HasSuffix(short[e-1], "…") || !strings.HasSuffix(short[n-1], "…") {
		t.Errorf("not cut:\n%s", strings.Join(short, "\n"))
	}
	full := strings.Join(strings.Fields(strings.ReplaceAll(strings.Join(paneText(d, decisionView{dec: d, expanded: true}, 100, 40), " "), "▌", "")), " ")
	for _, w := range []string{d.Checked, d.Scenario, d.IfNothing} {
		if !strings.Contains(full, w) {
			t.Errorf("tab didn't show in full: %q", w)
		}
	}
}

func TestPaneOldDecisionHasNoNewSections(t *testing.T) {
	d := mk(func(d *Decision) { d.Scenario = "It runs from packages/api." })
	ls := paneText(d, decisionView{dec: d}, 100, 40)
	for _, w := range []string{"CHECKED", "EXAMPLE", "IF NOTHING", "OPTIONS"} {
		if strings.Contains(strings.Join(ls, "\n"), w) {
			t.Errorf("old decision draws %q", w)
		}
	}
	if !strings.Contains(strings.Join(ls, "\n"), "It runs from packages/api.") {
		t.Error("scenario missing")
	}
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "1")
	eq(t, "digit highlights", m.(Model).dv.highlight, 1)
}

func TestPaneCollapsedOnAnotherDecision(t *testing.T) {
	d := shapedForPane()
	s := reviewSnapshot()
	s.Decisions[0].Checked = d.Checked
	a := &acts{}
	m := opened(t, a, 40, s, "d1")
	m = press(t, m, "tab")
	eq(t, "expanded", m.(Model).dv.expanded, true)
	m = press(t, m, "b")
	mm := m.(Model)
	mm.list.Ring = "row:d2"
	m = press(t, mm, "enter")
	if m.(Model).screen != screenDecision || m.(Model).dv.dec.ID != "d2" {
		t.Fatalf("d2 not opened:\n%s", view(m))
	}
	eq(t, "d2 collapsed", m.(Model).dv.expanded, false)
}

// On the pane float's decision screen, going against Claude's pick asks why
// before the answer is saved.

func TestTheDecisionScreenAsksWhyOnAnotherOption(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "1", "1")
	eq(t, "nothing saved yet", len(a.got), 0)
	if v := view(m); !strings.Contains(v, reasonPrompt) {
		t.Fatalf("no %q:\n%s", reasonPrompt, v)
	}
	m = typeKeys(t, m, "too slow")
	m = press(t, m, "enter")
	eq(t, "saved", a.got, []Action{{Do: "choose", Folder: "/f/inout", ID: "d1", Option: 1, Reason: "too slow"}})
	eq(t, "back on the list", m.(Model).screen, screenList)
}

func TestTheDecisionScreenSkipsTheReasonOnEnterAndAsksNothingOnThePick(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	press(t, m, "1", "1", "enter")
	eq(t, "skipped", a.got, []Action{{Do: "choose", Folder: "/f/inout", ID: "d1", Option: 1}})
	a = &acts{}
	m = opened(t, a, 40, reviewSnapshot(), "d1")
	press(t, m, "2", "2")
	eq(t, "the pick", a.got, []Action{{Do: "choose", Folder: "/f/inout", ID: "d1", Option: 2}})
}

func TestEscFromTheDecisionScreensReasonBoxAnswersNothing(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "1", "1")
	m = typeKeys(t, m, "too")
	m = press(t, m, "esc")
	eq(t, "nothing sent", len(a.got), 0)
	eq(t, "still on the decision", m.(Model).screen, screenDecision)
	eq(t, "box closed", m.(Model).dv.box == nil, true)
	eq(t, "ring on 1", m.(Model).dv.ring, "opt:1")
}

func TestTheDecisionScreensOwnAnswerAndConditionAskWhy(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "3")
	m = typeKeys(t, m, "after CI is green")
	m = press(t, m, "enter")
	eq(t, "nothing saved yet", len(a.got), 0)
	m = typeKeys(t, m, "neither fits")
	press(t, m, "enter")
	eq(t, "saved", a.got, []Action{{Do: "text", Folder: "/f/inout", ID: "d1", Option: 3, Text: "after CI is green", Reason: "neither fits"}})

	a = &acts{}
	m = opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "1", "c")
	m = typeKeys(t, m, "on Fridays")
	m = press(t, m, "enter", "enter")
	eq(t, "condition", a.got, []Action{{Do: "condition", Folder: "/f/inout", ID: "d1", Option: 1, Text: "on Fridays"}})
}

func TestAQuestionNeverAsksWhy(t *testing.T) {
	a := &acts{}
	s := reviewSnapshot()
	s.Decisions[1].Recommendation = &Recommendation{Option: 1, Reason: "x"}
	m := opened(t, a, 40, s, "d2")
	m = press(t, m, "enter")
	m = typeKeys(t, m, "warp")
	press(t, m, "enter")
	eq(t, "saved", a.got, []Action{{Do: "text", Folder: "/f/inout", ID: "d2", Option: 1, Text: "warp"}})
}

func TestTheDecisionScreensReasonBoxIgnoresCtrlV(t *testing.T) {
	m := opened(t, &acts{}, 40, reviewSnapshot(), "d1")
	m = press(t, m, "1", "1")
	if _, cmd := m.Update(kCtrlV); cmd != nil {
		t.Error("ctrl+v in the reason box asked for the clipboard")
	}
}

func TestBackspaceOnTheDecisionScreensEmptyReasonBoxGoesBack(t *testing.T) {
	a := &acts{}
	m := opened(t, a, 40, reviewSnapshot(), "d1")
	m = press(t, m, "3")
	m = typeKeys(t, m, "after CI")
	m = press(t, m, "enter")
	if v := view(m); !strings.Contains(v, "backspace on empty goes back") {
		t.Errorf("hint:\n%s", v)
	}
	m = typeKeys(t, m, "x")
	m = press(t, m, "backspace")
	eq(t, "still open", m.(Model).dv.box != nil && m.(Model).dv.box.kind == "reason", true)
	m = press(t, m, "backspace")
	eq(t, "closed", m.(Model).dv.box == nil, true)
	eq(t, "on the decision", m.(Model).screen, screenDecision)
	eq(t, "nothing sent", len(a.got), 0)
	m = press(t, m, "3")
	if v := view(m); !strings.Contains(v, "after CI") {
		t.Errorf("draft lost:\n%s", v)
	}
}
