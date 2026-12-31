package server

// This file is what stops every session at once, each as it comes to its next
// request: Claude's sign-in failing, and a usage limit. A is told once for each,
// and one action starts them all again.

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/keys"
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

// stopsAll is one kind of thing that stops every session: kind is its entry in
// the history, and began when the server started. Two limits that lift at
// different times are two causes, by their key.
type stopsAll struct {
	kind    string
	stopped func(store.TabRecord) bool

	mu     sync.Mutex
	began  time.Time
	read   bool // causes has what sessions stopped before began say
	causes map[string]*cause
}

// cause is one failed sign-in or one limit: told is that A has been told and
// it hasn't worked since, last when a session last stopped for it, and coming
// that the notification is on its way.
type cause struct {
	told, coming bool
	last         time.Time
	why          string
	lifts        time.Time
}

// causeKey tells what stopped c from any other.
func causeKey(c *claude.Session) string {
	if c.Lifts.IsZero() {
		return c.Stopped
	}
	return c.Stopped + "|" + strconv.FormatInt(c.Lifts.Unix(), 10)
}

// cause is o's cause that stopped c, new if it has to be. o.mu must be held.
func (o *stopsAll) cause(c *claude.Session) *cause {
	k := causeKey(c)
	if o.causes[k] == nil {
		if o.causes == nil {
			o.causes = map[string]*cause{}
		}
		o.causes[k] = &cause{why: c.Stopped, lifts: c.Lifts}
	}
	return o.causes[k]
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
		if c := t.Record.Claude; c.Since.Before(o.began) {
			k := o.cause(c)
			k.told = true
			if c.Since.After(k.last) {
				k.last = c.Since
			}
		}
	}
	for _, t := range s.tabs.List() {
		if c := t.Record.Claude; c != nil && c.State == claude.Done {
			o.worked(c)
		}
	}
}

// worked is c having got somewhere: with a prompt from after a cause last
// stopped a session, that one is over. A limit is over when it lifts, as a
// session on another model or login can work meanwhile. o.mu must be held.
func (o *stopsAll) worked(c *claude.Session) {
	for _, k := range o.causes {
		if k.lifts.IsZero() && c.PromptAt.After(k.last) {
			k.told = false
		}
	}
}

// stoppedForAll is r's Claude having stopped for o. A is told unless A has
// been since it last worked.
func (s *Server) stoppedForAll(o *stopsAll, r store.TabRecord) {
	c := r.Claude
	o.mu.Lock()
	s.readBefore(o)
	k := o.cause(c)
	first, coming := !k.told, k.coming
	k.told, k.last = true, s.now()
	if first && !coming {
		k.coming = true
		o.note()
	}
	o.mu.Unlock()
	if !first {
		return
	}
	n := protocol.Notification{Kind: o.kind, Text: "Signed out, so sessions are stopping", Why: c.Stopped}
	if o == &s.limit {
		n.Text = limitName(c.Stopped) + ", so sessions are stopping"
		if !c.Lifts.IsZero() {
			n.Lifts = c.Lifts.Unix()
		}
	}
	s.recordEntry(n)
	if !coming { // else it's still to come, and counts these too
		s.tellLater(o, k)
	}
}

// limitName is why, of a session at a usage limit, to start a line with.
func limitName(why string) string {
	if why == claude.UsageLimit {
		return "Usage limit reached"
	}
	return "U" + why[1:]
}

// tellLater notifies A of k, one of o's causes, after stopsAllWait.
func (s *Server) tellLater(o *stopsAll, k *cause) {
	wait := time.After(stopsAllWait)
	go func() {
		select {
		case <-wait:
		case <-s.done:
			return // the next server tells A (see tellNoted)
		}
		o.mu.Lock()
		still := k.told // unless it has worked since, or A has carried them on
		k.coming = false
		o.note()
		o.mu.Unlock()
		if still {
			s.tellStopped(o, k)
		}
	}()
}

// note keeps, for the next server, which of o's notifications are on their
// way. o.mu must be held.
func (o *stopsAll) note() {
	var keys []string
	for key, k := range o.causes {
		if k.coming {
			keys = append(keys, key)
		}
	}
	writeTelling(o.kind, keys)
}

