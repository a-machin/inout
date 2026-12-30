package server

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// carryServer is budgetServer at noon, with the tabs back but no goroutine at
// the clock: checkCarry is called by the test.
func carryServer(t *testing.T) (srv *Server, ts *Tabs, project, one, out string, noon time.Time) {
	t.Helper()
	srv, ts, project, one, out = budgetServer(t, "0", "finish")
	n := time.Now()
	noon = time.Date(n.Year(), n.Month(), n.Day(), 12, 0, 0, 0, time.Local)
	setTime(srv, noon)
	return srv, ts, project, one, out, noon
}

func setTime(srv *Server, at time.Time) { srv.setClock(func() time.Time { return at }) }

// hasFinished has the session key in tab told to finish up, and stop.
func hasFinished(t *testing.T, srv *Server, ts *Tabs, tab, key string) {
	t.Helper()
	finishHook(t, srv, ts, tab, key, claude.Event{Name: "PostToolUse", ToolName: "Edit"})
	finishHook(t, srv, ts, tab, key, claude.Event{Name: "Stop"})
	wantFinish(t, srv, tab, "it to stop", func(r protocol.FinishRow) bool { return r.Stopped != 0 })
}

func carrySays(t *testing.T, srv *Server, project, text, want string) {
	t.Helper()
	if got := srv.setCarry(project, text); !strings.Contains(got, want) {
		t.Errorf("%q says %q, want %q", text, got, want)
	}
}

func wantTyped(t *testing.T, out string) {
	t.Helper()
	eventually(t, busy, "carry on to be typed", func() bool { return typed(out) == "carry on\n" })
}

func TestCarryTime(t *testing.T) {
	now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
	for text, want := range map[string]string{"18:00": "30 18:00", "6pm": "30 18:00", "at 6:30 PM": "30 18:30", "18.15": "30 18:15",
		"9:00": "31 09:00", "14:00": "31 14:00", "6": "", "soup": "", "25:00": "", "": ""} {
		got := ""
		if at, ok := carryTime(text, now); ok {
			got = at.Format("2 15:04")
		}
		if got != want {
			t.Errorf("%q is %q, want %q", text, got, want)
		}
	}
}

// Sessions that finished up start at the time, once, and another project's stay.
func TestCarryOnAtStartsThoseThatFinishedUp(t *testing.T) {
	srv, ts, project, one, out, noon := carryServer(t)
	other, otherOut := sessionTab(t, ts, t.TempDir(), "1C1", claude.Working)
	srv.finishUp()
	hasFinished(t, srv, ts, one, "1B1")
	hasFinished(t, srv, ts, other, "1C1")
	carrySays(t, srv, project, "6pm", "Carrying on at 18:00 · 1 session. ")
	setTime(srv, noon.Add(6*time.Hour-time.Second))
	srv.checkCarry()
	nothingTyped(t, out)
	setTime(srv, noon.Add(6*time.Hour))
	srv.checkCarry()
	wantTyped(t, out)
	srv.checkCarry()
	nothingTyped(t, otherOut)
	if typed(out) != "carry on\n" {
		t.Errorf("typed %q", typed(out))
	}
	if len(srv.carryMessage().Carry.Set) != 0 {
		t.Error("it's still set")
	}
	if srv.stopsNow(project) {
		t.Error("what waits in it is still held, for another project's sessions")
	}
	if !srv.stopsNow(forumProject) {
		t.Error("what waits in the other isn't held")
	}
	srv.finishUp()
}

func TestCarryOnAtChangedAndCleared(t *testing.T) {
	srv, _, project, _, _, noon := carryServer(t)
	carrySays(t, srv, project, "18:00", "none to start yet")
	carrySays(t, srv, project, "soup", "isn't a time")
	carrySays(t, srv, project, "19:00", "at 19:00")
	if at := srv.carryMessage().Carry.Set[project]; at != noon.Add(7*time.Hour).Unix() {
		t.Errorf("it's set for %v", time.Unix(at, 0))
	}
	carrySays(t, srv, project, "off", "Not carrying on")
	carrySays(t, srv, project, "off", "No time was set")
	if _, err := os.Stat(carryFile()); !os.IsNotExist(err) {
		t.Errorf("its file is left: %v", err)
	}
	carrySays(t, srv, project, "usage", "can't see when your usage comes back")
}

