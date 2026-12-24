package server

// This file is the server's part of focus mode: which project it's on, for
// every window, and holding back the desktop notifications of sessions in any
// other. They're in the notifications list all the same. It isn't kept through
// a restart of the server, which turns it off.

import (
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
