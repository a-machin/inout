package tools

import (
	"reflect"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func paneAnswer(t *testing.T, h *harness, id string, a PaneInput) (*store.Decision, string) {
	t.Helper()
	d, notice, err := Answer(h.st, id, a, nil)
	if err != nil {
		t.Fatalf("Answer(%s): %v", id, err)
	}
	return d, notice
}

func TestChoosingAnswersAndMakesTheDecisionReady(t *testing.T) {
	h := newHarness(t)
	h.write(make1(1, nil))
	d, notice := paneAnswer(t, h, "d1", PaneInput{Option: 2})
	eq(t, "state", d.State, "ready")
	if d.Answer == nil || d.Answer.Option == nil || *d.Answer.Option != 2 || d.Answer.AnsweredAt == "" {
		t.Errorf("answer %+v", d.Answer)
	}
	eq(t, "stored", h.one("d1").State, "ready")
	eq(t, "a first answer reopens nothing", notice, "")
}

func TestASentDecisionOrAnOptionThatIsNotThereCannotBeChosen(t *testing.T) {
	h := newHarness(t)
	h.write(make1(1, func(d *store.Decision) { ready(1)(d); d.State = "sent" }))
	h.write(make1(2, nil))
	if _, _, err := Answer(h.st, "d1", PaneInput{Option: 2}, nil); err == nil || err.Error() != "d1 is already sent" {
		t.Errorf("sent: %v", err)
	}
	if _, _, err := Answer(h.st, "d2", PaneInput{Option: 7}, nil); err == nil || err.Error() != "option 7 is not one of d2's options" {
		t.Errorf("no such option: %v", err)
	}
	if _, _, err := Answer(h.st, "d9", PaneInput{Option: 1}, nil); err == nil || err.Error() != "d9: no such decision" {
		t.Errorf("unknown: %v", err)
	}
	eq(t, "untouched", h.one("d2").State, "open")
}

func TestATypedAnswerAndAConditionAreSaved(t *testing.T) {
	h := newHarness(t)
	h.write(make1(1, nil))
	h.write(make1(2, nil))
	d, _ := paneAnswer(t, h, "d1", PaneInput{Text: "  a config folder "})
	if d.Answer.Option != nil || d.Answer.Text != "a config folder" || d.State != "ready" {
		t.Errorf("text: %+v %s", d.Answer, d.State)
	}
	d, _ = paneAnswer(t, h, "d2", PaneInput{Option: 1, Condition: " it is gitignored "})
	if d.Answer.Option == nil || *d.Answer.Option != 1 || d.Answer.Condition != "it is gitignored" {
		t.Errorf("condition: %+v", d.Answer)
	}
}

func TestATypedAnswerReplacesAChosenOptionAndAConditionKeepsIt(t *testing.T) {
	h := newHarness(t)
	h.write(make1(1, ready(1)))
	d, _ := paneAnswer(t, h, "d1", PaneInput{Text: "neither"})
	if d.Answer.Option != nil || d.Answer.Text != "neither" {
		t.Errorf("typed: %+v", d.Answer)
	}
	d, _ = paneAnswer(t, h, "d1", PaneInput{Option: 2})
	d, _ = paneAnswer(t, h, "d1", PaneInput{Option: 2, Condition: "it is cheap"})
	if *d.Answer.Option != 2 || d.Answer.Text != "" || d.Answer.Condition != "it is cheap" {
		t.Errorf("condition: %+v", d.Answer)
	}
}

func TestAnEmptyTypedAnswerOrConditionIsRefused(t *testing.T) {
	h := newHarness(t)
	h.write(make1(1, nil))
	for _, in := range []PaneInput{{Text: "  "}, {}, {Option: 1, Condition: " ", HasCondition: true}} {
		if _, _, err := Answer(h.st, "d1", in, nil); err == nil {
			t.Errorf("%+v was saved", in)
		}
	}
	eq(t, "still open", h.one("d1").State, "open")
}

func TestChangingAReadyAnswerReopensItsDependentsAndSaysSo(t *testing.T) {
	h := newHarness(t)
	h.write(make1(1, ready(1)))
	h.write(make1(2, func(d *store.Decision) { d.DependsOn = []string{"d1"}; ready(2)(d) }))
	h.write(make1(3, func(d *store.Decision) { d.DependsOn = []string{"d1"}; ready(1)(d); d.State = "sent" }))
	// The same answer again changes nothing.
	_, notice := paneAnswer(t, h, "d1", PaneInput{Option: 1})
	eq(t, "same answer", notice, "")
	eq(t, "d2 kept", h.one("d2").State, "ready")
	var written []string
	_, notice, err := Answer(h.st, "d1", PaneInput{Option: 2}, func(d *store.Decision) { written = append(written, d.ID) })
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "notice", notice, "d1 changed. Reopened d2. d3 was already sent.")
	eq(t, "d2 reopened", h.one("d2").State, "open")
	if !reflect.DeepEqual(written, []string{"d1", "d2"}) {
		t.Errorf("written %v", written)
	}
}

