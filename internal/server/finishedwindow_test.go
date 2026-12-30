package server

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// The window is offered a finished session, closing it goes ahead, and it
// opens again in its conversation.
func TestAWindowClosesAFinishedSessionAndItReopens(t *testing.T) {
	srv, ts, id, _, _, _ := finisher(t)
	c := pipeClient(t, srv)
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	if m := c.next("welcome", isType(protocol.TypeWelcome)); !m.TakesFinished {
		t.Error("the welcome doesn't say it takes them")
	}
	c.send(protocol.Message{Type: protocol.TypeFinished, ID: "1"})
	m := c.next("the finished sessions", isType(protocol.TypeFinished))
	if len(m.Finished) != 1 || m.Finished[0].Tab != id || m.Finished[0].Memory == 0 || m.Finished[0].Unsure != "" || m.ID != "1" {
		t.Fatalf("offered %+v", m)
	}
	c.send(protocol.Message{Type: protocol.TypeFinished, ID: "2", Finished: m.Finished})
	m = c.next("it closed", isType(protocol.TypeFinished))
	if len(m.Finished) != 0 || !strings.HasPrefix(m.Text, "Closed 1 session") {
		t.Fatalf("closing said %+v", m)
	}
	eventually(t, busy, "the tab history", func() bool {
		return slices.ContainsFunc(ts.closedInfo(), func(c protocol.ClosedTab) bool { return c.ID == id })
	})
	back, err := ts.Reopen(id, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if r := back.Tab.Record; r.ClaudeSession != "s-1B1" || !slices.Contains(r.Argv, "--resume") || !slices.Contains(r.Argv, "s-1B1") {
		t.Errorf("reopened as %+v", r)
	}
}

// One that has got something to do since the list was shown stays open.
func TestClosingLooksAgain(t *testing.T) {
	srv, ts, id, _, _, tree := finisher(t)
	c := pipeClient(t, srv)
	helloAs(c, "")
	c.send(protocol.Message{Type: protocol.TypeFinished})
	m := c.next("the finished sessions", isType(protocol.TypeFinished))
	appendTo(t, filepath.Join(tree, "a.txt"), "two\n")
	c.send(protocol.Message{Type: protocol.TypeFinished, Finished: m.Finished})
	m = c.next("it stayed", isType(protocol.TypeFinished))
	if ts.Get(id) == nil || m.Text != "Nothing was closed. One was left: 1 file not committed in shop-basket" {
		t.Fatalf("said %q", m.Text)
	}
}

// A session that has only just stopped isn't offered.
func TestOneThatJustFinishedIsntOffered(t *testing.T) {
	srv, _, _, transcript, _, _ := finisher(t)
	appendTo(t, transcript, saysAt(time.Now(), "All done."))
	if got := srv.finishedNow(); len(got) != 0 {
		t.Errorf("offered %+v", got)
	}
}

// One used since the list was shown stays open, even with nothing left again.
func TestOneUsedSinceItWasListedStays(t *testing.T) {
	srv, ts, id, transcript, _, _ := finisher(t)
	c := pipeClient(t, srv)
	helloAs(c, "")
	c.send(protocol.Message{Type: protocol.TypeFinished})
	m := c.next("the finished sessions", isType(protocol.TypeFinished))
	appendTo(t, transcript, saysAt(time.Now(), "Did that as well."))
	c.send(protocol.Message{Type: protocol.TypeFinished, Finished: m.Finished})
	m = c.next("it stayed", isType(protocol.TypeFinished))
	if ts.Get(id) == nil || !strings.Contains(m.Text, "done something since it was listed") {
		t.Fatalf("said %q", m.Text)
	}
}

// A window that asks as InOut starts is answered once the sessions are back:
// it asks only once, so what was missing then would stay missing.
func TestTheListWaitsForSessionsStillComingBack(t *testing.T) {
	srv, ts, id, _, _, _ := finisher(t)
	coming := func(is bool) {
		ts.mu.Lock()
		defer ts.mu.Unlock()
		if is {
			ts.pending["late"], ts.returning["late"] = store.TabRecord{ID: "late", Kind: "claude"}, true
			return
		}
		delete(ts.pending, "late")
		delete(ts.returning, "late")
	}
	coming(true)
	t.Cleanup(func() { coming(false) })
	c := pipeClient(t, srv)
	helloAs(c, "")
	got := make(chan protocol.Message, 1)
	c.send(protocol.Message{Type: protocol.TypeFinished, ID: "1"})
	go func() { got <- c.next("the finished sessions", isType(protocol.TypeFinished)) }()
	select {
	case m := <-got:
		t.Fatalf("answered with one still coming back: %+v", m)
	case <-time.After(300 * time.Millisecond):
	}
	coming(false)
	if m := <-got; len(m.Finished) != 1 || m.Finished[0].Tab != id {
		t.Errorf("offered %+v", m.Finished)
	}
}

// What closing them freed is said as the button said it, not as 0.0 GB.
func TestClosedSessionsSayWhatTheyHeld(t *testing.T) {
	for freed, want := range map[uint64]string{26e6: "Closed 2 sessions, which held 26 MB", 1300e6: "Closed 2 sessions, which held 1.3 GB"} {
		if got := closedWords(2, freed, 0, ""); got != want {
			t.Errorf("%d bytes gave %q, want %q", freed, got, want)
		}
	}
}
