package server

// This file is what token use set to low does to what the server starts by
// itself. The setting is asked through s.spend.

import (
	"context"
	"fmt"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

// firstMessage is text, which InOut sends a session it opens by itself, or ""
// on low: the session opens and waits for the user.
func (s *Server) firstMessage(text string) string {
	p, err := s.spend.Start(context.Background(), spend.FirstMessage)
	if err != nil {
		return ""
	}
	p.Done()
	return text
}

// endImprover ends the program of a weekly run's session, leaving its tab and
// conversation as sleep does. One that hasn't begun has nothing to keep, so its
// tab closes. The error is that it may still be going, and is to be tried again.
func (s *Server) endImprover(id string) error {
	id = s.tabs.record.Now(id)
	tab := s.tabs.Get(id)
	if tab == nil {
		if s.lookImprover(id).Open {
			return fmt.Errorf("its tab %s isn't back yet", id)
		}
		return nil
	}
	if tab.Record.Role != improverRole {
		return nil
	}
	if tab.Record.Claude == nil {
		s.tabs.Close(id)
		return nil
	}
	return s.tabs.Renew(id, s.pausedImprover)
}

// pausedImprover is record r of a run's session put to sleep, or none when its
// Claude has gone meanwhile: Renew then refuses, and ending it is tried again.
// Given back as it was, r would be started again.
func (s *Server) pausedImprover(r store.TabRecord) store.TabRecord {
	if r.Claude == nil {
		return store.TabRecord{}
	}
	r = asleepRecord(r)
	// It was stopped, and may have been in the middle of something.
	r.Claude.State, r.Claude.Since = claude.Paused, s.clock()
	return r
}
