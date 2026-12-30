// Package run is the weekly improvement run: when one is due, the steps it
// goes through, and what the user hears about it. It knows nothing of tabs or
// windows: the server gives a Runner a way to open a session, look at it and
// notify, and calls Tick every minute.
package run

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/timetext"
)

// Slot is the latest time at or before now that a week's run was due.
func Slot(now time.Time, set settings.Improvements) time.Time {
	day, hour, minute := set.When()
	// A date made afresh each time, so it's the same time by the clock
	// whether or not the clocks have changed since.
	back := (int(now.Weekday()) - int(day) + 7) % 7
	slot := time.Date(now.Year(), now.Month(), now.Day()-back, hour, minute, 0, 0, now.Location())
	if slot.After(now) {
		slot = time.Date(now.Year(), now.Month(), now.Day()-back-7, hour, minute, 0, 0, now.Location())
	}
	return slot
}

// Next is the first time after now that a week's run is due.
func Next(now time.Time, set settings.Improvements) time.Time {
	_, hour, minute := set.When()
	s := Slot(now, set)
	return time.Date(s.Year(), s.Month(), s.Day()+7, hour, minute, 0, 0, s.Location())
}

// Last is last-run.json: what the server has to remember between checks and
// restarts. Only the server writes it.
type Last struct {
	// ID and At are the last run that finished, At being when it started.
	// With no ID, At is when InOut first looked, so installing it never
	// sets off a run.
	ID string    `json:"id,omitempty"`
	At time.Time `json:"at,omitzero"`
	// Current is the newest run, and the state the user last heard about.
	Current Seen `json:"current,omitzero"`
	// Tried is when a run was last started, or when it failed if it did: the
	// next try is a day later.
	Tried time.Time `json:"tried,omitzero"`
	// Told is the due time the user was last told a run waits on them for.
	Told time.Time `json:"told,omitzero"`
	// Skipped is when token use was last known to be low: a run due by then
	// went by, and isn't made up for once it's high.
	Skipped time.Time `json:"skipped,omitzero"`
	// Low is whether token use was low when last looked at, kept so that one
	// changed while InOut was closed is seen.
	Low bool `json:"low,omitempty"`
	// Project is the id of the project the sessions are in.
	Project string `json:"project,omitempty"`
}

// Seen is a run and the state it was last seen in.
type Seen struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Begun bool   `json:"begun,omitempty"` // its session has started work
	// Stuck is when the user was told its session hasn't begun.
	Stuck time.Time `json:"stuck,omitzero"`
	// Quiet is how long its session has done nothing, in nanoseconds, so that
	// restarting InOut doesn't start the count again.
	Quiet time.Duration `json:"quiet,omitempty"`
}

// tryAgain is how long after a run that failed the next try comes.
const tryAgain = 24 * time.Hour

// covers is whether the last run stands for the one due at slot: it came
// after it, or within the day before, as when it was started by hand on Sunday
// night or the time has been moved since.
func (l Last) covers(slot time.Time) bool {
	if !l.Skipped.IsZero() && !l.Skipped.Before(slot) {
		return true
	}
	if l.ID == "" {
		return !l.At.Before(slot)
	}
	return slot.Sub(l.At) < tryAgain
}

// owed is whether this week's run hasn't happened yet.
func (l Last) owed(now time.Time, set settings.Improvements) bool { return !l.covers(Slot(now, set)) }

// next is when the next run is due.
func (l Last) next(now time.Time, set settings.Improvements) time.Time {
	n := Next(now, set)
	if l.covers(n) {
		n = Next(n, set)
	}
	return n
}

// due is whether a run should start now: this week's hasn't happened, and it
// hasn't just been tried.
func (l Last) due(now time.Time, set settings.Improvements) bool {
	return l.owed(now, set) && (l.Tried.Before(Slot(now, set)) || now.Sub(l.Tried) >= tryAgain)
}

