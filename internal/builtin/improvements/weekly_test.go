package improvements

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/paths"
)

type fakeWeekly struct {
	runs Runs
	err  error
	on   int // calls of TurnOn
}

func (f *fakeWeekly) Runs() Runs { return f.runs }
func (f *fakeWeekly) TurnOn() error {
	f.on++
	if f.err == nil {
		f.runs.On = true
	}
	return f.err
}

const offLine = "Thursday runs are off. Press M to turn them on."

// switchedOff is the tab on the sample run with the weekly run off.
func switchedOff(t *testing.T) (*tab, *fakeWeekly) {
	t.Helper()
	x := open(t, 137, 40)
	f := &fakeWeekly{runs: Runs{Day: "Thursday", Time: "10:30"}}
	x.Weekly = f
	x.send(tickMsg{})
	return x, f
}

func TestSaysTheWeeklyRunIsOff(t *testing.T) {
	x, f := switchedOff(t)
	x.shows(t, offLine)
	x.press("a")
	x.shows(t, offLine) // it stays, whatever is pressed
	f.runs.On = true
	x.send(tickMsg{})
	x.hides(t, "runs are off")

	// With no run to show too.
	x = openOn(t, t.TempDir(), &fakeImprove{}, 100, 30)
	x.Weekly = &fakeWeekly{runs: Runs{Day: "Monday", Time: "09:00"}}
	x.send(tickMsg{})
	x.shows(t, "No weekly review yet.")
	x.shows(t, "Monday runs are off. Press M to turn them on.")
	x.press("M")
	x.shows(t, "every Monday at 09:00")
}

func TestTurningTheWeeklyRunOnAsksFirst(t *testing.T) {
	x, f := switchedOff(t)
	x.press("M")
	if f.on != 0 {
		t.Fatal("turned on before the answer")
	}
	x.shows(t, "Start a run by itself every Thursday at 10:30? (y/n)")
	x.shows(t, "counts and labels")
	x.hides(t, "as soon as it can")
	x.shows(t, "your transcripts since the last run (at least a week, at most four)")
	if h := x.hints(); h != "y turn on, n not yet" {
		t.Errorf("hints %s", h)
	}
	for _, k := range []string{"n", "a", "M", "enter", "esc"} {
		x.press(k)
		if x.hides(t, "Start a run"); f.on != 0 || len(x.marks) != 0 || x.confirm {
			t.Fatalf("%s: turned on %d times, marks %v", k, f.on, x.marks)
		}
		x.press("M")
	}
	x.press("y")
	if f.on != 1 {
		t.Fatalf("turned on %d times", f.on)
	}
	x.shows(t, "Thursday runs are on.")
	x.hides(t, offLine)
	x.press("M", "y") // nothing to turn on now
	if x.hides(t, "Start a run"); f.on != 1 {
		t.Fatalf("turned on %d times", f.on)
	}
}

func TestTheQuestionSaysWhatStarts(t *testing.T) {
	x, f := switchedOff(t)
	f.runs.Late, f.runs.Excerpts = true, true
	x.send(tickMsg{})
	x.press("M")
	said := strings.Join(strings.Fields(x.plain()), " ")
	for _, want := range []string{"This week's hasn't happened, so one starts as soon as it can, without waiting for next Thursday", "short redacted lines"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q isn't in:\n%s", want, x.plain())
		}
	}
}

func TestTurningItOnCanFail(t *testing.T) {
	x, f := switchedOff(t)
	f.err = errors.New("no room on the disk")
	x.press("M", "y")
	x.shows(t, "Couldn't turn Thursday runs on: no room on the disk")
	x.shows(t, offLine)
}

// Switched on elsewhere while the question is up, there's nothing to ask.
func TestTheQuestionGoesOnceItsOn(t *testing.T) {
	x, f := switchedOff(t)
	x.press("M")
	f.runs.On = true
	x.send(tickMsg{})
	x.hides(t, "Start a run")
	x.press("y")
	if f.on != 0 {
		t.Error("turned on again")
	}
}

func TestSettingsThatCantBeReadOfferNothing(t *testing.T) {
	x, f := switchedOff(t)
	f.runs = Runs{Broken: true}
	x.send(tickMsg{})
	x.shows(t, "settings.json can't be read, so no weekly run starts until it's put right.")
	x.press("M", "y")
	if x.hides(t, "Start a run"); f.on != 0 {
		t.Error("turned on")
	}
}

// With a mistake in the run's own settings only the server knows whether it's
// on, so the page says that rather than guess.
func TestAMistakeInTheRunsSettingsIsSaid(t *testing.T) {
	x, f := switchedOff(t)
	f.runs = Runs{Wrong: "settings.json line 2: improvements.enabled has to be true or false"}
	x.send(tickMsg{})
	x.shows(t, "settings.json line 2: improvements.enabled has to be true or false.")
	x.press("M", "y")
	if x.hides(t, "runs are off"); f.on != 0 {
		t.Error("turned on")
	}
}

// Once every change is decided it's said again, but not asked: the y that
// applied, pressed twice, must not turn it on.
func TestSaysItsOffOnceAllIsDecided(t *testing.T) {
	x, f := switchedOff(t)
	x.press("a", "enter", "y")
	x.hides(t, "still off")
	for _, c := range x.list {
		if x.left(c) {
			x.marks[c.key] = rejected
		}
	}
	x.press("enter", "y")
	x.shows(t, "Thursday runs are still off: M turns them on.")
	x.press("y")
	if f.on != 0 {
		t.Error("a second y turned it on")
	}
}

func TestWeeklySettings(t *testing.T) {
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	put := func(s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(paths.Settings()), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(paths.Settings(), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(`{"vim": false, "improvements": {"enabled": false, "day": "friday", "time": "8:05"}, "mine": 1}`)
	if r := (weeklySettings{}).Runs(); r.On || r.Broken || r.Day != "Friday" || r.Time != "08:05" || r.Excerpts || r.Late {
		t.Errorf("%+v", r)
	}
	if err := (weeklySettings{}).TurnOn(); err != nil {
		t.Fatal(err)
	}
	if r := (weeklySettings{}).Runs(); !r.On || r.Day != "Friday" {
		t.Errorf("%+v", r)
	}
	if data, _ := os.ReadFile(paths.Settings()); !strings.Contains(string(data), `"mine": 1`) || !strings.Contains(string(data), `"vim": false`) {
		t.Errorf("lost settings: %s", data)
	}
	put(`{"improvements": {"enabled": true},}`)
	if r := (weeklySettings{}).Runs(); !r.Broken || r.On {
		t.Errorf("%+v", r)
	}
	if err := (weeklySettings{}).TurnOn(); err == nil {
		t.Error("wrote over a file it couldn't read")
	}
}

func TestSaysTokenUseIsWhyNoRunStarts(t *testing.T) {
	x, f := switchedOff(t)
	f.runs.On, f.runs.Low = true, true
	x.send(tickMsg{})
	x.shows(t, "Off: token use is low")
	f.runs.Low = false
	x.send(tickMsg{})
	x.hides(t, "token use is low")
}
