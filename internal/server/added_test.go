package server

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/update"
)

// archiveAfterHours is how long a finished project stays quiet before it
// archives itself, as it is when InOut looks, and 0 is never.
func TestArchiveAfterHours(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	inProject(ts, ids["w"], p.ID, "builder", "1B1", "")
	withState(ts, ids["w"], "s1", claude.Done)
	set := ts.cfg()
	for _, c := range []struct {
		hours int
		quiet time.Duration
		want  bool
	}{
		{0, 60 * 24 * time.Hour, false},
		{48, 47 * time.Hour, false},
		{3, 2 * time.Hour, false},
		{3, 4 * time.Hour, true},
	} {
		set.ArchiveAfterHours = c.hours
		ts.setSettings(set)
		quietFor(at, c.quiet)
		if got := len(srv.autoArchive(srv.now())) == 1; got != c.want {
			t.Fatalf("%d hours, quiet for %v: archived %v", c.hours, c.quiet, got)
		}
	}
}

// With autoUpdate off InOut looks for no release, and looks again once it's on.
func TestAutoUpdateOff(t *testing.T) {
	var calls atomic.Int32
	srv, _ := updServer(t, installs("v0.2.0", &calls))
	srv.upd.every = 5 * time.Millisecond
	set := srv.tabs.cfg()
	set.AutoUpdate = false
	srv.tabs.setSettings(set)
	go srv.runUpdater()
	time.Sleep(100 * time.Millisecond)
	if n := calls.Load(); n != 0 {
		t.Fatalf("it looked %d times while off", n)
	}
	set.AutoUpdate = true
	srv.tabs.setSettings(set)
	eventually(t, 3*time.Second, "a look for a release", func() bool { return calls.Load() > 0 })
}

// Turned off after a release was installed, InOut doesn't swap to it until
// it's turned on again.
func TestAutoUpdateOffHoldsTheSwap(t *testing.T) {
	var calls atomic.Int32
	srv, _ := updServer(t, installs("v0.2.0", &calls))
	run := srv.upd.run
	srv.upd.run = func(ctx context.Context, o update.Options) (update.Result, error) {
		set := srv.tabs.cfg()
		set.AutoUpdate = false
		srv.tabs.setSettings(set)
		return run(ctx, o)
	}
	go srv.runUpdater()
	eventually(t, 3*time.Second, "the update to run", func() bool { return calls.Load() == 1 })
	staysUp(t, srv, "autoUpdate is off")
	set := srv.tabs.cfg()
	set.AutoUpdate = true
	srv.tabs.setSettings(set)
	eventually(t, 3*time.Second, "the swap", func() bool { return stoppedHow(srv) == stopUpdate })
}