// Late is whether the weekly run, switched on now, would start one before the
// next due time: this week's hasn't happened. It starts within a minute, or
// once the last one's changes are answered, or a day after one that failed.
func Late(now time.Time, set settings.Improvements) bool {
	l, err := readLast()
	if err != nil || !l.owed(now, set) {
		return false
	}
	going := l.Current.State == improve.Digesting || l.Current.State == improve.Analysing
	return !going || !l.Tried.After(Slot(now, set).Add(-tryAgain)) // one going now will be this week's
}

// Says is when the weekly run last ran and when it runs next, in words, for
// the setting that turns it on.
func (l Last) Says(now time.Time, set settings.Settings) (says string) {
	defer func() { says = strings.TrimSpace(says) }()
	says = "It hasn't run yet."
	if l.ID != "" {
		says = "It last ran on " + timetext.Day(l.At.In(now.Location())) + "."
	} else if l.Current.ID != "" {
		says = "" // it has, or is about to for the first time, and there's no note of when
	}
	when := set.Improvements
	switch {
	case !when.Enabled:
		return says
	case set.TokenUse == string(spend.Low):
		return says + " " + spend.Off + "."
	case l.Current.State == improve.Digesting || l.Current.State == improve.Analysing:
		return says + " One is running now."
	case !l.owed(now, when):
		return says + " The next is on " + dueAt(l.next(now, when), "Monday 2 Jan") + "."
	case l.Current.State == improve.Ready:
		return says + " The next is waiting for you to answer the last one's changes."
	case l.due(now, when):
		return says + " The next is due now."
	}
	again := l.Tried.In(now.Location()).Add(tryAgain)
	if due := l.next(now, when); due.Before(again) {
		again = due
	}
	return says + " It tries again on " + dueAt(again, "Monday 2 Jan") + "."
}

// ReadLast is what the server remembers of the runs, for a window to say.
func ReadLast() (Last, error) { return readLast() }

func lastFile() string { return filepath.Join(paths.Improvements(), "last-run.json") }

// readLast reads last-run.json. The error is os.ErrNotExist's kind when there
// is none yet.
func readLast() (Last, error) {
	data, err := os.ReadFile(lastFile())
	if err != nil {
		return Last{}, err
	}
	var l Last
	if err := json.Unmarshal(data, &l); err != nil {
		return Last{}, fmt.Errorf("%s: %w", lastFile(), err)
	}
	return l, nil
}

// skipTo lets every due time up to now go by.
func (l *Last) skipTo(now time.Time) error {
	l.Skipped = now
	return l.save()
}

func (l Last) save() error {
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(paths.Improvements(), 0o700); err != nil {
		return err
	}
	return claudewire.WriteFileAtomically(lastFile(), append(data, '\n'), 0o600)
}

// Project is the id of the project the runs' sessions were last in, or "".
func Project() string {
	l, _ := readLast()
	return l.Project
}

// first is what is remembered when there is no last-run.json, or none that
// can be read: the newest run there is, and that nothing is due until the
// next due time.
func first(now time.Time) (Last, error) {
	l := Last{At: now}
	runs, err := list(now)
	if err != nil {
		return Last{}, err
	}
	if len(runs) > 0 {
		l.Current = Seen{ID: runs[0].ID, State: runs[0].State, Begun: true}
	}
	for _, r := range runs { // one may have failed before it had a session
		if r.Session.Project != "" {
			l.Project = r.Session.Project
			break
		}
	}
	return l, nil
}

// sessionKey is a run's session's key: W52 for 2026-W52, and W52b for the
// week's second run.
func sessionKey(id string) string {
	_, week, _ := strings.Cut(id, "-")
	week, nth, again := strings.Cut(week, "-")
	n, err := strconv.Atoi(nth)
	switch {
	case !again:
		return week
	case err != nil || n < 2 || n > 26:
		return week + "-" + nth
	}
	return week + string(rune('a'+n-1))
}
