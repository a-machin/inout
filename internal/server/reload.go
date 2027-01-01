package server

// This file reloads tabs onto the build now installed. After make install
// the server runs the new build but each holder keeps the one it started
// with. A holder that knows how swaps itself for the new binary and the
// program keeps running; one from before that is too old to, so its
// program is ended and started again.

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

// How a reload went.
const (
	Swapped   = "swapped"   // the holder swapped itself; the program kept running
	Restarted = "restarted" // the program was ended and started again
	Moving    = "moving"    // the holder is swapping itself and hasn't answered yet; the program keeps running, and the tab is back once it does
	Unsent    = "unsent"    // the holder swapped itself, and the program was left as something is half written in it
)

// reexecWait is how long a holder has to answer a swap request, and
// reloadWait how long the tab then has to come back on its new holder. A
// restart has no such limit: see pendingRestart.
var reexecWait, reloadWait = 15 * time.Second, 15 * time.Second

// restartKillAfter is how long a program ended for a restart has to exit
// after the hangup before the server kills it. Holders from before reloading
// existed may have no SIGKILL of their own after a hangup, and a program
// that ignores SIGHUP would otherwise never be restarted.
var restartKillAfter = 5 * time.Second

// pendingRestart is a restart a reload began: the program has been hung up,
// and watch starts rec once it exits. It stays on the tab's entry until it
// ends, however long the program takes to exit or its turn to start (Claude
// tabs start claudeGap apart), so Close can still reach it. The fields other
// than rec are under ts.mu, and end ends it.
type pendingRestart struct {
	rec     store.TabRecord
	exited  chan struct{} // closed once the program exited or the restart ended: the kill is off
	done    chan error    // how the restart went, sent once
	taken   bool          // the program exited and watch is starting it again
	closed  bool          // A closed the tab meanwhile: it isn't started again
	stopped bool          // exited is closed
	ended   bool          // done has had its answer
}

// stopKill closes exited, once: the program has gone (or the restart was
// given up), so the kill timer must never fire. ts.mu must be held.
func (p *pendingRestart) stopKill() {
	if !p.stopped {
		p.stopped = true
		close(p.exited)
	}
}

// endRestartLocked ends e's restart, if it has one, with err (nil: the tab is back) and takes it
// off e. ts.mu must be held.
func (e *entry) endRestartLocked(err error) {
	p := e.restart
	if p == nil {
		return
	}
	p.stopKill()
	if !p.ended {
		p.ended = true
		p.done <- err
	}
	e.restart = nil
}

// startsAgain reports whether tab id's program is being started again, or a
// plugin is putting another conversation in its place.
func (ts *Tabs) startsAgain(id string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[id]
	return e != nil && (e.restart != nil || e.tab.Record.Replacing != "")
}

// ReloadSplit is how a reload of every tab went: how many swapped, how
// many had their program started again, and why any couldn't be reloaded.
type ReloadSplit struct {
	Swapped   int      `json:"swapped"`
	Restarted int      `json:"restarted"`
	Unsent    int      `json:"unsent,omitempty"` // of those that swapped, how many views were left as they were
	Moving    int      `json:"moving,omitempty"` // how many hadn't answered yet
	Failed    []string `json:"failed,omitempty"`
}

// Reload moves tab id onto the build now installed: its holder swaps
// itself in place when it knows how (Swapped), otherwise the program is
// ended and started again in the same folder (Restarted). The program of a
// forum, board or notes tab is InOut's own, so it's started again too, on the
// new build, unless something is half written in it (Unsent), and so is a
// plugin's permanent tab. It returns once the tab is back.
func (ts *Tabs) Reload(id string) (string, error) { return ts.reload(id, true) }

