package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claudeplugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// What a watcher is sent: watching once it is registered, then a delivery
// for each visible delivery, its Data {"id", "plugin", "text"}.
const (
	typeWatching = "watching"
	typeDelivery = "delivery"
)

// What a watcher is told, in an error message's Text, just before it is
// closed for good: watchReplaced when a newer watcher for its tab took
// over, and text starting watchNotCurrent when its session isn't (or is
// no longer) the one running in its tab, or the tab closed. Neither should
// reconnect. A connection that ends without one is InOut going away.
const (
	watchReplaced   = "replaced by a newer watcher"
	watchNotCurrent = "not current: "
)

// watchers are the Claude sessions holding a deliveries-watch connection
// open, one per tab, to be sent visible deliveries as they come rather than
// at the next hook. sent is what each tab's watcher has been sent and not
// yet claimed, or acked when it doesn't claim: it goes back in the tab's queue
// if the watcher goes first.
type watchers struct {
	mu    sync.Mutex
	byTab map[string]*watcher
	sent  map[string][]delivery
	// claims are the claims made for the tabs there are, by token.
	claims map[string]claim
	// modChanged is when the mod was last changed, or is about to be, and refused
	// has each older copy of it that was refused a claim since: true once it's to
	// be refused no more (see refuseLocked).
	modChanged time.Time
	refused    map[string]bool
}

// watcherWait is how long after InOut starts a watcher may take to connect again:
// the mod's longest wait between tries is 30 s, then a stream has 5 s to begin
// before it runs the process instead, and the rest is to spare.
const watcherWait = 45 * time.Second

// claim is a watcher's claim to text, for tab. ended says what came of it is
// settled: it is kept, without its text, so a late ack isn't taken for another's.
type claim struct {
	tab, text string
	ended     bool
	// changed says Claude was given another text under its id since it last had this one, if it did.
	changed bool
}

// watcher is one deliveries-watch connection: from the tab caller (the tab
// itself or a float over it), for Claude session session. claims says it claims
// each delivery just before Claude is given it. One that doesn't, from before
// InOut had claims, may give Claude a delivery any time after it is sent it.
type watcher struct {
	caller, session string
	claims          bool
	// order is when its connection came, after every lower one's.
	order int
	c     listener
}

// modWait is how long after a start a mod that's there already is brought up to
// date: by then sessions have said what they were given before the start. An open
// Claude loads the mod again when it changes, and what the old copy had claimed and
// not yet given Claude would be lost, so that waits for every claim to be settled,
// modSettle at most, and is tried again after modRetry.
var modWait, modSettle, modRetry = watcherWait, 10 * time.Second, time.Minute

// modReload is how long a mod loaded before the change is refused claims, from its
// first. Claude Code took up to 37 s to load it again when tried.
var modReload = time.Minute

// updateMod writes this build's mod over an older one. A server that stops first
// leaves that to the next.
func (s *Server) updateMod() {
	defer s.wg.Done()
	for wait := modWait; ; wait = modRetry {
		select {
		case <-time.After(wait):
		case <-s.done:
			return
		}
		if claudeplugin.Current(claudeplugin.Dir()) {
			return
		}
		s.watchers.changeMod(time.Now())
		if s.claimsSettle() {
			installMod()
			s.watchers.changeMod(time.Now()) // one loaded while it was written is the old one
			return
		}
		s.watchers.changeMod(time.Time{})
	}
}

// changeMod has a mod loaded before at refused claims (see loadedBefore).
func (w *watchers) changeMod(at time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.modChanged = at
}

// claimsSettle waits for every claim to be settled, and reports whether they were
// within modSettle.
func (s *Server) claimsSettle() bool {
	for end := time.Now().Add(modSettle); ; {
		s.watchers.mu.Lock()
		open := false
		for _, c := range s.watchers.claims {
			open = open || !c.ended
		}
		s.watchers.mu.Unlock()
		if !open || time.Now().After(end) {
			return !open
		}
		select {
		case <-time.After(50 * time.Millisecond):
		case <-s.done:
			return false
		}
	}
}