// A server that was down at the time runs it once, and says it's late.
func TestCarryOnAtAfterARestart(t *testing.T) {
	srv, ts, project, one, out, noon := carryServer(t)
	srv.finishUp()
	hasFinished(t, srv, ts, one, "1B1")
	carrySays(t, srv, project, "18:00", "18:00")
	srv.carry.mu.Lock()
	srv.carry.at = nil
	srv.carry.mu.Unlock()
	srv.loadCarry()
	setTime(srv, noon.Add(9*time.Hour))
	in := srv.carryScope(project, nil)
	at := srv.carryMessage().Carry.Set[project]
	if at != noon.Add(6*time.Hour).Unix() {
		t.Fatalf("the next server has it for %v", time.Unix(at, 0))
	}
	if got := srv.runCarry(project, at, srv.now(), in); got != "Recipe app: Carrying on 1 session. Late: it was set for 18:00, when InOut was closed or the Mac asleep" {
		t.Errorf("it says %q", got)
	}
	wantTyped(t, out)
	srv.checkCarry()
	var next Server
	next.loadCarry()
	if len(next.carry.at) != 0 {
		t.Error("it would run again after another restart")
	}
}

// One with a question up, one the user took over, and one that never stopped
// aren't typed into.
func TestCarryOnAtLeavesWhatWaitsOnTheUser(t *testing.T) {
	srv, ts, project, one, out, noon := carryServer(t)
	his, hisOut := sessionTab(t, ts, t.TempDir(), "1C1", claude.Working)
	idle, idleOut := sessionTab(t, ts, t.TempDir(), "1D1", claude.Done)
	inThe(ts, his, project)
	inThe(ts, idle, project)
	srv.finishUp()
	hasFinished(t, srv, ts, one, "1B1")
	hasFinished(t, srv, ts, his, "1C1")
	ts.update(one, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.State = claude.NeedsYou
		r.Claude = &c
		return true
	})
	srv.finish.mu.Lock()
	srv.finish.row(his).His = true
	srv.finish.mu.Unlock()
	carrySays(t, srv, project, "18:00", "18:00")
	setTime(srv, noon.Add(6*time.Hour))
	if got := srv.runCarry(project, noon.Add(6*time.Hour).Unix(), srv.now(), srv.carryScope(project, nil)); got != "Recipe app: None carried on. Not 1B1: it has a question for you" {
		t.Errorf("it says %q", got)
	}
	nothingTyped(t, out, hisOut, idleOut)
}

// At a limit it waits until Claude has had its time to start by itself.
func TestCarryOnAtWaitsOutALimit(t *testing.T) {
	srv, ts, project, one, out, noon := carryServer(t)
	lifts := noon.Add(3 * time.Hour)
	ts.update(one, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.State, c.Stopped, c.Lifts = claude.Error, claude.UsageLimit, lifts
		r.Claude = &c
		return true
	})
	if o := srv.usageBack(project); o.At != lifts.Unix() || o.What != protocol.CarryLimit {
		t.Errorf("it offers %+v", o)
	}
	carrySays(t, srv, project, "usage", "Carrying on at 15:00 · 1 session")
	setTime(srv, lifts.Add(time.Minute))
	srv.checkCarry()
	nothingTyped(t, out)
	if len(srv.carryMessage().Carry.Set) != 1 {
		t.Fatal("it didn't wait")
	}
	setTime(srv, lifts.Add(claude.LiftWait+time.Second))
	srv.checkCarry()
	wantTyped(t, out)
}

