package term

import (
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/past"
	"github.com/AaronMachin/inout/internal/shellmarks"
)

// This file keeps what the screen showed, to go back to (see internal/past).
// A screen is kept just before output changes it, so there is no timer and a
// tab that writes nothing costs nothing. A window has usually read the screen
// by then, and what it read is used again.

const (
	// stood is how long a screen has to stay to be kept: a program that draws
	// in several writes leaves its half-drawn ones for less.
	stood = 50 * time.Millisecond
	// keepEvery is how often one is kept while none of them stay that long.
	keepEvery = 250 * time.Millisecond
)

// pastScreens is for every tab of this process, as the cap is.
var pastScreens = past.New(past.Usual)

// keepDue keeps the screen before it changes at now, if it stood. t.mu is held.
func (t *Term) keepDue(now time.Time) {
	switch {
	case t.unkept:
		if now.Sub(t.drawnAt) >= stood || now.Sub(t.keptOr) >= keepEvery {
			t.keep(now)
		}
	case !t.drawnAt.IsZero() && !t.past.Showed(now):
		t.keep(now) // kept while it showed, for so long that it has gone since
	}
}

func (t *Term) keep(now time.Time) {
	t.past.Keep(t.drawnAt, now, t.emu.Width(), t.rendered())
	t.unkept = false
}

// drew notes that the screen changed at now. t.mu is held.
func (t *Term) drew(now time.Time) {
	if !t.unkept {
		t.keptOr = now
	}
	t.lines, t.drawnAt, t.unkept = nil, now, true
}

// rendered is the screen's rows with their styles, read once for each change.
// They're not to be changed. t.mu is held.
func (t *Term) rendered() []string {
	if t.lines != nil {
		return t.lines
	}
	rows := t.emu.Height()
	lines := strings.Split(t.emu.Render(), "\n")
	if len(lines) > rows {
		lines = lines[:rows]
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	t.lines = lines
	return lines
}

// Past is the screen by steps on from number from, then what showed ago on
// from that (see past.Tab.Move). What the screen shows now is the newest. It
// reports false when there is none, as once the program has ended.
func (t *Term) Past(from, by int, ago time.Duration) (past.Screen, bool) {
	t.mu.Lock()
	if _, newest := t.past.Held(); t.unkept || newest == 0 && !t.drawnAt.IsZero() {
		t.keep(time.Now())
	}
	t.mu.Unlock()
	return t.past.Move(from, by, ago)
}

// clears reports whether run is the shell having cleared the screen, which is
// for what it showed before as well. One that something else follows ("clear &&
// claude") ends too late to tell what came before it.
func clears(run shellmarks.Run) bool {
	words := strings.Fields(run.Words)
	if len(words) > 3 {
		return false // the marks give no more than four, so there may be others
	}
	words = strings.Fields(strings.TrimRight(run.Words, "; \t"))
	if len(words) > 1 && words[0] == "command" {
		words = words[1:]
	}
	if !run.Ended || len(words) == 0 {
		return false
	}
	switch words[0] { // not any path: ./reset is a script of the user's
	case "clear", "reset", "/usr/bin/clear", "/usr/bin/reset":
	default:
		return false
	}
	for _, w := range words[1:] {
		if !strings.HasPrefix(w, "-") {
			return false
		}
	}
	return true
}

// ForgetPast lets go of past screens that are too old to keep.
func (t *Term) ForgetPast() { t.past.Forget(time.Now()) }
