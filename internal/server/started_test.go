package server

import (
	"os"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// Only a Claude session newly started in the bar counts as started: a
// resumed one (a restart or a reopen), a float and a shell don't.
func TestIsNewSession(t *testing.T) {
	for _, tt := range []struct {
		name string
		rec  store.TabRecord
		want bool
	}{
		{"new claude", store.TabRecord{Kind: "claude", Argv: []string{"claude"}}, true},
		{"resumed", store.TabRecord{Kind: "claude", Argv: []string{"claude", "--resume", "s1"}}, false},
		{"float", store.TabRecord{Kind: "claude", FloatOf: "t1"}, false},
		{"shell", store.TabRecord{Kind: "shell"}, false},
	} {
		if got := isNewSession(tt.rec); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

// startedRows is how many started entries srv's history has.
func startedRows(srv *Server) int {
	n := 0
	for _, e := range srv.history.list() {
		if e.Kind == protocol.NotifyStarted {
			n++
		}
	}
	return n
}

// A tab counts as a session by what it was opened as: a claude begun in a
// shell before the server has handled the tab's opening adds no started row.
func TestClaudeInAShellIsNotAStartedSession(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	mustTake(t, ts, id, pidOf(ts, id), claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	srv.handle(Event{EventAdded, id})
	if n := startedRows(srv); n != 0 {
		t.Fatalf("%d started rows for a claude in a shell: %+v", n, srv.history.list())
	}
}

// A server restart that reattaches to a running session adds no started
// row: A opened it before the restart.
func TestReattachedSessionIsNotStartedAgain(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	first := newTabs(t)
	srv := newServer(first, "")
	t.Cleanup(srv.close)
	tab, err := first.New("claude", dir, "", []string{"claude", "--session-id", "s1"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	srv.handle(Event{EventAdded, id})
	if n := startedRows(srv); n != 1 {
		t.Fatalf("%d started rows after opening a session, want 1", n)
	}
	first.DetachAll()

	second := newTabs(t)
	next := newServer(second, "")
	t.Cleanup(next.close)
	before := startedRows(next)
	Start(second, saved(t))
	if second.Get(id) == nil {
		t.Fatal("the session wasn't reattached")
	}
	next.handle(Event{EventAdded, id})
	if n := startedRows(next); n != before {
		t.Fatalf("the restart added %d started rows", n-before)
	}
}

// A stopping server finishes the event it is on, so the row it adds is
// saved.
func TestCloseSavesARowBeingAdded(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	ts.events.stop()
	ts.events = idleEventQueue() // only the event sent below is delivered
	srv := newServer(ts, "")
	tab, err := ts.New("claude", dir, "fix it", []string{"claude", "--session-id", "s1"})
	if err != nil {
		t.Fatal(err)
	}
	go srv.readEvents()
	ts.mu.Lock() // holds the event part-way
	ts.events.out <- Event{EventAdded, tab.Record.ID}
	closed := make(chan struct{})
	go func() { srv.close(); close(closed) }()
	select {
	case <-closed:
		ts.mu.Unlock()
		t.Fatal("close didn't wait for the event being handled")
	case <-time.After(200 * time.Millisecond):
	}
	ts.mu.Unlock()
	<-closed
	if got := newHistory(paths.Notifications()).list(); len(got) != 1 || got[0].Kind != protocol.NotifyStarted {
		t.Fatalf("saved %+v, want the started row", got)
	}
}

// Once closed, a kept list writes nothing more: the file is the next
// server's.
func TestKeptListWritesNothingAfterClose(t *testing.T) {
	setup(t)
	h := newHistory(paths.Notifications())
	h.add(protocol.Notification{Kind: protocol.NotifyLook, Text: "one"})
	h.close()
	h.add(protocol.Notification{Kind: protocol.NotifyLook, Text: "late"})
	h.wg.Wait()
	if got := newHistory(paths.Notifications()).list(); len(got) != 1 || got[0].Text != "one" {
		t.Fatalf("saved %+v, want only the row from before the close", got)
	}
}
