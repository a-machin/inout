package server

// This file holds back the closing of a session that's answering its closing
// questions, until it has answered or a minute has gone.

import (
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

const (
	// closingHoldMost is how long closing waits for the answers.
	closingHoldMost = time.Minute
	// closingKept is how long after the turn is over they're waited for: they
	// are kept a moment after its state says so.
	closingKept = time.Second
	// closingNext is how long a prompt queued meanwhile has to start.
	closingNext = 500 * time.Millisecond
)

// closingHold is a tab that closes once the sessions in it and in a float over
// it have answered.
type closingHold struct {
	sessions []string
	why      string
	from     *client // the window that asked, nil for none
	sure     bool    // it closes even if it has gone on to other work
	// busy and drafts are the tabs that were at work, or had something half
	// typed, when it was asked: closing them was asked for all the same.
	busy, drafts map[string]bool
	then         func() // done as it closes, nil for nothing
	now, kept    func() // closes at once, and says the answers are kept
	cut, done    chan struct{}
}

// answeringIn is the tabs whose sessions are answering, of id and a float over
// it.
func (s *Server) answeringIn(id string) (out []string) {
	for _, t := range s.tabs.List() {
		if r := t.Record; (r.ID == id || r.FloatOf == id) && s.answering(r) {
			out = append(out, r.ID)
		}
	}
	return out
}

// wentOn is why tab id isn't to close after all, to follow the name of the
// session it's about, "" for no reason: the user has given it, or one in a float
// over it, something else to do since h was asked, or begun to.
func (s *Server) wentOn(id string, h *closingHold) (name, why string) {
	for _, t := range s.tabs.List() {
		r := t.Record
		if r.ID != id && r.FloatOf != id {
			continue
		}
		if !h.busy[r.ID] && s.atWork(r) {
			if r.Claude.State == claude.NeedsYou || r.Claude.InChat() != "" {
				return claude.OneLine(r.Name), " has a question for you"
			}
			return claude.OneLine(r.Name), " is on something else now"
		}
		if !h.drafts[r.ID] && halfTyped(t) {
			return claude.OneLine(r.Name), " has something typed and not sent"
		}
	}
	return "", ""
}

// atWork reports whether r's Claude is working, or waits on the user, on
// anything but its closing questions. A question it asked in chat counts.
func (s *Server) atWork(r store.TabRecord) bool {
	if r.Claude == nil || s.answering(r) {
		return false
	}
	state, _ := r.Claude.Shows()
	return state == claude.Working || state == claude.NeedsYou
}

// closeSoon closes tab id, with why for the tab history: now, or once its
// session has given its closing answers, which it reports. from is the window
// that asked, nil for none, and one asking again closes it at once. sure is
// that it closes whatever is done in it meanwhile, and then, when not nil, is
// done as it closes.
func (s *Server) closeSoon(id, why string, from *client, sure bool, then func()) (waits bool) {
	sessions := s.answeringIn(id)
	busy, drafts := map[string]bool{}, map[string]bool{}
	if len(sessions) > 0 {
		for _, t := range s.tabs.List() {
			if r := t.Record; r.ID == id || r.FloatOf == id {
				busy[r.ID], drafts[r.ID] = s.atWork(r), halfTyped(t)
			}
		}
	}
	s.holdMu.Lock()
	h := s.holds[id]
	switch {
	case h != nil:
		h.sure = h.sure || sure
		s.holdMu.Unlock()
		if from != nil && !sure {
			h.now()
		}
		return true
	case len(sessions) == 0:
		s.holdMu.Unlock()
		if then != nil {
			then()
		}
		s.tabs.CloseFor(id, why)
		return false
	}
	h = &closingHold{sessions: sessions, why: why, from: from, sure: sure, busy: busy, drafts: drafts, then: then, cut: make(chan struct{}), done: make(chan struct{})}
	h.now = sync.OnceFunc(func() { close(h.cut) })
	h.kept = sync.OnceFunc(func() { close(h.done) })
	if s.holds == nil {
		s.holds = map[string]*closingHold{}
	}
	s.holds[id] = h
	most := s.holdMost
	s.holdMu.Unlock()
	if most == 0 {
		most = closingHoldMost
	}
	s.tabs.events.push(Event{EventChanged, id})
	s.sayHolds(from)
	go s.closeHeldBack(id, h, most)
	return true
}

// closeHeldBack closes tab id once h is over.
func (s *Server) closeHeldBack(id string, h *closingHold, most time.Duration) {
	s.awaitAnswers(id, h, most)
	select {
	case <-h.cut:
	case <-s.done:
	case <-time.After(closingNext):
	}
	s.holdMu.Lock()
	delete(s.holds, id)
	sure := h.sure
	s.holdMu.Unlock()
	select {
	case <-h.cut:
		sure = true
	default:
	}
	s.sayHolds(h.from)
	if name, why := s.wentOn(id, h); why != "" && !sure {
		s.tabs.events.push(Event{EventChanged, id})
		if h.from != nil {
			h.from.send(protocol.Message{Type: protocol.TypeInfo, Text: "Not closed: " + name + why})
		}
		return
	}
	if h.then != nil {
		h.then()
	}
	s.tabs.CloseFor(id, h.why)
}

// awaitAnswers waits until every session in tab id has answered, for most at
// the longest.
func (s *Server) awaitAnswers(id string, h *closingHold, most time.Duration) {
	late := time.NewTimer(most)
	defer late.Stop()
	look := time.NewTicker(100 * time.Millisecond)
	defer look.Stop()
	var over time.Time
	for {
		select {
		case <-h.done:
			return
		case <-h.cut:
			return
		case <-late.C:
			return
		case <-s.done:
			return
		case <-look.C:
		}
		switch {
		case s.tabs.Get(id) == nil:
			return
		case len(s.answeringIn(id)) > 0:
			over = time.Time{}
		case over.IsZero():
			over = time.Now()
		case time.Since(over) >= closingKept:
			return
		}
	}
}

// answersKept is told that tab's session has ended the turn that answers, and
// that what it said is kept.
func (s *Server) answersKept(tab string) {
	s.holdMu.Lock()
	defer s.holdMu.Unlock()
	for id, h := range s.holds {
		if slices.Contains(h.sessions, tab) && len(s.answeringIn(id)) == 0 {
			h.kept()
		}
	}
}

// closesAfter reports whether tab closes once its session has answered.
func (s *Server) closesAfter(tab string) bool {
	s.holdMu.Lock()
	defer s.holdMu.Unlock()
	for id, h := range s.holds {
		if id == tab || slices.Contains(h.sessions, tab) {
			return true
		}
	}
	return false
}

// closeHolds closes at once every tab that waits for window c.
func (s *Server) closeHolds(c *client) {
	s.holdMu.Lock()
	defer s.holdMu.Unlock()
	for _, h := range s.holds {
		if h.from == c {
			h.now()
		}
	}
}

// sayHolds tells window c what it's waiting for, or that it no longer is.
func (s *Server) sayHolds(c *client) {
	if c == nil {
		return
	}
	n, name := 0, ""
	s.holdMu.Lock() // until it's sent, so an older line never lands last
	defer s.holdMu.Unlock()
	for _, h := range s.holds {
		if h.from != c {
			continue
		}
		for _, id := range h.sessions {
			n++
			if t := s.tabs.Get(id); t != nil {
				name = claude.OneLine(t.Record.Name)
			}
		}
	}
	text := ""
	switch {
	case n == 1 && name != "":
		text = "Waiting for " + name + "'s closing answers, up to a minute"
	case n == 1:
		text = "Waiting for closing answers, up to a minute"
	case n > 1:
		text = "Waiting for " + strconv.Itoa(n) + " sessions' closing answers, up to a minute"
	}
	c.send(protocol.Message{Type: protocol.TypeClosingHold, Text: text})
}
