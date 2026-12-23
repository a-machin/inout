package server

import (
	"log"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// The program of a forum or board tab moves to a new build by itself
// (tabprog.Swap). One started by a build from before it could goes on with
// the old one for as long as its tab is open, so the server starts it again,
// once. It can't ask such a program whether Ash has something half written in
// it, so it goes by the keys the program last said work, and by its screen,
// and leaves it alone unless both say there's nothing.

// oldViewsEvery is how often the server looks at them. A var for the tests.
var oldViewsEvery = 30 * time.Second

// renewOldViews renews every such tab, each as soon as it may be, and ends
// when there are none.
func (s *Server) renewOldViews() {
	tick := time.NewTicker(oldViewsEvery)
	defer tick.Stop()
	rested, told := map[string]bool{}, map[string]bool{}
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
		}
		old := s.tabs.oldViews()
		if len(old) == 0 {
			return
		}
		for _, r := range old {
			if len(r.Hints) == 0 && !told[r.ID] {
				told[r.ID] = true
				log.Printf("server: tab %s (%s) runs an older build, and doesn't say whether anything is half written in it, so it's left as it is", r.ID, r.Name)
			}
		}
		rested = s.renewRested(old, rested)
	}
}

// renewRested renews those of old that were at rest the last time too, and
// gives those that are for the first time. Once isn't enough: a post that was
// on its way comes back to be written again if it didn't go.
func (s *Server) renewRested(old []store.TabRecord, before map[string]bool) (rested map[string]bool) {
	rested = map[string]bool{}
	for _, r := range old {
		if !s.nothingBegun(r) {
			continue
		}
		if !before[r.ID] {
			rested[r.ID] = true
			continue
		}
		if err := s.renewView(r.ID); err != nil {
			log.Printf("server: tab %s (%s) stays on an older build for now: %v", r.ID, r.Name, err)
		}
	}
	return rested
}

// oldViews is the forum and board tabs whose programs don't move to a new
// build by themselves, those still to be brought back too.
func (ts *Tabs) oldViews() []store.TabRecord {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	var out []store.TabRecord
	is := func(r store.TabRecord) bool { return (r.Kind == "forum" || r.Kind == "board") && !r.MovesItself }
	for _, e := range ts.tabs {
		if is(e.tab.Record) && !e.hungUp {
			out = append(out, cloneRecord(e.tab.Record))
		}
	}
	for id, r := range ts.pending {
		if ts.tabs[id] == nil && is(r) {
			out = append(out, cloneRecord(r))
		}
	}
	return out
}

// renewView starts tab id's program again as this build's.
func (s *Server) renewView(id string) error {
	return s.tabs.Renew(id, func(r store.TabRecord) store.TabRecord {
		if !atRest(r) || r.MovesItself {
			return store.TabRecord{} // something was begun in it meanwhile
		}
		return restartRecord(r)
	})
}

// nothingBegun reports whether the program of r, a forum or board tab on an
// older build, can be ended with nothing lost: no window shows it, and it's
// at rest. A draft left in a forum's box isn't in its keys, but shows under
// the rule that is otherwise the last row.
func (s *Server) nothingBegun(r store.TabRecord) bool {
	tab := s.tabs.Get(r.ID)
	if tab == nil || tab.Term == nil || !atRest(r) || s.shownInWindow(r.ID) {
		return false
	}
	if r.Kind != "forum" {
		return true // a board keeps its drafts in files, or an older one had none
	}
	rows := tab.Term.SolidLines()
	last := strings.TrimSpace(rows[len(rows)-1])
	return strings.HasPrefix(last, "──") && strings.HasSuffix(last, "─")
}

// atRest reports whether the keys r's program last sent are those of the
// plain list or board, at the top: every build that sends them sends others
// while a box, an editor or a question is up, or an item is open.
func atRest(r store.TabRecord) bool {
	has := func(key string, labels ...string) bool {
		return slices.ContainsFunc(r.Hints, func(h protocol.TabHint) bool {
			return h.Key == key && (len(labels) == 0 || slices.Contains(labels, h.Label))
		})
	}
	if has("esc") {
		return false
	}
	switch r.Kind {
	case "forum":
		return has("type", "to post") && !has("home") && !has("end")
	case "board":
		return has("a", "add") && has("/", "search") && !has("v", "hide archived")
	}
	return false
}
