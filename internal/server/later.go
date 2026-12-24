package server

import (
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// A post can name a session as having nothing to do about it now (Later in
// work.Post). It doesn't wake that session: it's held for it, and its next
// prompt brings it, whatever starts that. Who each post is held for is kept
// in delivered.json with what each tab has been given, so a restart loses
// none, and a session that goes before it was given one leaves it to the next.

const (
	// laterWait is how long a held post waits for a turn before it wakes its
	// session.
	laterWait = 45 * time.Minute
	// cacheWait is how long after its last turn a session is woken at the
	// latest, if the post came before then. Claude's cache lasts an hour, and a
	// wake after that writes the whole conversation again, at about 20 times
	// the price of reading it.
	cacheWait = 55 * time.Minute
	// laterRetry is how long until the next try at a session that couldn't be
	// woken, and laterLook the longest between looks at a forum, for a tab
	// that has come back since the last.
	laterRetry = time.Minute
	laterLook  = 10 * time.Minute
)

// canHold reports whether p, one of posts, may be held for session r as it's
// made. newest is whether r is the newest on its workstream. Nothing is held
// for another agent than Claude, as its prompts don't bring it posts.
func canHold(posts []work.Post, r store.TabRecord, p work.Post, newest bool) bool {
	if len(p.Later) == 0 || r.Kind == agentKind {
		return false
	}
	var to work.Post
	if i := slices.IndexFunc(posts, func(q work.Post) bool { return q.ID == p.ReplyTo }); i >= 0 {
		to = posts[i]
	}
	return p.CanWait(r.Key, newest, to)
}

// hold notes that post is held for the tab whose marks m is, which has key.
func (m *tabMarks) hold(post, key string) {
	if m.Held == nil {
		m.Held = map[string]string{}
	}
	m.Held[post] = key
}

// heldFor is whether post was held for tab, given since or not. pf.mu must be
// held.
func (pf *projectForum) heldFor(tab, post string) bool {
	m := pf.marks[tab]
	return m != nil && m.Held[post] != ""
}

// anothers is whether post was held for another tab on r's workstream that is
// still there or has been given it, so it isn't r's as well. pf.mu must be
// held.
func (pf *projectForum) anothers(records []store.TabRecord, r store.TabRecord, post string) bool {
	ws, _, _ := splitSession(r.Key)
	for tab, m := range pf.marks {
		if key := m.Held[post]; key != "" && tab != r.ID {
			if hws, _, ok := splitSession(key); ok && hws == ws && (stillThere(records, tab, key) || pf.has(tab, post, false)) {
				return true
			}
		}
	}
	return false
}

// stillThere is whether tab is among records with key.
func stillThere(records []store.TabRecord, tab, key string) bool {
	return slices.ContainsFunc(records, func(r store.TabRecord) bool { return r.ID == tab && r.Key == key })
}

// passOn gives each held post whose session closed, or has another key now,
// before it was given it to the one that follows: the open one with its key
// (another main agent), or the newest on its workstream if that's a later one.
// With neither, the post stays where it is for when there is. pf.mu must be
// held.
func (pf *projectForum) passOn(records []store.TabRecord) {
	type move struct{ tab, post, key, to string }
	var moves []move
	for tab, m := range pf.marks {
		for post, key := range m.Held {
			if stillThere(records, tab, key) || pf.has(tab, post, false) {
				continue
			}
			for _, r := range records {
				if r.ID != tab && follows(records, r.Key, key) {
					moves = append(moves, move{tab, post, r.Key, r.ID})
					break
				}
			}
		}
	}
	for _, mv := range moves {
		delete(pf.marks[mv.tab].Held, mv.post)
		pf.marksOf(mv.to).hold(mv.post, mv.key)
	}
	if len(moves) > 0 {
		pf.heldNext = time.Time{} // one may be due already
		pf.save()
	}
}

// follows is whether the session called key takes over from one called was
// that has gone.
func follows(records []store.TabRecord, key, was string) bool {
	if key == was {
		return true
	}
	ws, n, ok := splitSession(key)
	wws, wn, wok := splitSession(was)
	return ok && wok && ws == wws && n > wn && newestOnWorkstream(records, key)
}

// dueAt is when p, held for r, wakes it.
func (s *Server) dueAt(r store.TabRecord, p work.Post) time.Time {
	made := time.Unix(p.At, 0)
	at := made.Add(laterWait)
	if cold := finishedAt(r, s.wakeFactsOf(r.ID)).Add(cacheWait); cold.After(made) && cold.Before(at) {
		return cold
	}
	return at
}

// heldStill reports whether p, held for r, still mustn't wake it: it isn't
// due, r is asleep, or token use is low, when it waits for r's next turn
// however long that is. One passed on to another agent than Claude never
// waits, as its prompts don't bring it.
func (s *Server) heldStill(r store.TabRecord, p work.Post) bool {
	if r.Kind == agentKind {
		return false
	}
	return r.Asleep || s.now().Before(s.dueAt(r, p)) || !s.mayWakeHeld()
}

// wakeForHeld wakes each session in project with a held post that's due. It's
// asked every few seconds, so it reads the forum only when one may be.
func (s *Server) wakeForHeld(project string) {
	pf, err := s.forumFor(project)
	if err != nil {
		return
	}
	now := s.now()
	pf.mu.Lock()
	defer pf.mu.Unlock()
	if now.Before(pf.heldNext) {
		return
	}
	pf.heldNext = now.Add(laterLook)
	pf.heldReads++
	posts, err := pf.forum.Read("", "")
	if err != nil {
		log.Printf("server: can't read the forum of %s for posts that waited: %v", project, err)
		return
	}
	records := projectRecords(s.tabs.List(), project)
	pf.passOn(records)
	pf.heldNext = now.Add(laterLook) // passOn may have asked for a look: this is it
	for _, r := range records {
		due := false
		for _, p := range posts {
			if p.From.Tab == r.ID || !pf.heldFor(r.ID, p.ID) || pf.has(r.ID, p.ID, false) || pf.has(r.ID, p.ID, true) {
				continue
			}
			if !s.heldStill(r, p) {
				due = true
			} else if at := s.dueAt(r, p); now.Before(at) {
				pf.lookBy(at)
			}
		}
		if due {
			pf.lookBy(now.Add(laterRetry)) // when it can't be woken now
			go s.wakeWaiting(r.ID)
		}
	}
}

// lookBy has wakeForHeld read the forum again at at, or before. pf.mu must be
// held.
func (pf *projectForum) lookBy(at time.Time) {
	if at.Before(pf.heldNext) {
		pf.heldNext = at
	}
}

// lookAtHeldAgain has every forum looked at afresh, for when token use goes
// back to high: posts that came due on low then wake their sessions.
func (s *Server) lookAtHeldAgain() {
	s.forumMu.Lock()
	defer s.forumMu.Unlock()
	for _, pf := range s.forums {
		pf.mu.Lock()
		pf.heldNext = time.Time{}
		pf.mu.Unlock()
	}
}

// laterNames checks that every name in later is one affects names, as one that
// isn't is most likely a slip, and its session would be woken after all.
func laterNames(later, affects []string) error {
	for _, l := range later {
		if !slices.Contains(affects, l) && !work.Names(affects, l, true) {
			return fmt.Errorf("later names %q, which isn't in affects: it's for those in affects with nothing to do about the post now", l)
		}
	}
	return nil
}
