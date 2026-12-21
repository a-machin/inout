package server

import (
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/store"
)

// A project archived while its tabs are still coming back gets them closed,
// into the closed tabs, rather than started and hidden.
func TestStartClosesAnArchivedProjectsTabs(t *testing.T) {
	setup(t)
	ws, err := loadProjects()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Create("SD-616", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	first := newTabs(t)
	its, other := floatShell(t, first, ""), floatShell(t, first, "")
	first.update(its, func(r *store.TabRecord) bool { r.FloatShell, r.ProjectID = false, "sd-616"; return true })
	first.update(other, func(r *store.TabRecord) bool { r.FloatShell = false; return true })
	pid := pidOf(first, its)
	first.DetachAll()
	if err := ws.Archive("sd-616"); err != nil {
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
