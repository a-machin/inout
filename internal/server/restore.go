package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	mrand "math/rand"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/emoji"
	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/starting"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

// claudeGap is how far apart restored Claude tabs start at most, so a restore
// of many doesn't start them all at once (see turnIn).
var claudeGap = 1500 * time.Millisecond // shorter in tests

// errGone means the tab's program has exited: there is nothing to bring back.
// Returned bare, or as an exitedError, it means the holder's exit file was
// found or there is nothing to start again (see onlyGone); launch wraps it when
// a program it just started exited at once.
var errGone = errors.New("the program has exited")

// errUnreachable means the tab's holder is running but this server can't
// talk to it (a protocol version it doesn't know, or no Hello in time).
// The program is still running, so the tab must not be restored over it.
var errUnreachable = errors.New("the holder is running but can't be spoken to")

// errLost means the tab's holder has gone without an exit file (its program
// was lost, as after a Mac restart) and reopenTabs is off, so it isn't
// started again.
var errLost = errors.New("the program was lost and reopenTabs is off")

// errShut is bringBack's for a tab closed while it waited to be brought back:
// nothing is started for it.
var errShut = errors.New("the tab was closed before it was brought back")

// exitedError is an errGone that knows the status its program exited with.
type exitedError struct{ code int }

func (e exitedError) Error() string        { return errGone.Error() }
func (e exitedError) Is(target error) bool { return target == errGone }

// readExit is what the exit file at path says: an exitedError, or a bare
// errGone when it doesn't read.
func readExit(path string) error {
	var got struct {
		Code *int `json:"code"`
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &got) != nil || got.Code == nil {
		return errGone
	}
	return exitedError{*got.Code}
}

// exitOf is readExit for tab rec, whose program is remembered for what it left
// running, as it can have ended before the server knew of it.
func (ts *Tabs) exitOf(rec store.TabRecord) error {
	var got struct {
		PID int `json:"pid"` // none from an older holder, or when it couldn't be run
	}
	if b, err := os.ReadFile(paths.HolderExit(rec.ID)); err == nil && json.Unmarshal(b, &got) == nil {
		ts.programs.noteEnded(got.PID)
	}
	return readExit(paths.HolderExit(rec.ID))
}

// onlyGone reports whether err says no more than that the program has
// exited: a bare errGone or an exitedError, not one launch wrapped.
func onlyGone(err error) bool {
	_, exited := err.(exitedError)
	return exited || err == errGone
}

// goneHow is what became of the program err, an onlyGone, is about.
func goneHow(err error) string {
	if e, ok := err.(exitedError); ok {
		return exitedWith(e.code)
	}
	return exitedWith(-1)
}

// Start brings back the saved tabs when the server starts, those on screen
// and last used first (see comebackOrder). A tab
// whose holder answers is reattached (its program kept running); one whose
// holder left an exit file, or that can't be brought back, goes to the tab
// history; one whose holder runs but can't be
// spoken to is held aside (kept in tabs.json, tried again next Start); any
// other is restored with a new program, or with reopenTabs off goes to the
// tab history instead (a float or panel is dropped), unless a float of its
// still runs. Restored Claude tabs
// start up to 1.5 s apart, so Start can take a while. Until Start reaches a record
// it is still saved as it was, and Start stops once DetachAll or CloseAll is
// called.
func Start(t *Tabs, records []store.TabRecord) {
	t.restore(prepareStart(t, records))
	t.retryResumes(nil)
}

// prepareStart is the quick part of Start: it takes every record into
// pending, so a save (DetachAll's included) keeps them all from here on,
// and prunes the holder files of tabs no record names. It returns the
// records in Order, for restore to bring back.
func prepareStart(t *Tabs, records []store.TabRecord) []store.TabRecord {
	records = slices.Clone(records)
	slices.SortStableFunc(records, func(a, b store.TabRecord) int { return a.Order - b.Order })
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.startedAt = time.Now().UnixMilli()
	was := records
	records, extra := oldNotes(was)
	t.extraNotes = extraProjects(was, extra)
	if t.cfg().TabIcons != "off" {
		dedupeEmoji(records, t.rand())
	}
	keep := map[string]bool{}
	for _, rec := range records {
		t.pending[rec.ID] = rec
		if rec.PanelOf == "" {
			t.returning[rec.ID] = true
		}
		keep[rec.ID] = true
	}
	for id := range t.tabs {
		keep[id] = true
	}
	for id := range t.heldAside {
		keep[id] = true
	}
	t.mu.Unlock()
	pruneHolderFiles(keep)
	t.record.Begin(forRecord(records), whyUnseen)
	t.forgetOpen(records)
	t.retries = t.takeRetries()
	t.keepInRecord()
	return records
}

// asFloatShells is records with every shell that belonged to a tab, as builds
// before this had them, made one that belongs to a float: to its owner's
// project, or to no one when the owner is at the top level (the main harness)
// or has gone. A pin's tab and a plugin's space stay their tab's. Done again
// it changes nothing, so a start that stops part-way is safe.
func asFloatShells(records []store.TabRecord) []store.TabRecord {
	projectOf := map[string]string{}
	for _, r := range records {
		projectOf[r.ID] = r.ProjectID
	}
	out := slices.Clone(records)
	for i, r := range out {
		if r.FloatOf != "" && r.Space == "" && r.Pin == "" {
			out[i].FloatShell, out[i].ProjectID, out[i].FloatOf = true, projectOf[r.FloatOf], ""
		}
	}
	return out
}

