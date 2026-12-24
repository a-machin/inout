package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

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
// yet acked: it goes back in the tab's queue if the watcher goes first.
type watchers struct {
	mu    sync.Mutex
	byTab map[string]*watcher
	sent  map[string][]delivery
}

// watcher is one deliveries-watch connection: from the tab caller (the tab
// itself or a float over it), for Claude session session.
type watcher struct {
	caller, session string
	c               *client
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
	if a.Session == "" {
		return refuse("give a session")
	}
	rec, err := s.callerRecord("deliveries-watch", m.Caller)
	if err != nil {
		return refuse(err.Error())
	}
	if err := s.notItsTab(m, c.conn); err != nil {
		return refuse(err.Error())
	}
	// A session that hasn't been recorded yet may watch: the record
	// catches up once its first hook runs, and feed closes the watcher if
	// it names another session.
	if cur := claudeSession(rec); cur != "" && cur != a.Session {
		return refuse(notCurrent(a.Session, m.Caller))
	}
	// A float's own shell watches as itself, so it never replaces its main
	// agent's watcher. Nothing is queued for it, but refusing it would have
	// it try again for as long as its Claude runs.
	tab := m.Caller
	if rec.FloatOf != "" {
		tab = rec.FloatOf
	}
	w := &watcher{caller: m.Caller, session: a.Session, c: c}
	c.mu.Lock()
	c.watching = true
	c.mu.Unlock()
	c.send(protocol.Message{Type: typeWatching})

	// What the old watcher hadn't acked goes back in the queue, and what is
	// queued for this one comes to it.
	s.watchers.mu.Lock()
	if s.watchers.byTab == nil {
		s.watchers.byTab = map[string]*watcher{}
		s.watchers.sent = map[string][]delivery{}
	}
	old := s.watchers.byTab[tab]
	s.watchers.byTab[tab] = w
	s.takeBackLocked(tab)
	s.watchers.mu.Unlock()
	if old != nil {
		old.c.closeWith(protocol.Message{Type: protocol.TypeError, Text: watchReplaced})
	}
	s.backAfterClose(tab)
	s.feed(tab)
	go func() {
		<-c.done
		s.unwatch(tab, w)
	}()
	return true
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
		s.undeliver(tab, s.deliveries.drop(tab), "closed")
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
	for i, x := range list {
		list[i].PutBack, list[i].SentTo = false, w.session
		data, _ := json.Marshal(map[string]string{"id": x.ID, "plugin": x.Plugin, "text": x.Text})
		w.c.send(protocol.Message{Type: typeDelivery, Data: data})
	}
	s.watchers.sent[tab] = append(s.watchers.sent[tab], list...)
	return list
}

// holds says x is with tab's watcher, sent and not yet acked.
func (w *watchers) holds(tab string, x delivery) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.ContainsFunc(w.sent[tab], func(o delivery) bool {
		return o.Plugin == x.Plugin && o.ID == x.ID && o.At.Equal(x.At)
	})
}

// deliveriesAck is the deliveries-ack call: a watcher saying whether a
// delivery it was sent went to Claude as a prompt (went) or was given up.
// The plugin is told claude/delivered or claude/undelivered.
func (s *Server) deliveriesAck(caller string, raw json.RawMessage) (any, error) {
	var a struct {
		ID     string `json:"id"`
		Plugin string `json:"plugin"`
		Went   bool   `json:"went"`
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
	s.watchers.mu.Lock()
	sent := s.watchers.sent[tab]
	i := slices.IndexFunc(sent, func(o delivery) bool { return o.Plugin == a.Plugin && o.ID == a.ID })
	var x delivery
	found := i >= 0
	if found {
		x = sent[i]
		s.watchers.sent[tab] = slices.Delete(slices.Clone(sent), i, i+1)
	} else {
		// Its watcher went before the ack came, so it was put back in the
		// queue: take it out, so no hook hands it over a second time.
		x, found = s.deliveries.removePutBack(tab, a.Plugin, a.ID)
	}
	s.watchers.mu.Unlock()
	if !found {
		return nil, fmt.Errorf("no delivery %s from %s is waiting for %s", a.ID, a.Plugin, tab)
	}
	if a.Went {
		// The session it was for, else the one it was sent to.
		session := x.Session
		if session == "" {
			session = x.SentTo
		}
		_ = s.host.Send(x.Plugin, "claude/delivered", map[string]any{"tab": tab, "session": session, "ids": []string{x.ID}, "event": "prompt"})
	} else {
		s.undeliver(tab, []delivery{x}, "dropped")
	}
	return map[string]any{}, nil
}
