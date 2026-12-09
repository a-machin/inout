package server

import (
	"encoding/json"
	"errors"
	"fmt"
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
	// A session that hasn't been recorded yet may watch: the record
	// catches up once its first hook runs.
	if cur := claudeSession(rec); cur != "" && cur != a.Session {
		return refuse(fmt.Sprintf("session %s isn't the one running in %s", a.Session, m.Caller))
	}
	tab := m.Caller
	if rec.FloatOf != "" {
		tab = rec.FloatOf
	}
	w := &watcher{caller: m.Caller, session: a.Session, c: c}
	c.mu.Lock()
	c.watching = true
	c.mu.Unlock()
	c.send(protocol.Message{Type: typeWatching})

	s.watchers.mu.Lock()
	if s.watchers.byTab == nil {
		s.watchers.byTab = map[string]*watcher{}
		s.watchers.sent = map[string][]delivery{}
	}
	old := s.watchers.byTab[tab]
	s.watchers.byTab[tab] = w
	back := s.watchers.sent[tab]
	delete(s.watchers.sent, tab)
	s.watchers.mu.Unlock()
	if old != nil {
		old.c.drop()
	}
	// What the old watcher hadn't acked goes back in the queue, and what is
	// queued for this one comes to it.
	s.putBack(tab, back)
	s.feed(tab)
	go func() {
		<-c.done
		s.unwatch(tab, w)
	}()
	return true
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
	back := s.watchers.sent[tab]
	delete(s.watchers.sent, tab)
	s.watchers.mu.Unlock()
	s.putBack(tab, back)
}

// unwatchClosed drops the watcher of tab, which has closed, and returns
// what it had been sent and not acked.
func (s *Server) unwatchClosed(tab string) []delivery {
	s.watchers.mu.Lock()
	w := s.watchers.byTab[tab]
	delete(s.watchers.byTab, tab)
	back := s.watchers.sent[tab]
	delete(s.watchers.sent, tab)
	s.watchers.mu.Unlock()
	if w != nil {
		w.c.drop()
	}
	return back
}

// putBack queues list for tab again. If the tab has closed meanwhile, its
// queue is handed back as closed instead.
func (s *Server) putBack(tab string, list []delivery) {
	if len(list) == 0 {
		return
	}
	s.deliveries.putBack(tab, list)
	if _, _, err := s.barTab(tab); err != nil {
		s.undeliver(tab, s.deliveries.drop(tab), "closed")
	}
}

// feed sends tab's watcher what is queued for it, and returns what it sent.
// A watcher whose session is no longer the one running in its tab is sent
// nothing, so it waits for a hook.
func (s *Server) feed(tab string) []delivery {
	s.watchers.mu.Lock()
	w := s.watchers.byTab[tab]
	s.watchers.mu.Unlock()
	if w == nil {
		return nil
	}
	// The tab is looked at without watchers.mu held.
	if t := s.tabs.Get(w.caller); t == nil {
		return nil
	} else if cur := claudeSession(t.Record); cur != "" && cur != w.session {
		return nil
	}
	s.watchers.mu.Lock()
	defer s.watchers.mu.Unlock()
	if s.watchers.byTab[tab] != w {
		return nil
	}
	list := s.deliveries.takeVisible(tab, w.session)
	for _, x := range list {
		data, _ := json.Marshal(map[string]string{"id": x.ID, "plugin": x.Plugin, "text": x.Text})
		w.c.send(protocol.Message{Type: typeDelivery, Data: data})
	}
	s.watchers.sent[tab] = append(s.watchers.sent[tab], list...)
	return list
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
	session := claudeSession(rec)
	s.watchers.mu.Lock()
	x, found := delivery{}, false
	for i, o := range s.watchers.sent[tab] {
		if o.Plugin == a.Plugin && o.ID == a.ID {
			x, found = o, true
			s.watchers.sent[tab] = append(s.watchers.sent[tab][:i:i], s.watchers.sent[tab][i+1:]...)
			break
		}
	}
	if w := s.watchers.byTab[tab]; w != nil {
		session = w.session
	}
	s.watchers.mu.Unlock()
	if !found {
		// Its watcher went before the ack came, so it was put back in the
		// queue: take it out, so no hook hands it over a second time.
		x, found = s.deliveries.remove(tab, a.Plugin, a.ID)
	}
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
