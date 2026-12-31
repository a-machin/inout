package server

import (
	"log"
	"time"

	"github.com/AaronMachin/inout/internal/work"
)

// newProject makes a project, which starts with nothing the user agreed to for
// another. An id comes back when the list of projects was lost, and what's kept
// by it outside the project's folder is still there then.
func (s *Server) newProject(name, ticket string, now time.Time) (work.Project, error) {
	return s.work.CreateAfter(name, ticket, now, s.forgetAgreed)
}

// forgetAgreed takes away what the user said yes to for project id: the dev
// servers, the cards that wait for its main agent, and when its sessions carry
// on. A server of its that still runs stays on the list, to be stopped.
func (s *Server) forgetAgreed(id string) {
	s.dev.mu.Lock()
	_, some := s.dev.saved.Agreed[id]
	s.dev.mu.Unlock()
	if some {
		s.dev.change(func(d *devSaved) { delete(d.Agreed, id) })
	}
	s.dropHeld(id, "")
	s.carry.mu.Lock()
	if some = s.carry.at[id] != 0; some { // 0 keeps it out of the time for every session
		delete(s.carry.at, id)
	}
	s.carry.mu.Unlock()
	if some {
		if err := s.saveCarry(); err != nil {
			log.Printf("server: can't save when sessions carry on: %v", err)
		}
		s.sendCarry()
	}
}
