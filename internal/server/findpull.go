package server

// This file finds the session a pull request is from, for a link pasted in the
// palette or its number typed there. It goes by what InOut already has of each
// session: the links in its record and summary, and what's on its screen. Only
// for a link that none of those have are the conversations themselves read,
// newest first and no further than the first that has it. Nothing is kept.

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"slices"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/conversation"
	"github.com/AaronMachin/inout/internal/linkscan"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/readers"
	"github.com/AaronMachin/inout/internal/store"
)

const (
	// pullRows is how far back in a tab's output a pull request is looked for.
	pullRows = 1000
	// pullMentions is how many messages of a conversation that may be about it
	// are looked at.
	pullMentions = 50
	// pullStretch is how long conversations are read before a rest as long, so
	// that it's never more than half of one core.
	pullStretch = 50 * time.Millisecond
)

// pullHit is what a session has to do with the pull request that was asked for.
type pullHit struct {
	says string // "opened example/shelf #51"
	rank int
	at   time.Time // zero when nothing says
}

// lookedPull is the last link the conversations were read for, and the session
// that had it, "" for none.
type lookedPull struct {
	url, kind, session string
	hit                pullHit
	missed             bool // one couldn't be read
}

// noneIn is whether every conversation was read for ask's link and none has it.
func (l *lookedPull) noneIn(ask protocol.Message) bool {
	asked, ok := linkscan.AsksPull(ask.Text)
	return ok && l != nil && l.url == asked.URL && l.kind == ask.Kind && l.session == "" && !l.missed
}

// pullsHad is the sessions that have to do with asked, by conversation, going
// by what InOut has of them and what looked, the last reading, found.
func (s *Server) pullsHad(asked linkscan.AskedPull, looked *lookedPull) map[string]pullHit {
	out := map[string]pullHit{}
	inLinks := func(session string, r store.TabRecord, rec *protocol.SessionRecord) bool {
		var links []protocol.SessionLink
		if rec != nil {
			links = rec.Links
		}
		if path := s.tabs.autoPath(r); path != "" {
			if d, err := readDetail(path, session); err == nil && d != nil {
				links = slices.Concat(links, d.Links)
			}
		}
		for _, l := range links {
			if name := asked.In(l.URL); name != "" {
				out[session] = pullHit{says: name + " is one of its links", rank: foundLinked}
				return true
			}
		}
		return false
	}
	for _, tab := range s.tabs.Listed() {
		r := tab.Record
		session := r.Conversation()
		if session == "" || r.PanelOf != "" || inLinks(session, r, tab.Session) || tab.Term == nil {
			continue
		}
		if name := onScreen(tab, asked); name != "" {
			out[session] = pullHit{says: name + " is on its screen", rank: foundShown}
		}
	}
	for _, e := range s.tabs.record.Conversations() {
		if session := e.Record.Conversation(); out[session].says == "" {
			inLinks(session, e.Record, nil)
		}
	}
	if looked != nil && looked.url == asked.URL && looked.session != "" {
		out[looked.session] = looked.hit
	}
	return out
}

// onScreen is what the last of tab's output calls asked, "" when it isn't there.
func onScreen(tab *Tab, asked linkscan.AskedPull) string {
	from := max(tab.Term.HistoryLen()-pullRows, 0)
	lines, _ := joinRows(tab.Term.PlainLines(from, 1<<30))
	for _, l := range slices.Backward(lines) {
		if name := asked.In(l); name != "" {
			return name
		}
	}
	for _, t := range tab.Term.LinkTargets() {
		if name := asked.In(t.URL); name != "" {
			return name
		}
	}
	return ""
}

// toLookFor is the link that the conversations are to be read for: ask's, when
// nothing was found for it and looked, the last reading, wasn't for it.
func toLookFor(ask protocol.Message, found []protocol.FoundSession, looked *lookedPull) (linkscan.AskedPull, bool) {
	asked, ok := linkscan.AsksPull(ask.Text)
	if !ok || asked.URL == "" || len(found) > 0 {
		return asked, false
	}
	return asked, looked == nil || looked.url != asked.URL || looked.kind != ask.Kind
}

