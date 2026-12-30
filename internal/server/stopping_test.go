package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/starting"
	"github.com/AaronMachin/inout/internal/store"
)

// holderStarts counts the holders started from now on, by tab.
func holderStarts(t *testing.T) func() map[string]int { return failingHolders(t, 0, "") }

// failingHolders is holderStarts, with each tab's first fail starts cut short,
// as something ending every program does: the holder's, or with what
// "program" the program's in it.
func failingHolders(t *testing.T, fail int, what string) func() map[string]int {
	t.Helper()
	var mu sync.Mutex
	n := map[string]int{}
	t.Cleanup(starting.StandIn(func(cmd *exec.Cmd) error {
		if i := slices.Index(cmd.Args, "--id"); i > 0 && cmd.Args[i-1] == "hold" {
			mu.Lock()
			n[cmd.Args[i+1]]++
			if n[cmd.Args[i+1]] <= fail {
				if what == "program" {
					end := slices.Index(cmd.Args, "--") + 1
					cmd.Args = append(slices.Clone(cmd.Args[:end]), "sh", "-c", "kill -TERM $$")
				} else {
					cmd.Path, cmd.Args = "/bin/sh", []string{"sh", "-c", "exit 1"}
				}
			}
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

// A tab whose new program or holder is ended too as it starts isn't closed for
// it: it's tried again, by a server that has lost its holder and by one
// bringing its tabs back.
func TestEndedTwiceIsntTheTabEnding(t *testing.T) {
	for _, what := range []string{"holder", "program"} {
		t.Run(what, func(t *testing.T) {
			dir := setup(t)
			ts := newTabs(t)
			id := mustNew(t, ts, "shell", dir, "tab")
			starts := failingHolders(t, 2, what)
			syscall.Kill(holderPID(t, id), syscall.SIGKILL)
			eventually(t, busy, "the tab to come back or go", func() bool { tab := ts.Get(id); return tab == nil || starts()[id] == 3 && tab.Term.ProgramPID() > 0 })
			if ts.Get(id) == nil || starts()[id] != 3 || len(closedIDs(ts)) != 0 {
				t.Fatalf("listed %v after %d starts, with %v in the tab history", openIDs(ts), starts()[id], closedIDs(ts))
			}
			within(t, "the stop", ts.DetachAll)
			syscall.Kill(holderPID(t, id), syscall.SIGKILL)
			wantHoldersGone(t, "killing it", id)
			starts = failingHolders(t, 2, what)
			next := newTabs(t)
			Start(next, saved(t))
			eventually(t, busy, "the tries", func() bool { return next.Get(id) == nil || starts()[id] == 3 })
			if next.Get(id) == nil || starts()[id] != 3 || len(closedIDs(next)) != 0 {
				t.Fatalf("the next server lists %v after %d starts, with %v in the tab history", openIDs(next), starts()[id], closedIDs(next))
			}
		})
	}
}

// One that never starts does go to the tab history, unless the server is
// stopping: then the next one tries it.
func TestOneThatIsAlwaysEnded(t *testing.T) {
	for name, stopping := range map[string]bool{"holder": false, "program": false, "holder, stopping": true, "program, stopping": true} {
		t.Run(name, func(t *testing.T) {
			what, _, _ := strings.Cut(name, ",")
			dir := setup(t)
			ts := newTabs(t)
			id := mustNew(t, ts, "shell", dir, "tab")
			starts := failingHolders(t, 1000, what)
			syscall.Kill(holderPID(t, id), syscall.SIGKILL)
			eventually(t, busy, "a try", func() bool { return starts()[id] > 0 })
			if stopping {
				within(t, "the stop", ts.DetachAll)
				if got := savedIDs(saved(t)); !slices.Equal(got, []string{id}) || len(closedIDs(ts)) != 0 {
					t.Errorf("saved %v, with %v in the tab history", got, closedIDs(ts))
				}
				return
			}
			eventually(t, busy, "the tab to go", func() bool { return ts.Get(id) == nil })
			if got := closedIDs(ts); !slices.Equal(got, []string{id}) || starts()[id] != relaunches {
				t.Errorf("%v in the tab history after %d starts", got, starts()[id])
			}
		})
	}
}

// One that is ended each time it starts is given up on just the same when it has to
// wait its turn behind other Claudes each time, however long that takes.
func TestOneAlwaysEndedThatWaitsItsTurn(t *testing.T) {
	_, ts, dir, id, _ := digging(t)
	runs := filepath.Join(dir, "runs")
	must(t, os.WriteFile(filepath.Join(dir, "bin", "codex"), []byte("#!/bin/sh\necho run >>'"+runs+"'\nsleep 0.2\nkill -KILL $$\n"), 0o700))
	must(t, ts.Renew(id, restartRecord))
	started := func() int { b, _ := os.ReadFile(runs); return strings.Count(string(b), "run") }
	for n := 1; n < relaunches; n++ {
		eventually(t, busy, "it to be tried again", func() bool {
			ts.mu.Lock()
			defer ts.mu.Unlock()
			e := ts.tabs[id]
			if e == nil || e.cuts != n {
				return false
			}
			e.relaunchedAt = time.Now().Add(-time.Hour) // as after a long wait
			return true
		})
		eventually(t, busy, "it to start", func() bool { return started() == n+1 })
	}
	eventually(t, busy, "the tab to close", func() bool { return ts.Get(id) == nil })
	if n := started(); n != relaunches {
		t.Errorf("started %d times, want %d", n, relaunches)
	}
}

// Nor does one closed while it waits its turn to be started again.
func TestATabClosedWhileItWaitsStaysClosed(t *testing.T) {
	dir := setup(t)
	ts, _ := claudesAndAShell(t, dir)
	starts := holderStarts(t)
	waiting, goOn := make(chan struct{}), make(chan struct{})
	ts.mu.Lock()
	ts.reconnecting = func(string) { close(waiting); <-goOn }
	ts.mu.Unlock()
	syscall.Kill(holderPID(t, "c2"), syscall.SIGKILL)
	<-waiting
	ts.Close("c2")
	close(goOn)
	eventually(t, busy, "the tab to go", func() bool { return ts.Get("c2") == nil })
	if got := closedIDs(ts); !slices.Equal(got, []string{"c2"}) || len(starts()) != 0 {
		t.Fatalf("%v in the tab history, and started %v", got, starts())
	}
}

// It starts nothing from when it's told to stop, though it has its plugins to
// see out first, and a tab closed after that isn't kept.
func TestAServerToldToStopStartsNothing(t *testing.T) {
	dir := setup(t)
	ts, _ := claudesAndAShell(t, dir)
	starts := holderStarts(t)
	ts.leaving()
	for _, id := range []string{"c1", "s1"} {
		syscall.Kill(holderPID(t, id), syscall.SIGKILL)
	}
	left := func(id string) bool {
		ts.mu.Lock()
		defer ts.mu.Unlock()
		return ts.tabs[id].nextServers
	}
	eventually(t, busy, "both to be left", func() bool { return left("c1") && left("s1") })
	ts.Close("s1")
	within(t, "the stop", ts.DetachAll)
	if len(starts()) != 0 {
		t.Errorf("started %v", starts())
	}
	next := newTabs(t)
	next.claudeHome = ts.claudeHome
	Start(next, saved(t))
	eventually(t, busy, "the closed one to go", func() bool { return next.Get("s1") == nil })
	if got := openIDs(next); !slices.Equal(got, []string{"c1", "c2", "c3"}) || !slices.Equal(closedIDs(next), []string{"s1"}) {
		t.Errorf("the next server has %v, with %v in the tab history", got, closedIDs(next))
	}
}

// One told to stop before it has brought its tabs back starts none of them
// either, and keeps them all.
func TestStoppingBeforeTheTabsAreBack(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	recs := append(threeClaudes(dir), store.TabRecord{ID: "s1", Kind: "shell", Cwd: dir, Argv: []string{"/bin/sh", "-l"}, Order: 3})
	ts := newTabs(t)
	transcripts(t, ts, "sess-c1", "sess-c2", "sess-c3")
	starts := holderStarts(t)
	ts.leaving()
	Start(ts, recs)
	within(t, "the stop", ts.DetachAll)
	if len(starts()) != 0 {
		t.Errorf("started %v", starts())
	}
	nextServerHas(t, ts, savedIDs(recs), true, starts)
}

// A tab whose program was ended to start another, as one being woken is, still
// gets it from a server told to stop, until the tabs are let go of: what was
// typed at it is waiting for that.
func TestARestartUnderWayFinishesBeforeTheTabsGo(t *testing.T) {
	dir := setup(t)
	ts, ids := claudesAndAShell(t, dir)
	starts := holderStarts(t)
	ts.leaving()
	tab := ts.Get("c1")
	ts.mu.Lock()
	e := ts.tabs["c1"]
	ts.mu.Unlock()
	if how, err := ts.restart(e, tab.Term, tab.Term.ProgramPID(), restartRecord); err != nil || how != Restarted {
		t.Fatalf("%q, %v", how, err)
	}
	within(t, "the stop", ts.DetachAll)
	if got := savedIDs(saved(t)); !slices.Equal(got, ids) || starts()["c1"] != 1 || len(holderProcs("c1")) != 1 {
		t.Fatalf("saved %v after starts %v, with %d holders", got, starts(), len(holderProcs("c1")))
	}
}

// A tab closed just as its program is being started again goes, and the new
// program with it.
func TestATabClosedAsItStartsAgainStaysClosed(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id := mustNew(t, ts, "shell", dir, "tab")
	var once sync.Once
	t.Cleanup(starting.StandIn(func(cmd *exec.Cmd) error {
		once.Do(func() { ts.Close(id) })
		return cmd.Start()
	}, func() []int { return nil }, starting.Limits{Held: busy, Try: []time.Duration{busy}, End: busy}))
	syscall.Kill(holderPID(t, id), syscall.SIGKILL)
	eventually(t, busy, "the tab to go", func() bool { return ts.Get(id) == nil })
	wantHoldersGone(t, "closing it", id)
	if got := closedIDs(ts); !slices.Equal(got, []string{id}) {
		t.Fatalf("%v in the tab history", got)
	}
}

// A new Claude given a first message is never started with it again, however
// its start was cut short, unless its program never began.
func TestAFirstMessageIsGivenOnce(t *testing.T) {
	for what, want := range map[string]int{"program": 1, "holder": 2} {
		t.Run(what, func(t *testing.T) {
			dir := setup(t)
			// A holder that says its program was ended, before the server connects.
			ended := filepath.Join(dir, "ended")
			if err := os.WriteFile(ended, []byte("#!/bin/sh\necho '{\"code\":143}' >"+paths.HolderExit("h1")+"\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			ts := newTabs(t)
			fakeClaude(t, dir)
			var mu sync.Mutex
			given := 0
			t.Cleanup(starting.StandIn(func(cmd *exec.Cmd) error {
				mu.Lock()
				defer mu.Unlock()
				if given++; given == 1 && what == "program" {
					cmd.Path, cmd.Args = ended, []string{ended}
				} else if given == 1 {
					cmd.Path, cmd.Args = "/bin/sh", []string{"sh", "-c", "exit 1"}
				}
				return cmd.Start()
			}, func() []int { return nil }, starting.Limits{Held: busy, Try: []time.Duration{busy}, End: busy}))
			rec := store.TabRecord{ID: "h1", Kind: "claude", Cwd: dir, ClaudeSession: "sess-h", Argv: []string{"claude", "--session-id", "sess-h", "--", "Start"}}
			tm, err := ts.launch(rec, "reload")
			if tm != nil {
				tm.Close()
			}
			mu.Lock()
			defer mu.Unlock()
			if given != want || (err == nil) != (what == "holder") {
				t.Fatalf("started %d times, want %d; %v", given, want, err)
			}
		})
	}
}
