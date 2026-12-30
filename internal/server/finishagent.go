package server

// This file is "Finish up and stop" for agents other than Claude. InOut can't
// add to a turn of theirs, so each is typed to as its turn ends, as it is for a
// forum post, and gets one more turn to commit in. One that doesn't say what
// it's doing can't be asked, and the page says so.

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

// finishAgentText is what an agent other than Claude is told.
const finishAgentText = `The user has asked every working session, through InOut, to finish up and stop. Don't start another step. In this order:
1. Stop anything you left running in the background.
2. Commit your own changes on the branch you're on, the way this repo does it. This is the user asking for the commit, and one that says it's unfinished is fine. Leave changes that aren't yours, and don't push.
3. End your turn with a short message a new agent who has seen none of this could carry on from: what the work is for, what's done and how it was checked, what isn't, what comes next, the branch, and what the user has decided. Put no password, key or token in it. Don't ask the user anything unless you can't stop without the answer.
InOut checks with git whether it's committed. The user will say when to carry on.`

// agentBusy reports whether r is another agent that says it's part way through
// something, a question to A included.
func agentBusy(r store.TabRecord) bool {
	return r.Kind == agentKind && r.PanelOf == "" && r.Said != nil && !settled(r.Said)
}

// unaskable is the other agents' sessions that can't be asked, as they don't
// say what they're doing and may be working, or are at work in a shell A ran
// them in, where InOut can't tell who has the prompt.
func (s *Server) unaskable() (out []protocol.FinishMissed) {
	for _, t := range s.tabsWhere(func(r store.TabRecord) bool {
		return r.Kind == agentKind && r.PanelOf == "" && !r.Asleep && r.Said == nil
	}) {
		why := agentIn(t.Record).Why(agent.State)
		out = append(out, protocol.FinishMissed{Tab: t.Record.ID, Name: claude.OneLine(t.Record.Name),
			Why: cmp.Or(why, agentName(t.Record)+" hasn't said what it's doing")})
	}
	for _, t := range s.tabsWhere(func(r store.TabRecord) bool {
		return r.Kind != agentKind && r.PanelOf == "" && r.Said != nil && !settled(r.Said)
	}) {
		if otherAgent(t) {
			out = append(out, protocol.FinishMissed{Tab: t.Record.ID, Name: claude.OneLine(t.Record.Name), Why: "it was started by hand in a shell"})
		}
	}
	return out
}

// saidMissed says which sessions couldn't be asked, "" for none.
func saidMissed(missed []protocol.FinishMissed) string {
	switch len(missed) {
	case 0:
		return ""
	case 1:
		return "InOut couldn't ask " + missed[0].Name + ": " + missed[0].Why
	}
	var names []string
	for _, m := range missed {
		names = append(names, m.Name)
	}
	return "InOut couldn't ask " + strings.Join(names, ", ") + ", as it can't safely type to them"
}

// doing is what r's session does, by rec, its record now. Another agent that
// has yet to be told still counts as working once its turn is over, as it's
// about to be typed to, and so does one that was and hasn't said it has begun.
func (r *finishRow) doing(rec store.TabRecord) string {
	does := finishDoes(rec, r.Held)
	if rec.Kind == agentKind && does == protocol.FinishStopped && r.Told.IsZero() && r.Cant == "" && !r.CutOff {
		return protocol.FinishWorking
	}
	return does
}

// finishSaid is finishMoved for another agent, which has said what it's doing.
func (s *Server) finishSaid(tab string, rec store.TabRecord) {
	if rec.Kind != agentKind || !s.finish.about(tab) {
		return
	}
	now := s.now()
	f := &s.finish
	f.mu.Lock()
	r := f.row(tab)
	rec, ok := s.tabs.listedRecord(tab) // with f.mu held, so an older state never lands last
	if r == nil || !ok || rec.Said == nil {
		f.mu.Unlock()
		return
	}
	if !settled(rec.Said) {
		r.Held = false
		if !r.Stopped.IsZero() && r.Enter.After(r.Stopped) {
			r.His = true
		}
	}
	news, look := r.goes(r.doing(rec), now)
	if r.CutOff && !r.info().Over() {
		f.drop(func(o *finishRow) bool { return o == r })
		news, look = true, false
	}
	f.mu.Unlock()
	if look {
		go s.finishLook(tab)
	}
	if news {
		s.finishNews()
	}
}