func TestCarryOnAtAndABudget(t *testing.T) {
	srv, ts, project, one, out, noon := carryServer(t)
	resets := noon.Add(48 * time.Hour)
	setBudget(t, srv, project, budgetName, "85")
	week(t, srv, 86, resets)
	hasFinished(t, srv, ts, one, "1B1")
	carrySays(t, srv, project, "18:00", "its budget has it stopped until")
	setTime(srv, noon.Add(6*time.Hour))
	in := srv.carryScope(project, nil)
	if got := srv.runCarry(project, noon.Add(6*time.Hour).Unix(), srv.now(), in); !strings.Contains(got, "nothing was started at 18:00") {
		t.Errorf("it says %q", got)
	}
	srv.setCarry(project, "off") // or the one for every session leaves it out anyway
	if got := srv.runCarry("", noon.Add(6*time.Hour).Unix(), srv.now(), srv.carryScope("", nil)); !strings.Contains(got, "Left for their budgets: Recipe app") {
		t.Errorf("for every session it says %q", got)
	}
	if typed(out) != "" || !srv.budgetStopped(project) {
		t.Fatal("the budget was let go")
	}
	// It's offered for when the week resets, and that week's budget doesn't
	// hold then, though no session has given the new week's figure.
	if o := srv.usageBack(project); o.At != resets.Unix() || o.What != protocol.CarryWeek {
		t.Errorf("it offers %+v", o)
	}
	carrySays(t, srv, project, "usage", "1 session")
	setTime(srv, resets)
	srv.checkCarry()
	wantTyped(t, out)
}

func TestWhenUsageComesBack(t *testing.T) {
	srv, _, project, _, _, noon := carryServer(t)
	want := func(at time.Time, what string) {
		t.Helper()
		if o := srv.usageBack(project); o.What != what || what != "" && o.At != at.Unix() {
			t.Errorf("it offers %+v, want %s at %v", o, what, at)
		}
	}
	five, resets := noon.Add(2*time.Hour), noon.Add(48*time.Hour)
	want(noon, "")
	give := func(raw string) {
		t.Helper()
		if fail := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "usage", Args: []byte(raw)}).Error; fail != "" {
			t.Fatal(fail)
		}
	}
	week(t, srv, 40, resets)
	want(resets, protocol.CarryWeek)
	give(`{"fiveResets":` + unixText(five) + `}`)
	want(five, protocol.CarryFive)
	if u, why := srv.usageNow(); u.Week != 40 || why != "" {
		t.Errorf("the week became %v, %q", u.Week, why)
	}
	give(`{"fiveResets":` + unixText(noon.Add(-time.Hour)) + `}`) // an idle session
	want(five, protocol.CarryFive)
	eventually(t, busy, "it to be saved", func() bool {
		var next Server
		next.loadUsage()
		return next.usage.five == five.Unix() && next.usage.last.Week == 40
	})
	week(t, srv, 100, resets)
	want(resets, protocol.CarryWeek)
	setTime(srv, resets)
	want(noon, "")
}

// The one for every session leaves out a project with a time of its own.
func TestCarryOnAtForEverySession(t *testing.T) {
	srv, ts, project, one, out, noon := carryServer(t)
	top, topOut := sessionTab(t, ts, t.TempDir(), "1C1", claude.Working)
	inThe(ts, top, "")
	srv.finishUp()
	hasFinished(t, srv, ts, one, "1B1")
	hasFinished(t, srv, ts, top, "1C1")
	carrySays(t, srv, project, "20:00", "1 session")
	carrySays(t, srv, "", "18:00", "1 session")
	setTime(srv, noon.Add(6*time.Hour))
	srv.checkCarry()
	wantTyped(t, topOut)
	nothingTyped(t, out)
	setTime(srv, noon.Add(8*time.Hour))
	srv.checkCarry()
	wantTyped(t, out)
}

// What's offered says how many would start, before anything is set.
func TestCarryOnAtOffersTheCount(t *testing.T) {
	srv, ts, project, one, _, noon := carryServer(t)
	top, _ := sessionTab(t, ts, t.TempDir(), "1C1", claude.Working)
	inThe(ts, top, "")
	want := func(project string, n int) {
		t.Helper()
		if o := srv.carryOffer(project); o.Start != n {
			t.Errorf("%q is offered %+v, want %d to start", project, o, n)
		}
	}
	want(project, 0)
	srv.finishUp()
	hasFinished(t, srv, ts, one, "1B1")
	hasFinished(t, srv, ts, top, "1C1")
	want(project, 1)
	want("", 2)
	week(t, srv, 40, noon.Add(48*time.Hour))
	want("", 2)
	if len(srv.carryMessage().Carry.Set) != 0 {
		t.Error("asking set a time")
	}
}

