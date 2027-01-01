package server

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/holderbin"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
)

// slowSwaps has holders take over a running tab only once go has been called,
// as on a Mac too busy to start the new build. Until then the one swapping
// listens and says nothing.
func slowSwaps(t *testing.T, dir string) (release func()) {
	t.Helper()
	real, gate, bin := os.Getenv("INOUT_BIN"), filepath.Join(dir, "gate"), filepath.Join(dir, "slow-inout")
	// A holder swaps to what FromEnv names, or else to its own program.
	script := fmt.Sprintf("#!/bin/sh\nexport %s='%s'\nif [ -n \"$%s\" ]; then while [ ! -e '%s' ]; do sleep 0.05; done; fi\nexec '%s' \"$@\"\n", holderbin.FromEnv, bin, holder.CarryEnv, gate, real)
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INOUT_BIN", bin)
	was := reloadWait
	reloadWait = 7 * time.Second // past the 5 s a holder has to answer
	t.Cleanup(func() { reloadWait = was })
	release = func() { os.WriteFile(gate, nil, 0o600) }
	t.Cleanup(release) // before CloseAll, when it's called after newTabs
	return release
}

// movingTab is a tab of a new Tabs that echoes what's typed in it, still moving.
func movingTab(t *testing.T, argv ...string) (ts *Tabs, srv *Server, id string, program int, release func()) {
	t.Helper()
	dir := setup(t)
	ts = newTabs(t)
	release = slowSwaps(t, dir)
	srv = newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	if argv == nil {
		argv = []string{"cat"}
	}
	tab, err := ts.New("command", dir, "", argv)
	if err != nil {
		t.Fatal(err)
	}
	id, program = tab.Record.ID, tab.Term.ProgramPID()
	split := ts.ReloadAll()
	if split.Moving != 1 || len(split.Failed) != 0 {
		t.Errorf("updating it gave %+v, want one still moving", split)
	}
	now := ts.Get(id)
	if now == nil {
		t.Fatal("the tab went from the list while its program runs on")
	}
	if !now.Moving || !isRunning(program) {
		t.Fatalf("moving %v, its program running %v; want both", now.Moving, isRunning(program))
	}
	return ts, srv, id, program, release
}

// A tab whose holder is slow to answer after a swap stays listed, says it's
// moving, and is back with its program and what was typed once it answers.
func TestASlowHolderKeepsItsTab(t *testing.T) {
	ts, srv, id, program, release := movingTab(t)
	list := srv.tabsMessage(ts.forWindows()).Tabs
	if i := slices.IndexFunc(list, func(i protocol.TabInfo) bool { return i.ID == id }); i < 0 || !list[i].Moving || !list[i].Returning {
		t.Errorf("windows are sent %+v, want it there and moving", list)
	}
	if got, failed := srv.reloadAllSaid(); failed || !strings.Contains(got, "1 tab still moving") {
		t.Errorf("updating again says %q", got)
	}
	if recs := saved(t); !slices.Contains(savedIDs(recs), id) {
		t.Errorf("saved %v, without it", savedIDs(recs))
	}
	release()
	eventually(t, busy, "the tab back", func() bool { now := ts.Get(id); return now != nil && !now.Moving })
	now := ts.Get(id)
	if now.Term.ProgramPID() != program || !isRunning(program) {
		t.Fatalf("it's back with program %d, want %d", now.Term.ProgramPID(), program)
	}
	now.Term.Paste("still here\r")
	eventually(t, busy, "the echo", func() bool { return strings.Count(screenOf(ts, id), "still here") >= 2 })
}

// What's typed in it while it moves reaches its program once it's back.
func TestTypingWhileAHolderIsSlowIsKept(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	release := slowSwaps(t, dir)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	tab, err := ts.New("command", dir, "", []string{"sh", "-c", "stty raw -echo; echo ready; exec cat >got"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, busy, "the program ready", func() bool { return strings.Contains(screenOf(ts, id), "ready") })
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	done := make(chan string, 1)
	go func() { got, _ := ts.Reload(id); done <- got }()
	time.Sleep(200 * time.Millisecond)
	c.send(protocol.Message{Type: protocol.TypePaste, Tab: id, Text: "typed early"})
	if got := <-done; got != Moving {
		t.Fatalf("Reload gave %q, want moving", got)
	}
	release()
	eventually(t, busy, "what was typed", func() bool { return typed(filepath.Join(dir, "got")) == "typed early" })
}

// Closed meanwhile, it's hung up on once it can be.
func TestClosingATabWithASlowHolder(t *testing.T) {
	ts, _, id, program, release := movingTab(t)
	ts.Close(id)
	release()
	eventually(t, busy, "the tab closed", func() bool { return ts.Get(id) == nil && !isRunning(program) })
}

// Closed when its holder never answers, it goes all the same, and so do its
// program, which ignores the hangup here, and the holder.
func TestClosingATabWhoseHolderNeverAnswers(t *testing.T) {
	was := restartKillAfter
	restartKillAfter = time.Second
	t.Cleanup(func() { restartKillAfter = was })
	ts, _, id, program, _ := movingTab(t, "sh", "-c", "trap '' HUP; while :; do sleep 0.1; done")
	holderPID := proc.Parent(program)
	time.Sleep(2 * time.Second)
	if now := ts.Get(id); now == nil || !now.Moving || !isRunning(program) {
		t.Fatalf("before it's closed: %+v", now)
	}
	ts.Close(id)
	eventually(t, busy, "the tab closed", func() bool { return ts.Get(id) == nil })
	eventually(t, busy, "its program and holder ended", func() bool { return !isRunning(program) && !proc.Alive(holderPID) })
	if closed := ts.ClosedTabs(); len(closed) != 1 || closed[0].Record.ID != id {
		t.Errorf("the tab history has %+v", closed)
	}
}

// Once its holder has really gone, the tab isn't moving any more.
func TestASlowHolderThatGoesIsNotWaitedFor(t *testing.T) {
	ts, _, id, program, release := movingTab(t)
	holderPID := proc.Parent(program)
	if holderPID <= 1 {
		t.Fatal("no holder found to end")
	}
	release() // so that the one started in its place isn't slow
	syscall.Kill(holderPID, syscall.SIGKILL)
	eventually(t, busy, "the end of the wait", func() bool { now := ts.Get(id); return now == nil || !now.Moving })
	if now := ts.Get(id); now != nil && now.Term.ProgramPID() == program {
		t.Error("it's listed with the program that went")
	}
}

// A server that stops meanwhile doesn't wait for it, and the next one has it.
func TestStoppingWithASlowHolder(t *testing.T) {
	ts, _, id, program, release := movingTab(t)
	began := time.Now()
	ts.DetachAll()
	if took := time.Since(began); took > 4*time.Second {
		t.Errorf("stopping took %v", took)
	}
	recs := saved(t)
	if !slices.Equal(savedIDs(recs), []string{id}) {
		t.Fatalf("saved %v, want %s", savedIDs(recs), id)
	}
	release()
	next := newTabs(t)
	Start(next, recs)
	eventually(t, busy, "the next server to have it", func() bool { return next.Get(id) != nil })
	if now := next.Get(id); now.Term.ProgramPID() != program {
		t.Errorf("the next server has program %d, want %d", now.Term.ProgramPID(), program)
	}
}
