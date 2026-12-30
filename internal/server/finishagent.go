package server

// This file is "Finish up and stop" for agents other than Claude. InOut can't
// add to a turn of theirs, so each is typed to as its turn ends, as it is for a
// forum post, and gets one more turn to commit in. One that doesn't say what
// it's doing can't be asked, and the page says so.

import (
	"cmp"
	"errors"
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
// say what they're doing: they may be working.
func (s *Server) unaskable() (out []protocol.FinishMissed) {
	for _, t := range s.tabsWhere(func(r store.TabRecord) bool {
		return r.Kind == agentKind && r.PanelOf == "" && !r.Asleep && r.Said == nil
	}) {
		why := agentIn(t.Record).Why(agent.State)
		out = append(out, protocol.FinishMissed{Tab: t.Record.ID, Name: claude.OneLine(t.Record.Name),
			Why: cmp.Or(why, agentName(t.Record)+" hasn't said what it's doing")})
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
	return "InOut couldn't ask " + strings.Join(names, ", ") + ", as it can't tell what they're doing"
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
	if r == nil {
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
	case r != nil && r.Told.IsZero() && r.Cant == "" && !r.CutOff && s.now().Sub(r.Asked) <= finishReach:
		r.Told, r.Held = s.now(), true // first, so nobody else types it as well
		text = finishAgentText
	}
	f.mu.Unlock()
	if text = s.spend.Text(spend.FinishUp, text, ""); text == "" {
		return false
	}
	err := s.typeToAgent(tab, text)
	look := false
	if err != nil {
		f.mu.Lock()
		switch {
		case on && f.row(tab) == nil:
			f.on[tab] = ""
		case !on && f.row(tab) == r:
			r.Told, r.Held, r.Cant = time.Time{}, false, err.Error()
			_, look = r.goes(r.doing(t.Record), s.now())
			r.CutOff = true
		}
		f.mu.Unlock()
	}
	if look {
		go s.finishLook(tab)
	}
	s.finishNews()
	return err == nil
}

// typeToAgent types text to the other agent in tab id and presses Enter, if
// that can't answer a question there. An error is why nothing was typed.
func (s *Server) typeToAgent(id, text string) error {
	if !s.up(id) {
		return errAsleep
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
		err := enterHeld(t)
		if err == nil {
			err = untypable(t, text)
		}
		if err == nil && !s.claimStart(id) {
			err = errors.New("something was just typed there")
		}
		if err == nil {
			_, err = in.typeText(s, text, true)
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
