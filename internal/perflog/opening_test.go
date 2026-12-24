package perflog

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/machine"
)

// slowStart is InOut opening with each step taking what steps says, and
// something on screen after shown.
func slowStart(t *testing.T, opened bool, shown time.Duration, steps ...any) []Entry {
	t.Helper()
	at := three
	now := func() time.Time { return at }
	use := func() (time.Duration, int64) { return 0, 0 }
	l := New(Options{Dir: t.TempDir(), Who: Window, Now: now, Usage: use, Read: func() (machine.Reading, error) { return machine.Reading{At: at, Cores: 10}, nil }})
	defer Use(l)()
	o := open(three, now, use)
	for i := 0; i < len(steps); i += 2 {
		o.Step(steps[i].(string))
		end := at.Add(steps[i+1].(time.Duration))
		if s := three.Add(shown); shown > 0 && !s.Before(at) && s.Before(end) {
			at = s
			o.Shown()
		}
		at = end
	}
	o.Done(opened)
	o.Done(false) // as leaving does
	return l.pending
}

func TestASlowStartSaysWhereItWent(t *testing.T) {
	const s = time.Second
	ms := time.Millisecond
	for _, c := range []struct {
		name  string
		list  []Entry
		cause Cause
		says  string
	}{
		{"before InOut's own code", slowStart(t, true, 3250*ms, StepProgram, 3*s, StepSettings, 100*ms, "Starting InOut", 200*ms), Starting,
			"Opening InOut took 3.3 s, with nothing on screen for 3.2 s. It took 3.0 s before any of InOut's own code ran: the computer starting the program, or the shell that became it."},
		{"reading a file", slowStart(t, true, 2200*ms, StepProgram, 20*ms, StepSettings, 2*s, "Starting InOut", 200*ms), InOut, "2.0 s went on the settings file, most of it waiting"},
		{"the terminal", slowStart(t, true, 2200*ms, StepProgram, 20*ms, StepTerminal, 2*s, "Starting InOut", 200*ms), Terminal, "2.0 s went on setting up the terminal"},
		{"the server", slowStart(t, true, 300*ms, StepProgram, 20*ms, "Waiting for the old server", 4*s, "Getting your tabs", 200*ms), TheServer,
			"Opening InOut took 4.2 s. It was waiting for InOut's server, and the loading screen said \"Waiting for the old server\" for 4.0 s."},
		{"the window held up while it waits", slowStart(t, true, 3100*ms, StepProgram, 20*ms, "Starting InOut", 3*s, "Getting your tabs", 200*ms), Unknown,
			"with nothing on screen for 3.1 s. The loading screen was due and didn't come"},
		{"left before it opened", slowStart(t, false, 300*ms, StepProgram, 20*ms, "Starting InOut", 9*s), TheServer, "InOut was still opening after 9.0 s when it ended."},
	} {
		t.Run(c.name, func(t *testing.T) {
			if len(c.list) != 1 {
				t.Fatalf("%d lines, want 1", len(c.list))
			}
			c.list[0].From, c.list[0].Kind, c.list[0].Mac = Window, KindSlow, calmMac()
			r := NewReport(c.list, three.Add(-time.Hour), three.Add(time.Hour))
			if e := r.Episodes[0]; e.Cause != c.cause || !strings.Contains(e.Says, c.says) {
				t.Errorf("%s: %s", e.Cause, e.Says)
			}
		})
	}
	if list := slowStart(t, true, 300*ms, StepProgram, 20*ms, "Starting InOut", 400*ms); len(list) != 0 {
		t.Errorf("an ordinary start is written down: %+v", list)
	}
}

func TestASlowStartOnASwappingComputer(t *testing.T) {
	list := slowStart(t, true, 3*time.Second, StepProgram, 20*time.Millisecond, StepSettings, 3*time.Second)
	mac := calmMac()
	mac.In = 60
	list[0].From, list[0].Kind, list[0].Mac = Window, KindSlow, mac
	r := NewReport(list, three.Add(-time.Hour), three.Add(time.Hour))
	if e := r.Episodes[0]; e.Cause != Memory || !strings.Contains(e.Says, "3.0 s went on the settings file, most of it waiting, such as for a file, as the computer was swapping") {
		t.Errorf("%s: %s", e.Cause, e.Says)
	}
}

func TestNoOpeningTimesNothing(t *testing.T) {
	var o *Opening
	o.Step(StepSettings)
	o.Shown()
	o.Done(true)
}

// The terminal's window can be closed while InOut starts: the process then
// ends with Stop, and nothing else is called.
func TestTheLogEndingEndsTheOpening(t *testing.T) {
	t.Setenv("INOUT_PERF_LOG", "")
	dir := t.TempDir()
	Open(time.Now().Add(-5 * time.Second)).Step("Starting InOut")
	t.Cleanup(func() { begun.Store(nil) })
	Start(dir, Window)
	Stop()
	list, err := Load(dir, time.Time{}, time.Now().Add(time.Hour))
	n := 0
	for _, e := range list {
		if e.What == Opened.String() {
			n++
			if !e.Unanswered || e.Name != StepProgram {
				t.Errorf("%+v", e)
			}
		}
	}
	if n != 1 || err != nil {
		t.Errorf("%d lines of it, want 1: %v", n, err)
	}
}

// The loading screen says the same again when only the detail under it is new.
func TestTheSameStepAgainCarriesOn(t *testing.T) {
	list := slowStart(t, true, time.Second, StepProgram, time.Second, "Starting InOut", time.Second, "Starting InOut", time.Second)
	if len(list) != 1 || len(list[0].Steps) != 2 || list[0].Steps[1].Ms != 2000 {
		t.Errorf("%+v", list)
	}
}

// A Mac that is only as busy as it often is doesn't hide InOut's own slow step.
func TestTwoSlowStartsOnABusyComputer(t *testing.T) {
	list := append(slowStart(t, true, 3*time.Second, StepProgram, 3*time.Second), slowStart(t, true, 2*time.Second, StepProgram, 20*time.Millisecond, StepSettings, 2*time.Second)...)
	for i := range list {
		mac := calmMac()
		mac.Load = 26
		list[i].From, list[i].Kind, list[i].Mac = Window, KindSlow, mac
	}
	const want = "InOut was slow to open 2 times, the slowest 3.0 s, with nothing on screen for 3.0 s. It took 3.0 s before any of InOut's own code ran: the computer starting the program, or the shell that became it, while the computer was busy, with a load of 26 on 10 cores. Also 2.0 s went on the settings file, most of it waiting, such as for a file, while the computer was busy, with a load of 26 on 10 cores."
	if e := NewReport(list, three.Add(-time.Hour), three.Add(time.Hour)).Episodes[0]; e.Cause != Starting || e.Says != want {
		t.Errorf("%s: %s", e.Cause, e.Says)
	}
}

// A process keeps the time it was made when it becomes another program, so a
// shell of an hour ago that becomes InOut isn't an hour's start.
func TestAShellThatBecomesInOutIsNotAnHoursStart(t *testing.T) {
	at := three
	now, usage := func() time.Time { return at }, func() (time.Duration, int64) { return 0, 0 }
	if o := open(at.Add(-time.Hour), now, usage); !o.began.Equal(at) {
		t.Errorf("made an hour ago, it's timed from %v, want %v", o.began, at)
	}
	if made := at.Add(-20 * time.Second); !open(made, now, usage).began.Equal(made) {
		t.Error("made 20 s ago, it isn't timed from then")
	}
}
