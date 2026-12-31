package server

// This file is the order a starting server brings its tabs back in, and how
// far apart it starts their Claudes: what's on screen first, with no wait,
// then the tabs the user was in last.

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"math"
	"os"
	"slices"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

// comebackOrder is records in the order to bring them back in. Panels and
// plugins' own tabs come first: neither can open until its record is reached.
// Then the main harness, which a window opens on when nothing waits on the user,
// then the rest as the user was last in them, and in the order given.
func comebackOrder(records []store.TabRecord) []store.TabRecord {
	last := lastIn()
	place := func(r store.TabRecord) int {
		switch {
		case r.PanelOf != "" || r.SpaceTab():
			return 0
		case r.Role == roles.Harness:
			return 1
		}
		return 2
	}
	out := slices.Clone(records)
	slices.SortStableFunc(out, func(a, b store.TabRecord) int {
		return cmp.Or(cmp.Compare(place(a), place(b)), cmp.Compare(last[b.ID], last[a.ID]))
	})
	return out
}

// lastIn says how lately the user was in each tab, by id, more being later: the
// sessions a window last visited, then any other it has a time for. The window
// keeps both (appState in internal/app).
func lastIn() map[string]int64 {
	var seen struct {
		Recent       []string         `json:"recent"`
		NotesVisited map[string]int64 `json:"notesVisited"`
	}
	b, err := os.ReadFile(paths.AppState())
	if err == nil {
		err = json.Unmarshal(b, &seen)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("server: %s doesn't read, so tabs come back in their order: %v", paths.AppState(), err)
	}
	last := map[string]int64{}
	for id, at := range seen.NotesVisited {
		last[id] = at
	}
	for i, id := range seen.Recent {
		last[id] = math.MaxInt64 - int64(i)
	}
	return last
}

// shownOrder is the tabs of a window's show, the one with the keys first.
func shownOrder(shown []protocol.ShownTab, focused string) []string {
	var ids []string
	if focused != "" {
		ids = append(ids, focused)
	}
	for _, s := range shown {
		if s.Tab != "" && s.Tab != focused {
			ids = append(ids, s.Tab)
		}
	}
	return ids
}

// onScreen notes that a window now shows tabs ids, the one with the keys first:
// those still to be brought back are next, without waiting for a turn. Those
// it showed before come after them.
func (ts *Tabs) onScreen(ids ...string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if len(ts.returning) == 0 {
		return
	}
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !ts.returning[id] })
	before := slices.DeleteFunc(ts.wanted, func(id string) bool { return !ts.returning[id] || slices.Contains(ids, id) })
	ts.wanted, ts.shownNow = append(ids, before...), len(ids)
	if len(ids) > 0 {
		ts.wakeRestore()
	}
}

// wakeRestore has a restore that's waiting for a turn look again.
func (ts *Tabs) wakeRestore() {
	select {
	case ts.wake <- struct{}{}:
	default: // it's to look again already
	}
}

// nextBack takes the record to bring back next out of left, waiting for a
// Claude's turn when all that's left needs one. run.shown says whether it's on
// screen. ok is false once the Tabs is finished with. starts keeps what
// startsClaude said of each record.
func (ts *Tabs) nextBack(left *[]store.TabRecord, run *restoreRun, starts map[string]bool) (rec store.TabRecord, ok bool) {
	take := func(i int) (store.TabRecord, bool) {
		r := (*left)[i]
		*left = slices.Delete(*left, i, i+1)
		return r, true
	}
	needsTurn := func(r store.TabRecord) bool {
		is, known := starts[r.ID]
		if !known {
			is = ts.startsClaude(run, r)
			starts[r.ID] = is
		}
		return is
	}
	for !ts.isClosed() {
		ts.mu.Lock()
		wanted, shown := slices.Clone(ts.wanted), ts.shownNow
		ts.mu.Unlock()
		order := make([]int, 0, len(*left)) // places in left, what's wanted first
		onNow := 0                          // how many of them are on screen
		for n, id := range wanted {
			if i := slices.IndexFunc(*left, func(r store.TabRecord) bool { return r.ID == id }); i >= 0 {
				order = append(order, i)
				if n < shown {
					onNow++
				}
			}
		}
		for i := range *left {
			if !slices.Contains(order, i) {
				order = append(order, i)
			}
		}
		now := time.Now()
		wait := ts.turnIn(false, now)
		for n, i := range order {
			turn := wait
			if n < onNow {
				turn = ts.turnIn(true, now)
			}
			// While a turn is due nobody is asked: a restore that only finds
			// its programs running knocks on each holder once.
			if turn > 0 && needsTurn((*left)[i]) {
				wait = min(wait, turn)
				continue
			}
			run.shown = n < onNow
			return take(i)
		}
		select {
		case <-ts.finished:
		case <-ts.wake:
		case <-time.After(wait):
		}
	}
	return rec, false
}

// startsClaude reports whether bringing rec back will start a Claude, or
// another agent on its conversation, which waits for its turn: not one that
// still runs, or whose program has ended.
func (ts *Tabs) startsClaude(run *restoreRun, rec store.TabRecord) bool {
	rec = asClaude(rec)
	if rec.Kind != "claude" && !(rec.Kind == "shell" && rec.Resume != "") && agentConversation(rec) == "" {
		return false
	}
	if rec.PanelOf != "" || !ts.reopens(run, rec) || ts.closing(rec.ID) {
		return false
	}
	if _, err := os.Stat(paths.HolderExit(rec.ID)); err == nil && rec.Replacing == "" {
		return false
	}
	return !ts.staysAsleep(rec) && !answers(paths.HolderSocket(rec.ID))
}

// staysAsleep reports whether rec comes back asleep, with no Claude started: it
// was, or its worktree has gone.
func (ts *Tabs) staysAsleep(rec store.TabRecord) bool {
	return rec.Asleep && rec.Claude != nil && ts.hasConversation(rec) || ts.stranded(rec)
}

// turnIn is how long it is from now until a Claude may be started again: the
// gap after the last, or half that once the last one's session has started. On
// a busy Mac that takes longer than the gap. One on screen has no turn to wait
// for, but for half a gap after the last one started that was.
func (ts *Tabs) turnIn(onScreen bool, now time.Time) time.Duration {
	ts.claudeMu.Lock()
	defer ts.claudeMu.Unlock()
	gap, since := ts.claudeGap, ts.lastClaude
	switch {
	case onScreen:
		gap, since = gap/2, ts.lastShown
	case ts.lastUp:
		gap /= 2
	}
	return max(gap-now.Sub(since), 0)
}

// claudeStarted notes that tab id's Claude is being started, for the next one's
// turn. shown is that it's on screen.
func (ts *Tabs) claudeStarted(id string, shown bool, now time.Time) {
	ts.claudeMu.Lock()
	defer ts.claudeMu.Unlock()
	if now.After(ts.lastClaude) { // else a reload has taken a turn still to come
		ts.lastClaude = now
	}
	ts.lastClaudeTab, ts.lastUp = id, false
	if shown {
		ts.lastShown = now
	}
}

// claudeUp notes that tab id's Claude says its session has started.
func (ts *Tabs) claudeUp(id string) {
	ts.claudeMu.Lock()
	defer ts.claudeMu.Unlock()
	if id == ts.lastClaudeTab {
		ts.lastUp = true
		ts.wakeRestore() // the next one's turn is sooner
	}
}

// isUp reports whether the last Claude a restore started has said so.
func (ts *Tabs) isUp() bool {
	ts.claudeMu.Lock()
	defer ts.claudeMu.Unlock()
	return ts.lastUp
}
