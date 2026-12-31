package server

// This file finds a session, open or closed, by its name, its project or what
// was said in it, for the palette. The words come from internal/said, which
// reads the conversations the permanent record of tabs has, and no others.

import (
	"cmp"
	"context"
	"errors"
	"log"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/linkscan"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/readers"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/said"
	"github.com/AaronMachin/inout/internal/store"
)

const (
	// foundMax is the most sessions one ask gets.
	foundMax = 30
	// readingAfter is how long after the server starts it first reads the
	// conversations, out of the way of bringing the tabs back.
	readingAfter = time.Minute
)

// finds is what the server holds for finding sessions.
type finds struct {
	mu      sync.Mutex
	index   *said.Index
	reading bool // conversations are being read
	again   bool // and are to be once more after that
	ready   bool // all of them have been, since the server started
}

// saidIndex is the index, made the first time it's asked for.
func (s *Server) saidIndex() *said.Index {
	s.finds.mu.Lock()
	defer s.finds.mu.Unlock()
	if s.finds.index == nil {
		s.finds.index = said.Open(paths.Search(), readers.Claude(s.tabs.homeOfClaude()))
	}
	return s.finds.index
}

// startReading reads the conversations a while after the server starts, so
// the first search has them.
func (s *Server) startReading() {
	if !s.begin() {
		return
	}
	go func() {
		defer s.wg.Done()
		if s.sleep(readingAfter) {
			s.readSaid()
		}
	}()
}

// readSaid reads what the conversations have gained, in the background, then
// answers each window's last ask again if there's more to find. Asked while it
// runs, it goes round once more.
func (s *Server) readSaid() {
	f := &s.finds
	f.mu.Lock()
	f.again = true
	if f.reading || !s.begin() {
		f.mu.Unlock()
		return
	}
	f.reading = true
	f.mu.Unlock()
	go func() {
		defer s.wg.Done()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			select {
			case <-s.done:
				cancel()
			case <-ctx.Done():
			}
		}()
		for {
			f.mu.Lock()
			if !f.again || ctx.Err() != nil {
				f.reading = false
				f.mu.Unlock()
				return
			}
			f.again = false
			f.mu.Unlock()
			changed, err := s.saidIndex().Update(ctx, s.tabs.everConversation())
			if err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("server: reading what was said in the sessions, for the palette: %v", err)
			}
			f.mu.Lock()
			first := !f.ready
			f.ready = f.ready || err == nil
			f.mu.Unlock()
			if changed || first {
				for _, w := range s.windows() {
					w.findAgain()
				}
			}
		}
	}()
}

