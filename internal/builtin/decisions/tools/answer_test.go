package tools

import (
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func TestAnswerRecordsAChatAnswerAsSentWithTheQuote(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	eq(t, "answer", h.ok("decisions_answer", obj(t, `{"id":"d1","option":1,"quote":"happy with your recommendations"}`)), "Recorded d1 as answered in chat and sent.")
	d := h.one("d1")
	eq(t, "state", d.State, "sent")
	if d.SentAt == "" {
		t.Errorf("no sentAt")
	}
	if d.Answer == nil || d.Answer.Option == nil || *d.Answer.Option != 1 || d.Answer.AnsweredAt == "" {
		t.Errorf("answer %+v", d.Answer)
	}
	last := d.Thread[len(d.Thread)-1]
	eq(t, "who", last.Who, "person")
	eq(t, "text", last.Text, "Answered in chat: happy with your recommendations")
	eq(t, "seenByMain", last.SeenByMain, true)
	eq(t, "changed", len(h.changed), 2)
}

func TestAnswerTakesThePersonsOwnWordsAndACondition(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	h.ok("decisions_answer", obj(t, `{"id":"d1","text":" a config folder ","condition":" it is gitignored ","quote":"put it in a config folder, if gitignored"}`))
	a := h.one("d1").Answer
	eq(t, "text", a.Text, "a config folder")
	eq(t, "condition", a.Condition, "it is gitignored")
	if a.Option != nil {
		t.Errorf("option %v", *a.Option)
	}
}

func TestAnswerRefusesEachBadShape(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	deny := func(s string) string { t.Helper(); return h.denied("decisions_answer", obj(t, s)) }
	eq(t, "unknown", deny(`{"id":"d9","option":1,"quote":"yes"}`), "decisions_answer refused: d9: no such decision in this session. decisions_list shows its open ones.")
	eq(t, "option", deny(`{"id":"d1","option":7,"quote":"yes"}`), "decisions_answer refused: option 7 is not one of d1's options.")
	eq(t, "neither", deny(`{"id":"d1","quote":"yes"}`), "decisions_answer refused: give an option or text, one of them.")
	eq(t, "both", deny(`{"id":"d1","option":1,"text":"x","quote":"yes"}`), "decisions_answer refused: give an option or text, one of them.")
	eq(t, "quote", deny(`{"id":"d1","option":1,"quote":"  "}`), "decisions_answer refused: quote is required: the person's chat message, verbatim.")
	eq(t, "condition", deny(`{"id":"d1","option":1,"condition":4,"quote":"yes"}`), "decisions_answer refused: condition must be a sentence, or left out.")
	h.ok("decisions_answer", obj(t, `{"id":"d1","option":1,"quote":"yes"}`))
	eq(t, "sent", deny(`{"id":"d1","option":2,"quote":"no, 2"}`), "decisions_answer refused: d1 is already sent.")
	d := h.one("d1")
	d.State = "withdrawn"
	h.write(d)
	eq(t, "withdrawn", deny(`{"id":"d1","option":1,"quote":"yes"}`), "decisions_answer refused: d1 is already withdrawn.")
}

func TestAnswerRefusesAnotherSessionsDecision(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	h.session = "session-2"
	eq(t, "other", h.denied("decisions_answer", obj(t, `{"id":"d1","option":1,"quote":"yes"}`)), "decisions_answer refused: d1: no such decision in this session. decisions_list shows its open ones.")
}

func TestAChatAnswerThatChangesAnEarlierAnswerReopensItsDependents(t *testing.T) {
	h := newHarness(t)
	good := obj(t, goodJSON)
	h.ok("decisions_add", good)
	h.ok("decisions_add", with(good, "title", "Second", "dependsOn", []any{"d1"}))
	for _, id := range []string{"d1", "d2"} {
		d := h.one(id)
		d.State = "ready"
		d.Answer = &store.Answer{Option: intp(1), AnsweredAt: "t"}
		h.write(d)
	}
	eq(t, "answer", h.ok("decisions_answer", obj(t, `{"id":"d1","option":2,"quote":"actually per package"}`)), "Recorded d1 as answered in chat and sent. Reopened d2.")
	eq(t, "d2", h.one("d2").State, "open")
}

func TestTheUpdateLineAndAChatAnswerAreSeenByTheMainSession(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	h.ok("decisions_update", obj(t, `{"id":"d1","summary":"Recommendation moved to 2","recommendation":{"option":2,"reason":"simpler"}}`))
	last := h.one("d1").Thread[0]
	eq(t, "update line", last.Text, "↻ Recommendation moved to 2")
	eq(t, "update seen", last.SeenByMain, true)
	h.ok("decisions_answer", obj(t, `{"id":"d1","option":1,"quote":"root is fine"}`))
	th := h.one("d1").Thread
	eq(t, "answer who", th[len(th)-1].Who, "person")
	eq(t, "answer seen", th[len(th)-1].SeenByMain, true)
}

func TestAnswerRefusesClarityCheck(t *testing.T) {
	h := newHarness(t)
	h.write(make1(1, func(d *store.Decision) { d.State = store.StateClarityCheck }))
	eq(t, "refused", validateAnswer(obj(t, `{"id":"d1","option":1,"quote":"q"}`), h.one("d1")), "decisions_answer refused: d1 is still being checked for clarity.")
}
