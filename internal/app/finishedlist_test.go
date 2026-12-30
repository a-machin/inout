package app

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// finishedWindow is the overview with sessions the server says are finished.
func finishedWindow(t *testing.T, w, h int, done ...protocol.FinishedSession) *harness {
	t.Helper()
	hs := col1Window(t, overviewProjects, overviewTabs(6), "s0")
	hs.srv.finishes = true
	hs.update(windowSize(w, h))
	hs.srv.take()
	hs.press("ctrl+b", "w")
	hs.saysFinished("", done...)
	return hs
}

// saysFinished answers the window's last ask.
func (h *harness) saysFinished(text string, done ...protocol.FinishedSession) protocol.Message {
	h.t.Helper()
	ask := h.srv.last(h.t, protocol.TypeFinished)
	h.server(protocol.Message{Type: protocol.TypeFinished, ID: ask.ID, Finished: done, Text: text})
	return ask
}

var fiveHoursAgo = time.Now().Add(-5 * time.Hour).Unix()

func someFinished() []protocol.FinishedSession {
	at := fiveHoursAgo
	return []protocol.FinishedSession{
		{Tab: "s1", Memory: 500e6, Last: at}, {Tab: "s2", Memory: 400e6, Last: at},
		{Tab: "s3", Memory: 200e6, Last: at, Unsure: "there are uncommitted changes in shop that may be its own"},
	}
}

func TestOverviewSaysHowManyAreFinished(t *testing.T) {
	none := finishedWindow(t, 160, 50)
	if s := none.plain(); strings.Contains(s, "ready to close") || strings.Contains(s, "may be") {
		t.Errorf("with none:\n%s", s)
	}
	h := finishedWindow(t, 160, 50, someFinished()...)
	if !strings.Contains(h.plain(), "2 sessions look ready to close and hold 0.9 GB, and 1 more may be") || !strings.Contains(h.bar(), "ready to close") {
		t.Errorf("it doesn't say:\n%s", h.plain())
	}
	// The cards are where they were.
	a, b := strings.Split(none.plain(), "\n"), strings.Split(h.plain(), "\n")
	for i := range a {
		if strings.Contains(a[i], "session 1") != strings.Contains(b[i], "session 1") {
			t.Errorf("row %d moved:\n%s\n%s", i, a[i], b[i])
		}
	}
}

func TestOnlyTickedSessionsClose(t *testing.T) {
	h := finishedWindow(t, 160, 50, someFinished()...)
	h.srv.take()
	h.press("x")
	h.saysFinished("", someFinished()...)
	if !strings.Contains(h.plain(), "╭ Ready to close") || !strings.Contains(h.plain(), "[ ]") || strings.Contains(h.plain(), "[✓]") {
		t.Fatalf("the list:\n%s", h.plain())
	}
	h.srv.take()
	h.press("x")
	if got := h.srv.take(); len(got) != 0 {
		t.Fatalf("with none ticked it sent %+v", got)
	}
	// a leaves out the one InOut isn't sure of, which can still be ticked.
	h.press("a")
	if n := strings.Count(h.plain(), "[✓]"); n != 2 {
		t.Fatalf("a ticked %d:\n%s", n, h.plain())
	}
	h.press("space", "down", "down", "space")
	if !strings.Contains(h.plain(), "InOut can't tell: there are uncommitted changes in shop that may be its own") {
		t.Errorf("why isn't said:\n%s", h.plain())
	}
	h.press("x")
	ask := h.saysFinished("Closed 1 session, which held 0.4 GB. One was left: something is half typed in it", someFinished()[0], someFinished()[2])
	if len(ask.Finished) != 2 || ask.Finished[0].Tab != "s2" || ask.Finished[1].Tab != "s3" || ask.Finished[1].Unsure == "" {
		t.Fatalf("asked to close %+v", ask.Finished)
	}
	if !strings.Contains(h.plain(), "One was left: something is half typed in it.") || strings.Contains(h.plain(), "[✓]") {
		t.Errorf("after closing:\n%s", h.plain())
	}
	h.press("esc")
	if h.m.OpenFloatNow().Name() != "overview" {
		t.Errorf("esc went to %s", h.m.OpenFloatNow().Name())
	}
}

func TestFinishedListByMouse(t *testing.T) {
	h := finishedWindow(t, 160, 50, someFinished()...)
	at := func(text string) (int, int) { return cellOf(t, h, text) }
	h.clicked(at("2 sessions look ready"))
	h.saysFinished("", someFinished()...)
	h.clicked(at("[ ]"))
	if n := strings.Count(h.plain(), "[✓]"); n != 1 {
		t.Fatalf("a click ticked %d:\n%s", n, h.plain())
	}
	h.srv.take()
	h.clicked(at("Close 1, freeing 0.5 GB"))
	if ask := h.srv.last(t, protocol.TypeFinished); len(ask.Finished) != 1 || ask.Finished[0].Tab != "s1" {
		t.Fatalf("asked to close %+v", ask.Finished)
	}
}

