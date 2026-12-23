package server

import (
	"bytes"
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
	mu   sync.Mutex // never held while writing, sending or asking about a tab
	all  []layout.Panes
	news bool // a tab that went was taken out, and the windows haven't been sent that

	// saving is held while the file is brought up to date with all, and is
	// taken before mu, so the file never ends up older than all.
	saving sync.Mutex
	saved  []byte // what the file has, nil for none or not known
}

// get is every split. None of them is ever changed in place.
func (sp *splits) get() []layout.Panes {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	return sp.all
}

func (sp *splits) set(all []layout.Panes) {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	sp.all = all
}

// drop takes tab id out of its split, and reports whether it was in one.
func (sp *splits) drop(id string) bool {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if !slices.ContainsFunc(sp.all, func(p layout.Panes) bool { return p.Has(id) }) {
		return false
	}
	sp.all = splitsWithout(sp.all, func(tab string) bool { return tab == id })
	sp.news = true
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

// save brings the file up to date. There's none with no splits.
func (sp *splits) save() {
	sp.saving.Lock()
	defer sp.saving.Unlock()
	all := sp.get()
	if len(all) == 0 {
		sp.saved = nil
		if err := os.Remove(splitsFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("server: can't remove the saved splits: %v", err)
		}
		return
	}
	b, err := json.Marshal(all)
	if err == nil && bytes.Equal(b, sp.saved) {
		return // several changes at once wait here, and the first saved them all
	}
	if err == nil {
		err = store.WriteFile(splitsFile(), b)
	}
	if err != nil {
		log.Printf("server: can't save the splits: %v", err)
		return
	}
	sp.saved = b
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
	s.splits.set(goodSplits(all))
	// With no tabs at all their own file may not have been read, so the splits
	// stay for when it can be.
	if s.dropEndedSplits() && len(s.tabs.Listed()) > 0 {
		s.splits.save()
	}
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

// splitTabGone follows the tab list without tab id. The windows have taken it
// out of its split by now, but when several go at once the sizes of the rest
// depend on which went first, so they're sent the server's. Sent before that
// list, the window would forget which pane the keys go to next.
func (s *Server) splitTabGone(id string) {
	if s.tabs.ended(id) {
		s.splits.drop(id)
	}
	if !s.splits.takeNews() {
		return
	}
	s.tabsMu.Lock()
	defer s.tabsMu.Unlock()
	s.sendSplitsLocked(s.clientsNow())
}

// takeSplits is Ash having changed a split in window c: m has them all. When two
// windows change them at the same moment the last to arrive wins, and every
// window is sent that.
func (s *Server) takeSplits(c *client, m protocol.Message) {
	s.tabsMu.Lock() // so windows are sent the changes in the order they were made
	s.splits.set(s.keepUnseen(goodSplits(m.Splits)))
	s.dropEndedSplits()
	c.mu.Lock()
	c.splitsAsked = m.Asked
	c.mu.Unlock()
	s.sendSplitsLocked(s.clientsNow())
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
	return ts.tabs[id] == nil && !ts.comingLocked(id) && !ts.detaching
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
// shown, in place of any still waiting. s.tabsMu must be held, as for a tab
// list, so what's sent comes after the lists made before it.
func (s *Server) sendSplitsLocked(clients []*client) {
	all := splitsWithout(s.splits.get(), s.tabs.unseen)
	for _, c := range clients {
		c.mu.Lock()
		if !c.greeted || c.closed {
			c.mu.Unlock()
			continue
		}
		c.queue = slices.DeleteFunc(c.queue, func(m protocol.Message) bool { return m.Type == protocol.TypeSplits })
		asked := c.splitsAsked
		c.mu.Unlock()
		c.send(protocol.Message{Type: protocol.TypeSplits, Splits: all, Asked: asked})
	}
}