// everConversation is every Claude conversation the permanent record or an
// open tab has.
func (ts *Tabs) everConversation() []string {
	var out []string
	for _, e := range ts.record.Conversations() {
		out = append(out, e.Record.Conversation())
	}
	for _, tab := range ts.Listed() {
		if c := tab.Record.Conversation(); c != "" && tab.Record.PanelOf == "" {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// find answers a window's ask, to that window only. As with record, a window
// has one search at a time, and a newer ask replaces one that's waiting.
func (c *client) find(m protocol.Message) {
	if m.Open {
		c.findMu.Lock()
		c.findLooked = nil
		c.findMu.Unlock()
		c.srv.readSaid()
		return
	}
	c.search(m, true)
}

// search answers ask m. looks is whether conversations may be read for it.
func (c *client) search(m protocol.Message, looks bool) {
	c.findMu.Lock()
	c.findLooks = c.findLooks && c.findNext != nil || looks
	if last := c.findLast; c.findStop != nil && (m.Text != last.Text || m.Kind != last.Kind) {
		c.findStop() // the link it's reading conversations for isn't wanted any more
	}
	c.findNext, c.findLast = &m, &m
	if c.findBusy || !c.srv.begin() {
		c.findMu.Unlock()
		return
	}
	c.findBusy = true
	c.findMu.Unlock()
	go func() {
		defer c.srv.wg.Done()
		for {
			c.findMu.Lock()
			ask, looks, looked := c.findNext, c.findLooks, c.findLooked
			c.findNext, c.findLooks = nil, false
			if ask == nil {
				c.findBusy = false
				c.findMu.Unlock()
				return
			}
			c.findMu.Unlock()
			c.srv.finds.mu.Lock()
			reading := c.srv.finds.reading && !c.srv.finds.ready
			c.srv.finds.mu.Unlock()
			found := c.srv.findSessionsIn(ask.Text, ask.Kind, looked, false, nil)
			asked, look := toLookFor(*ask, found, looked)
			look = look && looks
			c.send(protocol.Message{Type: protocol.TypeFind, ID: ask.ID, Found: found, Reading: reading, Looking: look, Looked: len(found) == 0 && looked.noneIn(*ask)})
			if look {
				c.lookForPull(*ask, asked)
			}
		}
	}()
}

// findAgain answers the window's last ask again.
func (c *client) findAgain() {
	c.findMu.Lock()
	last := c.findLast
	c.findMu.Unlock()
	if last != nil {
		c.search(*last, false)
	}
}

// How well a session matched, best first.
const (
	foundLinked = iota // the pull request asked for is one of its links, or in its conversation
	foundShown         // or on its screen
	foundWhole         // its name has the words, or a message has them as typed
	foundWords         // a message has them all
	foundAbout         // its project has some or all, and its name the rest
)

// findSessions is the sessions that have every word of text, best first and
// then the newest, at most foundMax: the open ones, the closed ones or with
// kind "" both. An open one found only by name is left out, as the palette
// lists those itself.
func (s *Server) findSessions(text, kind string) []protocol.FoundSession {
	return s.findSessionsIn(text, kind, nil, false, nil)
}

// findSessionsIn is findSessions with, when named, the open ones found only by
// name too, and only of the tabs may allows, nil for all. looked is what the
// conversations were last read for. With may it's an agent's search, which
// goes by what was said alone.
func (s *Server) findSessionsIn(text, kind string, looked *lookedPull, named bool, may func(store.TabRecord) bool) []protocol.FoundSession {
	if kind == "recent" {
		return s.recentSessions()
	}
	q := said.Words(text)
	if q.Empty() && kind != "closed" {
		return nil
	}
	pulls := map[string]pullHit{}
	var asked linkscan.AskedPull
	if may == nil {
		var ok bool
		if asked, ok = linkscan.AsksPull(text); ok {
			pulls = s.pullsHad(asked, looked)
		}
		if asked.URL != "" {
			q = said.Words(asked.URL) // whichever of its pages was pasted
		}
	}
	type candidate struct {
		found       protocol.FoundSession
		name, about string
		rank        int
	}
	index := s.saidIndex()
	known := index.Known()
	labels, projects := map[string]string{}, map[string]string{}
	about := map[string]string{} // by conversation, for the search
	var all []candidate
	add := func(r store.TabRecord, f protocol.FoundSession) {
		if (kind == "open") != (f.Tab != "") && kind != "" || ownKind(r) || may != nil && !may(r) {
			return
		}
		if _, ok := labels[r.Role]; !ok && r.Role != "" {
			labels[r.Role] = s.roleLabel(r.Role).label
		}
		if _, ok := projects[r.ProjectID]; !ok && r.ProjectID != "" && s.work != nil {
			if p, ok := s.work.Get(r.ProjectID); ok {
				projects[r.ProjectID] = p.Name + " " + p.Ticket
			}
		}
		f.Name, f.Key, f.Title, f.ProjectID, f.RoleLabel = r.Name, r.Key, r.Title, r.ProjectID, labels[r.Role]
		// With nothing typed the closed are listed as they closed.
		if at := known[f.Session]; !at.IsZero() && !(q.Empty() && f.Closed != "") {
			f.At = at.UnixMilli()
		}
		c := candidate{found: f, name: strings.Join([]string{r.Key, r.Title, r.Name}, " ")}
		c.about = c.name + " " + projects[r.ProjectID] + " " + filepath.Base(r.Repo)
		if f.Session != "" {
			about[f.Session] = c.about
		}
		all = append(all, c)
	}
	open := map[string]bool{}
	for _, tab := range s.tabs.Listed() { // with those still to be brought back
		r := tab.Record
		if session := r.Conversation(); session != "" && r.PanelOf == "" && !open[session] {
			open[session] = true
			add(r, protocol.FoundSession{Tab: r.ID, Session: session, At: r.Created * 1000})
		}
	}
	for _, e := range s.tabs.record.Conversations() {
		session := e.Record.Conversation()
		if open[session] {
			continue
		}
		f := protocol.FoundSession{Session: session, At: e.At}
		if e.Event == store.TabClosed {
			f.Closed = e.Record.ID
		} else if _, ok := known[session]; !ok && pulls[session].says == "" {
			continue // its tab has moved on, and there's nothing to resume
		}
		add(e.Record, f)
	}
	for _, e := range s.tabs.record.List() {
		if e.Record.Conversation() == "" {
			add(e.Record, protocol.FoundSession{Closed: e.Record.ID, At: e.At})
		}
	}
	hits := map[string]said.Hit{}
	if !q.Empty() {
		var err error
		if hits, err = index.Search(q, about); err != nil {
			log.Printf("server: searching what was said in the sessions: %v", err)
		}
	}
	if asked.URL != "" {
		// /pull/512 has /pull/51 in it, and may be what was said last.
		maps.DeleteFunc(hits, func(session string, h said.Hit) bool {
			if asked.In(h.Line) != "" {
				return false
			}
			all, _, err := index.Within(session, q, pullMentions)
			i := slices.IndexFunc(all, func(h said.Hit) bool { return asked.In(h.Line) != "" })
			if err == nil && i >= 0 {
				hits[session] = all[i]
			}
			return i < 0
		})
	}
	all = slices.DeleteFunc(all, func(c candidate) bool {
		_, hit := hits[c.found.Session]
		if pulls[c.found.Session].says != "" {
			return false
		}
		return !hit && (c.found.Tab != "" && !named || !q.In(c.about))
	})
	for i := range all {
		c := &all[i]
		hit, ok := hits[c.found.Session]
		if ok {
			c.found.Line, c.found.Claude = hit.Line, hit.Claude
			if !hit.At.IsZero() {
				c.found.At = hit.At.UnixMilli()
			}
		}
		pull := pulls[c.found.Session]
		if c.found.Pull = pull.says; pull.says != "" {
			c.found.Line = "" // that says it
			if !pull.at.IsZero() {
				c.found.At = pull.at.UnixMilli()
			}
		}
		switch {
		case pull.says != "":
			c.rank = pull.rank
		case hit.Phrase || q.In(c.name):
			c.rank = foundWhole
		case ok:
			c.rank = foundWords
		default:
			c.rank = foundAbout
		}
	}
	slices.SortStableFunc(all, func(a, b candidate) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		return int(b.found.At - a.found.At)
	})
	var out []protocol.FoundSession
	for _, c := range all[:min(len(all), foundMax)] {
		out = append(out, c.found)
	}
	return out
}

// recentMax is more than the overview has room for.
const recentMax = 8

// recentSessions is the Claude sessions that closed last, newest first: not
// the Asks, which have their own list, nor a harness, which InOut starts
// afresh. One that's open again, or on its way back, isn't closed.
func (s *Server) recentSessions() []protocol.FoundSession {
	open := map[string]bool{}
	for _, tab := range s.tabs.Listed() {
		open[tab.Record.Conversation()] = true
	}
	var closed []store.TabEntry
	exited := map[string]store.TabEntry{} // by tab, the last conversation of one that closed out of it
	for _, e := range s.tabs.record.Conversations() {
		r := e.Record
		ask := r.OpenedBy != nil && r.OpenedBy.Plugin == "notes"
		if open[r.Conversation()] || r.Role == roles.Harness || ask || ownKind(r) {
			continue
		}
		if e.Event == store.TabClosed {
			closed = append(closed, e)
			continue
		}
		// A ended Claude with /exit, so the tab closed in no conversation.
		last, ok := s.tabs.record.Get(r.ID)
		if ok && last.Event == store.TabClosed && last.Record.Conversation() == "" && e.At >= exited[r.ID].At {
			exited[r.ID] = e
		}
	}
	for id, e := range exited {
		last, _ := s.tabs.record.Get(id)
		e.At = last.At
		closed = append(closed, e)
	}
	slices.SortFunc(closed, func(a, b store.TabEntry) int {
		return cmp.Or(cmp.Compare(b.At, a.At), cmp.Compare(a.Record.Order, b.Record.Order), cmp.Compare(a.Record.ID, b.Record.ID))
	})
	var out []protocol.FoundSession
	for _, e := range closed[:min(len(closed), recentMax)] {
		r := e.Record
		f := protocol.FoundSession{Session: r.Conversation(), Name: r.Name, Key: r.Key, Title: r.Title, ProjectID: r.ProjectID, At: e.At}
		if e.Event == store.TabClosed {
			f.Closed = r.ID
		}
		if r.Role != "" {
			f.RoleLabel = s.roleLabel(r.Role).label
		}
		out = append(out, f)
	}
	return out
}

// ReopenConversation goes to Claude conversation session: the tab already in
// it, else its closed tab reopened (see Reopen). One whose tab is in another
// conversation now (after /clear) opens as a tab of its own, in that tab's
// project and folder, and so does a harness's, as plain Claude at the top
// level.
func (ts *Tabs) ReopenConversation(session, focused string) (Reopened, error) {
	return ts.reopenConversation(session, focused, whereItWas, "")
}

// reopenConversation is ReopenConversation, with where and by as reopen has them.
func (ts *Tabs) reopenConversation(session, focused string, where openWhere, by string) (Reopened, error) {
	if tab := ts.inSession(session); tab != nil {
		return Reopened{Tab: tab, Existing: true}, nil
	}
	list := ts.record.Conversations()
	i := slices.IndexFunc(list, func(e store.TabEntry) bool { return e.Record.Conversation() == session })
	if session == "" || i < 0 {
		return Reopened{}, errors.New("InOut has no record of that conversation")
	}
	e := list[i]
	if e.Event == store.TabClosed && e.Record.Role != roles.Harness && resumes(e.Record) == session {
		return ts.reopen(e.Record.ID, 0, focused, false, where, by)
	}
	claim := "conversation " + session
	if !ts.claim(claim) {
		return Reopened{}, errReopening
	}
	defer ts.release(claim)
	// Once it's claimed, as another window may just have opened it.
	if tab := ts.inSession(session); tab != nil {
		return Reopened{Tab: tab, Existing: true}, nil
	}
	if ts.comingIn(session) {
		return Reopened{}, errors.New("that conversation is in a tab that's still to be brought back")
	}
	was := e.Record
	rec := store.TabRecord{
		Name: was.Name, Renamed: was.Renamed, Kind: "claude", ClaudeSession: session, Cwd: was.Cwd, Repo: was.Repo,
		ProjectID: was.ProjectID, Role: was.Role, Title: was.Title, Group: was.Group, ClaudeArgs: was.ClaudeArgs, Agent: was.Agent, Worktree: was.Worktree,
	}
	if rec.Role == roles.Harness {
		rec.Role, rec.Title, rec.ProjectID = "", "", "" // only ensureHarness gives a tab that role
	}
	if !ts.hasConversation(rec) {
		return Reopened{}, errors.New("Claude Code has deleted that conversation, so it can't be resumed")
	}
	got := Reopened{}
	var err error
	if rec, got.Moved, err = ts.settle(rec, where); err != nil {
		return Reopened{}, err
	}
	rec, _ = ts.restored(rec)
	rec.ID = newID()
	rec.Reopened, rec.Placed = was.ID, ts.placing(by)
	ts.mu.Lock()
	live := ts.projectLive
	ts.mu.Unlock()
	if rec.ProjectID != "" && live != nil && !live(rec.ProjectID) {
		rec.ProjectID = ""
	}
	// Beside the tab it was in, else beside the one A is on, when that's in
	// its project; else last.
	after := ""
	for _, id := range []string{ts.record.Now(was.ID), focused} {
		if tab := ts.Get(id); tab != nil && tab.Record.InBar() && tab.Record.ProjectID == rec.ProjectID {
			after = id
			break
		}
	}
	ts.mu.Lock()
	ts.fromHistory[rec.ID] = true // before it starts, as it may exit at once
	ts.mu.Unlock()
	tab, err := ts.addIn(rec, after, true)
	if err != nil {
		return Reopened{}, err
	}
	got.Tab = tab
	return got, nil
}
