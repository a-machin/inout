package server

// This file is a Claude tab whose resume exited straight away as InOut brought
// it back. It goes to the tab history marked to be tried once more, and the
// next start reopens it.

import (
	"errors"
	"log"
	"slices"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

// failedResume reports whether e, a tab whose program has just exited, is a
// Claude a start resumed that stopped straight away by itself. One that Reopen
// opened isn't, so nothing is tried twice. ts.mu must be held.
func (ts *Tabs) failedResume(e *entry) bool {
	return e.atStart && e.quickEnd() && !e.hungUp && e.why == "" && ts.triesAgain(e.tab.Record)
}

// quickEnd reports whether e is a Claude resumed less than quickExit ago that
// nobody has ended by hand since.
func (e *entry) quickEnd() bool {
	return (e.claudeEnd == nil || !e.claudeEnd.byUser) && !e.resumedAt.IsZero() && time.Since(e.resumedAt) < quickExit
}

// triesAgain reports whether r is a tab that a later start may try to resume
// again: not the main harness, which InOut opens afresh.
func (ts *Tabs) triesAgain(r store.TabRecord) bool {
	return ts.cfg().ReopenTabs && r.InBar() && r.Role != roles.Harness && resumesClaude(r)
}

// sayFailed tells windows that the Claude of r stopped as it was resumed, and
// whether that was the second time.
func (ts *Tabs) sayFailed(r store.TabRecord, again bool) {
	name := claude.OneLine(r.Name)
	if again {
		ts.tellRestore(name + "'s Claude stopped straight away again, so InOut won't try it any more")
		return
	}
	ts.tellRestore(name + "'s Claude stopped straight away. \"" + keys.TabHistory.Label() + "\" in the palette has it, and InOut tries it once more the next time it starts")
}

// takeRetries is the ids of the closed tabs an earlier start left to be tried
// again, the last to close first: each goes back after the tab it sat after, so
// ones that sat together come back in the order they had.
func (ts *Tabs) takeRetries() []string {
	var ids []string
	for _, c := range ts.ClosedTabs() {
		if c.Retry {
			ids = append(ids, c.Record.ID)
		}
	}
	return ids
}

// retryResumes reopens the tabs takeRetries found as this start began, once
// the saved tabs are back, and tells reopened of each. Each loses its mark
// first, so it's only ever tried once. One that can't come back as it was
// stays in the tab history: its conversation or project has gone or been
// closed, its project has another main agent, or reopenTabs is off.
func (ts *Tabs) retryResumes(reopened func(Reopened)) {
	for _, id := range ts.retries {
		closed := ts.ClosedTabs()
		i := slices.IndexFunc(closed, func(c closedTab) bool { return c.Record.ID == id && c.Retry })
		if i < 0 {
			continue // reopened by hand
		}
		r, first := closed[i].Record, closed[i].After == ""
		if ts.isClosed() {
			return
		}
		if ts.canRetry(r) {
			ts.waitClaudeTurn()
			if ts.isClosed() {
				return // the next start tries it
			}
		}
		mark := func(retry bool) {
			ts.closedTabs.change(func(c closedTab) bool { return c.Record.ID == id }, func(c *closedTab) { c.Retry = retry })
		}
		mark(false)
		if !ts.canRetry(r) {
			continue
		}
		got, err := ts.reopen(id, 0, "", true, whereItWas, "")
		if errors.Is(err, errStopping) || errors.Is(err, errStillComing) {
			mark(true) // its Claude was never started, so the next start tries it
			continue
		}
		if err != nil {
			log.Printf("server: tab %s can't be tried again: %v", id, err)
			ts.sayFailed(r, true)
			continue
		}
		if first && !got.Existing {
			ts.Move(got.Tab.Record.ID, 0)
		}
		if reopened != nil {
			reopened(got)
		}
	}
}

func (ts *Tabs) canRetry(r store.TabRecord) bool {
	ts.mu.Lock()
	live, archived := ts.projectLive, ts.projectArchived
	ts.mu.Unlock()
	p := r.ProjectID
	if p != "" && (live != nil && !live(p) || archived != nil && archived(p) || r.Key == "main" && ts.mainID(p) != "") {
		return false
	}
	return ts.triesAgain(r) && ts.hasConversation(r)
}
