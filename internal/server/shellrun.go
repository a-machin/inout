package server

// This file is what a shell says of its commands: the lines InOut adds to a
// zsh it starts, and what the marks they print say (internal/shellmarks).

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/shellmarks"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

// shellEnv is what a zsh is started with so that it marks its commands: a
// ZDOTDIR whose .zshenv puts the real one back. It is nil for any other
// program, one given a ZDOTDIR of its own, and when the file can't be written:
// the shell is then as it would be without InOut.
func shellEnv(rec store.TabRecord) []string {
	if rec.Kind != "shell" || !hasShell(rec.Argv) || filepath.Base(rec.Argv[0]) != "zsh" {
		return nil
	}
	for _, kv := range rec.Env {
		if strings.HasPrefix(kv, "ZDOTDIR=") {
			return nil
		}
	}
	dir := paths.Zsh()
	// Looked at each time: with no file there zsh would read none of the
	// user's own.
	path := filepath.Join(dir, ".zshenv")
	if have, err := os.ReadFile(path); err != nil || !bytes.Equal(have, shellmarks.Zshenv) {
		if err = os.MkdirAll(dir, 0o700); err == nil {
			err = claudewire.WriteFileAtomically(path, shellmarks.Zshenv, 0o600)
		}
		if err != nil {
			log.Printf("server: tab %s won't say how its commands end: %v", rec.ID, err)
			return nil
		}
	}
	env := []string{"ZDOTDIR=" + dir}
	if was, ok := os.LookupEnv("ZDOTDIR"); ok && was != dir {
		env = append(env, shellmarks.Was+"="+was)
	}
	return env
}

// readShell keeps the last command of tab id's shell, as tm has read it. Every
// print comes here, and nearly always there's nothing new.
func (ts *Tabs) readShell(id string, tm *term.Term) {
	run, seq := tm.ShellRun()
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil || e.tab.Term != tm || seq == e.ranSeq {
		ts.mu.Unlock()
		return
	}
	e.ranSeq, e.ranIdle = seq, 0
	ts.mu.Unlock()
	ts.update(id, func(r *store.TabRecord) bool { return ranInShell(r, run) })
	if ts.shellRan != nil {
		ts.shellRan(id, run)
	}
}

// ranIdleLooks is how many looks in a row at a shell that's free mean the
// command it's said to run has ended without a mark: one may come between the
// prompt and the mark of what's typed at it.
const ranIdleLooks = 2

// shellFree reports whether a zsh whose own program, run with args, has the
// terminal is at its prompt, or has been replaced. zsh turns bracketed paste on
// at its prompt and off while anything runs, so a command that waits inside the
// shell (read, or x=$(make)) isn't taken for the prompt.
func shellFree(args []string, m store.Modes) bool {
	return m.BracketedPaste || len(args) > 0 && strings.TrimPrefix(filepath.Base(args[0]), "-") != "zsh"
}

// ranIdleLocked takes a look at e, whose shell is free or isn't, and reports
// whether the command it's said to run has gone unmarked: an exec inside a
// function, or hooks cleared while it ran. ts.mu must be held.
func (e *entry) ranIdleLocked(free bool) bool {
	r := e.tab.Record
	if !free || r.Kind != "shell" || r.Ran == nil || r.Ran.Ended {
		e.ranIdle = 0
		return false
	}
	e.ranIdle++
	return e.ranIdle >= ranIdleLooks
}

// ranInShell has r say run is its shell's last command, and reports whether
// that's a change. Only the cut-down command is kept (ranCommand). A tab whose
// shell has a Claude in it keeps it too, or the end of that Claude would be
// lost by the time the tab is a shell again.
func ranInShell(r *store.TabRecord, run shellmarks.Run) bool {
	if run.Started == 0 { // another program has taken the shell's place
		changed := r.Ran != nil
		r.Ran = nil
		return changed
	}
	now := protocol.ShellRun{Command: ranCommand(strings.Fields(run.Words)), Started: run.Started,
		Ended: run.Ended, Exit: run.Exit, Took: run.Took}
	if was := r.Ran; was != nil {
		if now.Command == "" && was.Started == now.Started {
			now.Command = was.Command // its start is no longer in the saved output
		}
		if *was == now {
			return false
		}
	}
	r.Ran = &now
	if now.Command != "" && r.Kind == "shell" {
		r.LastRan, r.RanBefore = now.Command, ""
	}
	return true
}

// shownRun is r's shell's last command as windows are told it, nil for none.
func shownRun(r store.TabRecord) *protocol.ShellRun {
	if r.Ran == nil || r.Kind != "shell" || !r.InBar() {
		return nil
	}
	run := *r.Ran
	run.Named = r.Renamed || r.Key != "" || r.Title != ""
	return &run
}