func BenchmarkCarryLook(b *testing.B) {
	s := &Server{clock: time.Now}
	s.carry.at = map[string]int64{"p": time.Now().Add(time.Hour).Unix()}
	for b.Loop() {
		s.checkCarry()
	}
}

// nothingTyped gives what was typed wrongly time to land.
func nothingTyped(t *testing.T, outs ...string) {
	t.Helper()
	time.Sleep(300 * time.Millisecond)
	for _, out := range outs {
		if got := typed(out); got != "" {
			t.Fatalf("typed %q", got)
		}
	}
}

// A session at a limit that lifts later isn't typed into, though it had been
// told to finish up, and is said to be at one.
func TestCarryOnAtBeforeALimitLifts(t *testing.T) {
	srv, ts, project, one, out, noon := carryServer(t)
	srv.finishUp()
	hasFinished(t, srv, ts, one, "1B1")
	ts.update(one, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.State, c.Stopped, c.Lifts = claude.Error, claude.UsageLimit, noon.Add(8*time.Hour)
		r.Claude = &c
		return true
	})
	carrySays(t, srv, project, "18:00", "none to start yet, but those that have stopped by then do. 1 session at a usage limit that hasn't lifted by then")
	setTime(srv, noon.Add(6*time.Hour))
	if got := srv.runCarry(project, noon.Add(6*time.Hour).Unix(), srv.now(), srv.carryScope(project, nil)); got != "Recipe app: None carried on. 1 session still at a usage limit, and not started" {
		t.Errorf("it says %q", got)
	}
	nothingTyped(t, out)
	if _, there := finishRowOf(srv, one); !there {
		t.Error("it can't be let carry on from the page any more")
	}
}

// Off in one project leaves it out of the time for every session.
func TestCarryOnAtOffInOneProject(t *testing.T) {
	srv, ts, project, one, out, noon := carryServer(t)
	srv.finishUp()
	hasFinished(t, srv, ts, one, "1B1")
	carrySays(t, srv, "", "18:00", "1 session")
	carrySays(t, srv, project, "off", "The other projects still do at 18:00")
	carrySays(t, srv, project, "off", "No time was set")
	carrySays(t, srv, "", "19:00", "none to start yet") // changed, it's still left out
	setTime(srv, noon.Add(7*time.Hour))
	srv.checkCarry()
	nothingTyped(t, out)
	if n := len(srv.carryMessage().Carry.Set); n != 0 {
		t.Errorf("%d are left once it has run", n)
	}
}

// After a start it waits for the Claudes, runs, and stops looking at the clock.
func TestCarryOnAtLooksAtTheClock(t *testing.T) {
	look, settle := carryLook, carrySettle
	t.Cleanup(func() { carryLook, carrySettle = look, settle })
	carryLook, carrySettle = 20*time.Millisecond, 400*time.Millisecond
	srv, ts, project, one, out, noon := carryServer(t)
	srv.finishUp()
	hasFinished(t, srv, ts, one, "1B1")
	carrySays(t, srv, project, "18:00", "18:00")
	setTime(srv, noon.Add(6*time.Hour))
	began := time.Now()
	srv.startCarry()
	if time.Since(began) < carrySettle {
		t.Error("it didn't wait for them")
	}
	wantTyped(t, out)
	idle := func() bool { srv.carry.mu.Lock(); defer srv.carry.mu.Unlock(); return !srv.carry.looking }
	eventually(t, busy, "it to stop looking", idle)
	carrySays(t, srv, project, "19:00", "19:00")
	if idle() {
		t.Error("it doesn't look again for another")
	}
	carrySays(t, srv, project, "off", "Not carrying on")
	eventually(t, busy, "it to stop looking", idle)
}

// An archived project's time does nothing.
func TestCarryOnAtArchived(t *testing.T) {
	srv, ts, project, one, out, noon := carryServer(t)
	srv.finishUp()
	hasFinished(t, srv, ts, one, "1B1")
	carrySays(t, srv, project, "18:00", "1 session")
	if err := srv.work.Archive(project); err != nil {
		t.Fatal(err)
	}
	setTime(srv, noon.Add(6*time.Hour))
	srv.checkCarry()
	nothingTyped(t, out)
}

func unixText(t time.Time) string { return strconv.FormatInt(t.Unix(), 10) }