// reload is Reload. asked is whether it was asked for of this tab: a plugin's,
// which InOut can't see into, is otherwise only started again when its program
// has changed and no key was typed there without an Enter.
func (ts *Tabs) reload(id string, asked bool) (string, error) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil {
		ts.mu.Unlock()
		return "", fmt.Errorf("no tab has the id %s", id)
	}
	if e.reloading {
		ts.mu.Unlock()
		return "", errors.New("it is already being reloaded")
	}
	if e.tab.Moving {
		ts.mu.Unlock()
		return Moving, nil // from the last time
	}
	e.reloading = true
	tm, gen, argv := e.tab.Term, e.tab.Gen, e.tab.Record.Argv
	ts.mu.Unlock()
	defer func() {
		ts.mu.Lock()
		e.reloading = false
		ts.mu.Unlock()
	}()
	if !tm.HasHolder() {
		return "", errors.New("InOut isn't connected to its program")
	}
	program := tm.ProgramPID()
	tab := ts.Get(id)
	begun := tab != nil && isView(tab.Record) && begunIn(tab)
	if tm.Build() == "" {
		// One that has never sent its keys can't be told, and would have no
		// other way to a new build.
		if begun && len(tab.Record.Hints) > 0 {
			return "", errors.New("something is half written in it, and it would be lost. Send it or clear it first")
		}
		return ts.restart(e, tm, program, restartRecord)
	}
	if ts.holdInput != nil {
		defer ts.holdInput(id)() // the holder drops what comes during the swap
	}
	how := Swapped
	if tab != nil && tab.Record.SpaceTab() && (asked || !tab.Record.Draft && programChanged(tab)) {
		return ts.restart(e, tm, program, restartRecord)
	}
	if tab != nil && isView(tab.Record) {
		if !begun {
			return ts.restart(e, tm, program, func(r store.TabRecord) store.TabRecord {
				if !slices.Equal(r.Hints, tab.Record.Hints) {
					return store.TabRecord{} // something was begun in it meanwhile
				}
				return restartRecord(r)
			})
		}
		how = Unsent
	}
	// A swap keeps the program, which may be a Claude left waiting for a
	// SIGCONT after Ctrl+Z (see carryOn): continue it, so a reload brings it
	// back. It's done first, as the swap waits for the program to read what
	// was typed. A shell's stopped jobs are its own.
	if program > 0 && !hasShell(argv) {
		syscall.Kill(-program, syscall.SIGCONT)
	}
	if err := tm.Reexec(reexecWait); err != nil {
		return "", err
	}
	// watch reconnects to the swapped holder.
	deadline := time.Now().Add(reloadWait)
	for {
		now := ts.Get(id)
		if now == nil {
			return "", errors.New("the tab closed while it was being reloaded")
		}
		if now.Gen != gen {
			if now.Term.ProgramPID() != program {
				// The new holder never took over, so the tab was
				// brought back as after a lost holder.
				log.Printf("server: tab %s's holder didn't come back from its swap; its program was started again", id)
				return Restarted, nil
			}
			return how, nil
		}
		if time.Now().After(deadline) {
			if now.Moving {
				return Moving, nil
			}
			return "", fmt.Errorf("it didn't come back within %v", reloadWait)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Renew ends tab id's program and starts next's in its place, in the same
// tab, as a reload does for a holder too old to swap. next makes the record
// to start from a copy of the tab's, with ts.mu held, so it must not read a
// role or run anything. It returns once the tab is back.
func (ts *Tabs) Renew(id string, next func(store.TabRecord) store.TabRecord) error {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil {
		ts.mu.Unlock()
		return fmt.Errorf("no tab has the id %s", id)
	}
	if e.reloading {
		ts.mu.Unlock()
		return errors.New("it is already being reloaded")
	}
	e.reloading = true
	tm := e.tab.Term
	ts.mu.Unlock()
	defer func() {
		ts.mu.Lock()
		e.reloading = false
		ts.mu.Unlock()
	}()
	if !tm.HasHolder() {
		return errors.New("InOut isn't connected to its program")
	}
	_, err := ts.restart(e, tm, tm.ProgramPID(), next)
	return err
}

// restart ends the program of tab e and waits for watch to start the one
// next makes from its record (restartAfterExit): for a reload, the same
// program again (restartRecord). What to start is settled before the
// hangup: once the program is ending, its Claude's hooks and the Claude
// check change the record. hungUp keeps the end of its Claude from being
// news. A program still running restartKillAfter after the hangup is
// killed, so the restart always happens.
func (ts *Tabs) restart(e *entry, tm *term.Term, program int, next func(store.TabRecord) store.TabRecord) (string, error) {
	// The holder is the program's parent; the kill checks it still is.
	holder := proc.Parent(program)
	p := &pendingRestart{exited: make(chan struct{}), done: make(chan error, 1)}
	ts.mu.Lock()
	id := e.tab.Record.ID
	if ts.closed {
		ts.mu.Unlock()
		return "", errStopping
	}
	if ts.tabs[id] != e || e.tab.Term != tm || e.restart != nil {
		ts.mu.Unlock()
		return "", errors.New("the tab changed while it was being reloaded")
	}
	if e.hungUp {
		ts.mu.Unlock()
		return "", errors.New("the tab is closing")
	}
	p.rec = next(cloneRecord(e.tab.Record))
	if p.rec.ID == "" {
		ts.mu.Unlock()
		return "", errors.New("the tab was used meanwhile")
	}
	e.restart, e.hungUp = p, true
	switch r := &e.tab.Record; {
	case r.Role == roles.Harness: // a new one is opened, not this resumed
	case claudeState(*r) == claude.Done && (r.Asleep || p.rec.Asleep):
		r.Replacing = store.ReplacingDone
	default:
		r.Replacing = store.ReplacingAny
	}
	ts.mu.Unlock()
	ts.save() // before it ends, so a server that dies now leaves word of it
	tm.Close()
	killAfter := restartKillAfter
	go func() {
		select {
		case <-p.exited:
		case <-ts.finished:
		case <-time.After(killAfter):
			ts.mu.Lock()
			gone := p.stopped
			ts.mu.Unlock()
			if gone || !killableProgram(program, holder) {
				return
			}
			log.Printf("server: tab %s's program (pid %d) didn't exit after the hangup; killing it to restart it", id, program)
			syscall.Kill(-program, syscall.SIGKILL)
			syscall.Kill(program, syscall.SIGKILL)
		}
	}()
	select {
	case err := <-p.done:
		if err != nil {
			return "", err
		}
		return Restarted, nil
	case <-ts.finished:
		// The server is stopping: the restart, if the program has
		// exited, is for the next server's restore to finish.
		return "", errStopping
	}
}

// ReloadAll reloads every tab, floats included, at the same time.
func (ts *Tabs) ReloadAll() ReloadSplit {
	var (
		mu    sync.Mutex
		split ReloadSplit
		wg    sync.WaitGroup
	)
	for _, tab := range ts.List() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outcome, err := ts.reload(tab.Record.ID, false)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				log.Printf("server: reloading tab %s: %v", tab.Record.ID, err)
				split.Failed = append(split.Failed, tabTitle(tab.Record)+": "+err.Error())
			case outcome == Unsent:
				split.Swapped++
				split.Unsent++
			case outcome == Moving:
				split.Moving++
			case outcome == Swapped:
				split.Swapped++
			default:
				split.Restarted++
			}
		}()
	}
	wg.Wait()
	slices.Sort(split.Failed)
	return split
}

