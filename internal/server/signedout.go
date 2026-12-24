package server

// This file is Claude's sign-in failing, which stops every session as each
// comes to its next request: A is told once, and one action starts them all
// again.

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

// signedOutWait is how long after the first session stops A is notified, so
// that it can say how many have. A var so tests can shorten it.
var signedOutWait = 30 * time.Second

// carryOnText is what's typed into a session to start it again.
const carryOnText = "carry on"

// outage is what's known of the sign-in failing. began is when the server
// started, told that A has been told and it hasn't worked since, last when it
// last failed, and telling that the notification is on its way.
type outage struct {
	mu    sync.Mutex
	began time.Time
	read  bool // told and last have what sessions stopped before began say
	told  bool
	last  time.Time

	telling bool
}

// signedOut reports whether r's Claude stopped as its sign-in failed.
func signedOut(r store.TabRecord) bool {
	return r.Claude != nil && r.Claude.State == claude.Error && r.Claude.Stopped == claude.SignedOut
}

// signedOutTabs is every tab whose Claude stopped as its sign-in failed.
func (s *Server) signedOutTabs() []*Tab {
	return slices.DeleteFunc(s.tabs.List(), func(t *Tab) bool { return !signedOut(t.Record) })
}

// readOutage has what sessions that stopped before this server started say:
// the one before it told A of them. s.outage.mu must be held.
func (s *Server) readOutage() {
	o := &s.outage
	if o.read {
		return
	}
	o.read = true
	for _, t := range s.signedOutTabs() {
		if since := t.Record.Claude.Since; since.Before(o.began) {
			o.told = true
			if since.After(o.last) {
				o.last = since
			}
		}
	}
	// It has worked since if one given a prompt after that has finished.
	if slices.ContainsFunc(s.tabs.List(), func(t *Tab) bool {
		c := t.Record.Claude
		return c != nil && c.State == claude.Done && c.PromptAt.After(o.last)
	}) {
		o.told = false
	}
}

// signInFailed is a Claude having stopped as its sign-in failed. A is told
// unless A has been since it last worked.
func (s *Server) signInFailed() {
	o := &s.outage
	o.mu.Lock()
	s.readOutage()
	first, telling := !o.told, o.telling
	o.told, o.last = true, s.now()
	o.telling = telling || first
	o.mu.Unlock()
	if !first {
		return
	}
	s.recordEntry(protocol.Notification{Kind: protocol.NotifySignedOut, Text: "Signed out, so sessions are stopping"})
	if telling {
		return // it's still to come, and counts these too
	}
	wait := time.After(signedOutWait)
	go func() {
		select {
		case <-wait:
			o.mu.Lock()
			still := o.told // else it has worked since, or A has carried them on
			o.telling = false
			o.mu.Unlock()
			if still {
				s.tellSignedOut()
			}
		case <-s.done:
		}
	}()
}

// tellSignedOut notifies A of how many sessions have stopped, unless they have
// all been started again or are all in view.
func (s *Server) tellSignedOut() {
	stopped := s.signedOutTabs()
	unseen := slices.ContainsFunc(stopped, func(t *Tab) bool {
		id := t.Record.ID
		if t.Record.FloatOf != "" {
			id = t.Record.FloatOf
		}
		return len(s.windowsOn(id)) == 0 && !s.paneSeen(id)
	})
	if unseen && s.tabs.cfg().Notifications.Stopped {
		s.tellDesktop("", "Signed out: "+plural(len(stopped), "session")+" stopped so far. Type /login in one of them")
	}
}

// signInWorks is told of every hook a Claude sends, with its tab's record. One
// that gets somewhere with a prompt from after the last failure is signed in,
// so the next failure is another.
func (s *Server) signInWorks(e claude.Event, r store.TabRecord) {
	if e.Name != "PreToolUse" && e.Name != "Stop" || r.Claude == nil {
		return
	}
	o := &s.outage
	o.mu.Lock()
	defer o.mu.Unlock()
	s.readOutage()
	if o.told && r.Claude.PromptAt.After(o.last) {
		o.told = false
	}
}

// carryOnSignedOut starts again every session that the sign-in failing
// stopped, and says how that went. A asked for it, so it goes into one a window
// is on too.
func (s *Server) carryOnSignedOut() string {
	tabs := s.signedOutTabs()
	if len(tabs) == 0 {
		return "No session is stopped by signing out"
	}
	// If A hasn't signed in they all stop again, and A is told so again.
	s.outage.mu.Lock()
	s.readOutage()
	s.outage.told = false
	s.outage.mu.Unlock()
	errs := make([]error, len(tabs))
	var all sync.WaitGroup
	for i, t := range tabs {
		all.Go(func() { errs[i] = s.typeCarryOn(t) })
	}
	all.Wait()
	started, not := 0, []string{}
	for i, err := range errs {
		if err == nil {
			started++
			continue
		}
		not = append(not, claude.OneLine(tabs[i].Record.Name)+": it "+err.Error())
	}
	said := "Carrying on " + plural(started, "session")
	if started == 0 {
		said = "None carried on"
	}
	if len(not) > 0 {
		said += ". Not " + not[0]
	}
	if more := len(not) - 1; more > 0 {
		said += fmt.Sprintf(", and %d more", more)
	}
	return said
}

// typeCarryOn types carryOnText into tab and presses Enter, if its Claude is
// at an empty prompt box. It's looked at on the tab's input goroutine, right
// before typing. An error is why not, to follow "it".
func (s *Server) typeCarryOn(tab *Tab) error {
	id := tab.Record.ID
	// A may have just signed in there.
	time.Sleep(time.Until(tab.Keyed.Add(drawWait)))
	try := func(in *tabInput) error {
		tab := s.tabs.Get(id)
		switch {
		case tab == nil || !signedOut(tab.Record):
			return errors.New("isn't stopped any more")
		case !s.up(id) || !claudeAtPrompt(tab):
			return errNoPrompt
		case s.wakeFactsOf(id).Draft:
			return errHeldDraft
		}
		if err := typingHeld(tab, false); err != nil {
			return err
		}
		if boxHeld(tab) || !s.claimStart(id) {
			return errors.New("was just typed in")
		}
		in.withTerm(s, func(tm *term.Term) {
			tm.Paste(carryOnText)
			tm.SendKey(uv.Key{Code: uv.KeyEnter})
		})
		return nil
	}
	var taken atomic.Bool // by the typing, or by giving up on it
	done := make(chan error, 1)
	queued := s.input(id, carryOnText, func(in *tabInput) {
		if taken.CompareAndSwap(false, true) {
			done <- try(in)
		}
	})
	if queued {
		select {
		case err := <-done:
			return err
		case <-time.After(sendWait):
			if !taken.CompareAndSwap(false, true) {
				return <-done
			}
		}
	}
	return errors.New("isn't taking input")
}

// carryOnSignedOut does it for a window and tells it how that went.
func (c *client) carryOnSignedOut() {
	c.send(protocol.Message{Type: protocol.TypeInfo, Text: c.srv.carryOnSignedOut()})
}
