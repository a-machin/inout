package server

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/starting"
	"github.com/AaronMachin/inout/internal/store"
)

// These tests are about macOS never finishing the start of a tab's program:
// only that tab waits, it says so, and it never ends up with two.

// stuckStart is a start of a holder that is held up until it's let go.
type stuckStart struct {
	held chan struct{} // closed once it is
	free func()
}

// holdUp has the first start of a holder whose command line has text in it
// wait until it's let go of. No copy of InOut is found to kill, so it could
// still start.
func holdUp(t *testing.T, text string, l starting.Limits) *stuckStart {
	t.Helper()
	release := make(chan struct{})
	s := &stuckStart{held: make(chan struct{}), free: sync.OnceFunc(func() { close(release) })}
	var seen atomic.Bool
	restore := starting.StandIn(func(cmd *exec.Cmd) error {
		if line := strings.Join(cmd.Args, " "); strings.Contains(line, " hold --id ") && strings.Contains(line, text) && !seen.Swap(true) {
			close(s.held)
			<-release
		}
		return cmd.Start()
	}, func() []int { return nil }, l)
	t.Cleanup(func() { restore(); s.free() })
	return s
}

// patient is limits for a start that's let go in the end.
var patient = starting.Limits{Held: 50 * time.Millisecond, Try: []time.Duration{busy}, End: time.Second}

// brief is limits for one that isn't.
var brief = starting.Limits{Held: 50 * time.Millisecond, Try: []time.Duration{200 * time.Millisecond, busy}, End: 50 * time.Millisecond}

func threeShells(dir string) []store.TabRecord {
	var recs []store.TabRecord
	for i, id := range []string{"one", "two", "three"} {
		recs = append(recs, store.TabRecord{ID: id, Name: id, Renamed: true, Kind: "shell", Cwd: dir, Argv: []string{"/bin/sh", "-l"}, Order: i})
	}
	return recs
}

func listedIDs(ts *Tabs) []string {
	ids := openIDs(ts)
	slices.Sort(ids)
	return ids
}

func TestTabsComeBackPastOneThatIsStuck(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	toasts := restoreToasts(ts)
	stuck := holdUp(t, "--id two ", patient)
	back := make(chan struct{})
	go func() { Start(ts, threeShells(dir)); close(back) }()
	<-stuck.held
	eventually(t, busy, "the other two", func() bool { return slices.Equal(listedIDs(ts), []string{"one", "three"}) })
	if root, answered := ts.roots.atOnce(dir); root != "" || !answered {
		t.Errorf("git's answer is %q, %v; want none for a folder outside git", root, answered)
	}
	if n := mustNew(t, ts, "command", dir, "new", "sleep", "60"); ts.Get(n) == nil {
		t.Error("a new tab didn't open")
	}
	stuck.free()
	select {
	case <-back:
	case <-time.After(busy):
		t.Fatal("the restore never ended")
	}
	if ts.Get("two") == nil || len(holderProcs("two")) != 1 {
		t.Errorf("two is listed as %v, with %d holders", ts.Get("two"), len(holderProcs("two")))
	}
	if got := toasts(); !slices.Equal(got, []string{"Reopened 3 tabs"}) {
		t.Errorf("toasts %q", got)
	}
}

// One that never starts goes to the tab history, saying why, and starting
// after all it leaves nothing running.
func TestATabThatNeverStartsSaysSo(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	toasts := restoreToasts(ts)
	stuck := holdUp(t, "--id two ", brief)
	Start(ts, threeShells(dir))
	if got := listedIDs(ts); !slices.Equal(got, []string{"one", "three"}) {
		t.Errorf("listed %v", got)
	}
	closed := ts.ClosedTabs()
	if len(closed) != 1 || closed[0].Record.ID != "two" || !strings.Contains(closed[0].Reason, starting.ErrStuck.Error()) {
		t.Errorf("the tab history has %+v", closed)
	}
	want := []string{"two couldn't be started: " + starting.ErrStuck.Error() + ". It's in the tab history", "Reopened 2 tabs"}
	if got := toasts(); !slices.Equal(got, want) {
		t.Errorf("toasts %q, want %q", got, want)
	}
	stuck.free()
	time.Sleep(200 * time.Millisecond) // for it to start
	wantHoldersGone(t, "starting late", "two")
}

// A new tab whose start froze is started again, with one holder.
func TestATabThatFrozeIsStartedAgain(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	kill, pid := make(chan struct{}), make(chan int, 1)
	var tries atomic.Int64
	t.Cleanup(starting.StandIn(func(cmd *exec.Cmd) error {
		if !strings.Contains(strings.Join(cmd.Args, " "), " hold --id ") || tries.Add(1) > 1 {
			return cmd.Start()
		}
		<-kill // then the start ends as if all were well, and the program is dead
		cmd.Path, cmd.Args = "/bin/sh", []string{"sh", "-c", "kill -9 $$"}
		err := cmd.Start()
		pid <- cmd.Process.Pid
		return err
	}, func() []int { close(kill); return []int{<-pid} }, brief))
	id := mustNew(t, ts, "command", dir, "tab", "sleep", "60")
	if n := len(holderProcs(id)); n != 1 || tries.Load() != 2 {
		t.Errorf("%d holders after %d tries, want 1 after 2", n, tries.Load())
	}
}