// killableProgram reports whether pid program is still the tab's program,
// to be killed: not 0 or 1 (kill would take those as this process's group
// or launchd), its parent still the tab's holder (so it hasn't been reaped
// and the pid handed on), and still leading its own group (the holder
// starts it as a session leader), so -program is its group alone.
func killableProgram(program, holder int) bool {
	if program <= 1 || holder <= 1 || proc.Parent(program) != holder {
		return false
	}
	pgid, err := syscall.Getpgid(program)
	return err == nil && pgid == program
}

// restartAfterExit starts tab id's program again when a reload ended it,
// in the same tab, and returns its new Term. It reports false when the
// exit wasn't a reload's, or the program couldn't be started again (the
// tab then goes, as a tab whose program exited does).
func (ts *Tabs) restartAfterExit(id string) (*term.Term, bool) {
	errClosed := errors.New("the tab was closed while it was being restarted")
	ts.mu.Lock()
	e := ts.tabs[id]
	if e != nil && e.restart == nil && e.tab.Record.Replacing != "" {
		// The server that hung it up stopped before it exited.
		e.hungUp = true
		e.restart = &pendingRestart{exited: make(chan struct{}), done: make(chan error, 1), rec: replaced(cloneRecord(e.tab.Record), restartRecord)}
	}
	if e == nil || e.restart == nil || e.restart.taken {
		ts.mu.Unlock()
		return nil, false
	}
	p := e.restart
	p.taken = true
	p.stopKill()
	if p.closed {
		e.endRestartLocked(errClosed)
		ts.mu.Unlock()
		return nil, false
	}
	ts.mu.Unlock()
	ts.forgetHints(id)
	rec := p.rec
	// The old holder has written its exit file and is closing its socket.
	untilHolderGone(id)
	if rec.Kind == "claude" && !rec.Asleep || agentConversation(rec) != "" {
		ts.waitClaudeTurn()
	}
	// A may have closed the tab while it waited (its turn can be many
	// seconds away): then nothing is started.
	ts.mu.Lock()
	if p.closed || ts.tabs[id] != e || e.restart != p {
		e.endRestartLocked(errClosed)
		ts.mu.Unlock()
		return nil, false
	}
	ts.mu.Unlock()
	// Until the tabs are let go of it's started still: a Claude being woken has
	// what was typed at it waiting (see takeLastKeys).
	if ts.isClosed() && ts.leaveToNext(id) != nil {
		return nil, false // the exit drops it, which keeps it listed for that
	}
	rec = withRole(rec)
	switch rec.Kind {
	case agentKind:
		if !rec.Asleep {
			rec = ts.agentAgain(rec)
		}
	case "forum":
		rec = asForum(rec) // this build's forum program
	case "board":
		rec = asBoard(rec)
	case "notes":
		rec = asNotes(rec)
	}
	how := "reload"
	if rec.Waking {
		how = "wake"
	}
	tm, rec, err := ts.launchAgain(rec, how)
	if err != nil {
		log.Printf("server: tab %s couldn't be started again after a reload: %v", id, err)
		ts.mu.Lock()
		if e.why == "" {
			e.why = "a reload ended its program and couldn't start it again: " + err.Error()
		}
		e.endRestartLocked(fmt.Errorf("its program ended but couldn't be started again: %w", err))
		ts.mu.Unlock()
		return nil, false
	}
	forgetPrompts(&rec)
	if restartLaunched != nil {
		restartLaunched(id)
	}
	ts.mu.Lock()
	closed := p.closed || ts.tabs[id] != e
	ts.mu.Unlock()
	if closed || !ts.swapTerm(id, tm, rec, true) {
		// Closed while it started: end the new program too.
		tm.Close()
		ts.mu.Lock()
		e.endRestartLocked(errClosed)
		ts.mu.Unlock()
		return nil, false
	}
	ts.mu.Lock()
	e.hungUp, e.why, e.claudeEnd = false, "", nil // a program running again, whose exit is news as ever
	e.endRestartLocked(nil)
	ts.mu.Unlock()
	return tm, true
}

