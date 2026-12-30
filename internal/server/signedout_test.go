package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// signOut has tab id's Claude stop as its sign-in failed.
func signOut(t *testing.T, srv *Server, ts *Tabs, id string) {
	t.Helper()
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "StopFailure", SessionID: ts.Get(id).Record.Claude.ID,
		Error: "authentication_failed", LastMessage: "Please run /login · API Error: 401 made up"})
}

func waitStopsAll(t *testing.T, d time.Duration) {
	was := stopsAllWait
	stopsAllWait = d
	t.Cleanup(func() { stopsAllWait = was })
}

// Sessions stopped by a failed sign-in are told of once between them, however
// long after the first the others stop, with no post to a main agent that is
// signed out itself. A sign-in that failed again after working is told again.
func TestSignedOutIsToldOnce(t *testing.T) {
	waitStopsAll(t, 400*time.Millisecond)
	srv, ts, dir := forumServer(t)
	set := ts.cfg()
	set.Notify, set.Notifications = true, everyKind
	ts.setSettings(set)
	n := &notified{}
	srv.notify = n.notify
	main, out := sessionTab(t, ts, dir, "main", claude.Done)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	two, _ := sessionTab(t, ts, dir, "1C1", claude.Working)
	three, _ := sessionTab(t, ts, dir, "1D1", claude.Working)
	entries := func() (of []protocol.Notification) {
		for _, e := range srv.history.list() {
			if e.Kind == protocol.NotifySignedOut || e.Kind == protocol.NotifyStopped {
				of = append(of, e)
			}
		}
		return of
	}
	signOut(t, srv, ts, one)
	signOut(t, srv, ts, two)
	if got := n.take(); len(got) != 0 {
		t.Fatalf("told before the rest had time to stop: %q", got)
	}
	want := []string{"InOut: Signed out: 2 sessions stopped so far. Type /login in one, then \"Carry on stopped sessions\" in the palette"}
	var got []string
	eventually(t, busy, "the notification", func() bool { got = append(got, n.take()...); return len(got) > 0 })
	signOut(t, srv, ts, three)
	time.Sleep(2 * stopsAllWait)
	if got = append(got, n.take()...); !slices.Equal(got, want) {
		t.Fatalf("told %q, want %q", got, want)
	}
	if e := entries(); len(e) != 1 || e[0].Kind != protocol.NotifySignedOut || e[0].Tab != "" || e[0].Text != "Signed out, so sessions are stopping" {
		t.Fatalf("the history has %+v", e)
	}
	if p := forumPosts(t); len(p) != 0 || typed(out) != "" {
		t.Fatalf("main was told: %+v %q", p, typed(out))
	}

	// One given a prompt may fail the same way: only getting somewhere says
	// the sign-in works.
	hook := func(e claude.Event) {
		t.Helper()
		e.SessionID = "s-1B1"
		hookVia(t, srv, one, pidOf(ts, one), e)
	}
	hook(claude.Event{Name: "UserPromptSubmit", Prompt: "carry on"})
	signOut(t, srv, ts, one)
	if e := entries(); len(e) != 1 {
		t.Fatalf("still signed out, it was told again: %+v", e)
	}
	hook(claude.Event{Name: "UserPromptSubmit", Prompt: "carry on"})
	hook(claude.Event{Name: "PreToolUse", ToolName: "Bash"})
	signOut(t, srv, ts, one)
	eventually(t, busy, "the second notification", func() bool { return len(n.take()) == 1 })
	if e := entries(); len(e) != 2 {
		t.Fatalf("the second time, the history has %+v", e)
	}
	_ = main
}

// One session that goes on failing, as turns Claude starts itself can, is told
// of once. Carried on without having signed in, it's told again.
func TestSignedOutAloneIsToldOnce(t *testing.T) {
	waitStopsAll(t, 3*time.Second)
	srv, ts, dir := forumServer(t)
	set := ts.cfg()
	set.Notify, set.Notifications = true, everyKind
	ts.setSettings(set)
	n := &notified{}
	srv.notify = n.notify
	one, out := sessionTab(t, ts, dir, "1B1", claude.Working)
	entries := func() int { return strings.Count(historyText(srv), "Signed out") }
	prompt := func() {
		t.Helper()
		hookVia(t, srv, one, pidOf(ts, one), claude.Event{Name: "UserPromptSubmit", SessionID: "s-1B1", Prompt: "carry on"})
	}
	signOut(t, srv, ts, one)
	prompt()
	signOut(t, srv, ts, one)
	if n := entries(); n != 1 {
		t.Fatalf("told %d times", n)
	}
	srv.carryOnStopped()
	eventually(t, busy, "carry on", func() bool { return typed(out) == "carry on\n" })
	prompt()
	signOut(t, srv, ts, one)
	if n := entries(); n != 2 {
		t.Fatalf("still signed out once carried on, told %d times in all, want 2", n)
	}
	time.Sleep(3 * stopsAllWait)
	if got := n.take(); len(got) != 1 {
		t.Fatalf("all inside the wait, it notified %q", got)
	}
}

