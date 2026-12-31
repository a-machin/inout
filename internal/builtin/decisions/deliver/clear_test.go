package deliver

import (
	"errors"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// An answer queued for the session /clear was just ending goes to the new one:
// InOut takes it, and gives it back once the new session has started.
func TestAnswerSentAsClearCameGoesToTheNewSession(t *testing.T) {
	r := newRig(t)
	r.s.Seen("t1", "s1")
	d := r.answered(r.here, "s1")
	q := r.question(r.here, "s1")
	r.s.Send("t1", "s1", []*store.Decision{d}, []*store.Decision{q}, nil)
	first := r.lastID()
	r.s.SessionStart("t1", "s9", "clear", "")
	r.s.Undelivered("t1", []string{first}, "session")

	got := r.host.delivers()
	if len(got) != 2 {
		t.Fatalf("%d deliveries, want the answer queued again", len(got))
	}
	second := got[1]
	if second["tab"] != "t1" || second["session"] != "s9" || second["id"] == first {
		t.Errorf("queued again as %+v", second)
	}
	if h := r.get(r.here, d.ID).HeldFor; h == nil || h.Session != "s9" {
		t.Errorf("held for %+v", h)
	}
	if h := r.get(r.here, q.ID).HeldFor; h != nil {
		t.Errorf("the question is still held: %+v", h)
	}
	// The old one handed over late isn't word of the new one.
	r.s.Delivered("t1", "s1", []string{first})
	if x := r.get(r.here, d.ID); x.ToldAt != "" {
		t.Errorf("told %s at %s", x.ToldTo, x.ToldAt)
	}
	r.s.Delivered("t1", "s9", []string{second["id"].(string)})
	if x := r.get(r.here, d.ID); x.ToldTo != "s9" || x.HeldFor != nil {
		t.Errorf("told %q, held for %+v", x.ToldTo, x.HeldFor)
	}
	if want := []string{"t1: 1 question not sent: the session changed. Ask again from the pane."}; len(r.notices) != 1 || r.notices[0] != want[0] {
		t.Errorf("notices %q", r.notices)
	}
}

// One that had waited a while for Claude goes back to ready, as before.
func TestAnswerQueuedLongBeforeClearGoesBackToReady(t *testing.T) {
	r := newRig(t)
	r.s.Seen("t1", "s1")
	d := r.answered(r.here, "s1")
	r.s.Send("t1", "s1", []*store.Decision{d}, nil, nil)
	x := r.get(r.here, d.ID)
	x.HeldFor.At = time.Now().Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
	if err := r.here.Write(x); err != nil {
		t.Fatal(err)
	}
	r.s.SessionStart("t1", "s9", "clear", "")
	r.s.Undelivered("t1", []string{r.lastID()}, "session")
	if n := len(r.host.delivers()); n != 1 {
		t.Errorf("%d deliveries", n)
	}
	if x := r.get(r.here, d.ID); x.HeldFor != nil || x.State != "ready" || x.Session != "s9" {
		t.Errorf("%+v", x)
	}
}

// Read just before /clear moved it, a decision isn't sent to the old session.
func TestSendSaysADecisionHasMoved(t *testing.T) {
	r := newRig(t)
	r.s.Seen("t1", "s1")
	d := r.answered(r.here, "s1")
	r.s.SessionStart("t1", "s9", "clear", "")
	if _, _, err := r.s.Send("t1", "s1", []*store.Decision{d}, nil, nil); !errors.Is(err, ErrMoved) {
		t.Errorf("err %v", err)
	}
	if n := len(r.host.delivers()); n != 0 {
		t.Errorf("%d deliveries", n)
	}
}

// A resume that comes up under a new id while an answer is queued for the old one:
// InOut hands it back, and it's then ready to send from the tab it's on.
func TestAnswerHandedBackAfterAResumeUnderANewId(t *testing.T) {
	r := newRig(t)
	k := r.talk("s-new") // which has the conversation before it
	s := r.repairer(tabInfo{ID: "t1", Session: "s1"})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	d := r.asked(r.here, k, "t1", "s1", "ready")
	if _, _, err := s.Send("t1", "s1", []*store.Decision{d}, nil, nil); err != nil {
		t.Fatal(err)
	}
	s.SessionStart("t1", "s-new", "resume", k.path)
	r.isOn(r.here, "d1", "s1") // still on its way there
	s.Undelivered("t1", []string{r.lastID()}, "session")
	r.isOn(r.here, "d1", "s-new")
	if d := r.get(r.here, "d1"); d.State != "ready" || d.HeldFor != nil {
		t.Errorf("%s, held for %+v", d.State, d.HeldFor)
	}
	if n := len(r.host.delivers()); n != 1 || len(r.notices) != 1 {
		t.Errorf("%d deliveries, notices %q", n, r.notices)
	}
}

// Refused the second time, as when the tab closes just after a /clear, it's ready
// again and the person is told.
func TestAnswerRefusedAfterClearIsSaid(t *testing.T) {
	r := newRig(t)
	r.s.Seen("t1", "s1")
	d := r.answered(r.here, "s1")
	r.s.Send("t1", "s1", []*store.Decision{d}, nil, nil)
	r.host.failing = "claude/deliver"
	r.s.SessionStart("t1", "s9", "clear", "")
	if x := r.get(r.here, d.ID); x.HeldFor != nil || x.State != "ready" {
		t.Errorf("%s, held for %+v", x.State, x.HeldFor)
	}
	if want := "t1: 1 not sent: the session changed. They are back to ready."; len(r.notices) != 1 || r.notices[0] != want {
		t.Errorf("notices %q", r.notices)
	}
}
