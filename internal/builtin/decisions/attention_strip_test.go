package decisions

import (
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func TestAttentionOpensWaitingDecisionInItsSession(t *testing.T) {
	w := world{root: t.TempDir()}
	add := func(id, session, waiting string, checking bool) {
		w.every = append(w.every, store.Located{Repo: "demo", Decision: &store.Decision{
			ID: id, Session: session, Waiting: waiting, State: "open", Section: "needs-you", Checking: checking,
		}})
	}
	add("other", "elsewhere", "blocked", false)
	add("first", "target", "carrying-on", false)
	add("checking", "target", "blocked", true)
	add("blocked", "target", "blocked", false)
	if got, ok := waitingDecision(w, "target"); !ok || got.ID != "blocked" {
		t.Fatalf("wanted blocked decision, got %q", got.ID)
	}
	w.every = w.every[:3]
	if got, ok := waitingDecision(w, "target"); !ok || got.ID != "first" {
		t.Fatalf("wanted first waiting decision, got %q", got.ID)
	}
}
