package server

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

// This file is for InOut being quit or restarted while the server is still
// bringing back the tabs of the last one, which windows already list.

// leftRunning is the records of a shell, a command and the shell's float,
// each with its program running and no server.
func leftRunning(t *testing.T) (records []store.TabRecord, ids []string) {
	t.Helper()
	dir := setup(t)
	t.Cleanup(func() { killHolders(dir) })
	ts := newTabs(t)
	shell := mustNew(t, ts, "shell", dir, "shell")
	command := mustNew(t, ts, "command", dir, "command", "sleep", "60")
	float, err := ownedShell(ts, shell, dir)
	if err != nil {
		t.Fatal(err)
	}
	ts.DetachAll()
	ids = []string{shell, command, float.Record.ID}
	for _, id := range ids {
		if !holderRunning(id) {
			t.Fatalf("letting go of the tabs stopped %s", id)
		}
	}
	return saved(t), ids
}

// Quitting closes the tabs it hadn't brought back yet too: their programs
// end, none is saved for the next start, and the permanent record says why.
func TestQuittingWhileTabsComeBackClosesThem(t *testing.T) {
	records, ids := leftRunning(t)
	next := newTabs(t)
	records = prepareStart(next, records)
	if !next.startOne(records[0], "", &restoreRun{}) {
		t.Fatal("the first didn't come back")
	}
	next.CloseAll()
	wantHoldersGone(t, "quitting", ids...)
	if recs := saved(t); len(recs) != 0 {
		t.Errorf("quitting saved %v", savedIDs(recs))
	}
	for _, id := range ids[:2] {
		if e := recorded(id); e.Event != store.TabClosed || e.Reason != whyQuit {
			t.Errorf("%s is recorded as %+v", id, e)
		}
	}
	if got := closedIDs(next); len(got) != 0 {
		t.Errorf("quitting put %v in the tab history", got)
	}
}

// A restart then leaves them all running and saved, those it had brought back
// and those it hadn't.
func TestRestartingWhileTabsComeBackLeavesThem(t *testing.T) {
	records, ids := leftRunning(t)
	next := newTabs(t)
	records = prepareStart(next, records)
	if !next.startOne(records[0], "", &restoreRun{}) {
		t.Fatal("the first didn't come back")
	}
	next.DetachAll()
	time.Sleep(200 * time.Millisecond)
	for _, id := range ids {
		if !holderRunning(id) || !answers(paths.HolderSocket(id)) {
			t.Errorf("a restart stopped %s", id)
		}
	}
	if got := savedIDs(saved(t)); !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(ids))) {
		t.Errorf("a restart saved %v, want %v", got, ids)
	}
}

// A tab with no program running when InOut is quit has nothing to close, so
// the next start brings it back.
func TestQuittingKeepsATabWhoseProgramWasLost(t *testing.T) {
	setup(t)
	next := newTabs(t)
	prepareStart(next, []store.TabRecord{{ID: "lost", Kind: "shell", Name: "lost"}})
	next.CloseAll()
	if got := savedIDs(saved(t)); !slices.Equal(got, []string{"lost"}) {
		t.Fatalf("saved %v, want lost", got)
	}
}

// Nor is one started by the quit: a Claude waiting for its turn to start
// again when InOut is quit is left for the next start.
func TestQuittingWhileAClaudeWaitsItsTurnKeepsIt(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	next := newTabs(t)
	records := prepareStart(next, []store.TabRecord{{ID: "waits", Kind: "claude", Name: "waits", Cwd: dir}})
	next.claudeMu.Lock()
	next.lastClaude = time.Now().Add(time.Second) // another started a moment ago
	next.claudeMu.Unlock()
	restored := make(chan struct{})
	go func() { next.restore(records); close(restored) }()
	time.Sleep(300 * time.Millisecond) // it's waiting its turn
	next.CloseAll()
	<-restored
	if got := savedIDs(saved(t)); !slices.Equal(got, []string{"waits"}) {
		t.Fatalf("saved %v, want waits", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "args", "waits")); err == nil {
		t.Fatal("quitting started its Claude")
	}
}

// A tab closed before it was back is in the tab history, as any A closes is,
// though InOut was quit before it was reached.
func TestQuittingKeepsATabClosedBeforeItWasBackInTheHistory(t *testing.T) {
	records, ids := leftRunning(t)
	next := newTabs(t)
	prepareStart(next, records)
	next.CloseFor(ids[1], "closed by hand")
	next.CloseAll()
	wantHoldersGone(t, "quitting", ids...)
	if got := closedIDs(next); !slices.Equal(got, []string{ids[1]}) {
		t.Errorf("the tab history has %v, want %s", got, ids[1])
	}
	if e := recorded(ids[1]); e.Event != store.TabClosed || e.Reason != "closed by hand" {
		t.Errorf("recorded as %+v", e)
	}
}