// refuseLocked is whether a claim under token, from tab's watcher for session, is
// refused as the mod making it is about to be loaded again. What it asked for stays
// sent, for the new copy, and is sent to this one again after modReload, when it's
// refused no more: its Claude keeps the mod it has. watchers.mu is held.
func (s *Server) refuseLocked(tab, session, token string) bool {
	run, ok := loadedBefore(token, session, s.watchers.modChanged)
	if !ok {
		return false
	}
	over, refused := s.watchers.refused[run]
	if refused {
		return !over
	}
	if s.watchers.refused == nil {
		s.watchers.refused = map[string]bool{}
	}
	s.watchers.refused[run] = false
	time.AfterFunc(modReload, func() {
		s.watchers.mu.Lock()
		defer s.watchers.mu.Unlock()
		s.watchers.refused[run] = true
		if w := s.watchers.byTab[tab]; w != nil && w.session == session {
			w.give(s.watchers.sent[tab])
		}
	})
	return true
}

// loadedBefore reports whether the mod that named a claim token began listening
// before at, and gives what it puts in all its tokens: the session and when that
// was, in milliseconds, and then a count (see watchLoop in watch.ts).
func loadedBefore(token, session string, at time.Time) (run string, before bool) {
	rest, ok := strings.CutPrefix(token, session+"-")
	began, _, counted := strings.Cut(rest, "-")
	ms, err := strconv.ParseInt(began, 10, 64)
	if !ok || !counted || err != nil {
		return "", false
	}
	return session + "-" + began, ms < at.UnixMilli()
}

func installMod() {
	if err := claudeplugin.Install(claudeplugin.Dir()); err != nil {
		log.Printf("server: couldn't write InOut's Claude mod to %s: %v", claudeplugin.Dir(), err)
	}
}

// listener is the connection a watcher is sent things on: a client of the
// protocol, or a stream (stream.go). closeWith sends its last message.
type listener interface {
	send(protocol.Message)
	closeWith(protocol.Message)
}

// has says tab has a watcher.
func (w *watchers) has(tab string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.byTab[tab] != nil
}

// claudeSession is the Claude session rec says is running in its tab, in
// handOver's order: the Claude it is watching, else the session it resumes.
func claudeSession(rec store.TabRecord) string {
	if rec.Claude != nil && rec.Claude.ID != "" {
		return rec.Claude.ID
	}
	return rec.ClaudeSession
}

// watch serves a deliveries-watch call: it registers the connection as the
// watcher for the caller's tab, replacing any before it. It reports false
// when the watcher was refused, having said why, and the connection is to
// be dropped.
func (c *client) watch(m protocol.Message) bool {
	s := c.srv
	var a struct {
		Session string `json:"session"`
		Claims  bool   `json:"claims"`
	}
	refuse := func(why string) bool {
		// Written here rather than queued: the connection is dropped next.
		c.conn.SetWriteDeadline(time.Now().Add(time.Second))
		c.enc.Send(protocol.Message{Type: protocol.TypeError, ID: m.ID, Text: why})
		return false
	}
	if err := json.Unmarshal(m.Args, &a); err != nil {
		return refuse(err.Error())
	}
	tab, err := s.watchedTab(m.Caller, a.Session)
	if err != nil {
		return refuse(err.Error())
	}
	w := &watcher{caller: m.Caller, session: a.Session, claims: a.Claims, order: c.order, c: c}
	c.mu.Lock()
	c.watching = true
	c.mu.Unlock()
	c.send(protocol.Message{Type: typeWatching})
	s.register(tab, w)
	go func() {
		<-c.done
		s.unwatch(tab, w)
	}()
	return true
}