// dedupeEmoji gives the tabs in records an emoji each (floats and panels
// have none), in Order: an empty one, one the set no longer has, or one a
// tab above holds is replaced.
func dedupeEmoji(records []store.TabRecord, r *mrand.Rand) {
	var listed []int
	var have []string
	for i, rec := range records {
		if rec.InBar() {
			listed = append(listed, i)
			have = append(have, rec.Emoji)
		}
	}
	for n, e := range emoji.Dedupe(have, r) {
		records[listed[n]].Emoji = e
	}
}

// restoreRun is where a restore has got to: reopened and fresh are what it
// has done so far (the tabs in
// the bar it started programs for again, and of those the Claude tabs that
// started fresh as their conversation had gone). keep is the tabs restored
// even with reopenTabs off, as a float of theirs still runs.
type restoreRun struct {
	keep            map[string]bool
	shown           bool // the one it's bringing back is on screen
	reopened, fresh int
	ended           int // tabs in the bar whose programs had ended, or that couldn't be brought back
	// aside waits for each start that macOS held up, counts what came of it, and
	// reports false once the Tabs is finished with.
	aside []func() bool
}

// reopens reports whether restore starts rec's program again should it
// have been lost: always with reopenTabs on, and with it off only for a tab
// with a float whose program still runs, which would otherwise be closed
// with it, and for the forum, board and notes tabs, which are InOut's own.
func (ts *Tabs) reopens(run *restoreRun, rec store.TabRecord) bool {
	return ts.cfg().ReopenTabs || run.keep[rec.ID] || rec.Replacing != "" || rec.Kind == "forum" || rec.Kind == "board" || rec.Kind == "notes"
}

// ownersOfRunningFloats is the tabs among records with a float whose holder
// answers, so its program still runs.
func ownersOfRunningFloats(records []store.TabRecord) map[string]bool {
	keep := map[string]bool{}
	for _, rec := range records {
		if rec.FloatOf != "" && answers(paths.HolderSocket(rec.ID)) {
			keep[rec.FloatOf] = true
		}
	}
	return keep
}

// news is what a toast says once a restore finishes, or "" when it started
// no program again.
func (t *restoreRun) news() string {
	if t.reopened == 0 {
		return ""
	}
	text := fmt.Sprintf("Reopened %d tabs", t.reopened)
	if t.reopened == 1 {
		text = "Reopened 1 tab"
	}
	switch {
	case t.fresh == 1:
		text += " · 1 started fresh, its conversation had gone"
	case t.fresh > 1:
		text += fmt.Sprintf(" · %d started fresh, their conversation had gone", t.fresh)
	}
	return text
}

// restore is the slow part of Start: it brings back the records
// prepareStart took, one at a time but for any macOS holds up the start of
// (see startNext), stopping once the Tabs is finished with.
// Windows are told once, at the end, of the tabs it put in the tab history,
// and, when it started programs again, of how many.
func (ts *Tabs) restore(records []store.TabRecord) {
	began := time.Now()
	// The tab above each in the bar, for the tab history.
	after, above := map[string]string{}, ""
	for _, rec := range records {
		after[rec.ID] = above
		if rec.InBar() {
			above = rec.ID
		}
	}
	run := &restoreRun{}
	if !ts.cfg().ReopenTabs {
		run.keep = ownersOfRunningFloats(records)
	}
	defer ts.closedNews()
	defer func() {
		if text := run.news(); text != "" {
			ts.tellRestore(text)
		}
		switch {
		case run.ended == 1:
			ts.tellRestore("1 tab had ended. \"" + keys.TabHistory.Label() + "\" in the palette has it")
		case run.ended > 1:
			ts.tellRestore(fmt.Sprintf("%d tabs had ended. %q in the palette has them", run.ended, keys.TabHistory.Label()))
		}
	}()
	left, starts := comebackOrder(records), map[string]bool{}
	for len(left) > 0 {
		rec, ok := ts.nextBack(&left, run, starts)
		if !ok || !ts.startNext(rec, after[rec.ID], run) {
			return
		}
	}
	for _, wait := range run.aside {
		if !wait() {
			return
		}
	}
	if len(records) > 0 {
		log.Printf("server: %d saved tabs dealt with in %.1f s, %d of them started again", len(records), time.Since(began).Seconds(), run.reopened)
	}
	ts.closeOrphanFloats()
	ts.markDirty()
}

// startNext is startOne, but when macOS holds up the start of rec's program it
// goes on without waiting for it: every other tab would wait too. What comes of
// it is counted once it's known (see aside).
func (ts *Tabs) startNext(rec store.TabRecord, after string, run *restoreRun) bool {
	one := *run // its own, as the next may be going at the same time
	one.reopened, one.fresh, one.ended, one.aside = 0, 0, 0, nil
	held, done := make(chan struct{}), make(chan bool, 1)
	ts.mu.Lock()
	ts.whenHeld[rec.ID] = held
	ts.mu.Unlock()
	go func() { done <- ts.startOne(rec, after, &one) }()
	count := func() {
		ts.mu.Lock()
		delete(ts.whenHeld, rec.ID)
		ts.mu.Unlock()
		run.reopened, run.fresh, run.ended = run.reopened+one.reopened, run.fresh+one.fresh, run.ended+one.ended
	}
	select {
	case ok := <-done:
		count()
		return ok
	case <-held:
		run.aside = append(run.aside, func() bool { ok := <-done; count(); return ok })
		return true
	}
}

// startHeld is macOS holding up the start of tab id's program.
func (ts *Tabs) startHeld(id string) {
	log.Printf("server: macOS is holding up the start of tab %s", id)
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if held := ts.whenHeld[id]; held != nil {
		close(held)
		delete(ts.whenHeld, id)
	}
}

