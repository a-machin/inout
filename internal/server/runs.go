package server

// This file is which tab each command's terminal session was started in. A Claude
// gives every command it runs a session of its own, so once the command's shell has
// gone nothing ties what it left running to the tab but that session, which a
// program can't join from outside. InOut notes each as it sees it under a tab, so not one
// that came and went between two looks.

import (
	"sync"

	"github.com/AaronMachin/inout/internal/machine"
	"github.com/AaronMachin/inout/internal/proc"
)

// tabRuns is those sessions, by the pid of the program that started each.
type tabRuns struct {
	noting sync.Mutex // held for a whole look
	mu     sync.Mutex
	by     map[int]tabRun
}

type tabRun struct {
	started int64 // that program, so another with its pid isn't it
	tab     string
}

func (r *tabRuns) note(first int, started int64, tab string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.by == nil {
		r.by = map[int]tabRun{}
	}
	r.by[first] = tabRun{started, tab}
}

// tab is the tab that terminal session first was started in, "" when that isn't
// known.
func (r *tabRuns) tab(first int) string {
	r.mu.Lock()
	was, ok := r.by[first]
	r.mu.Unlock()
	if !ok {
		return ""
	}
	// Its pid is nobody else's while anything is left in the session.
	if now := startedAt(first); now != 0 && !sameStart(now, was.started) {
		return ""
	}
	return was.tab
}

// noteRuns notes the terminal sessions there are under each tab now, and forgets
// those with nothing left in them.
func (s *Server) noteRuns() {
	if !s.runs.noting.TryLock() {
		return
	}
	defer s.runs.noting.Unlock()
	list, err := machine.Processes()
	if err != nil {
		return // lookAtPrograms says so
	}
	parent := parents(list)
	programs := s.tabPrograms()
	for _, p := range list {
		if p.PID != p.Group || programs[p.PID] != "" { // the first of a session is the first of its group too
			continue
		}
		s.runs.mu.Lock()
		was, known := s.runs.by[p.PID]
		s.runs.mu.Unlock()
		under := false
		for up, deep := p.PID, 0; up > 1 && deep < len(list) && !under; up, deep = parent[up], deep+1 {
			under = programs[up] != ""
		}
		if !under || proc.Session(p.PID) != p.PID || apartFrom(p.PID) {
			continue
		}
		at := startedAt(p.PID)
		if at == 0 || known && sameStart(was.started, at) {
			continue
		}
		if tab := s.tabOf(p.PID); tab != "" {
			s.runs.note(p.PID, at, tab)
		}
	}
	s.runs.forget(list)
}

// forget drops the sessions that none of list is in, as their pids can be others'
// from now on.
func (r *tabRuns) forget(list []machine.Process) {
	r.mu.Lock()
	defer r.mu.Unlock()
	there := map[int]bool{}
	if len(r.by) > 0 {
		for _, p := range list {
			there[proc.Session(p.PID)] = true
		}
	}
	for first, was := range r.by {
		// One noted since list was made is still running.
		if now := startedAt(first); now == 0 && !there[first] || now != 0 && !sameStart(now, was.started) {
			delete(r.by, first)
		}
	}
}
