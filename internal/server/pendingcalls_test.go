package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/testprocs"
)

// A project archived while its tabs are still coming back gets them closed,
// into the closed tabs, rather than started and hidden.
func TestStartClosesAnArchivedProjectsTabs(t *testing.T) {
	setup(t)
	ws, err := loadProjects()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Create("AB-616", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	first := newTabs(t)
	its, other := floatShell(t, first, ""), floatShell(t, first, "")
	first.update(its, func(r *store.TabRecord) bool { r.FloatShell, r.ProjectID = false, "ab-616"; return true })
	first.update(other, func(r *store.TabRecord) bool { r.FloatShell = false; return true })
	pid := pidOf(first, its)
	first.DetachAll()
	if err := ws.Archive("ab-616"); err != nil {
		t.Fatal(err)
	}
	_, next := startAgain(t)
	eventually(t, 10*time.Second, "the archived project's tab to end", func() bool { return next.Get(its) == nil && !isRunning(pid) })
	wantKept(t, next, "the start", other)
	eventually(t, 5*time.Second, "it to be in the closed tabs", func() bool {
		c := next.ClosedTabs()
		return len(c) == 1 && c[0].Record.ID == its
	})
}

// Close, rename and move of a tab that's still to be brought back are done
// to it, not ignored.
func TestCloseRenameAndMoveReachATabStillComingBack(t *testing.T) {
	setup(t)
	first := newTabs(t)
	var ids []string
	for range 3 {
		tab, err := first.New("shell", "", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tab.Record.ID)
	}
	pid := pidOf(first, ids[1])
	first.DetachAll()
	_, records, err := loadState(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	next := newTabs(t)
	records = prepareStart(next, records)
	next.Rename(ids[0], "Login bug")
	next.Close(ids[1])
	next.Move(ids[2], 0)
	listed := func(when string) {
		t.Helper()
		var got []string
		for _, tab := range next.Listed() {
			got = append(got, tab.Record.ID)
		}
		if len(got) < 2 || got[0] != ids[2] || got[1] != ids[0] {
			t.Errorf("%s the tabs are %v, want %s then %s first", when, got, ids[2], ids[0])
		}
	}
	listed("before the start")
	next.restore(records)
	eventually(t, 10*time.Second, "the closed one to end", func() bool { return next.Get(ids[1]) == nil && !isRunning(pid) })
	listed("after the start")
	if tab := next.Get(ids[0]); tab == nil || tab.Record.Name != "Login bug" || !tab.Record.Renamed {
		t.Errorf("the renamed tab is %+v", tab)
	}
	wantKept(t, next, "the start", ids[0], ids[2])
}

// Closing a tab that's still to be brought back takes it off the windows' list
// at once, and one whose program has gone goes straight to the closed tabs:
// Claude isn't started only to be hung up.
func TestClosingATabStillComingBackStartsNothing(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	first := newTabs(t)
	tab, err := first.New("claude", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	claudeArgs(t, dir, id)
	first.DetachAll()
	testprocs.KillContaining("hold --id " + id + " ")
	eventually(t, 5*time.Second, "its holder to go", func() bool { return !answers(paths.HolderSocket(id)) })
	args := filepath.Join(dir, "args", id)
	if err := os.Remove(args); err != nil {
		t.Fatal(err)
	}
	_, records, err := loadState(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	next := newTabs(t)
	records = prepareStart(next, records)

	next.Close(id)
	if got := next.Listed(); len(got) != 0 {
		t.Errorf("still listed: %+v", got[0].Record)
	}
	if _, ok := next.listedRecord(id); ok || next.isReturning(id) {
		t.Error("it can still be gone to")
	}
	select {
	case e := <-next.Events():
		if e != (Event{EventRemoved, id}) {
			t.Errorf("told %+v, want it removed", e)
		}
	case <-time.After(5 * time.Second):
		t.Error("not told it was removed")
	}

	next.restore(records)
	if c := next.ClosedTabs(); len(c) != 1 || c[0].Record.ID != id {
		t.Fatalf("closed tabs %+v", c)
	}
	if next.Get(id) != nil {
		t.Error("it was brought back")
	}
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(args); err == nil {
		t.Error("claude was started")
	}
}

// A move to another project and a group set on a tab still coming back are
// kept, and a tab that moves takes those under it that aren't back yet.
func TestMoveAndGroupReachATabStillComingBack(t *testing.T) {
	setup(t)
	ws, err := loadProjects()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Create("AB-616", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	first := newTabs(t)
	var ids []string
	for range 3 {
		tab, err := first.New("shell", "", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tab.Record.ID)
	}
	a, child, under := ids[0], ids[1], ids[2]
	first.update(child, func(r *store.TabRecord) bool { r.Parent = a; return true })
	first.DetachAll()
	_, records, err := loadState(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	next := newTabs(t)
	records = prepareStart(next, records)
	srv := newServer(next, "test")
	t.Cleanup(srv.close)
	srv.work = ws
	caller, err := next.New("shell", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	live := caller.Record.ID
	next.updateReturning(a, func(r *store.TabRecord) bool { r.OpenedBy = &store.Opener{Tab: live, Session: "s"}; return true })
	withSession(next, live, "s")
	next.updateReturning(under, func(r *store.TabRecord) bool { r.Parent = child; return true })

	got, err := srv.moveTab(a, "ab-616", "")
	if err != nil || got != "moved 3 tabs" {
		t.Errorf("move-tab = %v, %v", got, err)
	}
	args, _ := json.Marshal(updateTabArgs{ID: a, Group: new("bugs")})
	if _, err := srv.calls["update-tab"](live, args); err != nil {
		t.Errorf("update-tab: %v", err)
	}

	next.restore(records)
	for _, id := range ids {
		eventually(t, 10*time.Second, "the tab to be back", func() bool { return next.Get(id) != nil })
		if got := next.Get(id).Record.ProjectID; got != "ab-616" {
			t.Errorf("tab %s is in project %q", id, got)
		}
	}
	if got := next.Get(a).Record.Group; got != "bugs" {
		t.Errorf("group %q", got)
	}
}
