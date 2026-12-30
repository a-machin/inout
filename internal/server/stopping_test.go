package server

import (
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/starting"
	"github.com/AaronMachin/inout/internal/store"
)

// holderStarts counts the holders started from now on, by tab.
func holderStarts(t *testing.T) func() map[string]int {
	t.Helper()
	var mu sync.Mutex
	n := map[string]int{}
	t.Cleanup(starting.StandIn(func(cmd *exec.Cmd) error {
		if i := slices.Index(cmd.Args, "--id"); i > 0 && cmd.Args[i-1] == "hold" {
			mu.Lock()
			n[cmd.Args[i+1]]++
			mu.Unlock()
		}
		return cmd.Start()
	}, func() []int { return nil }, starting.Limits{Held: busy, Try: []time.Duration{busy}, End: busy}))
	return func() map[string]int {
		mu.Lock()
		defer mu.Unlock()
		out := map[string]int{}
		for id, c := range n {
			out[id] = c
		}
		return out
	}
}

// claudesAndAShell is a Tabs with three Claudes and a shell, all running.
func claudesAndAShell(t *testing.T, dir string) (*Tabs, []string) {
	t.Helper()
	fakeClaude(t, dir)
	ts := newTabs(t)
	transcripts(t, ts, "sess-c1", "sess-c2", "sess-c3")
	recs := append(threeClaudes(dir), store.TabRecord{ID: "s1", Kind: "shell", Cwd: dir, Argv: []string{"/bin/sh", "-l"}, Order: 3})
	Start(ts, recs)
	return ts, savedIDs(recs)
}

// nextServerHas checks that what was saved is every tab of ids, and that the
// next server, with reopenTabs as given, has each running once.
func nextServerHas(t *testing.T, ts *Tabs, ids []string, reopen bool, starts func() map[string]int) {
	t.Helper()
	recs := saved(t)
	if got := savedIDs(recs); !slices.Equal(got, ids) || len(closedIDs(ts)) != 0 {
		t.Fatalf("saved %v, with %v in the tab history; want %v and none", got, closedIDs(ts), ids)
	}
	next := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: reopen})
	next.claudeHome = ts.claudeHome
	t.Cleanup(next.CloseAll)
	Start(next, recs)
	if got := openIDs(next); !slices.Equal(got, ids) || len(closedIDs(next)) != 0 {
		t.Fatalf("the next server has %v, with %v in the tab history", got, closedIDs(next))
	}
	for _, id := range ids {
		if n := len(holderProcs(id)); n != 1 || starts()[id] != 1 {
			t.Errorf("%s has %d holders, from %d starts since they were lost; want 1 and 1", id, n, starts()[id])
		}
	}
}

// A server told to stop while its Claudes wait their turn to be started again,
// their holders having died, stops at once and leaves them to the next one.
func TestStoppingLeavesClaudesWaitingTheirTurn(t *testing.T) {
	dir := setup(t)
	ts, ids := claudesAndAShell(t, dir)
	ts.claudeMu.Lock()
	ts.claudeGap, ts.lastClaude = time.Hour, time.Now() // no turn comes
	ts.claudeMu.Unlock()
	starts := holderStarts(t)
	for _, id := range ids {
		syscall.Kill(holderPID(t, id), syscall.SIGKILL)
	}
	eventually(t, busy, "the shell to be started again", func() bool { return starts()["s1"] == 1 && len(holderProcs("s1")) == 1 })
	within(t, "the stop", ts.DetachAll)
	if got := starts(); len(got) != 1 {
		t.Errorf("started %v, want only the shell", got)
	}
	claudeGap = shortGap
	nextServerHas(t, ts, ids, true, starts)
}

// One whose holders die once it's stopping starts nothing. The next server
// brings every tab back, also when it's set not to reopen tabs: these were
// lost while a server ran.
func TestStoppingStartsNothing(t *testing.T) {
	for name, reopen := range map[string]bool{"reopenTabs on": true, "reopenTabs off": false} {
		t.Run(name, func(t *testing.T) {
			dir := setup(t)
			ts, ids := claudesAndAShell(t, dir)
			starts := holderStarts(t)
			var lost sync.WaitGroup
			lost.Add(len(ids))
			ts.mu.Lock()
			ts.reconnecting = func(string) { lost.Done(); <-ts.finished }
			ts.mu.Unlock()
			for _, id := range ids {
				syscall.Kill(holderPID(t, id), syscall.SIGKILL)
			}
			lost.Wait()
			within(t, "the stop", ts.DetachAll)
			if got := starts(); len(got) != 0 {
				t.Errorf("a server that was stopping started %v", got)
			}
			nextServerHas(t, ts, ids, reopen, starts)
		})
	}
}

// A tab closed just before its holder died and the server stopped stays closed.
func TestStoppingDoesntBringBackAClosedTab(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id := mustNew(t, ts, "command", dir, "tab", "sh", "-c", "trap '' HUP; while :; do sleep 1; done")
	other := mustNew(t, ts, "command", dir, "other", "sleep", "60")
	starts := holderStarts(t)
	gone := make(chan struct{})
	ts.mu.Lock()
	ts.reconnecting = func(string) { close(gone); <-ts.finished }
	ts.mu.Unlock()
	pid := holderPID(t, id)
	ts.Close(id)
	syscall.Kill(pid, syscall.SIGKILL)
	<-gone
	within(t, "the stop", ts.DetachAll)
	if got := savedIDs(saved(t)); !slices.Equal(got, []string{other}) || !slices.Equal(closedIDs(ts), []string{id}) || len(starts()) != 0 {
		t.Errorf("saved %v, with %v in the tab history, and started %v", got, closedIDs(ts), starts())
	}
}

// A server that stops while a reload's restarts wait their turn leaves those to
// the next one too.
func TestStoppingLeavesAReloadsRestarts(t *testing.T) {
	dir := setup(t)
	ts, _ := claudesAndAShell(t, dir)
	ids := []string{"c1", "c2", "c3", "s1"}
	ts.claudeMu.Lock()
	ts.claudeGap, ts.lastClaude = time.Hour, time.Now()
	ts.claudeMu.Unlock()
	starts := holderStarts(t)
	for _, id := range ids[:3] {
		tab := ts.Get(id)
		ts.mu.Lock()
		e := ts.tabs[id]
		ts.mu.Unlock()
		go ts.restart(e, tab.Term, tab.Term.ProgramPID(), restartRecord)
	}
	wantHoldersGone(t, "the reload", ids[:3]...)
	eventually(t, busy, "each to be waiting", func() bool {
		ts.mu.Lock()
		defer ts.mu.Unlock()
		for _, id := range ids[:3] {
			if e := ts.tabs[id]; e == nil || e.restart == nil || !e.restart.taken {
				return false
			}
		}
		return true
	})
	within(t, "the stop", ts.DetachAll)
	if got := starts(); len(got) != 0 {
		t.Errorf("started %v", got)
	}
	recs := saved(t)
	if got := savedIDs(recs); !slices.Equal(got, ids) {
		t.Fatalf("saved %v, want %v", got, ids)
	}
	claudeGap = shortGap
	next := newTabs(t)
	next.claudeHome = ts.claudeHome
	Start(next, recs)
	for _, id := range ids {
		if n := len(holderProcs(id)); n != 1 {
			t.Errorf("%s has %d holders", id, n)
		}
	}
}