func TestReplacingATypedAnswerOrDroppingAConditionReopensADependent(t *testing.T) {
	h := newHarness(t)
	h.write(make1(1, func(d *store.Decision) {
		d.State = "ready"
		d.Answer = &store.Answer{Text: "neither", AnsweredAt: "t"}
	}))
	dep := func() { h.write(make1(2, func(d *store.Decision) { d.DependsOn = []string{"d1"}; ready(2)(d) })) }
	dep()
	_, notice := paneAnswer(t, h, "d1", PaneInput{Option: 1})
	eq(t, "typed to option", notice, "d1 changed. Reopened d2.")
	paneAnswer(t, h, "d1", PaneInput{Option: 1, Condition: "cheap"})
	dep()
	_, notice = paneAnswer(t, h, "d1", PaneInput{Option: 1})
	eq(t, "condition dropped", notice, "d1 changed. Reopened d2.")
}

func TestAChoiceKeepsAReplyThatLandedSince(t *testing.T) {
	h := newHarness(t)
	h.write(make1(1, nil))
	d := h.one("d1")
	d.Thread = append(d.Thread, store.ThreadEntry{Who: "claude", Text: "a reply", At: "t"})
	h.write(d)
	got, _ := paneAnswer(t, h, "d1", PaneInput{Option: 1})
	if len(got.Thread) != 1 || got.Thread[0].Text != "a reply" {
		t.Errorf("thread %+v", got.Thread)
	}
}

func TestAskingRecordsTheQuestionAndMakesAnOpenDecisionLive(t *testing.T) {
	h := newHarness(t)
	h.write(make1(1, nil))
	h.write(make1(2, ready(1)))
	d, err := Ask(h.st, "d1", "  what would 2 cost? ", nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "live", d.State, "live")
	last := d.Thread[len(d.Thread)-1]
	if last.Who != "person" || last.Text != "what would 2 cost?" || last.At == "" {
		t.Errorf("entry %+v", last)
	}
	d, _ = Ask(h.st, "d2", "why?", nil)
	eq(t, "a ready one stays ready", d.State, "ready")
	if _, err := Ask(h.st, "d1", " ", nil); err == nil {
		t.Error("a blank question was recorded")
	}
}

// p on the pane: park with "Not needed", as the mod's parkDecision does,
// and p again unparks, as its unparkDecision does.
func TestParkAndUnpark(t *testing.T) {
	h := newHarness(t)
	h.write(make1(1, func(d *store.Decision) { d.Checking = true }))
	d, parked, err := Park(h.st, "d1")
	if err != nil || !parked {
		t.Fatalf("park: %v %v", parked, err)
	}
	d = h.one("d1")
	eq(t, "state", d.State, "parked")
	eq(t, "reason", d.ParkedReason, "Not needed")
	if d.ParkedAt == "" || d.Checking {
		t.Errorf("parkedAt %q checking %v", d.ParkedAt, d.Checking)
	}
	_, parked, err = Park(h.st, "d1")
	if err != nil || parked {
		t.Fatalf("unpark: %v %v", parked, err)
	}
	d = h.one("d1")
	if d.State != "open" || d.ParkedReason != "" || d.ParkedAt != "" {
		t.Errorf("unparked %s %q %q", d.State, d.ParkedReason, d.ParkedAt)
	}

	// A ready answer can be parked too, but not one on its way to Claude,
	// nor one already sent or gone.
	h.write(make1(2, ready(1)))
	if _, parked, err := Park(h.st, "d2"); err != nil || !parked {
		t.Errorf("ready: %v %v", parked, err)
	}
	h.write(make1(3, func(d *store.Decision) { ready(1)(d); d.HeldFor = &store.HeldFor{Tab: "t1", Session: "s1"} }))
	h.write(make1(4, func(d *store.Decision) { ready(1)(d); d.State = "sent" }))
	h.write(make1(5, func(d *store.Decision) { d.State = "withdrawn" }))
	for id, want := range map[string]string{
		"d3": "d3 is on its way to Claude, so it can't be parked",
		"d4": "d4 is already sent, so it can't be parked",
		"d5": "d5 is already withdrawn, so it can't be parked",
		"d9": "d9: no such decision",
	} {
		if _, _, err := Park(h.st, id); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %q", id, err, want)
		}
	}
}

