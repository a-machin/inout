package run

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/improve/repo"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/spend"
)

var weekly = settings.Improvements{Enabled: true, Excerpts: true, Day: "monday", Time: "09:00"}

func at(t *testing.T, zone, s string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestSlotAndNext(t *testing.T) {
	for _, c := range []struct{ zone, now, slot, next string }{
		{"UTC", "2026-12-21 09:00", "2026-12-21 09:00", "2026-12-28 09:00"}, // on the dot
		{"UTC", "2026-12-21 08:59", "2026-12-14 09:00", "2026-12-21 09:00"},
		{"UTC", "2026-12-27 23:00", "2026-12-21 09:00", "2026-12-28 09:00"},
		// The clocks change between the two: still 09:00 by the clock.
		{"Europe/London", "2026-10-26 08:30", "2026-10-19 09:00", "2026-10-26 09:00"},
		{"Pacific/Auckland", "2026-09-28 08:30", "2026-09-21 09:00", "2026-09-28 09:00"},
	} {
		now := at(t, c.zone, c.now)
		if got := Slot(now, weekly); !got.Equal(at(t, c.zone, c.slot)) {
			t.Errorf("Slot(%s) = %v, want %s", c.now, got, c.slot)
		}
		if got := Next(now, weekly); !got.Equal(at(t, c.zone, c.next)) {
			t.Errorf("Next(%s) = %v, want %s", c.now, got, c.next)
		}
	}
}

func TestDue(t *testing.T) {
	for _, c := range []struct {
		what, now, last, tried string
		want                   bool
	}{
		{"ran last week", "2026-12-21 09:00", "2026-12-14 09:00", "2026-12-14 09:00", true},
		{"not yet nine", "2026-12-21 08:59", "2026-12-14 09:00", "2026-12-14 09:00", false},
		{"already ran this week", "2026-12-23 10:00", "2026-12-21 09:00", "2026-12-21 09:00", false},
		{"off on Monday, on again on Wednesday", "2026-12-23 14:00", "2026-12-14 09:00", "2026-12-14 09:00", true},
		{"the Monday after a Wednesday run", "2026-12-28 09:00", "2026-12-23 14:00", "2026-12-23 14:00", true},
		{"ran at eight, then the time was moved to nine", "2026-12-21 09:00", "2026-12-21 08:00", "2026-12-21 08:00", false},
		{"the next day, after the time was moved", "2026-12-22 10:00", "2026-12-21 08:00", "2026-12-21 08:00", false},
		{"forced late on Sunday, Monday night", "2026-12-21 23:00", "2026-12-20 22:00", "2026-12-20 22:00", false},
		{"forced late on Sunday, a week on", "2026-12-28 09:00", "2026-12-20 22:00", "2026-12-20 22:00", true},
		{"off for a month", "2026-12-23 14:00", "2026-11-16 09:00", "2026-11-16 09:00", true},
		{"failed an hour ago", "2026-12-21 10:00", "2026-12-14 09:00", "2026-12-21 09:00", false},
		{"failed yesterday", "2026-12-22 09:00", "2026-12-14 09:00", "2026-12-21 09:00", true},
		{"failed late on Sunday, and now it's a new week", "2026-12-21 09:00", "2026-12-07 09:00", "2026-12-20 22:00", true},
	} {
		l := Last{ID: "2026-W01", At: at(t, "UTC", c.last), Tried: at(t, "UTC", c.tried)}
		if got := l.due(at(t, "UTC", c.now), weekly); got != c.want {
			t.Errorf("%s: due %v, want %v", c.what, got, c.want)
		}
	}
}

func TestSessionKey(t *testing.T) {
	for id, want := range map[string]string{"2026-W52": "W52", "2026-W52-2": "W52b", "2026-W01-3": "W01c", "2026-W52-40": "W52-40"} {
		if got := sessionKey(id); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
}

func TestNextSkipsADueTimeAlreadyCovered(t *testing.T) {
	l := Last{ID: "2026-W51", At: at(t, "UTC", "2026-12-20 22:00")}
	if got := l.next(at(t, "UTC", "2026-12-20 23:00"), weekly); !got.Equal(at(t, "UTC", "2026-12-28 09:00")) {
		t.Errorf("%v", got)
	}
}

func TestWhenItTriesAgainIsRight(t *testing.T) {
	set := settings.Settings{Improvements: weekly}
	old := at(t, "UTC", "2026-12-14 09:00")
	for name, c := range map[string]struct{ now, tried, want string }{
		"a day from now":      {"2026-12-22 10:00", "2026-12-22 10:00", ". It tries again tomorrow"},
		"due again before it": {"2026-12-28 08:50", "2026-12-28 08:50", ". It tries again on Monday at 09:00"},
		"already waited":      {"2026-12-24 10:00", "2026-12-22 10:00", ". It's trying again now"},
	} {
		l := Last{ID: "2026-W51", At: old, Tried: at(t, "UTC", c.tried)}
		if got := new(Runner).again(l, at(t, "UTC", c.now), set); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestTheProjectIsFoundAgainWithoutLastRun(t *testing.T) {
	w := started(t)
	want := Project()
	if want == "" {
		t.Fatal("no project")
	}
	if err := os.Remove(lastFile()); err != nil {
		t.Fatal(err)
	}
	w.pass(time.Minute)
	if got := Project(); got != want {
		t.Fatalf("project %q, want %q", got, want)
	}
}

// The newest run may have failed before it had a session.
func TestTheProjectIsFoundInAnOlderRun(t *testing.T) {
	newWorld(t)
	put(t, filepath.Join(paths.ImprovementRun("2026-W51"), "run.json"),
		`{"id": "2026-W51", "state": "failed", "started": "2026-12-14T09:00:00Z", "session": {"tab": "t", "project": "weekly", "key": "W51"}}`)
	put(t, filepath.Join(paths.ImprovementRun("2026-W52"), "run.json"),
		`{"id": "2026-W52", "state": "failed", "started": "2026-12-21T09:00:00Z", "error": "couldn't start its session"}`)
	l, err := first(at(t, "UTC", "2026-12-22 09:00"))
	if err != nil || l.Current.ID != "2026-W52" || l.Project != "weekly" {
		t.Fatalf("%+v %v", l, err)
	}
}

// With the weekly run off, the user hears so as a run finishes, once.
func TestAFinishedRunSaysTheWeeklyRunIsOff(t *testing.T) {
	const off = ". Monday runs are off: "
	w := newWorld(t)
	w.set.Improvements.Enabled = false
	w.tick()
	id, err := w.Start(context.Background(), true, true)
	if err != nil {
		t.Fatal(err)
	}
	propose(t, id)
	if _, err := Ready(context.Background(), id, w.now); err != nil {
		t.Fatal(err)
	}
	w.pass(5 * time.Minute)
	if got := w.lastSaid(2); got != "Weekly suggestions: 1 change to review, with ctrl+b I"+off+"M there turns them on" {
		t.Fatal(got)
	}
	w.now = w.now.Add(20 * 24 * time.Hour)
	w.pass(5 * time.Minute)
	w.lastSaid(2)
}

// What the pop-up has room for comes first, unless there's something to review,
// which takes the user to the tab.
func TestHowAFinishedRunSaysTheWeeklyRunIsOff(t *testing.T) {
	for name, c := range map[string]struct {
		propose, answer, broken bool
		want                    string
	}{
		"nothing to change": {want: "Monday runs are off (ctrl+b I, then M, turns them on). Weekly suggestions: nothing to change this week"},
		"answered before InOut looked": {propose: true, answer: true,
			want: "Monday runs are off (ctrl+b I, then M, turns them on)"},
		"broken settings": {propose: true, broken: true,
			want: "Weekly suggestions: 1 change to review, with ctrl+b I. No weekly run starts, as settings.json can't be read"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.set.Improvements.Enabled = false
			w.tick()
			id, err := w.Start(context.Background(), true, true)
			if err != nil {
				t.Fatal(err)
			}
			if c.propose {
				propose(t, id)
			} else {
				put(t, filepath.Join(paths.ImprovementRun(id), "summary.md"), "## Highlights\n- A quiet week.\n\n## Changes\n")
			}
			if _, err := Ready(context.Background(), id, w.now); err != nil {
				t.Fatal(err)
			}
			if c.answer {
				if _, err := repo.Open().Apply(context.Background(), id, repo.Choice{All: true}); err != nil {
					t.Fatal(err)
				}
			}
			if c.broken {
				w.setErr = errors.New("broken")
			}
			w.pass(5 * time.Minute)
			if got := w.lastSaid(2); got != c.want {
				t.Fatal(got)
			}
		})
	}
}

func TestLate(t *testing.T) {
	w := newWorld(t) // Wednesday
	off := w.set.Improvements
	off.Enabled = false
	if Late(w.now, off) {
		t.Error("late before InOut first looked")
	}
	w.tick()
	if Late(w.now, off) {
		t.Error("late in the week it was installed")
	}
	w.now = at(t, "UTC", "2026-12-22 12:00")
	if !Late(w.now, off) {
		t.Error("not late a day after the first due time")
	}
	l, err := readLast()
	if err != nil {
		t.Fatal(err)
	}
	l.Tried = w.now // one has just failed: the next try is tomorrow, not next Monday
	if err := l.save(); err != nil || !Late(w.now, off) {
		t.Error("not late once a try has failed", err)
	}
	if _, err := w.Start(context.Background(), true, true); err != nil {
		t.Fatal(err)
	}
	if Late(w.now, off) {
		t.Error("late while this week's is going")
	}
}

// On low the weekly run doesn't start by itself, one missed isn't made up for
// on high, and the user can still start one, which low leaves alone.
func TestLowStartsNoWeeklyRun(t *testing.T) {
	w := newWorld(t)
	w.Spend = spend.New(spend.Low)
	w.tick()
	w.now = at(t, "UTC", "2026-12-21 09:00")
	w.pass(3 * time.Minute)
	if len(w.opened) != 0 || len(w.said) != 0 {
		t.Fatalf("on low it opened %v and said %q", w.opened, w.said)
	}
	w.Spend.Set(spend.High)
	w.pass(3 * time.Minute)
	w.set.Improvements.Time = "09:02" // which has gone by too
	w.pass(3 * time.Minute)
	if len(w.opened) != 0 {
		t.Fatal("high made up for the run low had skipped")
	}
	w.set.Improvements.Time = "09:00"
	w.now = at(t, "UTC", "2026-12-28 09:00")
	w.tick()
	if len(w.opened) != 1 {
		t.Fatalf("the next week's run didn't start: %q", w.said)
	}
}

func TestLowEndsTheRunInOutStarted(t *testing.T) {
	w := newWorld(t)
	w.Spend = spend.New(spend.High)
	var ended []string
	stuck := true
	w.End = func(tab string) error {
		if stuck {
			stuck = false
			return errors.New("its tab isn't back yet")
		}
		ended = append(ended, tab)
		return nil
	}
	w.tick()
	w.now = at(t, "UTC", "2026-12-21 09:00")
	w.tick()
	if len(w.opened) != 1 {
		t.Fatalf("no session: %q", w.said)
	}
	w.Spend.Set(spend.Low)
	w.pass(3 * time.Minute)
	if r := w.run("2026-W52"); r.State != improve.Failed || !strings.Contains(r.Error, "token use") {
		t.Fatalf("the run is %s, %q", r.State, r.Error)
	}
	if len(ended) != 1 {
		t.Fatalf("its session was ended %d times", len(ended))
	}
	w.Spend.Set(spend.High)
	w.pass(3 * time.Minute)
	if len(w.opened) != 1 {
		t.Fatal("high started it again at once")
	}
}

func TestLowLeavesARunTheUserStarted(t *testing.T) {
	w := newWorld(t)
	w.Spend = spend.New(spend.Low)
	w.End = func(string) error { t.Error("ended the user's own run"); return nil }
	if _, err := w.Start(context.Background(), true, false); !errors.Is(err, spend.ErrLow) {
		t.Fatalf("an agent's start gave %v", err)
	}
	id, err := w.Start(context.Background(), true, true)
	if err != nil {
		t.Fatal(err)
	}
	w.pass(3 * time.Minute)
	if r := w.run(id); r.State != improve.Analysing {
		t.Fatalf("the run is %s, %q", r.State, r.Error)
	}
}

// One cut off by low as it starts isn't tried again, nor said to be, even when
// it's high again at once.
func TestLowAndHighAgainAsARunStartsMakesUpForNothing(t *testing.T) {
	w := newWorld(t)
	w.Spend = spend.New(spend.High)
	opens := 0
	w.Open = func(Opening) (improve.Session, error) {
		opens++
		w.Spend.Set(spend.Low)
		w.Spend.Set(spend.High)
		return improve.Session{}, errors.New("stopped")
	}
	w.tick()
	w.now = at(t, "UTC", "2026-12-21 09:00")
	w.tick()
	w.pass(3 * time.Minute)
	w.now = at(t, "UTC", "2026-12-22 10:00")
	w.tick()
	if opens != 1 {
		t.Errorf("it was started %d times", opens)
	}
	if r := w.run("2026-W52"); r.State != improve.Failed || r.Error != improve.StoppedByLow {
		t.Errorf("the run is %s, %q", r.State, r.Error)
	}
	if said := strings.Join(w.said, "\n"); strings.Contains(said, "again") {
		t.Errorf("it promised another try: %q", said)
	}
}

// Token use put back to high while InOut was closed makes up for nothing.
func TestARunLowSkippedStaysSkippedAfterARestart(t *testing.T) {
	w := newWorld(t)
	w.Spend = spend.New(spend.Low)
	w.tick()
	w.now = at(t, "UTC", "2026-12-21 08:00")
	w.tick()
	w.now = at(t, "UTC", "2026-12-21 10:00") // closed when it fell due
	w.Runner = &Runner{Now: w.Now, Settings: w.Settings, Open: w.Open, Look: w.Look, Close: w.Close, Notify: w.Notify,
		CanStart: w.CanStart, End: w.End, Spend: spend.New(spend.High)}
	w.pass(3 * time.Minute)
	if len(w.opened) != 0 {
		t.Fatal("high made up for the run low had skipped")
	}
}

// One that low let go by can be started by hand without --force.
func TestTheUserStartsTheRunLowSkipped(t *testing.T) {
	w := newWorld(t)
	w.Spend = spend.New(spend.Low)
	w.tick()
	w.now = at(t, "UTC", "2026-12-21 09:00")
	w.tick()
	if _, err := w.Start(context.Background(), false, true); err != nil {
		t.Fatal(err)
	}
}

func TestWhatTheSettingSaysOfTheRuns(t *testing.T) {
	ran := Last{ID: "2026-W51", At: at(t, "UTC", "2026-12-14 09:00"), Tried: at(t, "UTC", "2026-12-14 09:00")}
	with := func(change func(*Last)) Last { l := ran; change(&l); return l }
	for _, c := range []struct {
		what, now string
		last      Last
		off, low  bool
		want      string
	}{
		{"before the next", "2026-12-20 12:00", ran, false, false, "It last ran on 14 Dec. The next is on Monday 21 Dec at 09:00."},
		{"never run", "2026-12-20 12:00", Last{At: at(t, "UTC", "2026-12-15 10:00")}, false, false, "It hasn't run yet. The next is on Monday 21 Dec at 09:00."},
		{"its first run going", "2026-12-20 12:00", Last{At: at(t, "UTC", "2026-12-15 10:00"), Current: Seen{ID: "2026-W51", State: improve.Analysing}}, false, false, "One is running now."},
		{"off", "2026-12-20 12:00", ran, true, false, "It last ran on 14 Dec."},
		{"off, never run", "2026-12-20 12:00", Last{}, true, false, "It hasn't run yet."},
		{"low", "2026-12-20 12:00", ran, false, true, "It last ran on 14 Dec. Off: token use is low."},
		{"due", "2026-12-21 09:30", ran, false, false, "It last ran on 14 Dec. The next is due now."},
		{"going", "2026-12-21 09:30", with(func(l *Last) { l.Tried, l.Current.State = at(t, "UTC", "2026-12-21 09:00"), improve.Analysing }), false, false,
			"It last ran on 14 Dec. One is running now."},
		{"unanswered", "2026-12-21 09:30", with(func(l *Last) { l.Current.State = improve.Ready }), false, false,
			"It last ran on 14 Dec. The next is waiting for you to answer the last one's changes."},
		{"failed", "2026-12-21 10:00", with(func(l *Last) { l.Tried, l.Current.State = at(t, "UTC", "2026-12-21 09:00"), improve.Failed }), false, false,
			"It last ran on 14 Dec. It tries again on Tuesday 22 Dec at 09:00."},
	} {
		set := settings.Settings{Improvements: weekly, TokenUse: "high"}
		set.Improvements.Enabled = !c.off
		if c.low {
			set.TokenUse = "low"
		}
		if got := c.last.Says(at(t, "UTC", c.now), set); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.what, got, c.want)
		}
	}
}