// replaced is next's record for rec, whose program an earlier server ended to
// start it again. A Claude that was done is done still, and waking, so a
// post that came meanwhile is typed into it.
func replaced(rec store.TabRecord, next func(store.TabRecord) store.TabRecord) store.TabRecord {
	was := rec.Replacing
	rec = next(rec)
	rec.Replacing = ""
	if was != store.ReplacingDone || rec.Kind != "claude" || rec.Asleep {
		return rec
	}
	c := claude.Session{ID: rec.ClaudeSession}
	if rec.Claude != nil {
		c = *rec.Claude
	}
	c.State = claude.Done
	rec.Claude, rec.Waking = &c, true
	return rec
}

// withRole is rec resuming its Claude session as its role again, for a tab
// started as one whose record restartRecord made: Claude Code keeps none of a
// role's flags across a resume. Call it without ts.mu held.
func withRole(rec store.TabRecord) store.TabRecord {
	if rec.Kind != "claude" || rec.Role == "" || rec.ClaudeSession == "" {
		return rec
	}
	if plain, _ := resumeCommand(rec, roles.Role{}); slices.Equal(rec.Argv, plain) {
		role, _ := loadRole(rec.Role)
		rec.Argv, _ = resumeCommand(rec, role) // a Claude's doesn't fail
	}
	return rec
}

// restartLaunched lets tests hold restartAfterExit once the program has
// started again and before it looks at whether the tab closed meanwhile.
// Nil outside tests.
var restartLaunched func(id string)

