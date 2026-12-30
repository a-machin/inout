package server

// This file finds what a Claude is doing that InOut has heard nothing from.
// One started again says so with a hook, which is lost when no server is there
// just then, and says nothing more until its next prompt. Until it was found,
// nothing was typed into it and no post started a turn in it.

import (
	"os"
	"reflect"
	"slices"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/AaronMachin/inout/internal/work"
)

// pastAfter is how old a post is when it no longer starts a turn in a session
// that has had none since it was started again.
const pastAfter = 24 * time.Hour

// longestRest is the most between looks at a Claude that doesn't settle: each
// wait is twice the last.
const longestRest = 5 * time.Minute

// restLook is what a look at a Claude, by its process, came to: whether its
// box was up, and empty with nothing going on by it, and the mod time of a transcript
// that couldn't tell whether it's at rest. The next look is at next, wait after
// this one.
type restLook struct {
	pid   int
	open  bool
	empty bool
	read  time.Time
	next  time.Time
	wait  time.Duration
}

// notHeard reports whether InOut lacks something of r's Claude that it may
// find by looking: which process it is, or that it's at rest.
func notHeard(r store.TabRecord) bool {
	c := r.Claude
	switch {
	case r.Kind != "claude" || r.Waking || r.Closing || r.Replacing != "":
		return false
	case r.Asleep:
		return c != nil && c.State == "" && c.Rested.IsZero()
	case !startedAsClaude(r.Argv):
		// A person's own Claude. Its program may be a script that runs it, so
		// which process it is only its hooks say.
		return ownClaude(r) && c != nil && c.PID != 0 && c.State == "" && c.Rested.IsZero()
	}
	return c == nil || c.PID == 0 || c.State == "" && c.Rested.IsZero()
}

// findClaudes looks at each tab whose Claude InOut has heard nothing from. Its
// process is the tab's own program, once its first hook is long overdue and
// its input box has been up for two looks. It's at rest when the box has been empty for two looks
// with nothing going on by it, and its transcript has no turn under way. What
// can't be told is left. One is found at rest a look, so that what waited for
// them doesn't start all their turns at once.
func (ts *Tabs) findClaudes() {
	type look struct {
		r    store.TabRecord
		o    claudeOwner
		tm   *term.Term
		last restLook
	}
	ts.mu.Lock()
	var looks []look
	for _, e := range ts.tabs {
		if notHeard(e.tab.Record) && e.tab.Term != nil && e.restart == nil && !e.reloading && !e.leftHalf && !time.Now().Before(e.restLook.next) {
			looks = append(looks, look{cloneRecord(e.tab.Record), ts.ownerLocked(e), e.tab.Term, e.restLook})
		}
	}
	ts.mu.Unlock()
	slices.SortFunc(looks, func(a, b look) int { return a.r.Order - b.r.Order })
	found := false
	for _, l := range looks {
		c := claude.Session{ID: l.r.ClaudeSession}
		if l.r.Claude != nil {
			c = *l.r.Claude
		}
		started, now := time.Now(), restLook{empty: true} // asleep, none runs
		mayRest := c.State == ""
		if !l.r.Asleep {
			pid := l.o.program
			if !startedAsClaude(l.r.Argv) {
				pid = c.PID
			}
			if c.PID != 0 && c.PID != pid || !l.o.startedIn(pid) {
				continue
			}
			if started = proc.Started(pid); started.IsZero() || time.Since(started) < hookLimit {
				continue // taken now, its first hook would look like a second
			}
			_, open := promptBox(l.tm.SolidLines())
			if open && l.last.open && l.last.pid == pid {
				c.PID = pid
			}
			mayRest = mayRest && l.r.SwitchedPID != pid && startsOn(l.r, c.ID)
			now = restLook{pid: pid, open: open, empty: mayRest && c.PID != 0 && atRest(plainScreen(l.tm))}
		}
		if l.last.pid == now.pid {
			now.read, now.wait = l.last.read, l.last.wait
		}
		if c.Transcript == "" && (now.empty || c.PID != 0 && !(l.r.Claude != nil && l.r.Claude.PID != 0)) {
			c.Transcript = claude.TranscriptPath(ts.homeOfClaude(), c.ID)
		}
		rests := false
		if mayRest && now.empty && (l.r.Asleep || l.last.empty && l.last.pid == now.pid) && !found {
			if info, err := os.Stat(c.Transcript); err != nil {
				now.empty = false // it hasn't had a turn
			} else if !info.ModTime().Equal(now.read) {
				var at time.Time
				if at, rests = claude.TranscriptAtRest(c.Transcript, started); rests {
					c.Rested = at
				} else {
					now.read = info.ModTime()
				}
			}
		}
		switch {
		case rests:
			now = restLook{}
		case now.open && !l.last.open:
			now.wait = 0 // it has just come up
		case !now.empty || now.read != (time.Time{}):
			now.wait = min(max(2*now.wait, claudeCheckEvery), longestRest)
			now.next = time.Now().Add(now.wait)
		}
		var after store.TabRecord
		ts.update(l.r.ID, func(r *store.TabRecord) bool {
			e := ts.tabs[l.r.ID] // update holds ts.mu
			if e.tab.Term != l.tm || !reflect.DeepEqual(r.Claude, l.r.Claude) || r.Asleep != l.r.Asleep || !notHeard(*r) {
				rests = false
				return false // a hook, or something else, moved it on meanwhile
			}
			e.restLook = now
			if l.r.Claude != nil && reflect.DeepEqual(c, *l.r.Claude) || c.PID == 0 && !r.Asleep {
				return false
			}
			r.Claude = &c
			after = cloneRecord(*r)
			return true
		})
		if rests {
			found = true
			ts.tellHook(l.r.ID, claude.Event{}, after, "")
		}
	}
}

// mayBeBusy reports whether r's Claude has no state and InOut can't tell that
// it's idle: its hooks may have been lost, and its box is open while it works.
// One that's asleep or was found at rest is known to be, and so is one that this
// server heard move to another conversation, whose next prompt it hears of too.
func mayBeBusy(r store.TabRecord) bool {
	c := r.Claude
	return r.Kind == "claude" && c != nil && c.State == "" && c.Rested.IsZero() && !r.Asleep && (c.PID == 0 || r.SwitchedHere != c.PID)
}

// startsOn is startedOn for r's command, which may be a person's own Claude's.
func startsOn(r store.TabRecord, session string) bool {
	return startedOn(r.Argv, session) || ownClaude(r) && r.Agent.Agent.Resumes(r.Argv, session)
}

// startedOn reports whether argv starts Claude in conversation session.
func startedOn(argv []string, session string) bool {
	for i, a := range argv[:max(len(argv)-1, 0)] {
		if (a == "--resume" || a == "--session-id") && argv[i+1] == session {
			return true
		}
	}
	return false
}

// pastFor reports whether p, not given to r yet, isn't worth a turn in it: r
// has had none since it was started again, and p is old or for everyone. Its
// next prompt brings it. One held for r was for it when it was made, though r
// may not be the newest on its workstream any more.
func (s *Server) pastFor(r store.TabRecord, p work.Post, newest, held bool) bool {
	c := r.Claude
	if r.Kind != "claude" || c == nil || c.State != "" || c.Rested.IsZero() {
		return false
	}
	return !work.Names(p.Affects, r.Key, newest || held) || s.now().Sub(time.Unix(p.At, 0)) > pastAfter
}