func writeTelling(kind string, keys []string) {
	var err error
	if len(keys) > 0 {
		err = os.WriteFile(paths.Telling(kind), []byte(strings.Join(keys, "\n")), 0o600)
	} else if err = os.Remove(paths.Telling(kind)); os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		log.Printf("server: can't note whether A is still to be told of %s: %v", kind, err)
	}
}

// tellNoted has the notifications that the server before this one didn't get
// to come after all. It waits first, as the tabs are still coming back.
func (s *Server) tellNoted() {
	for _, o := range []*stopsAll{&s.signOut, &s.limit} {
		b, err := os.ReadFile(paths.Telling(o.kind))
		if err != nil {
			continue
		}
		wait := time.After(stopsAllWait)
		go func() {
			select {
			case <-wait:
			case <-s.done:
				return
			}
			var tell []*cause
			o.mu.Lock()
			o.read = false // a hook may have had it read before they were back
			s.readBefore(o)
			for _, key := range strings.Split(string(b), "\n") {
				if k := o.causes[key]; k != nil && k.told && !k.coming {
					tell = append(tell, k)
				}
			}
			o.note()
			o.mu.Unlock()
			for _, k := range tell {
				s.tellStopped(o, k)
			}
		}()
	}
}

// tellStopped notifies A of how many sessions have stopped for k, one of o's
// causes, unless they have all been started again or are all in view.
func (s *Server) tellStopped(o *stopsAll, k *cause) {
	stopped := s.tabsWhere(func(r store.TabRecord) bool {
		return o.stopped(r) && r.Claude.Stopped == k.why && r.Claude.Lifts.Equal(k.lifts)
	})
	unseen := slices.ContainsFunc(stopped, func(t *Tab) bool {
		id := t.Record.ID
		if t.Record.FloatOf != "" {
			id = t.Record.FloatOf
		}
		return len(lookedAt(s.windowsOn(id))) == 0 && !s.paneSeen(id)
	})
	if !unseen || !s.tabs.cfg().Notifications.Stopped {
		return
	}
	text := ": " + plural(len(stopped), "session") + " stopped so far. "
	switch {
	case o == &s.signOut:
		text = "Signed out" + text + "Type /login in one, then \"" + keys.CarryOn.Label() + "\" in the palette"
	case leftAtLimit(stopped[0].Record, s.now()): // the server was down until then
		text = "Usage limit over: " + plural(len(stopped), "session") + " still stopped. \"" + keys.CarryOn.Label() + "\" is in the palette"
	case k.lifts.IsZero():
		text = limitName(k.why) + text + "They should carry on by themselves when it lifts"
	default:
		text = limitName(k.why) + text + "They should carry on by themselves then"
	}
	s.tellDesktop("", "", text)
}

// worksAgain is told of every hook a Claude sends, with its tab's record. One
// that gets somewhere says a cause is over, so the next to stop is another.
func (s *Server) worksAgain(e claude.Event, r store.TabRecord) {
	if e.Name != "PreToolUse" && e.Name != "Stop" || r.Claude == nil {
		return
	}
	for _, o := range []*stopsAll{&s.signOut, &s.limit} {
		o.mu.Lock()
		s.readBefore(o)
		o.worked(r.Claude)
		o.mu.Unlock()
	}
}

// carryOnStopped starts again every session that the sign-in failing stopped,
// and those left stopped at a limit that has lifted, and says how that went. A
// asked for it, so it goes into one a window is on too.
func (s *Server) carryOnStopped() string {
	tabs, errs := s.carryOnLeft(func(store.TabRecord) bool { return true })
	if len(tabs) == 0 {
		return "No session is waiting to be carried on"
	}
	return s.saidCarriedOn(tabs, errs)
}

// carryOnForAgent is carryOnStopped once the user has said yes to an agent. It
// leaves out what mayCarryOn does.
func (s *Server) carryOnForAgent() string {
	tabs, errs := s.carryOnLeft(s.mayCarryOn)
	if len(tabs) == 0 {
		return "None carried on: " + s.noneToCarryOn()
	}
	return s.saidCarriedOn(tabs, errs)
}

// mayCarryOn reports whether an agent may have r carried on, which it can't in
// a project that the user or a budget has asked to stop.
func (s *Server) mayCarryOn(r store.TabRecord) bool { return !s.stopsNow(s.carryProject(r)) }

