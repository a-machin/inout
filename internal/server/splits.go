package server

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// This file keeps the splits, the tabs that share the session panel, for every
// window and over a restart. A window changes them and sends them all; what it
// takes out because a tab isn't in its list it never sends, as the server
// knows better which tabs have gone.

// splits is every split, in memory and in one file. A tab is in one at most.
type splits struct {
	mu      sync.Mutex // never held while writing, sending or asking about a tab
	all     []layout.Panes
	news    bool // a tab that went was taken out, and the windows haven't been sent that
	unsaved bool // the file is older than all

	// saving is held while the file is brought up to date with all, and is
	// taken before mu, so the file never ends up older than all.
	saving sync.Mutex
}

// get is every split. None of them is ever changed in place.
func (sp *splits) get() []layout.Panes {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	return sp.all
}

// has reports whether tab id is in a split.
func (sp *splits) has(id string) bool {
	return slices.ContainsFunc(sp.get(), func(p layout.Panes) bool { return p.Has(id) })
}

// set makes all the splits, changed when the file is to have them too.
func (sp *splits) set(all []layout.Panes, changed bool) {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	sp.all, sp.unsaved = all, changed
}

// drop takes tab id out of its split, and reports whether it was in one.
func (sp *splits) drop(id string) bool {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if !slices.ContainsFunc(sp.all, func(p layout.Panes) bool { return p.Has(id) }) {
		return false
	}
	sp.all = splitsWithout(sp.all, func(tab string) bool { return tab == id })
	sp.news, sp.unsaved = true, true
	return true
}

// takeNews reports whether the windows are to be sent what drop did.
func (sp *splits) takeNews() bool {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	news := sp.news
	sp.news = false
	return news
}

// splitsWithout is all with the tabs gone says yes to taken out. A split of
// one is no split.
func splitsWithout(all []layout.Panes, gone func(tab string) bool) []layout.Panes {
	var out []layout.Panes
	for _, p := range all {
		for _, tab := range p.Tabs() {
			if gone(tab) {
				p = p.Without(tab)
			}
		}
		if len(p.Tabs()) > 1 {
			out = append(out, p)
		}
	}
	return out
}

// goodSplits is those of all that make sense, for what came from a file or a
// window: each pane has a tab, each group two or more kids, and no tab is there
// twice.
func goodSplits(all []layout.Panes) []layout.Panes {
	seen := map[string]bool{}
	var out []layout.Panes
	for _, p := range all {
		tabs := p.Tabs()
		twice := len(slices.Compact(slices.Sorted(slices.Values(tabs)))) < len(tabs)
		if len(tabs) < 2 || twice || !goodPanes(p) || slices.ContainsFunc(tabs, func(tab string) bool { return seen[tab] }) {
			continue
		}
		for _, tab := range tabs {
			seen[tab] = true
		}
		out = append(out, p)
	}
	return out
}

// mostShare is far more than any share comes to, and small enough to multiply.
const mostShare = 1 << 24

func goodPanes(p layout.Panes) bool {
	if p.Share < 0 || p.Share > mostShare {
		return false
	}
	if len(p.Kids) == 0 {
		return p.Tab != ""
	}
	return p.Tab == "" && len(p.Kids) > 1 && !slices.ContainsFunc(p.Kids, func(k layout.Panes) bool { return !goodPanes(k) })
}

func splitsFile() string { return filepath.Join(paths.StateDir(), "splits.json") }

// save brings the file up to date, if it isn't. There's none with no splits.
// Of several changes at once, the first to get here saves them all.
func (sp *splits) save() {
	sp.saving.Lock()
	defer sp.saving.Unlock()
	sp.mu.Lock()
	all, unsaved := sp.all, sp.unsaved
	sp.unsaved = false
	sp.mu.Unlock()
	if !unsaved {
		return // the file may be one that couldn't be read, which stays
	}
	var err error
	if len(all) == 0 {
		if err = os.Remove(splitsFile()); errors.Is(err, os.ErrNotExist) {
			err = nil
		}
	} else {
		var b []byte
		if b, err = json.Marshal(all); err == nil {
			err = store.WriteFile(splitsFile(), b)
		}
	}
	if err != nil {
		log.Printf("server: can't save the splits: %v", err)
		sp.mu.Lock()
		sp.unsaved = true // for the next change
		sp.mu.Unlock()
	}
}

// loadSplits reads the splits the last server kept, less the tabs that have
// gone. A file that can't be read stays as it is until a split changes.
func (s *Server) loadSplits() {
	b, err := os.ReadFile(splitsFile())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var all []layout.Panes
	if err == nil {
		err = json.Unmarshal(b, &all)
	}
	if err != nil {
		log.Printf("server: the saved splits can't be read, so there are none: %v", err)
		return
	}
	s.splits.set(goodSplits(all), false)
	s.dropEndedSplits()
	if len(s.tabs.Listed()) == 0 {
		// Their own file may not have been read, so the splits stay for when
		// it can be.
		s.splits.set(nil, false)
	}
	s.splits.save()
}