// tellRestore has text, what a restore did, toasted; it waits for
// onRestoreNews when nothing listens yet.
func (ts *Tabs) tellRestore(text string) {
	ts.sayMu.Lock()
	defer ts.sayMu.Unlock()
	if ts.restoreSay == nil {
		ts.unsaid = append(ts.unsaid, text)
		return
	}
	ts.restoreSay(text)
}

// onRestoreNews has f told what each restore did, starting with what it
// said before f was set. f must not wait.
func (ts *Tabs) onRestoreNews(f func(text string)) {
	ts.sayMu.Lock()
	defer ts.sayMu.Unlock()
	ts.restoreSay = f
	for _, text := range ts.unsaid {
		f(text)
	}
	ts.unsaid = nil
}

// startOne brings back one of Start's records, counting it in run when its
// program was started again. after is the bar tab above it in the saved
// order, for the tab history should its program have been lost. It reports
// false once the Tabs is finished with.
func (ts *Tabs) startOne(saved store.TabRecord, after string, run *restoreRun) bool {
	ended := false
	defer func() { // once startMu is released, as what it tells writes to disk
		if ended {
			ts.markDirty() // a server that stops now mustn't have it in tabs.json too
			ts.tellEnded(saved.ID)
		}
	}()
	ts.startMu.RLock()
	defer ts.startMu.RUnlock()
	if ts.isClosed() || ts.isLeaving() {
		return false
	}
	turn := func() { ts.claudeStarted(saved.ID, run.shown, time.Now()) } // nextBack has waited for it
	tm, rec, launched, fresh, err := ts.bringBack(saved, ts.reopens(run, saved), turn)
	ts.mu.Lock()
	if p, ok := ts.pending[saved.ID]; ok {
		// What was closed, renamed, grouped, moved or given an emoji while it was coming back.
		for _, r := range []*store.TabRecord{&saved, &rec} {
			r.Name, r.Renamed, r.Order, r.Closing, r.ClosingWhy = p.Name, p.Renamed, p.Order, p.Closing, p.ClosingWhy
			r.ProjectID, r.Key, r.Group = p.ProjectID, p.Key, p.Group
			r.Parent, r.OpenedBy = p.Parent, p.OpenedBy
			r.Emoji = p.Emoji
		}
	}
	listed := ts.returning[saved.ID] && !saved.Closing // Close said it was removed
	gone := func() {                                   // windows had it listed
		if listed {
			ts.removed(saved)
		}
	}
	switch {
	case errors.Is(err, errUnreachable):
		ts.reachedLocked(rec.ID)
		ts.heldAside[rec.ID] = saved
		unknown := ts.extraNotes[rec.ID].any
		ts.mu.Unlock()
		if unknown {
			log.Printf("server: tab %s has notes open and can't be told to close, and whose they are isn't known, so other notes open without waiting for it", rec.ID)
		}
		log.Printf("server: tab %s is held aside and will be tried again next start: %v", rec.ID, err)
		gone()
		return true
	case err != nil && !exitedItself(err) && (ts.closed || ts.detaching):
		// DetachAll or CloseAll came first: it stays saved, for the next server.
		ts.mu.Unlock()
		return false
	case errors.Is(err, errShut) || onlyGone(err) && saved.Closing:
		ts.reachedLocked(rec.ID)
		closed := ts.keepClosingLocked(saved, after)
		ts.mu.Unlock()
		ts.recordClosed(closed)
		removePinFile(rec)
		ended = true
		return true
	case errors.Is(err, errLost):
		ts.reachedLocked(rec.ID)
		// The pins of one in the bar go with it into the tab history.
		closed := ts.keepLostLocked(saved, after, whyLost, false)
		ts.mu.Unlock()
		ts.recordClosed(closed)
		removePinFile(rec)
		gone()
		ended = true
		return true
	case err != nil:
		ts.reachedLocked(rec.ID)
		why := saved.ClosingWhy
		// launch says so of a program that exited at once.
		stuck := false
		failed := errors.Is(err, errGone) && !onlyGone(err) && !saved.Closing && ts.triesAgain(rec)
		switch {
		case why != "":
		case failed:
			why = "Claude stopped straight away when InOut started"
		case onlyGone(err):
			why = "found ended when InOut started: " + goneHow(err)
			if saved.InBar() {
				run.ended++
			}
		default:
			why = "it couldn't be brought back when InOut started: " + err.Error()
			if errors.Is(err, starting.ErrStuck) {
				stuck = saved.InBar()
			} else if saved.InBar() {
				run.ended++
			}
		}
		kept := saved
		if failed {
			kept.Kind, kept.ClaudeSession, kept.Argv = rec.Kind, rec.ClaudeSession, rec.Argv // as it was resumed
		}
		closed := ts.keepLostLocked(kept, after, why, failed)
		ts.mu.Unlock()
		if failed {
			ts.sayFailed(rec, false)
		}
		if stuck {
			ts.tellRestore(claude.OneLine(saved.Name) + " couldn't be started: " + err.Error() + ". It's in Closed tabs")
		}
		ts.recordClosed(closed)
		removePinFile(rec)
		if !onlyGone(err) {
			log.Printf("server: tab %s can't be brought back: %v", rec.ID, err)
		}
		gone()
		ended = true
		return true
	case ts.closed:
		// DetachAll or CloseAll came while this one was starting: leave its
		// program running and save the record of what now runs, for the next server.
		ts.pending[rec.ID] = rec
		ts.mu.Unlock()
		tm.Detach()
		return false
	}
	ts.reachedLocked(rec.ID)
	e := ts.insertLocked(rec, tm, launched)
	e.atStart = launched
	if launched {
		e.relaunchedAt = time.Now()
	}
	_, extra := ts.extraNotes[rec.ID]
	ts.mu.Unlock()
	ts.started(e)
	if extra {
		// The project's notes are open in another editor too, or will be:
		// this one saves what it has and ends.
		log.Printf("server: tab %s has notes open that are open elsewhere too, so it's closed", rec.ID)
		go ts.CloseFor(rec.ID, "its notes are open in another editor")
	}
	archived := (rec.InBar() || rec.FloatShell || rec.SpaceTab()) && ts.inClosed(rec.ProjectID)
	if archived || rec.Closing {
		// Closed before it was back; or its project was closed then, so that
		// didn't close it and nothing shows it. (A project that archived
		// itself keeps its tabs.) A tab in the bar goes to the closed
		// tabs. On its own, as a stuck tab may not read.
		why := rec.ClosingWhy
		if !rec.Closing {
			why = whyArchived
		}
		go ts.CloseFor(rec.ID, why)
	}
	if launched && rec.InBar() && !archived && !rec.Closing {
		run.reopened++
		if fresh {
			run.fresh++
		}
	}
	return true
}

