package server

// This file asks a session that has done real work and gone quiet its closing
// questions (internal/claude/closing.go), once, while its conversation is still
// cached, and keeps the answers in its record. Asking later would read the whole
// conversation again, at about twenty-five times the cost, so it's never late.

import (
	"context"
	"errors"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

const (
	// closingQuiet is how long a session has been quiet before it's asked, and
	// closingLate when it's too late to: the cache lasts an hour.
	closingQuiet = 45 * time.Minute
	closingLate  = 55 * time.Minute
	// closingWork is how long it has to have worked.
	closingWork = 10 * time.Minute
	// closingMost is how often InOut asks one session by itself.
	closingMost = 2
	// closingLength is the most characters an answer keeps.
	closingLength = 2000
)

// sinceDone is how long r's Claude has been finished at now, by the clock on the
// wall: Go's own stops while a Mac sleeps, and the cache doesn't. Go's own is
// used when it says longer, as the wall's can be set back.
func sinceDone(r store.TabRecord, now time.Time) time.Duration {
	return max(now.Round(0).Sub(r.Claude.Since.Round(0)), now.Sub(r.Claude.Since))
}

// closingBy is who asks a session its closing questions.
type closingBy int

const (
	byItself closingBy = iota // InOut, for a session that's due
	byAgent                   // at any time it's still cached, but not on low
	byUser                    // whenever it's not busy, whatever it costs
)

// closingRests reports whether r's Claude is doing nothing until it's typed
// into, with nothing left going in the background.
func closingRests(r store.TabRecord) bool {
	return finishRests(r) && r.Claude.State != claude.Working
}

// closingWorked reports whether r has finished real work it hasn't been asked
// about: long enough, and with something changed.
func closingWorked(r store.TabRecord) bool {
	c := r.Claude
	return c != nil && c.State == claude.Done && c.Changed && !c.WorkFrom.IsZero() &&
		r.Role != roles.Harness && r.Key != "main" && c.Since.Round(0).Sub(c.WorkFrom.Round(0)) >= closingWork
}

// closingDue reports whether t is to be asked by itself at now, as far as its
// record says.
func (s *Server) closingDue(t *Tab, now time.Time) bool {
	r := t.Record
	if !s.tabs.cfg().AskClosingQuestions || !closingWorked(r) || s.answering(r) || r.ClosingAnswers != nil && r.ClosingAnswers.Asked >= closingMost {
		return false
	}
	quiet := sinceDone(r, now)
	return quiet >= closingQuiet && quiet < closingLate && sleepable(t, now, closingQuiet) &&
		!s.isClosing(r.ID) && !s.waits.any(r.ID) && !s.finish.about(r.ID) && !s.stopsNow(s.carryProject(r))
}

// askQuiet asks every session that's due at now. It reads transcripts, so never
// on a window's reader.
func (s *Server) askQuiet(now time.Time) (asked []string) {
	for _, t := range s.tabs.List() {
		if !s.closingDue(t, now) {
			continue
		}
		if err := s.askClosing(t.Record.ID, byItself); err == nil {
			asked = append(asked, t.Record.ID)
		} else if !errors.Is(err, spend.ErrLow) {
			log.Printf("server: tab %s isn't asked its closing questions: it %v", t.Record.ID, err)
		}
		select {
		case <-s.done:
			return asked
		default:
		}
	}
	return asked
}

// closingRefused is why t's session can't be asked its closing questions now, to
// follow "it", nil when it can.
func (s *Server) closingRefused(t *Tab, by closingBy) error {
	switch {
	case t.Record.Kind != "claude" || t.Record.Claude == nil:
		return errors.New("isn't a Claude session")
	case t.Record.Asleep || t.Record.Waking:
		return errors.New("is asleep: open it first")
	case !closingRests(t.Record):
		return errors.New("is still working, or hasn't started")
	case s.answering(t.Record):
		return errors.New("is answering them now")
	case s.isClosing(t.Record.ID):
		return errors.New("is closing")
	case by == byAgent && (s.finish.about(t.Record.ID) || s.stopsNow(s.carryProject(t.Record))):
		return errors.New("has been asked to finish up and stop")
	case by == byAgent && t.Record.Claude.State == claude.Paused:
		return errors.New("was stopped part way by the user. They can still ask, from the palette")
	case by == byAgent && sinceDone(t.Record, s.now()) >= closingLate:
		return errors.New("has been quiet for too long, so asking would read its whole conversation again. The user can still ask, from the palette")
	case by != byUser && s.spend.Level() == spend.Low:
		return spend.ErrLow
	case by != byUser && !hourCache(t.Record.Claude.Transcript):
		return errors.New("isn't known to be on the one-hour cache, so asking would cost too much")
	}
	return nil
}

// askClosing asks tab's session its closing questions. An error is why not, to
// follow "it".
func (s *Server) askClosing(tab string, by closingBy) error {
	t := s.tabs.Get(tab)
	if t == nil {
		return errors.New("has closed")
	}
	if err := s.closingRefused(t, by); err != nil {
		return err
	}
	start := s.spend.Start
	if by == byUser {
		start = s.spend.Asked
	}
	permit, err := start(context.Background(), spend.Closing)
	if err != nil {
		return err
	}
	defer permit.Done()
	still := func(r store.TabRecord) bool {
		if s.isClosing(tab) {
			return false
		}
		if by == byUser {
			return closingRests(r)
		}
		if by == byAgent {
			return permit.Context().Err() == nil && closingRests(r) && r.Claude.State != claude.Paused && sinceDone(r, s.now()) < closingLate
		}
		now := s.tabs.Get(tab)
		return now != nil && permit.Context().Err() == nil && s.closingDue(now, s.now())
	}
	was := t.Record.Claude.WorkFrom
	if err := s.typeResting(t, claude.ClosingAsk, still); err != nil {
		return err
	}
	s.tabs.update(tab, func(r *store.TabRecord) bool {
		if c := r.Claude; c != nil { // here too, in case its hook is lost
			next := *c
			if !was.IsZero() && c.WorkFrom.Equal(was) && c.Closing.IsZero() {
				next.Closing = s.now() // so nothing closes it before its hook comes
			}
			next.WorkFrom, next.Changed = time.Time{}, false
			r.Claude = &next
		}
		if by == byItself {
			next := store.ClosingAnswers{Asked: 1}
			if r.ClosingAnswers != nil {
				next = *r.ClosingAnswers
				next.Asked++
			}
			r.ClosingAnswers = &next
		}
		return true
	})
	return nil
}

// hourCache reads whether the last request in transcript used the one-hour
// cache. No file is no.
func hourCache(transcript string) bool {
	f, err := os.Open(transcript)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	return err == nil && info.Mode().IsRegular() && claude.HourCache(f, info.Size())
}

// closingAnswered keeps the reply of e, the end of the turn that answered, in
// tab. From a turn that went on to other work only answers by number are kept,
// as the rest may be about that. at is when they were kept, 0 for nothing kept.
func (s *Server) closingAnswered(tab string, e claude.Event) (at int64) {
	answers := claude.ClosingAnswers(cleanSecrets(e.Reply))
	if len(answers) == 0 || !e.Closing && len(answers) != len(claude.ClosingLabels) {
		return 0
	}
	for i, a := range answers {
		answers[i] = ansi.Truncate(claude.Lines(ansi.Strip(a), closingLength), closingLength, "…")
	}
	at = s.now().Unix()
	s.tabs.update(tab, func(r *store.TabRecord) bool {
		next := store.ClosingAnswers{Session: currentSession(*r), Answers: answers, At: at}
		if r.ClosingAnswers != nil {
			next.Asked = r.ClosingAnswers.Asked
		}
		r.ClosingAnswers = &next
		return true
	})
	return at
}

// closingCostWait is how long the end of a turn has to reach the transcript,
// which is looked at closingCostLooks times.
const (
	closingCostWait  = 300 * time.Millisecond
	closingCostLooks = 3
)

// closingCost keeps what e's turn, which gave the answers tab kept at at, used. One that
// went on to other work isn't counted, as that's in it too. It reads r's
// transcript, so never on a window's reader.
func (s *Server) closingCost(tab string, at int64, e claude.Event, r store.TabRecord) {
	if at == 0 || !e.Closing || e.Asked.IsZero() || r.Claude == nil {
		return
	}
	to := s.now()
	for i := range closingCostLooks {
		if i > 0 {
			select {
			case <-s.done:
				return
			case <-time.After(closingCostWait):
			}
		}
		cost, ok := costOf(r.Claude.Transcript, e.Asked, to)
		if !ok {
			continue
		}
		s.tabs.update(tab, func(now *store.TabRecord) bool {
			if now.ClosingAnswers == nil || now.ClosingAnswers.At != at || now.ClosingAnswers.Session != currentSession(r) {
				return false
			}
			next := *now.ClosingAnswers
			next.Cost = &store.ClosingCost{ClosingCost: cost, At: e.Asked.Unix()}
			now.ClosingAnswers = &next
			return true
		})
		return
	}
}

// costOf is claude.CostOf for the file transcript.
func costOf(transcript string, from, to time.Time) (claude.ClosingCost, bool) {
	f, err := os.Open(transcript)
	if err != nil {
		return claude.ClosingCost{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return claude.ClosingCost{}, false
	}
	return claude.CostOf(f, info.Size(), from, to)
}

// answering reports whether r's Claude is answering them.
func (s *Server) answering(r store.TabRecord) bool {
	return r.Claude != nil && r.Claude.InClosing(s.now())
}

// closingOf is what the windows show of r's closing questions, nil for
// nothing. The answers show only in the conversation they're from.
func (s *Server) closingOf(r store.TabRecord) *protocol.Closing {
	out := protocol.Closing{Asking: s.answering(r), Worked: r.Kind == "claude" && closingWorked(r), Ends: s.closesAfter(r.ID)}
	if c := r.ClosingAnswers; c != nil && len(c.Answers) > 0 && (c.Session == "" || c.Session == currentSession(r)) {
		out.Answers, out.At = slices.Clone(c.Answers), c.At
		if c.Cost != nil {
			out.Cost = &protocol.ClosingCost{Read: c.Cost.Read, Write: c.Cost.Write, Output: c.Cost.Output, About: c.Cost.About, At: c.Cost.At}
		}
	}
	if !out.Asking && !out.Worked && !out.Ends && out.Answers == nil {
		return nil
	}
	return &out
}

// askClosing asks for a window, and tells it how that went.
func (c *client) askClosing(tab string) {
	said := "Asked its closing questions"
	if err := c.srv.askClosing(tab, byUser); err != nil {
		said = "Not asked: it " + strings.TrimSuffix(err.Error(), ".")
	}
	c.send(protocol.Message{Type: protocol.TypeInfo, Text: said})
}