// dropEndedSplits takes out the tabs that ended before they were in splits, and
// reports whether there were any. One that ends after is told of.
func (s *Server) dropEndedSplits() bool {
	dropped := false
	for _, p := range s.splits.get() {
		for _, tab := range p.Tabs() {
			if s.tabs.ended(tab) && s.splits.drop(tab) {
				dropped = true
			}
		}
	}
	return dropped
}

// splitTabEnded takes tab id out of its split for good.
func (s *Server) splitTabEnded(id string) {
	s.splits.drop(id)
	s.splits.save() // splitTabGone may have dropped it already
}

// splitTabGone follows windows being told that tab id left their list. They have
// taken it out of its split by now, but when several go at once the sizes of the
// rest depend on which went first, so they're sent the server's.
func (s *Server) splitTabGone(id string) {
	in := s.splits.has(id) // it stays in when it may be back at the next start
	if s.tabs.ended(id) || s.tabs.closing(id) {
		s.splits.drop(id)
	}
	if !s.splits.takeNews() && !in {
		return
	}
	s.tabsMu.Lock()
	defer s.tabsMu.Unlock()
	s.sendListAndSplitsLocked()
}

// sendListAndSplitsLocked sends every window the splits after a tab has gone
// from them. The list goes first, as a window that heard of the splits before it
// would forget which pane the keys go to next. s.tabsMu must be held.
func (s *Server) sendListAndSplitsLocked() {
	clients := s.clientsNow()
	s.sendTabsLocked(clients)
	s.sendSplitsLocked(clients)
}

// takeSplits is the user having changed a split in window c: m has them all. When two
// windows change them at the same moment the last to arrive wins, and every
// window is sent that.
func (s *Server) takeSplits(c *client, m protocol.Message) {
	s.tabsMu.Lock() // so windows are sent the changes in the order they were made
	s.splits.set(s.keepUnseen(goodSplits(m.Splits)), true)
	ended := s.dropEndedSplits()
	c.mu.Lock()
	c.splitsAsked = m.Asked
	c.mu.Unlock()
	if ended {
		s.sendListAndSplitsLocked()
	} else {
		s.sendSplitsLocked(s.clientsNow())
	}
	s.tabsMu.Unlock()
	if !s.begin() {
		s.splits.save()
		return
	}
	go func() { // it waits on the disk: never on the reader
		defer s.wg.Done()
		s.splits.save()
	}()
}

// keepUnseen is now, from a window, with what it couldn't have known of: the
// tabs held aside for the next start, which it isn't sent. Their split keeps
// them as long as the window left the rest of it as it was sent.
func (s *Server) keepUnseen(now []layout.Panes) []layout.Panes {
	now = slices.Clone(now)
	for _, was := range s.splits.get() {
		sent := splitsWithout([]layout.Panes{was}, s.tabs.unseen)
		if len(sent) == 0 {
			if !slices.ContainsFunc(now, func(p layout.Panes) bool { return slices.ContainsFunc(was.Tabs(), p.Has) }) {
				now = append(now, was)
			}
			continue
		}
		if i := slices.IndexFunc(now, func(p layout.Panes) bool { return reflect.DeepEqual(p, sent[0]) }); i >= 0 {
			now[i] = was
		}
	}
	return now
}

// unseen reports whether windows aren't shown tab id, though it may come back.
// It's false for every tab once DetachAll has begun, as they're all let go of.
func (ts *Tabs) unseen(id string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.detaching {
		return false
	}
	if e := ts.tabs[id]; e != nil {
		return e.leaving // notes told to close: listed again if they don't
	}
	return !ts.comingLocked(id)
}

// sendFirstSplits is window c, of this build, having said hello: from here on
// it's sent tab lists, and the splits come before the first, so a split shows
// from the window's first drawing.
func (s *Server) sendFirstSplits(c *client, build string) {
	s.tabsMu.Lock() // no list can come between
	defer s.tabsMu.Unlock()
	c.mu.Lock()
	c.greeted, c.build = true, build
	c.mu.Unlock()
	s.sendSplitsLocked([]*client{c})
}

// sendSplitsLocked sends clients the splits, less the tabs windows aren't
// shown, after every list made before them. They take the place of any still
// waiting, but for those ahead of a list, which may be a window's first.
// s.tabsMu must be held, as for a tab list.
func (s *Server) sendSplitsLocked(clients []*client) {
	all := splitsWithout(s.splits.get(), s.tabs.unseen)
	for _, c := range clients {
		c.mu.Lock()
		if !c.greeted || c.closed {
			c.mu.Unlock()
			continue
		}
		is := func(typ string) func(protocol.Message) bool {
			return func(m protocol.Message) bool { return m.Type == typ }
		}
		after := slices.IndexFunc(c.queue, is(protocol.TypeTabs)) + 1 // a list is replaced where it waits, so there's one at most
		c.queue = append(c.queue[:after:after], slices.DeleteFunc(slices.Clone(c.queue[after:]), is(protocol.TypeSplits))...)
		asked := c.splitsAsked
		c.mu.Unlock()
		c.send(protocol.Message{Type: protocol.TypeSplits, Splits: all, Asked: asked})
	}
}