// watchedTab is the tab a watcher from tab caller, for session, watches, or why
// it can't.
func (s *Server) watchedTab(caller, session string) (string, error) {
	if session == "" {
		return "", errors.New("give a session")
	}
	rec, err := s.callerRecord("deliveries-watch", caller)
	if err != nil {
		return "", err
	}
	// A session that hasn't been recorded yet may watch: the record
	// catches up once its first hook runs, and feed closes the watcher if
	// it names another session.
	if cur := claudeSession(rec); cur != "" && cur != session {
		return "", errors.New(notCurrent(session, caller))
	}
	// A float's own shell watches as itself, so it never replaces its main
	// agent's watcher. Nothing is queued for it, but refusing it would have
	// it try again for as long as its Claude runs.
	if rec.FloatOf != "" {
		return rec.FloatOf, nil
	}
	return caller, nil
}

// register makes w, which has been told it's watching, tab's watcher in place of
// one that came before it. When one that came later is there, w is what a session
// has given up on, and it's w that is told it was replaced.
func (s *Server) register(tab string, w *watcher) {
	// What the old watcher hadn't acked comes to this one, then what is queued
	// for it. For the same session it isn't queued on the way, where a hook
	// would find it.
	sleeping := s.wakeFactsOf(tab).Sleeping
	s.watchers.mu.Lock()
	if s.watchers.byTab == nil {
		s.watchers.byTab = map[string]*watcher{}
		s.watchers.sent = map[string][]delivery{}
	}
	old := s.watchers.byTab[tab]
	if old != nil && old.order > w.order {
		s.watchers.mu.Unlock()
		w.c.closeWith(protocol.Message{Type: protocol.TypeError, Text: watchReplaced})
		return
	}
	s.watchers.byTab[tab] = w
	if old != nil && old.session == w.session && !sleeping {
		w.give(s.watchers.sent[tab])
	} else {
		s.takeBackLocked(tab)
	}
	s.watchers.mu.Unlock()
	if old != nil {
		old.c.closeWith(protocol.Message{Type: protocol.TypeError, Text: watchReplaced})
	}
	s.backAfterClose(tab)
	s.feed(tab)
}

func notCurrent(session, tab string) string {
	return fmt.Sprintf("%ssession %s isn't the one running in %s", watchNotCurrent, session, tab)
}

// takeBackLocked puts what tab's watcher was sent and hasn't acked back at
// the front of tab's queue, marked as put back. watchers.mu is held, so an
// ack finds each item either still sent or back in the queue, never
// neither.
func (s *Server) takeBackLocked(tab string) {
	back := s.watchers.sent[tab]
	delete(s.watchers.sent, tab)
	for i := range back {
		back[i].PutBack = true
	}
	s.deliveries.putBack(tab, back)
}

// backAfterClose hands back tab's queue if the tab has closed, for what was
// put back after its queue was dropped.
func (s *Server) backAfterClose(tab string) {
	if _, _, err := s.barTab(tab); err != nil {
		s.undeliver(tab, s.drop(tab), "closed")
	}
}

// unwatch forgets w, gone, if it is still tab's watcher, and puts back what
// it was sent and didn't ack, for the next hook.
func (s *Server) unwatch(tab string, w *watcher) {
	s.watchers.mu.Lock()
	if s.watchers.byTab[tab] != w {
		s.watchers.mu.Unlock()
		return
	}
	delete(s.watchers.byTab, tab)
	s.takeBackLocked(tab)
	s.watchers.mu.Unlock()
	s.backAfterClose(tab)
	if s.deliveries.hasVisible(tab) {
		s.wakeAsleep(tab) // it went to sleep before taking it
	}
}

// unwatchClosed closes the watcher of tab, which has closed, and returns
// what it had been sent and not acked.
func (s *Server) unwatchClosed(tab string) []delivery {
	s.watchers.mu.Lock()
	w := s.watchers.byTab[tab]
	delete(s.watchers.byTab, tab)
	back := s.watchers.sent[tab]
	delete(s.watchers.sent, tab)
	s.watchers.mu.Unlock()
	if w != nil {
		w.c.closeWith(protocol.Message{Type: protocol.TypeError, Text: watchNotCurrent + "tab " + tab + " closed"})
	}
	return back
}