// attachWaiting lists the tabs Start hasn't reached whose programs still run,
// for CloseAll to close with the rest: windows have had them listed since the
// start, so A has quit them too. Start must have stopped (beginClosing). They
// are dialled at once, as a stuck holder takes a few seconds to give up on.
func (ts *Tabs) attachWaiting() {
	ts.mu.Lock()
	var waiting []store.TabRecord
	for id, rec := range ts.pending {
		if ts.returning[id] || rec.PanelOf != "" {
			waiting = append(waiting, rec)
		}
	}
	ts.mu.Unlock()
	var wg sync.WaitGroup
	for _, rec := range waiting {
		wg.Go(func() {
			c, err := holder.Dial(paths.HolderSocket(rec.ID))
			if err != nil {
				return // none runs, or it can't be told: it stays saved
			}
			tm := term.Attach(c, defaultCols, defaultRows, ts.cfg().Scrollback, rec.Modes, false)
			ts.mu.Lock()
			ts.reachedLocked(rec.ID)
			e := ts.insertLocked(rec, tm, false)
			if rec.Closing { // closed before it was back, not by the quit
				e.why = cmp.Or(rec.ClosingWhy, whyInOut)
			}
			ts.mu.Unlock()
			ts.started(e)
		})
	}
	wg.Wait()
}

// reachedLocked is Start having dealt with record id. ts.mu must be held.
func (ts *Tabs) reachedLocked(id string) {
	delete(ts.pending, id)
	delete(ts.returning, id)
}

// attach is rec's terminal on c, a connection to its holder, and rec as it runs on there.
func (ts *Tabs) attach(c *holder.Conn, rec store.TabRecord) (*term.Term, store.TabRecord) {
	forgetPrompts(&rec)
	if c := rec.Claude; c != nil && !c.Rested.IsZero() && !rec.Asleep {
		again := *c
		again.Rested = time.Time{} // it may have been given a prompt no server heard of
		rec.Claude = &again
	}
	return term.Attach(c, defaultCols, defaultRows, ts.cfg().Scrollback, rec.Modes, false), rec
}

// bringBack reconnects to rec's holder, or, when it has gone without an exit
// file, restores the tab in a new one. It returns errGone when the program
// exited (having deleted the exit file), errUnreachable when the holder
// runs but can't be spoken to, errShut instead of restoring a tab closed
// while it waited, and errLost instead of restoring when reopen
// is false (Start passes reopenTabs; a tab whose holder went while the
// server runs is always restored). The record returned is what now runs, launched says
// whether its program was just started, and fresh whether that was a new
// Claude because its conversation had gone. turn is called just before a
// Claude is started again, to wait until it may be.
func (ts *Tabs) bringBack(rec store.TabRecord, reopen bool, turn func()) (tm *term.Term, now store.TabRecord, launched, fresh bool, err error) {
	socket := paths.HolderSocket(rec.ID)
	c, err := holder.Dial(socket)
	if err == nil {
		tm, rec = ts.attach(c, rec)
		return tm, rec, false, false, nil
	}
	if answers(socket) {
		return nil, rec, false, false, fmt.Errorf("%w: %w", errUnreachable, err)
	}
	rec.Hints, rec.Crumb, rec.Aside, rec.About = nil, "", "", nil // its program has gone
	ts.forgetHints(rec.ID)
	exit := paths.HolderExit(rec.ID)
	if _, err := os.Stat(exit); err == nil {
		gone := ts.exitOf(rec)
		os.Remove(exit)
		if rec.Replacing == "" {
			return nil, rec, false, false, gone
		}
		reopen = true // InOut ended it, to start its program again
	}
	if rec.PanelOf != "" {
		// A panel isn't brought back once its program has gone: it starts
		// again the next time it is shown.
		return nil, rec, false, false, errGone
	}
	if rec.Server != "" {
		// Nor is a dev server, which starts when somebody asks for it.
		return nil, rec, false, false, errGone
	}
	if ts.closing(rec.ID) {
		return nil, rec, false, false, errShut
	}
	if err := ts.leaveToNext(rec.ID); err != nil {
		return nil, rec, false, false, err
	}
	if !reopen {
		return nil, rec, false, false, errLost
	}
	if rec.Pin != "" {
		// A pin's float shows its file again, while the file is there and
		// its id is one InOut made.
		if !validPinID(rec.Pin) {
			return nil, rec, false, false, errGone
		}
		if _, err := os.Stat(pinFile(rec.Pin)); err != nil {
			return nil, rec, false, false, errGone
		}
		rec, rec.Modes, rec.Replacing = inUsableDir(rec), store.Modes{}, ""
		tm, err = ts.launch(rec, "reopen")
		return tm, rec, err == nil, false, err
	}
	if rec.Space != "" && rec.Kind != "notes" {
		// A plugin's space tab runs its program again, never a shell, while
		// its plugin is turned on and still declares its space.
		if !plugin.SpaceInstalled(rec.Space) {
			return nil, rec, false, false, errGone
		}
		rec, rec.Modes, rec.Replacing = inUsableDir(rec), store.Modes{}, ""
		tm, err = ts.launch(rec, "reopen")
		return tm, rec, err == nil, false, err
	}
	rec = replaced(rec, func(r store.TabRecord) store.TabRecord {
		r, fresh = ts.restored(r)
		return r
	})
	forgetPrompts(&rec)
	rec.Draft, rec.DraftLeft, rec.ToRead = false, false, false // what was half typed went with the old program
	if rec.Kind == "claude" && !rec.Asleep || rec.Kind == agentKind {
		turn()
	}
	// Its turn can be many seconds away, and it may have been closed since, or
	// the server may be stopping.
	if ts.closing(rec.ID) || ts.stoppedBefore(rec.ID) {
		return nil, rec, false, false, errShut
	}
	if err := ts.leaveToNext(rec.ID); err != nil {
		return nil, rec, false, false, err
	}
	tm, rec, err = ts.launchAgain(rec, "reopen")
	return tm, rec, err == nil, fresh, err
}

