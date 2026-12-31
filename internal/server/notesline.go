package server

// This file is ctrl+enter in the notes: the line the cursor is on goes into
// the prompt of the session behind the project's float, never sent, and the
// float closes so the user sees it there.

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/term"
)

// Why a line of the notes isn't typed, as the notes' bottom row says it.
var (
	errLineEmpty = errors.New("there's nothing on this line to type")
	errLineWhere = errors.New("no session is behind the notes to type into: open them in the project's float over one")
)

// lineSession is the session a line of notes tab caller goes to: the one in
// view behind the float the notes are in, in the window the user used last.
func (s *Server) lineSession(caller string) (w *client, session string, err error) {
	if w = s.lastUsed(); w == nil {
		return nil, "", errLineWhere
	}
	w.mu.Lock()
	session = w.base
	ok := w.focused == caller && session != caller && slices.Contains(w.inViewLocked(), session)
	w.mu.Unlock()
	if r, listed := s.tabs.listedRecord(session); !ok || !listed || !r.InBar() {
		return nil, "", errLineWhere
	}
	return w, session, nil
}

// takesLine says why a line can't be typed at the prompt of tab id, nil when
// it can. Nothing is ever added to what the user has typed there and not sent, or
// typed at a question or into a program a shell is running.
func (s *Server) takesLine(id string) error {
	t := s.tabs.Get(id)
	if t == nil || t.Term == nil {
		return errors.New("the session has gone")
	}
	s.tabs.readSignal(id)
	if t = s.tabs.Get(id); t == nil {
		return errors.New("the session has gone")
	}
	r := t.Record
	name := claude.OneLine(r.Name)
	switch {
	case !s.up(id):
		return fmt.Errorf("%s is asleep or only just waking, so nothing was typed", name)
	case r.Draft:
		return fmt.Errorf("%s has something typed and not sent, so nothing was added", name)
	case doing(r) != nil && doing(r).State == claude.NeedsYou:
		return fmt.Errorf("%s is asking you something, so nothing was typed", name)
	case atPrompt(t):
		return nil
	}
	return fmt.Errorf("%s isn't at a prompt, so nothing was typed", name)
}

// atPrompt reports whether what is typed into t now goes to its agent, or to
// a shell with nothing running in it. An agent other than Claude is at its
// prompt when Enter could be pressed there. One of InOut's own tabs, a panel and a
// Claude that hasn't said it started never are.
func atPrompt(t *Tab) bool {
	r := t.Record
	if otherAgent(t) {
		return enterHeld(t) == nil
	}
	if r.Claude != nil && r.Claude.PID != 0 {
		return claudeAtPrompt(t)
	}
	return r.Kind == "shell" && proc.HasTerminal(t.Term.ProgramPID())
}

// notesLine is the notes-line call: it types text, a line of the notes tab
// calling, into the session behind it. It's looked at again on the session's
// input queue, after every key the user has typed there.
func (s *Server) notesLine(caller string, raw json.RawMessage) (any, error) {
	var a struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	if r, ok := s.tabs.listedRecord(caller); !ok || r.Kind != "notes" {
		return nil, errors.New("only the notes can type a line")
	}
	text := usersLine(a.Text) // the notes are the user's own
	if text == "" {
		return nil, errLineEmpty
	}
	w, id, err := s.lineSession(caller)
	if err != nil {
		return nil, err
	}
	var settled atomic.Bool // typed, refused or given up on
	done := make(chan error, 1)
	queued := s.input(id, "a line of the notes", func(in *tabInput) {
		if !settled.CompareAndSwap(false, true) {
			return
		}
		if now, on, err := s.lineSession(caller); err != nil || now != w || on != id {
			done <- errLineWhere
			return
		}
		err := s.takesLine(id)
		if err == nil {
			s.tabs.userIn(id, true)
			s.drafting(id, true) // before it's there, so nothing is sent after it
			in.withTerm(s, func(tm *term.Term) { tm.Paste(text) })
		}
		done <- err
	})
	if !queued {
		return nil, errors.New("the session isn't taking input, so nothing was typed")
	}
	select {
	case err = <-done:
	case <-time.After(sendWait):
		if settled.CompareAndSwap(false, true) {
			return nil, errors.New("the session isn't taking input, so nothing was typed")
		}
		err = <-done
	}
	if err != nil {
		return nil, err
	}
	w.send(protocol.Message{Type: protocol.TypeUncover, Tab: id, Input: true})
	return nil, nil
}