// feed sends tab's watcher what is queued for it, and returns what it sent.
// A watcher whose session is no longer the one running in its tab is told
// so and closed, and what it held waits for a hook.
func (s *Server) feed(tab string) []delivery {
	s.watchers.mu.Lock()
	w := s.watchers.byTab[tab]
	s.watchers.mu.Unlock()
	if w == nil || s.wakeFactsOf(tab).Sleeping {
		return nil // a Claude being ended would take it and do nothing
	}
	// The tab is looked at without watchers.mu held.
	stale := true
	if t := s.tabs.Get(w.caller); t != nil {
		cur := claudeSession(t.Record)
		stale = cur != "" && cur != w.session
	}
	s.watchers.mu.Lock()
	if s.watchers.byTab[tab] != w {
		s.watchers.mu.Unlock()
		return nil
	}
	if stale {
		delete(s.watchers.byTab, tab)
		s.takeBackLocked(tab)
		s.watchers.mu.Unlock()
		w.c.closeWith(protocol.Message{Type: protocol.TypeError, Text: notCurrent(w.session, w.caller)})
		s.backAfterClose(tab)
		return nil
	}
	defer s.watchers.mu.Unlock()
	list := s.deliveries.takeVisible(tab, w.session)
	w.give(list)
	s.watchers.sent[tab] = append(s.watchers.sent[tab], list...)
	return list
}

// give sends w each of list, and marks it sent. watchers.mu is held.
func (w *watcher) give(list []delivery) {
	for i, x := range list {
		list[i].PutBack, list[i].SentTo, list[i].MayHave = false, w.session, x.MayHave || !w.claims
		data, _ := json.Marshal(map[string]string{"id": x.ID, "plugin": x.Plugin, "text": x.Text})
		w.c.send(protocol.Message{Type: typeDelivery, Data: data})
	}
}

// holds says x is with tab's watcher, sent and not yet acked.
func (w *watchers) holds(tab string, x delivery) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.ContainsFunc(w.sent[tab], func(o delivery) bool {
		return o.Plugin == x.Plugin && o.ID == x.ID && o.At.Equal(x.At)
	})
}

