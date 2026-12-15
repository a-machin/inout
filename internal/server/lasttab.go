package server

import (
	"log"
	"sync"
)

// lastTabs saves each project's last tab (see client.remember) off the
// goroutine that decided it, the reader or the events goroutine, as the
// save writes and syncs the projects file. One goroutine saves at a time,
// taking the latest tab for each project, so a later choice for a project
// is never overwritten by an earlier one finishing late.
type lastTabs struct {
	mu sync.Mutex
	// pending is each project's tab still to be saved, or being saved. A
	// project stays in it until its tab is saved, so a choice made while
	// the save runs is compared with what is being saved, not with the
	// projects file it hasn't reached yet.
	pending map[string]string
	saving  bool
}

// queued is the tab waiting to be saved as project's last tab, if any.
func (l *lastTabs) queued(project string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	tab, ok := l.pending[project]
	return tab, ok
}

// idle says nothing is waiting to be saved.
func (l *lastTabs) idle() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.pending) == 0 && !l.saving
}

// rememberLastTab saves tab as project's last tab when that is a change,
// on another goroutine, and then sends every window the tab list again.
func (s *Server) rememberLastTab(project, tab string) {
	l := &s.lastTabs
	l.mu.Lock()
	now, ok := l.pending[project]
	if !ok {
		p, found := s.work.Get(project)
		if !found {
			l.mu.Unlock()
			return
		}
		now = p.LastTab
	}
	if now == tab {
		l.mu.Unlock()
		return
	}
	if l.pending == nil {
		l.pending = map[string]string{}
	}
	l.pending[project] = tab
	start := !l.saving
	l.saving = true
	l.mu.Unlock()
	if start {
		// In wg, so close waits for the last save rather than dropping it.
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.saveLastTabs()
		}()
	}
}

// saveLastTabs saves the pending last tabs until there are none left.
func (s *Server) saveLastTabs() {
	l := &s.lastTabs
	saved := false
	for {
		l.mu.Lock()
		if len(l.pending) == 0 {
			l.saving = false
			l.mu.Unlock()
			break
		}
		var project, tab string
		for project, tab = range l.pending {
			break
		}
		l.mu.Unlock()
		err := s.work.SetLastTab(project, tab)
		l.mu.Lock()
		if l.pending[project] == tab {
			delete(l.pending, project)
		}
		l.mu.Unlock()
		if err != nil {
			log.Printf("server: can't save the last tab of %q: %v", project, err)
			continue
		}
		saved = true
	}
	if saved {
		s.resendTabs()
	}
}
