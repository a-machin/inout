package server

// This file reloads tabs onto the build now installed. After make install
// the server runs the new build but each holder keeps the one it started
// with. A holder that knows how swaps itself for the new binary and the
// program keeps running; one from before that is too old to, so its
// program is ended and started again.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

// How a reload went.
const (
	Swapped   = "swapped"   // the holder swapped itself; the program kept running
	Restarted = "restarted" // the program was ended and started again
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
// and watch starts rec once it exits. It is never taken back once the
// hangup is sent, however long the program takes to exit or its turn to
// start (Claude tabs start claudeGap apart). exited is closed when the
// program has exited; done gets how the restart went.
type pendingRestart struct {
	rec    store.TabRecord
	exited chan struct{}
	done   chan error
	closed bool // A closed the tab meanwhile; under ts.mu
}

// ReloadSplit is how a reload of every tab went: how many swapped, how
// many had their program started again, and why any couldn't be reloaded.
type ReloadSplit struct {
	Swapped   int      `json:"swapped"`
	Restarted int      `json:"restarted"`
	Failed    []string `json:"failed,omitempty"`
}

// Reload moves tab id onto the build now installed: its holder swaps
// itself in place when it knows how (Swapped), otherwise the program is
// ended and started again in the same folder (Restarted). It returns once
// the tab is back.
func (ts *Tabs) Reload(id string) (string, error) {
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
	e.reloading = true
	tm, gen := e.tab.Term, e.tab.Gen
	ts.mu.Unlock()
	defer func() {
		ts.mu.Lock()
		e.reloading = false
		ts.mu.Unlock()
	}()
	if !tm.HasHolder() {
		return "", errors.New("it has no holder")
	}
	program := tm.ProgramPID()
	if tm.Build() == "" {
		return ts.restart(e, tm, program)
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
			return Swapped, nil
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("it didn't come back within %v", reloadWait)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// restart ends the program of tab e, whose holder is too old to swap, and
// waits for watch to start it again (restartAfterExit). What to start is
// settled before the hangup: once the program is ending, its Claude's hooks
// and the Claude check change the record. hungUp keeps the end of its
// Claude from being news. A program still running restartKillAfter after
// the hangup is killed, so the restart always happens.
func (ts *Tabs) restart(e *entry, tm *term.Term, program int) (string, error) {
	p := &pendingRestart{exited: make(chan struct{}), done: make(chan error, 1)}
	ts.mu.Lock()
	p.rec = restartRecord(cloneRecord(e.tab.Record))
	e.restart, e.hungUp = p, true
	ts.mu.Unlock()
	tm.Close()
	killAfter := restartKillAfter
	go func() {
		select {
		case <-p.exited:
		case <-ts.finished:
		case <-time.After(killAfter):
			log.Printf("server: tab %s's program (pid %d) didn't exit after the hangup; killing it to restart it", e.tab.Record.ID, program)
			// The program leads its own group (its holder started it in
			// a new session), and it hasn't exited, so the pid is still its.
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
			outcome, err := ts.Reload(tab.Record.ID)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				log.Printf("server: reloading tab %s: %v", tab.Record.ID, err)
				split.Failed = append(split.Failed, tab.Record.Name+": "+err.Error())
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

// restartAfterExit starts tab id's program again when a reload ended it,
// in the same tab, and returns its new Term. It reports false when the
// exit wasn't a reload's, or the program couldn't be started again (the
// tab then goes, as a tab whose program exited does).
func (ts *Tabs) restartAfterExit(id string) (*term.Term, bool) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil || e.restart == nil {
		ts.mu.Unlock()
		return nil, false
	}
	p := e.restart
	e.restart = nil
	closed := p.closed
	ts.mu.Unlock()
	close(p.exited)
	if closed {
		p.done <- errors.New("the tab was closed while it was being restarted")
		return nil, false
	}
	rec := p.rec
	// The old holder has written its exit file and is closing its socket.
	socket := paths.HolderSocket(id)
	for deadline := time.Now().Add(3 * time.Second); answers(socket) && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if rec.Kind == "claude" {
		ts.waitClaudeTurn()
	}
	tm, err := ts.launch(rec)
	if err != nil {
		log.Printf("server: tab %s couldn't be started again after a reload: %v", id, err)
		p.done <- fmt.Errorf("its program ended but couldn't be started again: %w", err)
		return nil, false
	}
	forgetPrompts(&rec)
	if !ts.swapTerm(id, tm, rec, true) {
		p.done <- errors.New("the tab closed while it was being restarted")
		return nil, false
	}
	ts.mu.Lock()
	e.hungUp = false // a program running again, whose exit is news as ever
	ts.mu.Unlock()
	p.done <- nil
	return tm, true
}

// restartRecord is rec as its program starts again after a reload, in the
// folder it was last in. A tab with a Claude session known (the one its
// Claude runs now, after a /clear say, else the one a Claude tab started
// with, else one a shell tab's Claude left to resume) resumes it with
// `claude --resume`, and no prompt; any other tab runs what it was first
// opened with. What was known of the old program's Claude (its process,
// what it was doing) goes; what it was about stays.
func restartRecord(rec store.TabRecord) store.TabRecord {
	rec.Cwd = usableDir(rec.Cwd)
	rec.Modes = store.Modes{}
	session := ""
	switch {
	case rec.Claude != nil && rec.Claude.ID != "":
		session = rec.Claude.ID
	case rec.Kind == "claude":
		session = rec.ClaudeSession
	case rec.Resume != "":
		session = rec.Resume
	}
	rec.Resume = ""
	forgetClaudeProcess(&rec)
	if session != "" {
		rec.Kind, rec.ClaudeSession = "claude", session
		rec.Argv = []string{"claude", "--resume", session}
	}
	return rec
}

// registerReloadCalls adds reload-tab {id} (answering "swapped" or
// "restarted") and reload-all (answering a ReloadSplit).
func (s *Server) registerReloadCalls() {
	s.calls["reload-tab"] = func(_ string, raw json.RawMessage) (any, error) {
		var a struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		return s.tabs.Reload(a.ID)
	}
	s.calls["reload-all"] = func(string, json.RawMessage) (any, error) {
		return s.tabs.ReloadAll(), nil
	}
}

// reload reloads one tab for a window and tells it how that went.
func (c *client) reload(id string) {
	name := id
	if tab := c.srv.tabs.Get(id); tab != nil {
		name = tab.Record.Name
	}
	outcome, err := c.srv.tabs.Reload(id)
	switch {
	case err != nil:
		c.send(protocol.Message{Type: protocol.TypeError, Tab: id, Text: "Couldn't reload " + name + ": " + err.Error()})
	case outcome == Swapped:
		c.send(protocol.Message{Type: protocol.TypeInfo, Tab: id, Text: "Reloaded " + name + " - it kept running"})
	default:
		c.send(protocol.Message{Type: protocol.TypeInfo, Tab: id, Text: "Started " + name + "'s program again on this build"})
	}
}

// reloadAll reloads every tab for a window and tells it how that went.
func (c *client) reloadAll() {
	split := c.srv.tabs.ReloadAll()
	text := "Reloaded " + plural(split.Swapped+split.Restarted, "tab")
	if split.Restarted > 0 {
		text += " (" + strconv.Itoa(split.Restarted) + " started their program again)"
	}
	if n := len(split.Failed); n > 0 {
		text += " - " + strconv.Itoa(n) + " couldn't be: " + split.Failed[0]
		c.send(protocol.Message{Type: protocol.TypeError, Text: text})
		return
	}
	c.send(protocol.Message{Type: protocol.TypeInfo, Text: text})
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}
