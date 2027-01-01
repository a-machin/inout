package server

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/update"
)

// newReleaseServer is updServer with autoUpdate off, where tag is out. goes is what
// installing it gives, and tried each thing that was asked of update.Run.
func newReleaseServer(t *testing.T, tag string, goes func(update.Options) (update.Result, error)) (srv *Server, clk *fakeClock, tried func() []update.Options) {
	t.Helper()
	var mu sync.Mutex
	var all []update.Options
	srv, clk = updServer(t, func(_ context.Context, o update.Options) (update.Result, error) {
		mu.Lock()
		all = append(all, o)
		mu.Unlock()
		if o.Look {
			return update.Result{From: o.Version, To: tag}, nil
		}
		return goes(o)
	})
	set := srv.tabs.cfg()
	set.AutoUpdate = false
	srv.tabs.setSettings(set)
	srv.upd.notes = func(_ context.Context, tag string) string {
		return "# InOut " + tag + "\n\n- **Faster** `inout`, see [the page](https://till.example/x).\n"
	}
	return srv, clk, func() []update.Options {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(all)
	}
}

func installsIt(o update.Options) (update.Result, error) {
	return update.Result{From: o.Version, To: o.Only, Installed: true}, nil
}

// asksWindow is a window that can answer, and the question it's sent.
func asksWindow(t *testing.T, srv *Server) (*testClient, protocol.Message) {
	t.Helper()
	c := pipeClient(t, srv)
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version, TakesAsks: true})
	c.next("the welcome", isType(protocol.TypeWelcome))
	return c, c.next("the question", func(m protocol.Message) bool { return m.Type == protocol.TypeAsk && m.Open })
}

// Nothing is installed until the user says yes, whenever a window opens.
func TestANewReleaseIsAskedAbout(t *testing.T) {
	srv, _, tried := newReleaseServer(t, "v0.2.0", installsIt)
	go srv.runUpdater()
	eventually(t, 3*time.Second, "a look", func() bool { return len(tried()) == 1 })
	staysUp(t, srv, "nobody has been asked")
	c, q := asksWindow(t, srv)
	labels := map[string]string{}
	for _, ch := range q.Choices {
		labels[ch.Key] = ch.Label
	}
	if q.Name != "InOut v0.2.0 is out. Install it?" || labels["y"] != "install it" || labels["n"] != "not now" || labels["v"] != "what's new" {
		t.Errorf("asked %q, %v", q.Name, labels)
	}
	if !strings.Contains(q.Whole, "- Faster inout, see the page.") || !strings.Contains(q.Whole, "/releases/tag/v0.2.0") {
		t.Errorf("what's new: %q", q.Whole)
	}
	if got := tried(); len(got) != 1 || !got[0].Look {
		t.Fatalf("before an answer: %+v", got)
	}
	c.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "y"})
	eventually(t, 3*time.Second, "the install", func() bool { return len(tried()) == 2 })
	if got := tried()[1]; got.Look || got.Only != "v0.2.0" {
		t.Errorf("installed with %+v", got)
	}
}

// Said yes to, it's swapped to once the keys have been still for a moment,
// with autoUpdate off as it is.
func TestAYesSwaps(t *testing.T) {
	srv, clk, tried := newReleaseServer(t, "v0.2.0", installsIt)
	go srv.runUpdater()
	c, q := asksWindow(t, srv)
	c.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "y"})
	eventually(t, 3*time.Second, "the install", func() bool { return len(tried()) == 2 })
	staysUp(t, srv, "the y was a moment ago")
	clk.advance(askedQuiet)
	eventually(t, 3*time.Second, "the swap", func() bool { return stoppedHow(srv) == stopUpdate })
}

// Not now is kept for a week, for that release.
func TestNotNow(t *testing.T) {
	srv, clk, tried := newReleaseServer(t, "v0.2.0", installsIt)
	done := make(chan bool, 1)
	go func() { done <- srv.checkForUpdate() }()
	c, q := asksWindow(t, srv)
	c.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "n"})
	if <-done {
		t.Fatal("not now stopped the updater")
	}
	if srv.checkForUpdate() || len(tried()) != 2 || !tried()[1].Look {
		t.Errorf("after not now: %+v", tried())
	}
	clk.advance(7 * 24 * time.Hour)
	go func() { done <- srv.checkForUpdate() }()
	c.next("the question again", func(m protocol.Message) bool { return m.Type == protocol.TypeAsk && m.Open })
}

// Left unanswered until the next look, it's no answer, and is asked again.
func TestNoAnswerIsntNotNow(t *testing.T) {
	srv, clk, _ := newReleaseServer(t, "v0.2.0", installsIt)
	srv.upd.every = 300 * time.Millisecond
	done := make(chan bool, 1)
	go func() { done <- srv.checkForUpdate() }()
	c, q := asksWindow(t, srv)
	if <-done {
		t.Fatal("no answer stopped the updater")
	}
	c.next("it to go", func(m protocol.Message) bool { return m.Type == protocol.TypeAsk && m.ID == q.ID && !m.Open })
	if !update.LoadState(srv.upd.statePath).MayAsk("v0.2.0", clk.now()) {
		t.Error("no answer was taken for not now")
	}
}

// After a yes the user hears when it didn't work, and the server stays.
func TestAYesThatFailsIsTold(t *testing.T) {
	var calls atomic.Int32
	srv, _, _ := newReleaseServer(t, "v0.2.0", func(update.Options) (update.Result, error) {
		calls.Add(1)
		return update.Result{To: "v0.2.0"}, errors.New("its checksum is wrong")
	})
	done := make(chan bool, 1)
	go func() { done <- srv.checkForUpdate() }()
	c, q := asksWindow(t, srv)
	c.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "y"})
	c.next("why", func(m protocol.Message) bool {
		return m.Type == protocol.TypeToast && strings.Contains(m.Text, "wasn't installed") && strings.Contains(m.Text, "checksum is wrong")
	})
	if <-done || calls.Load() != 1 || stoppedHow(srv) != -1 {
		t.Error("the server didn't stay as it was")
	}
}

func TestReleaseNotesFitTheQuestion(t *testing.T) {
	got := releaseNotes(strings.Repeat("A line.\n\n\n", 60), "https://till.example/v1")
	if n := strings.Count(got, "\n"); n > notesMost+3 || !strings.HasSuffix(got, "https://till.example/v1") || strings.Contains(got, "\n\n\n") {
		t.Errorf("%d lines:\n%s", n, got)
	}
	if got := releaseNotes(strings.Repeat("- "+strings.Repeat("word ", 30)+"\n", 20), "x"); len(got) > notesMost*notesWide {
		t.Errorf("%d letters of long lines", len(got))
	}
	if got := releaseNotes("", "https://till.example/v1"); got != "All of it is at https://till.example/v1" {
		t.Errorf("with none: %q", got)
	}
}
