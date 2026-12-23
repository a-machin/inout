package server

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// A turn that fails tells A why, and waits on them in the order; one A stops
// with esc says nothing.
func TestAFailedTurnTellsA(t *testing.T) {
	srv, ts, n, id, _ := notifyServer(t, true)
	pid, name := pidOf(ts, id), who(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "boil the kettle"})
	mustTake(t, ts, id, pid, claude.Event{Name: "Interrupt", SessionID: "s1", Source: "user"})
	if got := n.take(); len(got) != 0 || ts.needsYou() != "" {
		t.Fatalf("esc notified %q, and waiting is %q", got, ts.needsYou())
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "go on"})
	mustTake(t, ts, id, pid, claude.Event{Name: "StopFailure", SessionID: "s1", Error: "account_on_hold"})
	if got := n.take(); !slices.Equal(got, []string{"InOut: " + name + " stopped: account on hold"}) {
		t.Fatalf("the failure notified %q", got)
	}
	if h := srv.history.list(); len(h) == 0 || h[0].Kind != protocol.NotifyStopped || h[0].Text != "account on hold" {
		t.Fatalf("the history has %+v", h)
	}
	if ts.needsYou() != id {
		t.Fatalf("waiting is %q", ts.needsYou())
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "go on"})
	if c := ts.Get(id).Record.Claude; ts.needsYou() != "" || c.Stopped != "" || c.State != claude.Working {
		t.Fatalf("after a prompt: %+v", c)
	}
}

// A session that stops part way tells its project's main agent, which is
// woken for it, but not at a usage limit it has itself. The main agent's own
// stop, and one A paused, are told to nobody. list_tabs says which is which.
func TestAFailedSessionTellsItsMain(t *testing.T) {
	srv, ts, dir := forumServer(t)
	_, out := sessionTab(t, ts, dir, "main", claude.Done)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	two, _ := sessionTab(t, ts, dir, "1C1", claude.Working)
	three, _ := sessionTab(t, ts, dir, "1D1", claude.Working)
	hookVia(t, srv, three, pidOf(ts, three), claude.Event{Name: "Interrupt", SessionID: "s-1D1", Source: "user"})
	hookVia(t, srv, two, pidOf(ts, two), claude.Event{Name: "StopFailure", SessionID: "s-1C1", Error: "rate_limit",
		LastMessage: "You've hit your 5-hour limit · resets 9pm (Europe/London)"})
	eventually(t, busy, "the post about the limit", func() bool { return len(forumPosts(t)) == 1 })
	if p := forumPosts(t)[0]; !strings.HasPrefix(p.Text, "1C1 stopped part way through: usage limit until 9pm. Once the limit is over") ||
		!slices.Equal(p.Affects, []string{"main"}) || p.Kind != "status" || p.From != inoutFrom {
		t.Fatalf("the post is %+v", p)
	}
	if got := typed(out); got != "" {
		t.Fatalf("main was woken at a limit: %q", got)
	}
	hookVia(t, srv, one, pidOf(ts, one), claude.Event{Name: "StopFailure", SessionID: "s-1B1", Error: "server_error",
		LastMessage: "API Error: Connection lost mid-response. The response above may be incomplete."})
	eventually(t, busy, "main to be woken", func() bool { return strings.Contains(typed(out), "New forum post") })
	posts := forumPosts(t)
	if p := posts[1]; !strings.Contains(p.Text, "Connection lost mid-response. Look at it") || !strings.Contains(p.Text, "id "+one) {
		t.Fatalf("the post is %+v", p)
	}
	main := tabByKey(srv, "main")
	hookVia(t, srv, main, pidOf(ts, main), claude.Event{Name: "StopFailure", SessionID: "s-main", Error: "server_error"})

	want := map[string][2]string{one: {"error", "Connection lost mid-response"}, two: {"error", "usage limit until 9pm"}, three: {"paused", ""}}
	for id, w := range want {
		tab := ts.Get(id)
		l := srv.describe(tab, tab.Record, srv.mainOf, srv.clock())
		if l.State != w[0] || l.Stopped != w[1] {
			t.Errorf("list_tabs has %q %q, want %q", l.State, l.Stopped, w)
		}
	}
	for _, p := range forumPosts(t) {
		if p.Kind == "status" && strings.HasPrefix(p.Text, "main") {
			t.Errorf("main was told of its own stop: %+v", p)
		}
	}
}

// The post about a usage limit doesn't wake the main agent later either: not
// as a window leaves it, nor at its next stop.
func TestAPostAboutALimitNeverWakesMain(t *testing.T) {
	srv, ts, dir := forumServer(t)
	main, out := sessionTab(t, ts, dir, "main", claude.Done)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	hookVia(t, srv, one, pidOf(ts, one), claude.Event{Name: "StopFailure", SessionID: "s-1B1", Error: "rate_limit",
		LastMessage: "You've hit your 5-hour limit · resets 9pm (Europe/London)"})
	eventually(t, busy, "the post about the limit", func() bool { return len(srv.unseenPosts(main)) == 1 })
	srv.stopped(main)
	stillTyped(t, srv, main, out, "")
	if got := srv.pendingPosts(main); len(got) != 1 {
		t.Fatalf("main's next prompt brings %+v", got)
	}
}

// Only a session of the project's work is posted about, only where there is a
// main agent to tell, and once for the same stop again and again.
func TestWhichStopsArePostedAbout(t *testing.T) {
	srv, ts, dir := forumServer(t)
	own, _ := sessionTab(t, ts, dir, "", claude.Working)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	fails := func(id string) {
		hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "StopFailure", SessionID: ts.Get(id).Record.Claude.ID, Error: "server_error", LastMessage: "API Error: Overloaded"})
	}
	fails(one) // no main agent yet
	sessionTab(t, ts, dir, "main", claude.Working)
	fails(own)
	time.Sleep(300 * time.Millisecond)
	if got := forumPosts(t); len(got) != 0 {
		t.Fatalf("posted %+v", got)
	}
	prompt := func(text string) {
		hookVia(t, srv, one, pidOf(ts, one), claude.Event{Name: "UserPromptSubmit", SessionID: ts.Get(one).Record.Claude.ID, Prompt: text})
	}
	prompt("carry on")
	fails(one)
	eventually(t, busy, "the post", func() bool { return len(forumPosts(t)) == 1 })
	prompt("") // a turn Claude starts itself
	fails(one)
	time.Sleep(300 * time.Millisecond)
	if got := forumPosts(t); len(got) != 1 {
		t.Fatalf("posted again: %+v", got)
	}
	prompt("carry on again")
	fails(one)
	eventually(t, busy, "a post about the next one", func() bool { return len(forumPosts(t)) == 2 })
}

// A harness that stopped part way isn't idle, however long ago it was: it
// isn't swapped for a new conversation as A opens it to see why.
func TestAStoppedHarnessIsKept(t *testing.T) {
	for state, want := range map[claude.State]bool{claude.Error: true, claude.Paused: true, claude.Working: true, claude.Done: false} {
		if got := harnessBusy(store.TabRecord{Claude: &claude.Session{State: state}}); got != want {
			t.Errorf("%q: busy %v, want %v", state, got, want)
		}
	}
}
