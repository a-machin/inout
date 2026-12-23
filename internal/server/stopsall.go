package server

// This file is what stops every session at once, each as it comes to its next
// request: Claude's sign-in failing, and a usage limit. A is told once for each,
// and one action starts them all again.

import (
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

// stopsAllWait is how long after the first session stops A is notified, so
// that it can say how many have. A var so tests can shorten it.
var stopsAllWait = 30 * time.Second

// carryOnText is what's typed into a session to start it again.
const carryOnText = "carry on"

// stopsAll is one thing that stops every session: kind is its entry in the
// history. began is when the server started. told is that A has been told and
// it hasn't worked since, last when a session last stopped for it, why and
// lifts what that one gave, and telling that the notification is on its way.
type stopsAll struct {
	kind    string
	stopped func(store.TabRecord) bool

	mu      sync.Mutex
	began   time.Time
	read    bool // the rest have what sessions stopped before began say
	told    bool
	telling bool
	last    time.Time
	why     string
	lifts   time.Time
}

// signedOut reports whether r's Claude stopped as its sign-in failed.
func signedOut(r store.TabRecord) bool {
	return r.Claude != nil && r.Claude.State == claude.Error && r.Claude.Stopped == claude.SignedOut
}

// atLimit reports whether r's Claude stopped at a usage limit.
func atLimit(r store.TabRecord) bool {
	return r.Claude != nil && r.Claude.State == claude.Error && strings.HasPrefix(r.Claude.Stopped, claude.UsageLimit)
}

// leftAtLimit reports whether r is still stopped at a limit that has lifted,
// with time for Claude to have carried on by itself.
func leftAtLimit(r store.TabRecord, now time.Time) bool {
	return atLimit(r) && !r.Claude.Lifts.IsZero() && now.After(r.Claude.Lifts.Add(claude.LiftWait))
}

// causeOf is what stopped r that stops every session, nil for anything else.
func (s *Server) causeOf(r store.TabRecord) *stopsAll {
	for _, o := range []*stopsAll{&s.signOut, &s.limit} {
		if o.stopped(r) {
			return o
		}
	}
	return nil
}

// tabsWhere is the tabs whose record is is true of.
func (s *Server) tabsWhere(is func(store.TabRecord) bool) []*Tab {
	return slices.DeleteFunc(s.tabs.List(), func(t *Tab) bool { return !is(t.Record) })
}

// readBefore has o say what sessions that stopped before this server started
// do: the one before it told A of them. o.mu must be held.
func (s *Server) readBefore(o *stopsAll) {
	if o.read {
		return
	}
	o.read = true
	for _, t := range s.tabsWhere(o.stopped) {
		if c := t.Record.Claude; c.Since.Before(o.began) && (!o.told || c.Since.After(o.last)) {
			o.told, o.last, o.why, o.lifts = true, c.Since, c.Stopped, c.Lifts
		}
	}
	// It has worked since if one given a prompt after that has finished.
	if len(s.tabsWhere(func(r store.TabRecord) bool {
		return r.Claude != nil && r.Claude.State == claude.Done && r.Claude.PromptAt.After(o.last)
	})) > 0 {
		o.told = false
	}
}

// stoppedForAll is r's Claude having stopped for o. A is told unless A has
// been since it last worked. A limit that lifts later is another one.
func (s *Server) stoppedForAll(o *stopsAll, r store.TabRecord) {
	c := r.Claude
	o.mu.Lock()
	s.readBefore(o)
	first, telling := !o.told || c.Lifts.After(o.lifts.Add(time.Minute)), o.telling
	o.told, o.last = true, s.now()
	if first {
		o.why, o.lifts = c.Stopped, c.Lifts
	}
	if first && !telling {
		o.telling = true
		noteTelling(o.kind, true)
	}
	o.mu.Unlock()
	if !first {
		return
	}
	n := protocol.Notification{Kind: o.kind, Name: "Signed out", Text: "so sessions are stopping"}
	if o == &s.limit {
		n.Name = limitName(c.Stopped)
	}
	s.recordEntry(n)
	if !telling { // else it's still to come, and counts these too
		s.tellLater(o, false)
	}
}

// limitName is why, of a session at a usage limit, to start a line with.
func limitName(why string) string {
	if why == claude.UsageLimit {
		return "Usage limit reached"
	}
	return "U" + why[1:]
}

// tellLater notifies A of o after stopsAllWait. noted is that the server
// before this one was to: its tabs may still be coming back until then.
func (s *Server) tellLater(o *stopsAll, noted bool) {
	go func() {
		select {
		case <-time.After(stopsAllWait):
		case <-s.done:
			return // the next server tells A (see tellNoted)
		}
		o.mu.Lock()
		if noted && !o.told {
			o.read = false
		}
		s.readBefore(o)
		still, why := o.told, o.why // told unless it has worked since, or A has carried them on
		o.telling = false
		noteTelling(o.kind, false)
		o.mu.Unlock()
		if still {
			s.tellStopped(o, why)
		}
	}()
}

// noteTelling keeps, for the next server, that the notification of kind is on
// its way, or that it no longer is.
func noteTelling(kind string, on bool) {
	var err error
	if on {
		err = os.WriteFile(paths.Telling(kind), nil, 0o600)
	} else if err = os.Remove(paths.Telling(kind)); os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		log.Printf("server: can't note whether A is still to be told of %s: %v", kind, err)
	}
}