// A restart doesn't wait for a stuck tab, which the next server brings back.
func TestRestartWhileATabIsStuckKeepsIt(t *testing.T) {
	dir := setup(t)
	t.Cleanup(func() { killHolders(dir) })
	ts := newTabs(t)
	forEver := patient
	forEver.Try = []time.Duration{time.Hour}
	stuck := holdUp(t, "--id two ", forEver)
	back, detached := make(chan struct{}), make(chan struct{})
	go func() { Start(ts, threeShells(dir)); close(back) }()
	<-stuck.held
	eventually(t, busy, "the other two", func() bool { return len(ts.List()) == 2 })
	go func() { ts.DetachAll(); close(detached) }()
	for _, done := range []chan struct{}{detached, back} {
		select {
		case <-done:
		case <-time.After(busy):
			t.Fatal("the restart waited for the stuck tab")
		}
	}
	got := savedIDs(saved(t))
	slices.Sort(got)
	if !slices.Equal(got, []string{"one", "three", "two"}) || len(closedIDs(ts)) != 0 {
		t.Errorf("saved %v, with %v in the tab history", got, closedIDs(ts))
	}
}

// A copy of the server that froze as it was made has the server's lock open
// too. That mustn't stop the next server.
func TestTheLockGoesWhenACopyStillHasItOpen(t *testing.T) {
	setup(t)
	unlock, err := lockServer(context.Background(), paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	lock, err := os.Stat(paths.Socket() + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	copies := 0
	for fd := 3; fd < 256; fd++ {
		var st syscall.Stat_t
		if syscall.Fstat(fd, &st) == nil && st.Ino == lock.Sys().(*syscall.Stat_t).Ino && st.Dev == lock.Sys().(*syscall.Stat_t).Dev {
			copied, err := syscall.Dup(fd) // shares its lock, as a forked copy does
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { syscall.Close(copied) })
			copies++
			break
		}
	}
	if copies != 1 {
		t.Fatal("the lock's file isn't open")
	}
	unlock()
	was := lockWait
	lockWait = 100 * time.Millisecond
	t.Cleanup(func() { lockWait = was })
	again, err := lockServer(context.Background(), paths.Socket())
	if err != nil {
		t.Fatalf("the next server is refused: %v", err)
	}
	again()
}

// With a new tab stuck, keys for the window's other tabs still get there, and
// asking again doesn't leave two.
func TestAStuckNewTabDoesntHoldUpTheWindow(t *testing.T) {
	_, ts, _, c := projectWindow(t)
	dir := t.TempDir()
	tab, file := keysFile(t, c, dir)
	before := len(ts.List())
	stuck := holdUp(t, " hold --id ", patient)
	ask := protocol.Message{Type: protocol.TypeNew, ID: "n1", Kind: "command", Argv: []string{"sleep", "60"}, Cwd: dir}
	c.send(ask)
	<-stuck.held
	c.typeText(tab, "abc")
	eventually(t, busy, "the keys to arrive", func() bool { b, _ := os.ReadFile(file); return string(b) == "abc" })
	ask.ID = "n2"
	c.send(ask)
	c.next("the second to be refused", func(m protocol.Message) bool { return m.Type == protocol.TypeError && m.ID == "n2" })
	stuck.free()
	c.next("the first", func(m protocol.Message) bool { return m.Type == protocol.TypeNew && m.ID == "n1" })
	if n := len(ts.List()); n != before+1 {
		t.Errorf("%d tabs, want %d", n, before+1)
	}
	ask.ID = "n3"
	c.send(ask)
	c.next("another, now that it's there", func(m protocol.Message) bool { return m.Type == protocol.TypeNew && m.ID == "n3" })
}

// What Ash types straight after asking for a new tab that is stuck waits for
// it, in order, and never reaches the tab they were on.
func TestTypingForAStuckNewTabWaitsForIt(t *testing.T) {
	if testing.Short() {
		t.Skip("some seconds")
	}
	j := join(t, false)
	j.put(false)
	before := openIDs(j.ts)
	stuck := holdUp(t, " hold --id ", patient)
	j.ctrl('t')
	j.typed("zq12")
	<-stuck.held
	time.Sleep(4 * patient.Held) // the server has gone on without it
	j.typed("34zq")
	j.settle(100 * time.Millisecond)
	if in := j.typedInto("zq"); len(in) != 0 {
		t.Errorf("before it's there, what Ash typed is in %v", in)
	}
	stuck.free()
	eventually(t, busy, "what Ash typed to show", func() bool { return len(j.typedInto("zq1234zq")) > 0 })
	in := j.typedInto("zq")
	if len(in) != 1 || slices.Contains(before, in[0]) {
		t.Errorf("what Ash typed is in %v, want only the new tab", in)
	}
	j.tidy()
}