// With every one started again there's nothing to tell once the wait is over.
func TestSignedOutAndBackIsNotTold(t *testing.T) {
	waitStopsAll(t, 300*time.Millisecond)
	srv, ts, n, id, _ := notifyServer(t, true)
	pid := pidOf(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "boil the kettle"})
	mustTake(t, ts, id, pid, claude.Event{Name: "StopFailure", SessionID: "s1", Error: "authentication_failed"})
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "carry on"})
	time.Sleep(2 * stopsAllWait)
	if got := n.take(); len(got) != 0 {
		t.Fatalf("told %q", got)
	}
	_ = srv
}

// Carrying on starts each session the sign-in stopped, main agents too and
// whether or not a window is on it, once. Others are left, and so is one
// where something is half typed.
func TestCarryOn(t *testing.T) {
	waitStopsAll(t, time.Hour)
	srv, ts, dir := forumServer(t)
	if got := srv.carryOnStopped(); got != "No session is waiting to be carried on" {
		t.Fatalf("with none: %q", got)
	}
	main, mainOut := sessionTab(t, ts, dir, "main", claude.Working)
	one, oneOut := sessionTab(t, ts, dir, "1B1", claude.Working)
	half, halfOut := sessionTab(t, ts, dir, "1C1", claude.Working)
	done, doneOut := sessionTab(t, ts, dir, "1D1", claude.Done)
	limit, limitOut := sessionTab(t, ts, dir, "1E1", claude.Working)
	for _, id := range []string{main, one, half} {
		signOut(t, srv, ts, id)
	}
	// Always ahead: one that has just lifted is carried on too.
	lifts := time.Now().UTC().Add(2 * time.Hour).Format("3:04pm")
	hookVia(t, srv, limit, pidOf(ts, limit), claude.Event{Name: "StopFailure", SessionID: "s-1E1", Error: "rate_limit", LastMessage: "You've hit your 5-hour limit · resets " + lifts + " (UTC)"})
	srv.keyTyped(half, uv.Key{Code: 'd', Text: "d"})
	c := pipeClient(t, srv)
	c.hello()
	c.show(one, 80, 24, one)
	eventually(t, busy, "the window to show it", func() bool { return srv.shownInWindow(one) })

	want := "Carrying on 2 sessions. Not 1C1: it has something typed and not sent"
	if got := srv.carryOnStopped(); got != want {
		t.Fatalf("it says %q, want %q", got, want)
	}
	eventually(t, busy, "carry on in both", func() bool { return typed(mainOut) == "carry on\n" && typed(oneOut) == "carry on\n" })
	// Again before their hooks say they started.
	srv.carryOnStopped()
	time.Sleep(300 * time.Millisecond)
	if typed(mainOut) != "carry on\n" || typed(oneOut) != "carry on\n" {
		t.Errorf("typed twice: %q %q", typed(mainOut), typed(oneOut))
	}
	if typed(halfOut)+typed(doneOut)+typed(limitOut) != "" {
		t.Errorf("typed into others: %q %q %q", typed(halfOut), typed(doneOut), typed(limitOut))
	}
	_ = done
}

// Carried on after signing in, with one left as it's half typed: the
// notification that was on its way doesn't come.
func TestCarriedOnBeforeTheNotification(t *testing.T) {
	waitStopsAll(t, 3*time.Second)
	srv, ts, n, id, _ := notifyServer(t, true)
	pid := pidOf(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "boil the kettle"})
	mustTake(t, ts, id, pid, claude.Event{Name: "StopFailure", SessionID: "s1", Error: "authentication_failed"})
	if got := srv.carryOnStopped(); !strings.HasPrefix(got, "None carried on. Not deploy: it ") {
		t.Fatalf("it says %q", got)
	}
	time.Sleep(stopsAllWait + 500*time.Millisecond)
	if got := n.take(); len(got) != 0 {
		t.Fatalf("told %q", got)
	}
}

// A server that starts with sessions stopped by an earlier sign-in has told
// of them.
func TestSignedOutOverAServerRestart(t *testing.T) {
	waitStopsAll(t, 100*time.Millisecond)
	srv, ts, n, id, other := notifyServer(t, true)
	ts.update(other, func(r *store.TabRecord) bool {
		r.Claude = &claude.Session{ID: "s0", State: claude.Error, Stopped: claude.SignedOut, Since: srv.signOut.began.Add(-time.Minute)}
		return true
	})
	pid := pidOf(ts, id)
	hookVia(t, srv, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "boil the kettle"})
	hookVia(t, srv, id, pid, claude.Event{Name: "StopFailure", SessionID: "s1", Error: "authentication_failed"})
	time.Sleep(4 * stopsAllWait)
	if got := n.take(); len(got) != 0 || strings.Contains(historyText(srv), "Signed out") {
		t.Fatalf("told again: %q, %s", got, historyText(srv))
	}
}

func historyText(srv *Server) string {
	var b strings.Builder
	for _, e := range srv.history.list() {
		b.WriteString(e.Text + "\n")
	}
	return b.String()
}