// restartRecord is rec as its program starts again after a reload, in the
// folder it was last in. A tab with a Claude session known (the one its
// Claude runs now, after a /clear say, else the one a Claude tab started
// with, else one a shell tab's Claude left to resume) resumes it with
// `claude --resume`, with the options a plugin opened it with and no
// prompt; another agent's is settled by agentAgain when it starts, and any
// other tab runs what it was first opened with. What was known
// of the old program's Claude (its process, what it was doing) goes; what
// it was about stays, and that it had stopped part way (stillStopped). A role's flags are added by withRole when the program
// starts, not here: restart calls this with ts.mu held, and reading a role
// can mean asking claude for its plugins. A session whose worktree has gone
// sleeps instead (see goneTree).
func restartRecord(rec store.TabRecord) store.TabRecord {
	session := ""
	switch {
	case rec.Claude != nil && rec.Claude.ID != "":
		session = rec.Claude.ID
	case rec.Kind == "claude":
		session = rec.ClaudeSession
	case rec.Resume != "":
		session = rec.Resume
	}
	if _, gone := goneTree(rec); gone && (session != "" || agentConversation(rec) != "") {
		rec.Replacing = ""
		return strandedRecord(rec, session)
	}
	if rec.Server == "" { // the user agreed to a dev server in its folder only
		rec.Cwd = usableDir(rec.Cwd)
	}
	rec.Modes = store.Modes{}
	rec.Resume, rec.Asleep, rec.Waking, rec.Replacing = "", false, false, ""
	was := rec.Claude
	forgetClaudeProcess(&rec)
	if session != "" {
		rec.Kind, rec.ClaudeSession = "claude", session
		if resumable(rec) {
			stillStopped(&rec, was)
		} else {
			forgetConversation(&rec)
			rec.ClaudeSession = newUUID()
		}
		rec.Argv, _ = resumeCommand(rec, roles.Role{}) // a Claude's doesn't fail
	}
	return rec
}

// reload reloads one tab for a window and tells it how that went.
func (c *client) reload(id string) {
	c.sayHow(id, func() (string, error) { return c.srv.reloadSaid(id) })
}

// reloadAll reloads every tab for a window and tells it how that went.
func (c *client) reloadAll() {
	c.sayHow("", func() (string, error) {
		said, failed := c.srv.reloadAllSaid()
		if failed {
			return "", errors.New(said)
		}
		return said, nil
	})
}

func (c *client) sayHow(tab string, do func() (string, error)) {
	said, err := do()
	if err != nil {
		c.send(protocol.Message{Type: protocol.TypeError, Tab: tab, Text: upperFirst(err.Error())})
		return
	}
	if said != "" {
		c.send(protocol.Message{Type: protocol.TypeInfo, Tab: tab, Text: said})
	}
}

// reloadSaid reloads tab id and says how that went.
func (s *Server) reloadSaid(id string) (string, error) {
	name := id
	if tab := s.tabs.Get(id); tab != nil {
		name = tabTitle(tab.Record)
	}
	outcome, err := s.tabs.Reload(id)
	switch {
	case err != nil:
		return "", fmt.Errorf("couldn't update %s: %w", name, err)
	case outcome == Unsent:
		return "Something is half written in " + name + ", so it wasn't started again. Send it or clear it first", nil
	case outcome == Moving:
		return name + " is still moving to this build. It's still running, and is back once it answers", nil
	case outcome == Swapped:
		return "Updated " + name + " - it kept running", nil
	}
	return "Started " + name + "'s program again on this build", nil
}

// reloadAllSaid reloads every tab and says how that went, and whether any
// couldn't be.
func (s *Server) reloadAllSaid() (said string, failed bool) {
	split := s.tabs.ReloadAll()
	text := "Updated " + plural(split.Swapped+split.Restarted, "tab")
	if split.Restarted > 0 {
		text += " (" + strconv.Itoa(split.Restarted) + " started their program again)"
	}
	if n := split.Unsent; n > 0 {
		text += ". " + strconv.Itoa(n) + " with something half written kept the old program"
	}
	if n := split.Moving; n > 0 {
		text += ". " + plural(n, "tab") + " still moving, and running: back once they answer"
	}
	if n := len(split.Failed); n > 0 {
		return text + " - " + strconv.Itoa(n) + " couldn't be: " + split.Failed[0], true
	}
	return text, false
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}