// closing is whether tab id was closed while waiting to be brought back.
func (ts *Tabs) closing(id string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.pending[id].Closing
}

// errLeftToNext is a listed tab whose program has gone being left for the next
// server to start again, as this one is letting go of its tabs.
var errLeftToNext = errors.New("the server is stopping, so the next one starts it")

// leaveToNext leaves listed tab id, whose program has gone, to the next server
// when this one is letting go of its tabs, and says so with errLeftToNext. It's
// errGone for one closed meanwhile, and nil when the program is to be started
// here. Doing that while stopping would only hold the next server up: the
// tabs' Claudes start one by one.
func (ts *Tabs) leaveToNext(id string) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[id]
	switch {
	case e == nil:
		return nil
	case e.closing():
		return errGone
	case !ts.detaching:
		return nil
	}
	ts.leaveToNextLocked(e)
	return errLeftToNext
}

func (ts *Tabs) leaveToNextLocked(e *entry) {
	e.nextServers = true
	if r := &e.tab.Record; e.restart == nil && r.Replacing == "" { // else the reload has said
		r.Replacing = store.ReplacingAny // so it's started whatever reopenTabs says
	}
}

// stoppedBefore is whether the server began to stop before Start had brought
// back tab id. It is false for a listed tab getting its holder back, which
// would be dropped for it.
func (ts *Tabs) stoppedBefore(id string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return (ts.closed || ts.detaching) && ts.returning[id]
}

// forgetPrompts drops r's prompt lines, for a tab getting a new terminal:
// they were numbered against the old one, and the new one numbers from what
// the holder replays (or from nothing, for a program started again), so
// they would name other lines. The Session is copied, not changed in place:
// Get hands out the pointer.
func forgetPrompts(r *store.TabRecord) {
	if r.Claude == nil || r.Claude.Prompts == nil {
		return
	}
	next := *r.Claude
	next.Prompts = nil
	r.Claude = &next
}

// restored is rec as it comes back after its program was lost: Claude tabs
// resume their session (as their role again, for one started as a role), as
// does another agent's whose conversation is known (see agentAgain),
// as do shell tabs whose Claude stopped without being ended, a forum tab
// runs this build's forum program, a board tab its board program and a notes
// tab its notes editor, every other tab is a shell (which says what last ran
// in it, and doesn't run it), and a folder that no
// longer exists becomes its repo's main one, or $HOME, and is told. A session
// whose folder was a worktree that has gone comes back asleep there instead (see
// goneTree). What was known of the old program's Claude (its process,
// what it was doing) goes; what it was about stays, and so does that it had
// stopped part way (stillStopped). A Claude whose
// conversation has gone (no transcript is left to resume) starts fresh
// instead, under a new session, and fresh says so.
func (ts *Tabs) restored(rec store.TabRecord) (_ store.TabRecord, fresh bool) {
	if ts.stranded(rec) {
		if !rec.Asleep {
			ts.tellRestore(tildePath(rec.Cwd, os.Getenv("HOME")) + " has gone, so " + tabTitle(rec) + " stays asleep until you say where it opens")
		}
		return strandedRecord(rec, resumes(rec)), false
	}
	if dir, gone := insteadOf(rec); gone {
		who, what := tabTitle(rec)+" came back in ", tildePath(rec.Cwd, os.Getenv("HOME"))+" has gone"
		if rec.Kind == "shell" && !rec.Renamed { // its title is its folder
			who = "a shell came back in "
		}
		ts.tellRestore(what + ", so " + who + inFolder(dir))
	}
	rec = inUsableDir(rec)
	rec.Modes = store.Modes{}
	rec = asClaude(rec)
	if ts.staysAsleep(rec) {
		return asleepRecord(rec), false
	}
	rec.Asleep, rec.Waking = false, false
	if rec.Kind == "shell" && rec.Resume != "" {
		rec.Kind, rec.ClaudeSession = "claude", rec.Resume
	}
	rec.Resume = ""
	was := rec.Claude
	forgetClaudeProcess(&rec)
	if (rec.Kind == "claude" || agentConversation(rec) != "") && rec.Role != "" {
		if _, err := roles.Load(paths.Roles(), rec.Role); err != nil {
			// The tab still says its role, so A is told it came back
			// without it (loadRole below logs why).
			ts.tellRestore(fmt.Sprintf("%s's role file doesn't read, so %s came back without it", rec.Role, claude.OneLine(rec.Name)))
		}
	}
	switch {
	case rec.Kind == "claude" && rec.ClaudeSession != "" && resumable(rec) && ts.hasConversation(rec):
		role, _ := loadRole(rec.Role)
		rec.Argv, _ = resumeCommand(rec, role) // a Claude's doesn't fail
		stillStopped(&rec, was)
	case rec.Kind == agentKind:
		rec = ts.agentAgain(rec)
	case rec.Kind == "forum":
		rec = asForum(rec)
	case rec.Kind == "board":
		rec = asBoard(rec)
	case rec.Kind == "notes":
		rec = asNotes(rec)
	case rec.Kind == "claude":
		if rec.ClaudeSession != "" {
			fresh = true
			forgetConversation(&rec)
		}
		rec.ClaudeSession = newUUID()
		role, _ := loadRole(rec.Role)
		rec.Argv = freshClaude(rec, role)
	default:
		rec = ts.leftShell(rec)
	}
	return rec, fresh
}