// tellNoted has the notifications that the server before this one didn't get
// to come after all.
func (s *Server) tellNoted() {
	for _, o := range []*stopsAll{&s.signOut, &s.limit} {
		if _, err := os.Stat(paths.Telling(o.kind)); err == nil {
			o.mu.Lock()
			o.telling = true
			o.mu.Unlock()
			s.tellLater(o, true)
		}
	}
}

// tellStopped notifies A of how many sessions have stopped for o, giving why,
// unless they have all been started again or are all in view.
func (s *Server) tellStopped(o *stopsAll, why string) {
	stopped := s.tabsWhere(func(r store.TabRecord) bool { return o.stopped(r) && r.Claude.Stopped == why })
	unseen := slices.ContainsFunc(stopped, func(t *Tab) bool {
		id := t.Record.ID
		if t.Record.FloatOf != "" {
			id = t.Record.FloatOf
		}
		return len(s.windowsOn(id)) == 0 && !s.paneSeen(id)
	})
	if !unseen || !s.tabs.cfg().Notifications.Stopped {
		return
	}
	text := ": " + plural(len(stopped), "session") + " stopped so far. "
	switch {
	case o == &s.signOut:
		text = "Signed out" + text + "Type /login in one of them"
	case why == claude.UsageLimit:
		text = limitName(why) + text + "They should carry on by themselves when it lifts"
	default:
		text = limitName(why) + text + "They should carry on by themselves then"
	}
	s.tellDesktop("", text)
}

// worksAgain is told of every hook a Claude sends, with its tab's record. One
// that gets somewhere with a prompt from after a cause last stopped a session
// is past it, so the next to stop is another.
func (s *Server) worksAgain(e claude.Event, r store.TabRecord) {
	if e.Name != "PreToolUse" && e.Name != "Stop" || r.Claude == nil {
		return
	}
	for _, o := range []*stopsAll{&s.signOut, &s.limit} {
		o.mu.Lock()
		s.readBefore(o)
		if o.told && r.Claude.PromptAt.After(o.last) {
			o.told = false
		}
		o.mu.Unlock()
	}
}

// carryOnStopped starts again every session that the sign-in failing stopped,
// and those left stopped at a limit that has lifted, and says how that went. A
// asked for it, so it goes into one a window is on too.
func (s *Server) carryOnStopped() string {
	now := s.now()
	tabs := s.tabsWhere(func(r store.TabRecord) bool { return signedOut(r) || leftAtLimit(r, now) })
	if len(tabs) == 0 {
		return "No session is waiting to be carried on"
	}
	// If A hasn't signed in they all stop again, and A is told so again.
	s.signOut.mu.Lock()
	s.readBefore(&s.signOut)
	s.signOut.told = false
	s.signOut.mu.Unlock()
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
		not = append(not, s.whichTab(tabs[i].Record)+": it "+err.Error())
	}
	said := "Carrying on " + plural(started, "session")
	if started == 0 {
		said = "None carried on"
	}
	for i, n := range not {
		if i == namedAtMost {
			return said + fmt.Sprintf(". And %d more left", len(not)-i)
		}
		said += ". Not " + n
	}
	return said
}

// namedAtMost is how many of the sessions left out are named.
const namedAtMost = 3

// whichTab is r's name, with its project when other tabs have that name, and
// its number there too when that's the same.
func (s *Server) whichTab(r store.TabRecord) string {
	name := claude.OneLine(r.Name)
	same := s.tabsWhere(func(o store.TabRecord) bool { return o.ID != r.ID && claude.OneLine(o.Name) == name })
	if len(same) == 0 {
		return name
	}
	if slices.ContainsFunc(same, func(t *Tab) bool { return t.Record.ProjectID == r.ProjectID }) {
		name += ", tab " + s.numberOf(r.ID)
	}
	if project := claude.OneLine(s.projectName(r.ProjectID)); project != "" {
		return name + " in " + project
	}
	return name + " at the top level"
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
		case tab == nil || !signedOut(tab.Record) && !leftAtLimit(tab.Record, s.now()):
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

// carryOnStopped does it for a window and tells it how that went.
func (c *client) carryOnStopped() {
	c.send(protocol.Message{Type: protocol.TypeInfo, Text: c.srv.carryOnStopped()})
}