// deliveriesClaim is the deliveries-claim call: a watcher about to give Claude a
// delivery it was sent. It gets the text to give, or claimed false when there is
// none to give any more: it was taken back, or the watcher isn't the tab's now.
// Up to here a delivery can be taken back, and from here on it can't. Token is
// the watcher's own name for the claim, which its ack gives, and claiming again
// with it answers the same, for a watcher that missed the answer.
func (s *Server) deliveriesClaim(caller string, raw json.RawMessage) (any, error) {
	var a struct {
		Session string `json:"session"`
		Plugin  string `json:"plugin"`
		ID      string `json:"id"`
		Token   string `json:"token"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	if a.Session == "" || a.ID == "" || a.Plugin == "" || a.Token == "" {
		return nil, errors.New("give a session, an id, a plugin and a token")
	}
	rec, err := s.callerRecord("deliveries-claim", caller)
	if err != nil {
		return nil, err
	}
	tab := caller
	if rec.FloatOf != "" {
		tab = rec.FloatOf
	}
	type reply struct {
		Claimed bool   `json:"claimed"`
		Text    string `json:"text,omitempty"`
		// Changed says the last Claude was given under this id was another
		// text, so this isn't one the watcher gave it before InOut restarted.
		Changed bool `json:"changed,omitempty"`
	}
	cur := claudeSession(rec)
	sleeping := s.wakeFactsOf(tab).Sleeping
	s.watchers.mu.Lock()
	defer s.watchers.mu.Unlock()
	if c, ok := s.watchers.claims[a.Token]; ok && !c.ended {
		return reply{true, c.text, c.changed}, nil
	}
	w := s.watchers.byTab[tab]
	if w == nil || w.session != a.Session || cur != "" && cur != a.Session {
		return reply{}, nil
	}
	if sleeping {
		s.takeBackLocked(tab) // to be sent again if it stays awake (see sleepIdle)
		go s.feed(tab)        // which may have been found out since
		return reply{}, nil
	}
	sent := s.watchers.sent[tab]
	i := slices.IndexFunc(sent, func(o delivery) bool { return o.Plugin == a.Plugin && o.ID == a.ID })
	if i < 0 {
		return reply{}, nil
	}
	if s.refuseLocked(tab, a.Session, a.Token) {
		return reply{}, nil
	}
	x := sent[i]
	s.watchers.sent[tab] = slices.Delete(slices.Clone(sent), i, i+1)
	s.deliveries.mu.Lock()
	last, same := s.deliveries.lastGiven(tab, x)
	changed := last.id != "" && !same
	s.deliveries.give(tab, x, a.Session, a.Token)
	s.deliveries.mu.Unlock()
	if s.watchers.claims == nil {
		s.watchers.claims = map[string]claim{}
	}
	s.watchers.claims[a.Token] = claim{tab: tab, text: x.Text, changed: changed}
	time.AfterFunc(claimWait, func() { s.settleClaim(tab, a.Token, true) })
	return reply{true, x.Text, changed}, nil
}

// settleClaim ends the claim made under token, if it hasn't ended, and tells the
// plugin what came of it. It reports false when it knows of no such claim.
func (s *Server) settleClaim(tab, token string, went bool) bool {
	s.watchers.mu.Lock()
	c, known := s.watchers.claims[token]
	if known {
		c.ended, c.text = true, ""
		s.watchers.claims[token] = c
	}
	s.watchers.mu.Unlock()
	g, ok := s.deliveries.settle(tab, token, went)
	switch {
	case !ok:
		return known // an ack that came twice, or late
	case went:
		s.wentAs(tab, g, "prompt")
	default:
		s.undeliver(tab, []delivery{{Plugin: g.plugin, ID: g.id}}, "dropped")
	}
	return true
}

// deliveriesAck is the deliveries-ack call: a watcher saying whether a
// delivery it was sent went to Claude as a prompt (went) or was given up.
// The plugin is told claude/delivered or claude/undelivered.
func (s *Server) deliveriesAck(caller string, raw json.RawMessage) (any, error) {
	var a struct {
		ID     string `json:"id"`
		Plugin string `json:"plugin"`
		Went   bool   `json:"went"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	if a.ID == "" || a.Plugin == "" {
		return nil, errors.New("give an id and a plugin")
	}
	rec, err := s.callerRecord("deliveries-ack", caller)
	if err != nil {
		return nil, err
	}
	tab := caller
	if rec.FloatOf != "" {
		tab = rec.FloatOf
	}
	if a.Token != "" && s.settleClaim(tab, a.Token, a.Went) {
		return map[string]any{}, nil
	}
	s.watchers.mu.Lock()
	sent := s.watchers.sent[tab]
	// A watcher that claims only acks what it hasn't claimed to hand it back, when
	// its claim had no answer.
	i := slices.IndexFunc(sent, func(o delivery) bool {
		return o.Plugin == a.Plugin && o.ID == a.ID && (a.Token == "" || !a.Went)
	})
	var x delivery
	found := i >= 0
	if found {
		x = sent[i]
		s.watchers.sent[tab] = slices.Delete(slices.Clone(sent), i, i+1)
	} else if a.Token == "" {
		// Its watcher went before the ack came, so it was put back in the
		// queue: take it out, so no hook hands it over a second time.
		x, found = s.deliveries.removePutBack(tab, a.Plugin, a.ID)
	}
	// The session it was for, else the one it was sent to.
	session := x.Session
	if session == "" {
		session = x.SentTo
	}
	if found && a.Went {
		s.deliveries.mu.Lock()
		s.deliveries.give(tab, x, session, "")
		s.deliveries.mu.Unlock()
	}
	s.watchers.mu.Unlock()
	if !found {
		return nil, fmt.Errorf("no delivery %s from %s is waiting for %s", a.ID, a.Plugin, tab)
	}
	if a.Went {
		_ = s.host.Send(x.Plugin, "claude/delivered", map[string]any{"tab": tab, "session": session, "ids": []string{x.ID}, "event": "prompt"})
	} else {
		s.undeliver(tab, []delivery{x}, "dropped")
	}
	return map[string]any{}, nil
}