func TestFinishedListFits(t *testing.T) {
	for _, s := range [][2]int{{160, 50}, {80, 24}, {57, 20}} {
		h := finishedWindow(t, s[0], s[1], someFinished()...)
		h.press("x")
		if lines := strings.Split(h.plain(), "\n"); len(lines) != s[1] || !strings.Contains(h.plain(), "Tick all ready") {
			t.Errorf("%v: %d rows:\n%s", s, len(lines), h.plain())
		}
	}
}

// With only ones InOut isn't sure of, a has nothing to tick and says so, and
// why it isn't sure is said to its end while there's room.
func TestFinishedListOfUnsureOnes(t *testing.T) {
	one := someFinished()[2]
	one.Unsure = "its screen doesn't show an empty prompt with nothing running, it moved to another conversation, and InOut looks only at the one it's in"
	h := finishedWindow(t, 80, 24, one)
	h.press("x")
	h.saysFinished("", one)
	if !strings.Contains(h.plain(), "│ it's in.") || !strings.Contains(h.plain(), "Tick all ready") {
		t.Errorf("why is cut:\n%s", h.plain())
	}
	h.press("a")
	if strings.Contains(h.plain(), "[✓]") || !strings.Contains(h.bar(), "None is sure to be ready") {
		t.Errorf("a says nothing:\n%s", h.plain())
	}
	none := finishedWindow(t, 80, 24, one)
	none.press("x")
	none.saysFinished("")
	none.press("a")
	if strings.Contains(none.bar(), "None is sure") {
		t.Errorf("a says to tick some with none there:\n%s", none.plain())
	}
}

// An older server would answer what it doesn't know with an error.
func TestOlderServerIsntAskedWhatIsFinished(t *testing.T) {
	h := col1Window(t, overviewProjects, overviewTabs(3), "s0")
	h.srv.take()
	h.press("ctrl+b", "w")
	h.press("x")
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeFinished {
			t.Fatalf("asked %+v", m)
		}
	}
}

// A tick is for the session as it was shown.
func TestATickGoesWhenTheSessionChanges(t *testing.T) {
	h := finishedWindow(t, 160, 50, someFinished()...)
	h.press("x", "a")
	if n := strings.Count(h.plain(), "[✓]"); n != 2 {
		t.Fatalf("ticked %d", n)
	}
	now := someFinished()
	now[0].Unsure = "there are uncommitted changes in shop that may be its own"
	h.saysFinished("", now...)
	h.press("x")
	if ask := h.srv.last(t, protocol.TypeFinished); len(ask.Finished) != 1 || ask.Finished[0].Tab != "s2" {
		t.Fatalf("asked to close %+v", ask.Finished)
	}
}

// A server that goes away while closing never answers, so the next is asked.
func TestFinishedListAsksANewServer(t *testing.T) {
	h := finishedWindow(t, 160, 50, someFinished()...)
	h.press("x", "a", "x")
	if !strings.Contains(h.plain(), "Checking them again") {
		t.Fatalf("not closing:\n%s", h.plain())
	}
	next := newFake()
	next.finishes = true
	h.srv = next
	h.update(reconnectedMsg{srv: next})
	if ask := next.last(t, protocol.TypeFinished); len(ask.Finished) != 0 || strings.Contains(h.plain(), "Checking them again") {
		t.Fatalf("asked %+v:\n%s", ask, h.plain())
	}
}

// Until the first answer has come, x says InOut is still looking.
func TestReadyToCloseSaysItsStillLooking(t *testing.T) {
	h := col1Window(t, overviewProjects, overviewTabs(6), "s0")
	h.srv.finishes = true
	h.srv.take()
	h.press("ctrl+b", "w", "x")
	if got := h.m.notice; got != "Still looking for sessions that are ready to close" {
		t.Errorf("before the answer: %q", got)
	}
	h.saysFinished("")
	h.press("x")
	if got := h.m.notice; got != "No sessions look ready to close" {
		t.Errorf("with none: %q", got)
	}
	// One that connects to a server that can't say doesn't look for ever.
	h.m.overviewUp().askFinished(h.m, nil)
	h.srv = newFake()
	h.update(reconnectedMsg{srv: h.srv})
	if h.m.overviewUp().done.asking {
		t.Error("still looking, with nobody asked")
	}
}
