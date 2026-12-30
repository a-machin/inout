package server

// This file is the server's part of focus mode: which project it's on, for
// every window, holding back the desktop notifications of sessions in any
// other, and keeping a window from landing on one of those that waits. They're in the notifications list all the same. It isn't kept through
// a restart of the server, which turns it off.

import (
	"slices"
	"sync"

	"github.com/AaronMachin/inout/internal/protocol"
)

type focusMode struct {
	mu sync.Mutex
	on *protocol.Focus // replaced, never changed
}

// setFocus puts focus mode on project, or turns it off for "", and tells every
// window. A project that isn't there, or is archived, changes nothing.
func (s *Server) setFocus(project string) {
	var on *protocol.Focus
	if project != "" {
		if p, err := s.project(project); err != nil || p.Archived {
			return
		}
		on = &protocol.Focus{Project: project, Since: s.clock().Unix()}
	}
	s.quietBut.mu.Lock()
	if on != nil && s.quietBut.on != nil {
		on.Since = s.quietBut.on.Since // moved on to another project: leaving lists it all
	}
	s.quietBut.on = on
	s.quietBut.mu.Unlock()
	s.resendTabs()
}

// focusNow is what focus mode is on, nil for off. It goes off with its project,
// as there would be nothing left to show.
func (s *Server) focusNow() *protocol.Focus {
	s.quietBut.mu.Lock()
	defer s.quietBut.mu.Unlock()
	if s.quietBut.on != nil {
		if p, err := s.project(s.quietBut.on.Project); err != nil || p.Archived {
			s.quietBut.on = nil
		}
	}
	return s.quietBut.on
}

// outOfFocus reports whether a session in project, "" for none, is kept quiet.
func (s *Server) outOfFocus(project string) bool {
	on := s.focusNow()
	return on != nil && on.Project != project
}

// nextInFocus is where windows go as a tab closes when nothing in its own
// project takes them: next, or with focus mode on the first tab of the focused
// project, of trees, "" for none. lands is those of some tabs a window may go to
// by itself. Arriving at a session puts its flag out, so with focus mode on one
// in another project that waits for the user is left for them to go to. The window works out the same (landsOn in internal/app).
func (s *Server) nextInFocus(next string, trees map[string][]string) (to string, lands func([]string) []string) {
	on := s.focusNow()
	if on == nil {
		return next, func(tabs []string) []string { return tabs }
	}
	called := map[string]bool{} // by a plugin
	s.plugMu.Lock()
	for id, calls := range s.attention {
		called[id] = len(calls) > 0
	}
	s.plugMu.Unlock()
	var waits []string
	for _, r := range tabRecords(s.tabs.List()) {
		if !called[r.ID] && !waitsOnA(doing(r)) {
			continue
		}
		id := r.ID
		if r.FloatOf != "" && r.Space != "" {
			id = r.FloatOf // a plugin's space waits as its tab: standsFor in the window
		}
		if tab := s.tabs.Get(id); tab != nil && tab.Record.ProjectID != on.Project {
			waits = append(waits, id)
		}
	}
	to = ""
	if in := trees[on.Project]; len(in) > 0 {
		to = in[0]
	}
	return to, func(tabs []string) []string {
		return slices.DeleteFunc(slices.Clone(tabs), func(id string) bool { return slices.Contains(waits, id) })
	}
}