// finishType types to the other agent in tab, whose turn is over, what it's to
// be told: to finish up, or that it can carry on. It reports whether it did.
// Nothing is typed after a turn that may not have ended by itself. The word to
// carry on is given once, or not at all: what the user has had it do since is
// newer.
func (s *Server) finishType(tab string) bool {
	t := s.tabs.Get(tab)
	if t == nil || t.Record.Kind != agentKind || !s.finish.about(tab) {
		return false
	}
	f := &s.finish
	f.mu.Lock()
	r := f.row(tab)
	_, on := f.on[tab]
	text := ""
	switch {
	case on:
		delete(f.on, tab)
		text = finishUndoText
	case r != nil && r.Told.IsZero() && r.Cant == "" && !r.CutOff && !r.Quiet && s.now().Sub(r.Asked) <= r.reach():
		r.Told, r.Held = s.now(), true // first, so nobody else types it as well
		text = finishAgentText
	}
	f.mu.Unlock()
	if text = s.spend.Text(spend.FinishUp, text, ""); text == "" {
		return false
	}
	began := time.Now()
	err := s.typeToAgent(tab, text, notFinished)
	look, untold := false, ""
	if err != nil {
		var later *notYetError
		passes := errors.As(err, &later)
		f.mu.Lock()
		switch {
		case on:
			now := s.tabs.Get(tab)
			switch {
			case now == nil || f.row(tab) != nil || now.Entered.After(began):
			case passes: // it's told in a moment, or as the turn that's on ends
				f.on[tab] = ""
			default:
				untold = s.whichTab(now.Record) + " couldn't be told to carry on: " + err.Error()
			}
		case !on && f.row(tab) == r && passes: // the end of the turn that's on brings it back here
			r.Told, r.Held = time.Time{}, false
		case !on && f.row(tab) == r:
			r.Told, r.Held, r.Cant = time.Time{}, false, err.Error()
			_, look = r.goes(r.doing(t.Record), s.now())
			r.CutOff = true
		}
		f.mu.Unlock()
		if passes && later.look {
			s.lookLater(tab) // and here, no turn may be on
		}
	}
	if look {
		go s.finishLook(tab)
	}
	if untold != "" {
		s.toast(untold) // its row went when it was let carry on
	}
	s.finishNews()
	return err == nil
}

// notYetError is why another agent can't be typed to now, when it can be soon:
// it has started on something else, or was just sent something. look is
// whether to try again shortly, as no turn may end meanwhile.
type notYetError struct {
	error
	look bool
}

// notYet is err, from enterHeld for t, as a notYetError when it passes.
func notYet(t *Tab, err error) error {
	switch said := t.Record.Said; {
	case err == nil || said == nil:
		return err
	case !settled(said) || said.Report && !t.Entered.IsZero() && !said.At.After(t.Entered):
		return &notYetError{err, false}
	case !said.Report && time.Since(t.Entered) < caughtUp:
		return &notYetError{err, true}
	}
	return err
}

// typeToAgent types text to the other agent in tab id and presses Enter, if
// that can't answer a question there and may, when there is one, allows it. An
// error is why it wasn't sent.
func (s *Server) typeToAgent(id, text string, may func(*Tab) error) error {
	if !s.up(id) {
		if s.asksWhere(id) {
			return s.whyAsleep(id)
		}
		return errAsleep
	}
	if t := s.tabs.Get(id); t != nil { // the last key may still be being drawn
		time.Sleep(time.Until(t.Keyed.Add(drawWait)))
	}
	var taken atomic.Bool // by the typing, or by giving up on it
	done := make(chan error, 1)
	queued := s.input(id, "text from InOut", func(in *tabInput) {
		if !taken.CompareAndSwap(false, true) {
			return
		}
		s.tabs.readSignal(id)
		t := s.tabs.Get(id)
		if t == nil {
			done <- errors.New("it has closed")
			return
		}
		err := notYet(t, enterHeld(t))
		if err == nil && may != nil {
			err = may(t)
		}
		if err == nil && time.Since(t.Keyed) < drawWait {
			err = &notYetError{errors.New("the user is typing there"), true}
		}
		if err == nil {
			err = untypable(t, text)
		}
		if err == nil && !s.claimStart(id) {
			err = &notYetError{errors.New("something was just typed there"), true}
		}
		if err == nil {
			var noEnter error
			if noEnter, err = in.typeText(s, text, true); noEnter != nil {
				err = fmt.Errorf("the words are there but not sent, as %w", noEnter)
			}
		}
		done <- err
	})
	if !queued {
		return errors.New(notTakingInput)
	}
	select {
	case err := <-done:
		return err
	case <-time.After(sendWait):
		if taken.CompareAndSwap(false, true) {
			return errors.New(notTakingInput)
		}
		return <-done
	}
}

// finishTypeRested types to those of tabs that are other agents whose turn is
// over already.
func (s *Server) finishTypeRested(tabs []string) {
	for _, id := range tabs {
		if t := s.tabs.Get(id); t != nil && t.Record.Kind == agentKind && settled(t.Record.Said) {
			go s.finishType(id)
		}
	}
}

// missedNow is those of missed still open. f.mu must be held.
func (s *Server) missedNow() []protocol.FinishMissed {
	return slices.DeleteFunc(slices.Clone(s.finish.missed), func(m protocol.FinishMissed) bool {
		_, ok := s.tabs.listedRecord(m.Tab)
		return !ok
	})
}
