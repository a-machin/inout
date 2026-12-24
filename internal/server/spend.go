package server

// This file is what token use set to low does to what the server starts by
// itself. The setting is asked through s.spend.

import (
	"context"
	"log"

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

// agentsTab is whether tab caller has an agent in it, whose asking isn't the
// user's. One an agent was started in by hand counts.
func (s *Server) agentsTab(caller string) bool {
	t := s.tabs.Get(caller)
	return t != nil && (t.Record.Kind != "shell" || t.Record.Claude != nil)
}

// endImprover ends the program of a weekly run's session, leaving its tab and
// conversation as sleep does. One that hasn't begun has nothing to keep, so its
// tab closes.
func (s *Server) endImprover(id string) {
	id = s.tabs.record.Now(id)
	tab := s.tabs.Get(id)
	if tab == nil || tab.Record.Role != improverRole {
		return
	}
	if tab.Record.Claude == nil {
		s.tabs.Close(id)
		return
	}
	err := s.tabs.Renew(id, func(r store.TabRecord) store.TabRecord { return asleepRecord(r) })
	if err != nil {
		log.Printf("server: couldn't end the weekly improvements in tab %s: %v", id, err)
	}
}