// lookForPull reads the conversations of the sessions of kind, as findSessions
// has it, for asked, the one written to last first, and stops at the first
// that has it. It gives nil when ctx ends first.
func (s *Server) lookForPull(ctx context.Context, asked linkscan.AskedPull, kind string) *lookedPull {
	looked := &lookedPull{url: asked.URL, kind: kind}
	open, ids := map[string]bool{}, []string{}
	for _, tab := range s.tabs.Listed() {
		if r := tab.Record; r.Conversation() != "" && r.PanelOf == "" {
			open[r.Conversation()] = true
			if kind != "closed" && !ownKind(r) {
				ids = append(ids, r.Conversation())
			}
		}
	}
	for _, e := range s.tabs.record.Conversations() {
		if session := e.Record.Conversation(); kind != "open" && !open[session] && !ownKind(e.Record) {
			ids = append(ids, session)
		}
	}
	reader := readers.Claude(s.tabs.homeOfClaude())
	sources, _, err := reader.List(conversation.Query{IDs: ids})
	if err != nil {
		log.Printf("server: looking for a pull request in the conversations: %v", err)
		looked.missed = true
		return looked
	}
	slices.SortFunc(sources, func(a, b conversation.Source) int { return b.Modified.Compare(a.Modified) })
	since := time.Now()
	more := func() error {
		if spent := time.Since(since); spent >= pullStretch {
			select {
			case <-ctx.Done():
			case <-time.After(spent):
			}
			since = time.Now()
		}
		return ctx.Err()
	}
	for _, src := range sources {
		files := []conversation.Source{src}
		if subs, _, err := reader.Subagents(src.Path); err == nil {
			files = append(files, subs...)
		}
		var best claude.Pull
		for _, f := range files {
			got, err := claude.FindPull(f.Path, asked, more)
			if ctx.Err() != nil {
				return nil
			}
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				log.Printf("server: looking for a pull request in a conversation: %v", err)
				looked.missed = true
			}
			if got.How > best.How {
				best = got
			}
		}
		if best.How == claude.PullNone {
			continue
		}
		does := map[claude.PullHow]string{claude.PullOpened: "opened ", claude.PullOn: "worked on ", claude.PullSeen: "came across "}
		looked.session, looked.hit = src.ID, pullHit{says: does[best.How] + best.Name, rank: foundLinked, at: best.At}
		break
	}
	return looked
}

// startsLooking is called as a window's link starts being looked for, for tests.
var startsLooking = func(context.Context) {}

// lookForPull has the conversations read for ask's link and answers it again,
// unless the window asks for something else or goes first.
func (c *client) lookForPull(ask protocol.Message, asked linkscan.AskedPull) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.findMu.Lock()
	if n := c.findNext; n != nil && (n.Text != ask.Text || n.Kind != ask.Kind) {
		c.findMu.Unlock()
		return
	}
	c.findStop = cancel
	c.findMu.Unlock()
	go func() {
		select {
		case <-c.ended:
		case <-c.done:
		case <-c.srv.done:
		case <-ctx.Done():
		}
		cancel()
	}()
	startsLooking(ctx)
	looked := c.srv.lookForPull(ctx, asked, ask.Kind)
	c.findMu.Lock()
	c.findStop = nil
	if looked != nil {
		c.findLooked = looked
	}
	c.findMu.Unlock()
	if looked != nil {
		found := c.srv.findSessionsIn(ask.Text, ask.Kind, looked, false, nil)
		c.send(protocol.Message{Type: protocol.TypeFind, ID: ask.ID, Found: found, Looked: len(found) == 0 && looked.noneIn(ask)})
	}
}
