package server

// This file finds a Claude that asks something before its first hook, such as
// whether to trust the folder. Nothing but its screen says so. InOut only marks
// it as needing the user, and never answers.

import (
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

// mayAskAtStart reports whether r is a Claude that no hook has come from since
// it started. One that had stopped on an error needs the user already, and going
// back to that would be told as another.
func mayAskAtStart(r store.TabRecord) bool {
	c := r.Claude
	return r.Kind == "claude" && !r.Asleep && !r.Waking && !r.Closing && r.Replacing == "" &&
		(c == nil || c.PID == 0 && (c.State == "" || c.State == claude.Paused || c.AtStart))
}

// startAsk is what the choice on rows, a screen, asks, "" with none up.
func startAsk(rows []string) string {
	at := len(rows) - 1
	for at >= 0 && !picked.MatchString(rows[at]) {
		at--
	}
	if at < 0 {
		return ""
	}
	if _, open := promptBox(rows); open {
		return ""
	}
	for i := at - 1; i >= 0 && !boxRule.MatchString(rows[i]); i-- {
		line := strings.Trim(rows[i], " \t│")
		if strings.HasSuffix(line, "?") || strings.HasSuffix(line, ":") {
			return claude.OneLine(line)
		}
	}
	return "a question on its screen"
}

// neverBegan reports whether r's Claude is a new one that no hook has come
// from, whether or not it's marked for what it asks.
func neverBegan(r store.TabRecord) bool { return r.Claude == nil || r.Claude.NeverBegan() }

// startLook is what a look at a Claude's screen saw it ask, and the look before.
type startLook struct{ asks, was string }

// findStartAsks marks each Claude that has asked the same at its start for two
// looks running, and takes the mark off one that has asked nothing for two.
func (ts *Tabs) findStartAsks() {
	type look struct {
		id string
		tm *term.Term
	}
	ts.mu.Lock()
	var looks []look
	for id, e := range ts.tabs {
		if mayAskAtStart(e.tab.Record) && e.tab.Term != nil && e.restart == nil && !e.reloading && !e.leftHalf {
			looks = append(looks, look{id, e.tab.Term})
		} else {
			e.startLook = startLook{}
		}
	}
	ts.mu.Unlock()
	for _, l := range looks {
		asks := startAsk(l.tm.SolidLines())
		var after store.TabRecord
		var was claude.State
		changed := false
		ts.update(l.id, func(r *store.TabRecord) bool {
			e := ts.tabs[l.id] // update holds ts.mu
			if e.tab.Term != l.tm || !mayAskAtStart(*r) {
				return false // a hook, or something else, moved it on meanwhile
			}
			e.startLook = startLook{asks, e.startLook.asks}
			if e.startLook.was != asks {
				return false // it may be part way through drawing
			}
			c := claude.Session{ID: r.ClaudeSession}
			if r.Claude != nil {
				c = *r.Claude
			}
			switch {
			case asks != "" && (!c.AtStart || c.NeedsYou != asks):
				was, c = c.State, claude.AsksAtStart(c, asks, time.Now())
			case asks == "" && c.AtStart:
				was = c.State
				if c.NeverBegan() && c.Look == "" {
					r.Claude = nil // as it was
					after, changed = cloneRecord(*r), true
					return true
				}
				c = claude.StartOver(c)
			default:
				return false
			}
			r.Claude = &c
			after, changed = cloneRecord(*r), true
			return true
		})
		if !changed {
			continue
		}
		ts.tellHook(l.id, claude.Event{}, after, was)
		// A hook may have come since.
		if now := ts.Get(l.id); asks != "" && now != nil && now.Record.Claude != nil && now.Record.Claude.AtStart {
			ts.tell(l.id, newsNeedsYou, after)
		}
	}
}
