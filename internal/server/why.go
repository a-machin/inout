package server

// This file is why each tab closed, and the permanent record of the tabs in
// the bar: what is written to it, and finding a closed tab in it.

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"syscall"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// Why a tab closed, where nothing more is known.
const (
	whyWindow   = "closed from the window"
	whyArchived = "its project was archived"
	whyGo       = "you picked another go at the job"
	whyFinished = "its project was finished, so it was closed"
	whyQuit     = "InOut was quit"
	whyInOut    = "closed by InOut"
	whyLost     = "its program was lost while InOut wasn't running, and reopenTabs is off"
	whyUnseen   = "it wasn't in tabs.json when InOut started, and nothing saw it close"
)

// claudeEnd is how a tab's Claude ended: how, in words; whether A ended it;
// whether it was the tab's own program, so the tab closes with it; and
// whether the news of it has been told.
type claudeEnd struct {
	how                   string
	byUser, program, told bool
}

// claudeGone is a Claude found gone with no SessionEnd.
const claudeGone = "Claude stopped without saying why"

// sessionEnded is how a Claude ended whose SessionEnd gave reason, named by
// what A typed when that's what it means.
func sessionEnded(reason string) string {
	switch reason {
	case "":
		reason = "no reason given"
	case "prompt_input_exit":
		reason = "/exit"
	case "clear", "logout", "resume":
		reason = "/" + reason
	}
	return "Claude ended (" + claude.OneLine(reason) + ")"
}

// exitedWith is what became of a program that exited with code, which is 128
// and the signal for one a signal ended, and below 0 when it isn't known.
func exitedWith(code int) string {
	switch {
	case code < 0:
		return "its program exited"
	case code > 128 && code < 160:
		return fmt.Sprintf("its program exited with status %d (%v)", code, syscall.Signal(code-128))
	}
	return fmt.Sprintf("its program exited with status %d", code)
}

// closeReason is why e's tab is closing: what asked for it, else how the
// Claude it ran ended, else how, which is what became of its program. ts.mu
// must be held.
func closeReason(e *entry, how string) string {
	end := e.claudeEnd
	switch {
	case e.why != "":
		return e.why
	case e.hungUp:
		return whyInOut
	case end != nil && end.program:
		return end.how + ", " + how
	case e.tab.Record.Claude != nil && startedAsClaude(e.tab.Record.Argv):
		return claudeGone + ", " + how
	}
	return how
}

// closedBy is why a tab closed that caller, a tab's id or "", closed with
// the close_tab tool.
func (s *Server) closedBy(caller string) string {
	if tab := s.tabs.Get(caller); tab != nil {
		return fmt.Sprintf("close_tab, by tab %s (%s)", claude.OneLine(tab.Record.Name), caller)
	}
	return "close_tab"
}

// forRecord is the tabs of records that are in the bar, as the permanent
// record keeps them.
func forRecord(records []store.TabRecord) []store.TabRecord {
	var out []store.TabRecord
	for _, r := range records {
		if r.InBar() {
			kept := closedRecord(r)
			kept.Order = r.Order
			out = append(out, kept)
		}
	}
	return out
}

// entry is c as the permanent record keeps it.
func (c closedTab) entry() store.TabEntry {
	r := c.Record
	r.Order = c.order
	return store.TabEntry{At: c.At, Record: r, Reason: c.Reason, Colour: c.Colour, After: c.After}
}

// recordClosed puts c, a tab that closed, in the permanent record and the
// server's log, if it was in the bar. ts.mu must not be held.
func (ts *Tabs) recordClosed(c closedTab) {
	if !c.inBar {
		return
	}
	ts.record.Closed(c.entry())
	log.Printf("server: tab %s (%s) closed: %s", c.Record.ID, claude.OneLine(c.Record.Name), claude.OneLine(c.Reason))
}

// forgetOpen takes off the closed tabs those that are among records, open
// again, or that were reopened: a server that died part-way through bringing
// tabs back, or a reopen, can leave them on both.
func (ts *Tabs) forgetOpen(records []store.TabRecord) {
	open := map[string]bool{}
	for _, r := range records {
		open[r.ID] = true
	}
	ts.closedTabs.remove(func(c closedTab) bool {
		e, _ := ts.record.Get(c.Record.ID)
		return open[c.Record.ID] || e.Event == store.TabReopened
	})
}

// comingIn reports whether a tab still to be brought back, or held aside, is
// in Claude conversation session.
func (ts *Tabs) comingIn(session string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for id := range ts.returning {
		if ts.comingLocked(id) && resumes(ts.pending[id]) == session {
			return true
		}
	}
	for _, r := range ts.heldAside {
		if resumes(r) == session {
			return true
		}
	}
	return false
}

// keepInRecord adds the closed tabs the permanent record has never had (an
// older build closed them), so falling off the list doesn't lose them.
func (ts *Tabs) keepInRecord() {
	var missing []store.TabEntry
	for _, c := range ts.ClosedTabs() {
		if _, ok := ts.record.Get(c.Record.ID); !ok {
			missing = append(missing, c.entry())
		}
	}
	if len(missing) > 0 {
		ts.record.Closed(missing...)
	}
}

// everClosed is the closed tabs with those only the permanent record still
// has after them, newest first.
func (ts *Tabs) everClosed() []protocol.ClosedTab {
	var out []protocol.ClosedTab
	for _, c := range ts.everClosedTabs() {
		out = append(out, c.info())
	}
	return out
}

func (ts *Tabs) everClosedTabs() []closedTab {
	out := slices.Clone(ts.ClosedTabs())
	have := map[string]bool{}
	for _, c := range out {
		have[c.Record.ID] = true
	}
	for _, e := range ts.record.List() {
		if !have[e.Record.ID] && !ownKind(e.Record) {
			out = append(out, fromEntry(e))
		}
	}
	return out
}

func fromEntry(e store.TabEntry) closedTab {
	c := closedTab{Record: e.Record, Colour: e.Colour, After: e.After, At: e.At, Reason: e.Reason, order: e.Record.Order, inBar: true}
	c.Record.Order = 0
	return c
}

// errReopening is a reopen of a tab another is reopening.
var errReopening = errors.New("it is already being reopened")

// claim takes closed tab id for one reopen, reporting false when another has
// it: two at once would open it twice. release lets it go.
func (ts *Tabs) claim(id string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.reopening[id] {
		return false
	}
	ts.reopening[id] = true
	return true
}

func (ts *Tabs) release(id string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	delete(ts.reopening, id)
}

// fromRecord finds the closed tab with the old id in the permanent record
// and claims it, for Reopen. When it's open, under that id or as the tab it
// was reopened as since, open is that tab and nothing is claimed.
func (ts *Tabs) fromRecord(id string) (c closedTab, open *Tab, ok bool, err error) {
	now := ts.record.Now(id)
	if !ts.claim(now) {
		return c, nil, false, errReopening
	}
	defer func() {
		if !ok {
			ts.release(now)
		}
	}()
	// Now again, as another reopen may have finished since it was asked.
	if tab := ts.Get(ts.record.Now(now)); tab != nil {
		return c, tab, false, nil
	}
	e, found := ts.record.Get(now)
	switch {
	case !found || e.Event != store.TabClosed:
		return c, nil, false, nil
	case ownKind(e.Record):
		return c, nil, false, fmt.Errorf("that was the %s, which InOut opens itself", e.Record.Kind)
	case e.Reason == whyUnseen && answers(paths.HolderSocket(now)):
		return c, nil, false, fmt.Errorf("its program is still running, in holder %s, so it can't be started a second time", now)
	}
	return fromEntry(e), nil, true, nil
}