func TestPaneAnswerAndParkRefuseClarityCheck(t *testing.T) {
	h := newHarness(t)
	h.write(make1(1, func(d *store.Decision) { d.State = store.StateClarityCheck }))
	if _, _, err := Answer(h.st, "d1", PaneInput{Option: 1}, nil); err == nil || err.Error() != "d1 is still being checked for clarity" {
		t.Errorf("answer: %v", err)
	}
	if _, _, err := Park(h.st, "d1"); err == nil || err.Error() != "d1 is still being checked for clarity, so it can't be parked" {
		t.Errorf("park: %v", err)
	}
	eq(t, "untouched", h.one("d1").State, store.StateClarityCheck)
}

// Taken back, an answer waits for the user again and isn't one for Claude to read. What
// was answered on it reopens only if the new answer is another.
func TestTakeBackWaitsAgain(t *testing.T) {
	for _, again := range []int{1, 2} {
		h := newHarness(t)
		h.write(make1(1, func(d *store.Decision) {
			d.Checking = true
			d.Thread = []store.ThreadEntry{{Who: "person", Text: "Why?", At: now()}}
		}))
		h.write(make1(2, func(d *store.Decision) { ready(1)(d); d.DependsOn = []string{"d1"} }))
		paneAnswer(t, h, "d1", PaneInput{Option: 1, Condition: "it's small"})
		d, back, err := TakeBack(h.st, "d1")
		if err != nil || !back {
			t.Fatal(back, err)
		}
		if d = h.one("d1"); d.State != "live" || d.Checking || d.Answer != nil || d.TakenBack == nil || d.TakenBack.Condition != "it's small" {
			t.Errorf("%+v", d)
		}
		if text, _ := h.call("decisions_get", map[string]any{"id": "d1"}); strings.Contains(text, "it's small") || strings.Contains(text, "takenBack") {
			t.Errorf("Claude reads it:\n%s", text)
		}
		eq(t, "the one on it", h.one("d2").State, "ready")
		paneAnswer(t, h, "d1", PaneInput{Option: again, Condition: "it's small"})
		if h.one("d1").TakenBack != nil {
			t.Error("still taken back")
		}
		eq(t, "the one on it, after", h.one("d2").State, map[int]string{1: "ready", 2: "open"}[again])
	}
	h := newHarness(t)
	h.write(make1(1, func(d *store.Decision) { ready(1)(d); d.Overruled = true }))
	h.write(make1(2, func(d *store.Decision) { ready(1)(d); d.ToldAt = now() }))
	for _, id := range []string{"d1", "d2"} {
		if _, back, err := TakeBack(h.st, id); back || err != nil || h.one(id).State != "ready" {
			t.Errorf("%s taken back: %v %v", id, back, err)
		}
	}
}

// Taken back, a decision added as Claude's call is the user's: Claude can't settle it
// with an outcome or move it out of needs-you.
func TestClaudeCannotTakeOneTakenBack(t *testing.T) {
	h := newHarness(t)
	h.write(make1(1, func(d *store.Decision) { ready(1)(d); d.AddedAs, d.Impact = "claudes-call", "easy-to-undo" }))
	if _, back, err := TakeBack(h.st, "d1"); !back || err != nil {
		t.Fatal(back, err)
	}
	h.call("decisions_outcome", map[string]any{"id": "d1", "did": "Built it"})
	h.call("decisions_update", map[string]any{"id": "d1", "summary": "Mine", "section": "claudes-call"})
	if d := h.one("d1"); d.State != "open" || d.Section != "needs-you" || d.DecidedBy == "claude" {
		t.Errorf("%+v", d)
	}
	// An overruled call that had reopened was waiting, so it waits again.
	h.write(make1(2, func(d *store.Decision) {
		ready(1)(d)
		d.Overruled, d.ReopenedBy = true, &store.ReopenedBy{ID: "d1"}
	}))
	if _, back, _ := TakeBack(h.st, "d2"); !back || h.one("d2").State != "open" {
		t.Error("d2 doesn't wait")
	}
}
