package server

import (
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// A post can name a session as having nothing to do about it now (Later in
// work.Post). It doesn't wake that session: it's held for it, and its next
// prompt brings it, whatever starts that. Who each post is held for is kept
// in delivered.json with what each tab has been given, so a restart loses
// none. A session that goes takes what was held for it along: the one that
// follows reads the forum as it starts, as it does for every earlier post.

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
	return p.CanWait(r.ID, r.Key, newest, to)
}

// heldFor is whether post was held for tab, given since or not. pf.mu must be
// held.
func (pf *projectForum) heldFor(tab, post string) bool {
	m := pf.marks[tab]
	return m != nil && slices.Contains(m.Held, post)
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
// due, r is asleep, its project was asked to stop, or token use is low, when it
// waits for r's next turn however long that is.
func (s *Server) heldStill(r store.TabRecord, p work.Post) bool {
	return r.Asleep || s.stopsNow(r.ProjectID) || s.now().Before(s.dueAt(r, p)) || !s.spend.MayWake(spend.ForumWake, false)
}

// wakeForHeld wakes each session in project with a held post that's due. It's
// asked every few seconds, so it reads the forum only when one may be.
func (s *Server) wakeForHeld(project string) {
	pf, err := s.forumFor(project)
	if err != nil {
		return
	}
	s.wakeAfterStop(pf)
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
	for _, r := range records {
		due := false
		for _, p := range posts {
			if p.From.Tab == r.ID || !pf.heldFor(r.ID, p.ID) || pf.has(r.ID, p.ID, false) || pf.has(r.ID, p.ID, true) {
				continue
			}
			named := pf.names(r, p, true)
			if !named && slices.Contains(p.Affects, "all") || s.pastFor(r, p, named) {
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

// lookAtHeldAgain has every forum looked at afresh, for when token use changes:
// back on high, posts that came due on low then wake their sessions.
func (s *Server) lookAtHeldAgain() {
	s.forumMu.Lock()
	defer s.forumMu.Unlock()
	for _, pf := range s.forums {
		pf.mu.Lock()
		pf.heldNext = time.Time{}
		pf.mu.Unlock()
	}
}

// laterNames checks that every name in later is for sessions that affects names
// too, as one that isn't is most likely a slip, and its session would be woken
// after all.
func laterNames(records []store.TabRecord, later, affects []string) error {
	named := reached(records, affects)
	for _, l := range later {
		to := reached(records, []string{l})
		if len(to) > 0 && !slices.ContainsFunc(to, func(tab string) bool { return !slices.Contains(named, tab) }) {
			continue
		}
		// One that reaches nobody is fine if affects has it as well.
		if !slices.ContainsFunc(affects, func(a string) bool {
			return a == l || strings.EqualFold(a, l) && len(reached(records, []string{a})) == 0
		}) {
			return fmt.Errorf("later names %q, which isn't in affects: it's for those in affects with nothing to do about the post now", l)
		}
	}
	return nil
}