// toCarryOn is the sessions carryOnForAgent starts again.
func (s *Server) toCarryOn() []*Tab {
	return s.tabsWhere(func(r store.TabRecord) bool { return s.leftStopped(r) && s.mayCarryOn(r) })
}

// noneToCarryOn is why toCarryOn has none.
func (s *Server) noneToCarryOn() string {
	if len(s.tabsWhere(s.leftStopped)) > 0 {
		return "the sessions that stopped are in projects the user or a budget has asked to stop. The user can start them, with \"Carry on stopped sessions\" in the palette"
	}
	return "no session is waiting to be carried on"
}

// leftStopped reports whether r's Claude stopped as its sign-in failed, or is
// still stopped at a limit that has lifted.
func (s *Server) leftStopped(r store.TabRecord) bool {
	return signedOut(r) || leftAtLimit(r, s.now())
}

// carryOnLeft is carryOnStopped for the sessions that in is true of: those it
// typed into, and why not for each.
func (s *Server) carryOnLeft(in func(store.TabRecord) bool) ([]*Tab, []error) {
	left := func(r store.TabRecord) bool { return s.leftStopped(r) && in(r) }
	tabs := s.tabsWhere(left)
	if len(tabs) == 0 {
		return nil, nil
	}
	// If A hasn't signed in they all stop again, and A is told so again.
	s.signOut.mu.Lock()
	s.readBefore(&s.signOut)
	for _, k := range s.signOut.causes {
		k.told = false
	}
	s.signOut.mu.Unlock()
	errs := make([]error, len(tabs))
	var all sync.WaitGroup
	for i, t := range tabs {
		all.Go(func() {
			errs[i] = s.typeCarryOn(t, left)
			if r, ok := s.tabs.listedRecord(t.Record.ID); errs[i] != nil && ok && !in(r) {
				errs[i] = errors.New("is in a project that has just been asked to stop")
			}
		})
	}
	all.Wait()
	return tabs, errs
}

// saidCarriedOn says how starting tabs again went, errs being why not for each.
func (s *Server) saidCarriedOn(tabs []*Tab, errs []error) string {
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
	name := tabTitle(r)
	same := s.tabsWhere(func(o store.TabRecord) bool { return o.ID != r.ID && tabTitle(o) == name })
	if len(same) == 0 {
		return name
	}
	if slices.ContainsFunc(same, func(t *Tab) bool { return t.Record.ProjectID == r.ProjectID }) {
		name += s.andNumber(r.ID)
	}
	if r.ProjectID == "" {
		return name + " at the top level"
	}
	return name + " in " + claude.OneLine(cmp.Or(s.projectName(r.ProjectID), r.ProjectID))
}

// typeCarryOn types carryOnText into tab, if stopped is still true of it. An
// error is why not, to follow "it".
func (s *Server) typeCarryOn(tab *Tab, stopped func(store.TabRecord) bool) error {
	return s.typeResting(tab, carryOnText, stopped)
}

// typeResting types text into tab and presses Enter, if its Claude is at an
// empty prompt box and rests is still true of it. It's looked at on the tab's
// input goroutine, right before typing. An error is why not, to follow "it".
// Whoever calls it has leave to spend what that turn costs.
func (s *Server) typeResting(tab *Tab, text string, rests func(store.TabRecord) bool) error {
	id := tab.Record.ID
	// A may have just signed in there.
	time.Sleep(time.Until(tab.Keyed.Add(drawWait)))
	try := func(in *tabInput) error {
		tab := s.tabs.Get(id)
		switch {
		case tab == nil || !rests(tab.Record):
			return errors.New("isn't stopped any more")
		case s.up(id) && mayBeBusy(tab.Record):
			return errNotKnownIdle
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
		s.tabs.typedByInOut(id, text)
		in.withTerm(s, func(tm *term.Term) {
			tm.Paste(text)
			tm.SendKey(uv.Key{Code: uv.KeyEnter})
		})
		return nil
	}
	var taken atomic.Bool // by the typing, or by giving up on it
	done := make(chan error, 1)
	queued := s.input(id, text, func(in *tabInput) {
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