// resumes is the conversation restored would resume rec in: a
// Claude tab's session, or the one a shell tab's Claude stopped in without
// being ended. Another agent's has the agent before it, so its id is never
// taken for a Claude's. It is "" for any other tab.
func resumes(rec store.TabRecord) string {
	rec = asClaude(rec)
	switch {
	case rec.Kind == "shell":
		return rec.Resume
	case rec.Kind == "claude":
		return rec.ClaudeSession
	case agentConversation(rec) != "":
		return agentIn(rec).ID() + "\x00" + rec.AgentSession
	}
	return ""
}

// hasConversation reports whether the transcript of the conversation rec's
// Claude tab was in is still there to resume: at the path its record keeps,
// else in Claude Code's projects under the Claude home. With no home folder
// to look in, it reports true.
func (ts *Tabs) hasConversation(rec store.TabRecord) bool {
	if c := rec.Claude; c != nil && c.Transcript != "" && (c.ID == "" || c.ID == rec.ClaudeSession) {
		if info, err := os.Stat(c.Transcript); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	home := ts.homeOfClaude()
	if home == "" {
		return true // nowhere to look, so resume as InOut always did
	}
	return claude.TranscriptExists(home, rec.ClaudeSession)
}

// homeOfClaude is the folder Claude Code's .claude is in, "" when there's no
// home folder.
func (ts *Tabs) homeOfClaude() string {
	if ts.claudeHome != "" {
		return ts.claudeHome
	}
	home, _ := os.UserHomeDir()
	return home
}

// forgetConversation drops what named the conversation r's Claude was in,
// for one that has gone; what it was about stays. The Session is copied,
// not changed in place.
func forgetConversation(r *store.TabRecord) {
	if r.Claude == nil {
		return
	}
	c := *r.Claude
	c.ID, c.Transcript = "", ""
	r.Claude = &c
}

// loadRole reads role from the roles folder. A role that can't be read
// (its file deleted, or edited into something that isn't a role) is
// logged and reported false, so the tab comes back as plain Claude rather
// than not at all.
func loadRole(role string) (roles.Role, bool) {
	if role == "" {
		return roles.Role{}, false
	}
	r, err := roles.Load(paths.Roles(), role)
	if err != nil {
		log.Printf("server: role %s can't be read, so its tab starts as plain Claude: %s", role, roleWhy(role, err))
		return roles.Role{}, false
	}
	return r, true
}

// launchArgv is the program rec runs when it is started: rec.Argv, and for a
// Claude tab with a name A or Claude gave it, `--name=<name>` so the session
// shows under that name in Claude's peer list. It goes in at launch, not in
// the saved Argv, so a rename is picked up the next time Claude starts and
// the positions restore reads in Argv stay as they are. It sits before a
// `--` prompt separator, which stays last. A tab with only InOut's default
// name, or whose command already names the session, runs as it is.
func launchArgv(rec store.TabRecord) []string {
	if rec.Kind != "claude" || !rec.Renamed || rec.Name == "" || len(rec.Argv) == 0 ||
		filepath.Base(rec.Argv[0]) != "claude" {
		return rec.Argv
	}
	end := len(rec.Argv)
	for i, a := range rec.Argv[1:] {
		switch {
		case a == "--":
			end = i + 1
		case a == "-n" || a == "--name" || strings.HasPrefix(a, "--name="):
			return rec.Argv
		}
		if end != len(rec.Argv) {
			break
		}
	}
	argv := slices.Clone(rec.Argv[:end])
	argv = append(argv, shippedClaude().NameArgs(rec.Name)...)
	return append(argv, rec.Argv[end:]...)
}

// forgetClaudeProcess drops what was known of the process of r's Claude
// (its pid, what it was doing) for a program started again; what it was
// about stays. The Session is copied, not changed in place.
func forgetClaudeProcess(r *store.TabRecord) {
	if r.Claude == nil {
		return
	}
	c := *r.Claude
	c.PID, c.State, c.Since, c.Turn, c.TurnEnded, c.AtStart = 0, "", time.Time{}, time.Time{}, time.Time{}, false
	c.Before, c.BeforeAt = "", time.Time{}
	c.NeedsYou, c.Stopped, c.Lifts, c.Background, c.Rested = "", "", time.Time{}, 0, time.Time{}
	c = c.NoBox()
	r.Claude = &c
}

// stillStopped has r, whose Claude is started again in the conversation it was
// in, say what was did if that had stopped on an error or A had paused it: the
// work is still part way through, until a prompt starts it again.
func stillStopped(r *store.TabRecord, was *claude.Session) {
	if was == nil {
		return
	}
	is := claude.StartOver(*was) // one that asked something as it came back
	is = is.BoxGone(time.Now())  // or that had a box up over that
	if was = &is; was.State != claude.Error && was.State != claude.Paused {
		return
	}
	c := *r.Claude
	c.State, c.Since, c.Stopped, c.Lifts = was.State, was.Since, was.Stopped, was.Lifts
	r.Claude = &c
}

// asClaude is rec as a Claude tab when it's a command tab running
// `claude --resume <session>`, so it's saved and brought back as that
// session rather than as a shell. Anything after the session (a first
// prompt) isn't sent again when it's brought back.
func asClaude(rec store.TabRecord) store.TabRecord {
	if rec.Kind == "command" && len(rec.Argv) >= 3 && filepath.Base(rec.Argv[0]) == "claude" &&
		rec.Argv[1] == "--resume" && rec.Argv[2] != "" {
		rec.Kind = "claude"
		rec.ClaudeSession = rec.Argv[2]
	}
	return rec
}

// waitClaudeTurn takes the next turn to start a Claude, claudeGap after the
// last one taken, and blocks until it comes, or until the server lets go of its
// tabs: the caller looks again whether it may start anything. It sleeps with
// claudeMu released, as a hook takes that too.
func (ts *Tabs) waitClaudeTurn() {
	ts.claudeMu.Lock()
	turn := time.Now()
	if next := ts.lastClaude.Add(ts.claudeGap); next.After(turn) {
		turn = next
	}
	ts.lastClaude, ts.lastClaudeTab, ts.lastUp = turn, "", false
	ts.claudeMu.Unlock()
	select {
	case <-ts.finished:
		ts.mu.Lock()
		detaching := ts.detaching
		ts.mu.Unlock()
		if !detaching { // InOut is being quit
			time.Sleep(time.Until(turn))
		}
	case <-time.After(time.Until(turn)):
	}
}

// relaunches is how many times a tab that is brought back has its program
// started, when each is cut short, and relaunchGap the wait between them.
const relaunches, relaunchGap = 3, time.Second

// errCutShort is a program that something ended as it was starting, or whose
// holder it did, as when every program on the Mac is told to end. It isn't the
// program's own doing, so its tab isn't over.
var errCutShort = errors.New("something ended it as it started")

// exitedItself is whether err, a launch's or bringBack's, is that the program
// exited, and not because something ended it as it started.
func exitedItself(err error) bool { return errors.Is(err, errGone) && !errors.Is(err, errCutShort) }

// launch starts rec's program in a new holder, with rec.Env added to its
// environment, and attaches to it. restarted is "reload" or "reopen" when
// InOut is starting the program of a tab again; a Claude resumed that way
// gets INOUT_RESTARTED set to it, for its SessionStart note. It goes to
// this launch only, never into rec.Env, which is saved. A program started
// again that is cut short is tried again.
func (ts *Tabs) launch(rec store.TabRecord, restarted string) (*term.Term, error) {
	for try := 1; ; try++ {
		tm, err := ts.launchOnce(rec, restarted)
		again := errors.Is(err, errCutShort) && restarted != "" && try < relaunches &&
			(!hasFirstMessage(rec) || errors.Is(err, errHolderStopped)) // whose program never began
		if !again || !ts.mayRelaunch(rec.ID) {
			if err != nil && !exitedItself(err) {
				ts.leaveToNext(rec.ID)
			}
			return tm, err
		}
		log.Printf("server: tab %s is tried again: %v", rec.ID, err)
	}
}

// hasFirstMessage is whether rec's program is given a first message as it
// starts, as a new Main harness is. Starting it twice could send that twice.
func hasFirstMessage(rec store.TabRecord) bool {
	return (rec.Kind == "claude" || rec.Kind == agentKind) && slices.Contains(rec.Argv, "--")
}

// mayRelaunch waits relaunchGap and reports whether tab id's program may be
// tried again: not once the tab is closed or the server is stopping.
func (ts *Tabs) mayRelaunch(id string) bool {
	select {
	case <-ts.finished:
	case <-time.After(relaunchGap):
	}
	if ts.isClosed() || ts.closing(id) {
		return false
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[id]
	return e == nil || !e.closing()
}

// startAfterCut starts tab id's program again, as reconnect does for a lost
// holder, when code says something told it to end within quickExit of InOut
// starting it again, before anything was typed in it. After relaunches in a
// row the tab goes, as one whose program exited does.
func (ts *Tabs) startAfterCut(id string, tm *term.Term, code int) (*term.Term, bool) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil || !toldToEnd(code) || e.hungUp || e.restart != nil || e.typedIn || ts.closed && !ts.detaching ||
		time.Since(e.relaunchedAt) > quickExit {
		ts.mu.Unlock()
		return nil, false
	}
	if e.cuts++; e.cuts >= relaunches {
		ts.mu.Unlock()
		return nil, false
	}
	atStart, cuts := e.atStart, e.cuts
	ts.mu.Unlock()
	log.Printf("server: tab %s is tried again as it had only just been started: %s", id, exitedWith(code))
	untilHolderGone(id)
	os.Remove(paths.HolderExit(id)) // or it says the tab is over
	ts.mayRelaunch(id)              // for its wait: reconnect sees to a tab closed or left meanwhile
	next, ok := ts.reconnect(id, tm)
	ts.mu.Lock()
	// The server's start brought it back, however many tries that took, and
	// however long each waited for its turn.
	e.atStart, e.cuts = atStart, cuts
	ts.mu.Unlock()
	return next, ok
}

// runsPlugins reports whether r's program is a plugin's own: its panel, its
// space, or a command it opened a tab with.
func runsPlugins(r store.TabRecord) bool {
	return r.PanelOf != "" || r.Space != "" || r.Kind == "command" && r.OpenedBy != nil && r.OpenedBy.Plugin != ""
}

func (ts *Tabs) launchOnce(rec store.TabRecord, restarted string) (*term.Term, error) {
	if rec.Server != "" && !isRealFolder(rec.Cwd) {
		return nil, errServerFolder(rec.Cwd)
	}
	env := rec.Env
	if restarted != "" && resumesClaude(rec) {
		env = append(slices.Clone(env), "INOUT_RESTARTED="+restarted)
	}
	if note := ts.startNote(rec); note != "" && rec.Kind == "claude" && !rec.Asleep {
		env = append(slices.Clone(env), "INOUT_START_NOTE="+note, "INOUT_START_NOTE_FOR="+rec.ClaudeSession)
	}
	env = append(slices.Clip(env), shellEnv(rec)...)
	if rec.Server != "" {
		env = append(env, holder.RealCwdEnv+"=1") // looked at again as it starts
	}
	if runsPlugins(rec) {
		env = append(env, holder.SizeAgainEnv+"=1")
	}
	cwd := rec.Cwd
	if rec.Asleep {
		cwd = usableDir(cwd) // the program that waits can do so anywhere
	}
	pid, err := spawnHolder(rec.ID, launchArgv(rec), cwd, defaultCols, defaultRows, env, starting.Watch{Held: func() { ts.startHeld(rec.ID) }, Stop: ts.finished})
	if err == nil {
		var c *holder.Conn
		if c, err = dialNew(paths.HolderSocket(rec.ID)); err == nil {
			tm := term.Attach(c, defaultCols, defaultRows, ts.cfg().Scrollback, store.Modes{}, true)
			ts.programs.note(tm) // now, as its tab may close before it's listed
			return tm, nil
		}
	}
	// The holder writes its exit file before it stops answering, so a
	// program that exited at once (or couldn't be run) has left one. Its
	// log stays until the next Start, so the reason can be read.
	exit := paths.HolderExit(rec.ID)
	if _, serr := os.Stat(exit); serr == nil {
		gone := ts.exitOf(rec)
		os.Remove(exit)
		if e, ok := gone.(exitedError); ok && toldToEnd(e.code) {
			err = fmt.Errorf("%s was ended straight away (see %s): %w: %w", rec.Argv[0], paths.HolderLog(rec.ID), errCutShort, errGone)
		} else {
			err = fmt.Errorf("%s exited straight away (see %s): %w", rec.Argv[0], paths.HolderLog(rec.ID), errGone)
		}
		return nil, err
	}
	if pid != 0 {
		// It started but can't be spoken to (no Hello in time): stop it, as
		// no record will point to it.
		syscall.Kill(-pid, syscall.SIGKILL)
		var slow net.Error
		if !errors.As(err, &slow) || !slow.Timeout() { // it had gone
			err = fmt.Errorf("%w: %w", errCutShort, err)
		}
		err = fmt.Errorf("%w (see %s)", err, paths.HolderLog(rec.ID))
	} else if errors.Is(err, errHolderStopped) {
		err = fmt.Errorf("%w: %w", errCutShort, err)
	}
	return nil, err
}

// toldToEnd is whether code, how a program exited, is one of the signals that
// tell a program to end, rather than a crash or its own choice.
func toldToEnd(code int) bool {
	switch syscall.Signal(code - 128) {
	case syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM, syscall.SIGKILL:
		return true
	}
	return false
}

// dialNew connects to a holder that has just made its socket. The socket
// file appears a moment before the holder listens on it, so a refused
// connection is tried again for up to a second.
func dialNew(socket string) (*holder.Conn, error) {
	deadline := time.Now().Add(time.Second)
	for {
		c, err := holder.Dial(socket)
		if err == nil || !errors.Is(err, syscall.ECONNREFUSED) || time.Now().After(deadline) {
			return c, err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// pruneHolderFiles deletes holder logs and exit files of tabs not in keep.
// Sockets are left alone: one that answers belongs to a running program.
func pruneHolderFiles(keep map[string]bool) {
	dir := filepath.Dir(paths.HolderLog("x"))
	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, f := range files {
		name := f.Name()
		// A state file a holder left for a build that died before taking
		// it (a live swap reads its file within moments).
		if strings.HasPrefix(name, "carried-") && strings.HasSuffix(name, ".json") {
			if info, err := f.Info(); err == nil && time.Since(info.ModTime()) > time.Minute {
				os.Remove(filepath.Join(dir, name))
			}
			continue
		}
		for _, ext := range []string{".log", ".exit"} {
			if id, ok := strings.CutSuffix(name, ext); ok && !keep[id] {
				os.Remove(filepath.Join(dir, name))
			}
		}
	}
}

// inUsableDir is rec in a folder that exists: its repo's main one when its own
// has gone (see insteadOf). One moved to $HOME is no longer known to be in a
// repo.
func inUsableDir(rec store.TabRecord) store.TabRecord {
	dir, gone := insteadOf(rec)
	switch {
	case gone && (dir == rec.Repo || rec.Worktree != nil && dir == rec.Worktree.Dir):
		rec.Cwd = dir
	case gone || dir == "":
		rec.Cwd, rec.Repo = usableDir(dir), ""
	}
	return rec
}

// usableDir is dir if it is a folder that exists, otherwise $HOME.
func usableDir(dir string) string {
	if dir != "" {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return dir
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	return "/"
}
