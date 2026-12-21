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
