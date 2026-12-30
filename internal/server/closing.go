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
	// closingWait is how long an answer is waited for before the session no
	// longer says it's answering.
	closingWait = 10 * time.Minute
	// closingLength is the most characters an answer keeps.
	closingLength = 2000
)

// sinceDone is how long r's Claude has been finished at now, by the clock on the
// wall: Go's own stops while a Mac sleeps, and the cache doesn't.
func sinceDone(r store.TabRecord, now time.Time) time.Duration {
	return now.Round(0).Sub(r.Claude.Since.Round(0))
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
	if !closingWorked(r) || !r.Claude.Closing.IsZero() || r.ClosingAnswers != nil && r.ClosingAnswers.Asked >= closingMost {
		return false
	}
	quiet := sinceDone(r, now)
	return quiet >= closingQuiet && quiet < closingLate && sleepable(t, now, closingQuiet) &&
		!s.finish.about(r.ID) && !s.stopsNow(r.ProjectID)
}

// askQuiet asks every session that's due at now. It reads transcripts, so never
// on a window's reader.
func (s *Server) askQuiet(now time.Time) (asked []string) {
	for _, t := range s.tabs.List() {
		if !s.closingDue(t, now) {
			continue
		}
		if err := s.askClosing(t.Record.ID, false); err == nil {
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

// askClosing asks tab's session its closing questions. byHand is that the user
// has just asked for it, which goes ahead on low and whatever it costs. An error
// is why not, to follow "it".
func (s *Server) askClosing(tab string, byHand bool) error {
	t := s.tabs.Get(tab)
	switch {
	case t == nil:
		return errors.New("has closed")
	case t.Record.Kind != "claude" || t.Record.Claude == nil:
		return errors.New("isn't a Claude session")
	case t.Record.Asleep || t.Record.Waking:
		return errors.New("is asleep: open it first")
	case !finishRests(t.Record):
		return errors.New("is still working, or hasn't started")
	case s.answering(t.Record):
		return errors.New("is answering them now")
	}
	start := s.spend.Start
	if byHand {
		start = s.spend.Asked
	}
	permit, err := start(context.Background(), spend.Closing)
	if err != nil {
		return err
	}
	defer permit.Done()
	if !byHand && !hourCache(t.Record.Claude.Transcript) {
		return errors.New("isn't known to be on the one-hour cache, so asking would cost too much")
	}
	still := func(r store.TabRecord) bool {
		if byHand {
			return finishRests(r)
		}
		now := s.tabs.Get(tab)
		return now != nil && permit.Context().Err() == nil && s.closingDue(now, s.now())
	}
	if err := s.typeResting(t, claude.ClosingAsk, still); err != nil {
		return err
	}
	if !byHand {
		s.tabs.update(tab, func(r *store.TabRecord) bool {
			next := store.ClosingAnswers{Asked: 1}
			if r.ClosingAnswers != nil {
				next = *r.ClosingAnswers
				next.Asked++
			}
			r.ClosingAnswers = &next
			return true
		})
	}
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

// closingAnswered keeps reply, the end of the turn that answered, in tab.
func (s *Server) closingAnswered(tab, reply string) {
	answers := claude.ClosingAnswers(cleanSecrets(reply))
	if len(answers) == 0 {
		return
	}
	for i, a := range answers {
		answers[i] = ansi.Truncate(claude.Lines(ansi.Strip(a), closingLength), closingLength, "…")
	}
	at := s.now().Unix()
	s.tabs.update(tab, func(r *store.TabRecord) bool {
		next := store.ClosingAnswers{Session: currentSession(*r), Answers: answers, At: at}
		if r.ClosingAnswers != nil {
			next.Asked = r.ClosingAnswers.Asked
		}
		r.ClosingAnswers = &next
		return true
	})
}

// answering reports whether r's Claude is answering them.
func (s *Server) answering(r store.TabRecord) bool {
	return r.Claude != nil && !r.Claude.Closing.IsZero() && s.now().Round(0).Sub(r.Claude.Closing.Round(0)) < closingWait
}

// closingOf is what the windows show of r's closing questions, nil for
// nothing. The answers show only in the conversation they're from.
func (s *Server) closingOf(r store.TabRecord) *protocol.Closing {
	out := protocol.Closing{Asking: s.answering(r), Worked: r.Kind == "claude" && closingWorked(r)}
	if c := r.ClosingAnswers; c != nil && len(c.Answers) > 0 && (c.Session == "" || c.Session == currentSession(r)) {
		out.Answers, out.At = slices.Clone(c.Answers), c.At
	}
	if !out.Asking && !out.Worked && out.Answers == nil {
		return nil
	}
	return &out
}

// askClosing asks for a window, and tells it how that went.
func (c *client) askClosing(tab string) {
	said := "Asked its closing questions"
	if err := c.srv.askClosing(tab, true); err != nil {
		said = "Not asked: it " + strings.TrimSuffix(err.Error(), ".")
	}
	c.send(protocol.Message{Type: protocol.TypeInfo, Text: said})
}
