package server

import (
	"fmt"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/unseen"
	"github.com/AaronMachin/inout/internal/work"
)

// A post to all names nobody, so it wakes nobody: most of a project has nothing
// to do about most of them. But one that answers another post, such as the end
// of a hold, is what those who answered that one wait for, and they'd wait for
// ever. So it's for them by name too. The poster is told who it wakes and who
// it doesn't.

const (
	// followMost is the most sessions a post to all is for by name. With more,
	// it's a whole project's, and its author can name those it's for.
	followMost = 3
	// saidMost is the most sessions its author is told the names of at a time,
	// saidLong the most characters of each, and waitsMost the most it's told
	// what they wait for.
	saidMost  = 5
	saidLong  = 24
	waitsMost = 3
)

// followed is the tabs of the sessions among records that p, a post to all in
// project, is for by name: whoever wrote the post it answers and, when p's
// author wrote that too or is the user, those that answered it. Anyone else's
// answer doesn't count for those, or sessions answering one post would go on
// waking each other. There are none when p says it can wait, or on low.
func (s *Server) followed(project string, records []store.TabRecord, p work.Post) []string {
	if p.ReplyTo == "" || p.Corrects != "" || !slices.Contains(p.Affects, "all") || slices.Contains(p.Later, "all") || !s.spend.MayWake(spend.ForumWake, false) {
		return nil
	}
	pf, err := s.forumFor(project)
	if err != nil {
		return nil // which posting says
	}
	posts, err := pf.forum.Read("", "")
	if err != nil {
		return nil
	}
	i := slices.IndexFunc(posts, func(q work.Post) bool { return q.ID == p.ReplyTo })
	if i < 0 {
		return nil
	}
	pf.mu.Lock()
	defer pf.mu.Unlock()
	wrote := func(tab, key string, q work.Post) bool {
		return q.From.Home == "" && (pf.wrote(tab, nil, q) || key != "" && q.From.Key == key)
	}
	ends := wrote(p.From.Tab, p.From.Key, posts[i])
	if p.From.Tab == "" && p.From.Key == "A" {
		ends = true
	}
	var out []string
	for _, r := range records {
		if takesPosts(r) && r.ID != p.From.Tab && slices.ContainsFunc(posts, func(q work.Post) bool {
			return (q.ID == p.ReplyTo || ends && q.ReplyTo == p.ReplyTo) && wrote(r.ID, r.Key, q)
		}) {
			out = append(out, r.ID)
		}
	}
	if len(out) > followMost {
		return nil
	}
	return out
}

// whoIsWoken tells the author of p, just posted in project, which sessions that
// had finished it wakes when that's more than they named, and which it doesn't.
// It's "" when there's nothing to say. follows is as followed has it, and byUser
// is that the author is the user, in the forum's tab.
func (s *Server) whoIsWoken(project string, p work.Post, follows []string, byUser bool) string {
	pf, err := s.forumFor(project)
	if err != nil {
		return ""
	}
	records := projectRecords(s.tabs.List(), project)
	var w wokenText
	for _, r := range records {
		if !takesPosts(r) || r.ID == p.From.Tab {
			continue
		}
		pf.mu.Lock()
		named := pf.names(r, p, newestOnWorkstream(records, r.Key))
		woken, held, given := pf.has(r.ID, p.ID, true), pf.heldFor(r.ID, p.ID), pf.has(r.ID, p.ID, false)
		pf.mu.Unlock()
		if held || given || !named && !slices.Contains(p.Affects, "all") {
			continue
		}
		name := nameToGive(records, r)
		if named {
			why := ""
			if !woken {
				why = s.wakeWaitsFor(r, p)
			}
			if why != "" {
				w.yet, w.why = append(w.yet, name), append(w.why, why)
			} else if slices.Contains(follows, r.ID) && (woken || turnOver(r)) {
				w.wakes = append(w.wakes, name)
			}
			continue
		}
		switch {
		case !turnOver(r):
		case r.Kind == agentKind:
			w.others = append(w.others, name)
		default:
			w.idle = append(w.idle, name)
		}
	}
	return s.spend.Text(spend.WhoIsWoken, w.full(p.ReplyTo, byUser), w.short(byUser))
}

// wokenText is what goes in the words a post's author is told. The names are
// cut and only some given, which keeps full under 400 tokens and short under 200.
type wokenText struct {
	wakes  []string // that it wakes, for what it answers
	idle   []string // that a post to all doesn't
	others []string // that aren't Claude, which it doesn't reach
	yet    []string // that it names and can't wake yet
	why    []string // what each of those waits for
}

func (w wokenText) full(answers string, byUser bool) string {
	var says []string
	if n := len(w.wakes); n > 0 {
		says = append(says, "it wakes "+someOf(w.wakes)+", as "+oneOr(n, "it", "they")+" wrote or answered "+answers)
	}
	if n := len(w.idle); n > 0 {
		says = append(says, someOf(w.idle)+oneOr(n, " has finished, and a post to all doesn't wake it: it gets it with its next prompt",
			" have finished, and a post to all doesn't wake them: they get it with their next prompt"))
	}
	if n := len(w.others); n > 0 {
		says = append(says, someOf(w.others)+oneOr(n, " isn't Claude, so only a post that names it reaches it", " aren't Claude, so only a post that names one reaches it"))
	}
	if len(w.idle)+len(w.others) > 0 {
		if byUser {
			says = append(says, "To have one carry on now, send it a prompt")
		} else {
			says = append(says, "For one that should carry on now, post again with it in affects")
		}
	}
	for i, name := range w.yet[:min(len(w.yet), waitsMost)] {
		says = append(says, name+" isn't woken yet: "+w.why[i])
	}
	if more := len(w.yet) - waitsMost; more > 0 {
		says = append(says, fmt.Sprintf("%d more can't be woken yet", more))
	}
	return strings.Join(says, ". ")
}

func (w wokenText) short(byUser bool) string {
	var says []string
	if len(w.wakes) > 0 {
		says = append(says, "it wakes "+someOf(w.wakes))
	}
	if left := slices.Concat(w.idle, w.others); len(left) > 0 {
		says = append(says, "not woken: "+someOf(left))
		if !byUser {
			says = append(says, "Name one in affects to wake it")
		}
	}
	if len(w.yet) > 0 {
		says = append(says, "can't be woken yet: "+someOf(w.yet))
	}
	return strings.Join(says, ". ")
}

// nameToGive is what a post's author is told to call r: its name when a post to
// that reaches it alone, or its tab's id, with the start of its name.
func nameToGive(records []store.TabRecord, r store.TabRecord) string {
	name := sessionName(r)
	if len([]rune(name)) <= saidLong && unseen.First(name) == "" { // it's cleaned on its way, and would be nobody's
		if to := reached(records, []string{name}); len(to) == 1 && to[0] == r.ID {
			return name
		}
	}
	return r.ID + " (" + claude.Shorten(name, saidLong) + ")"
}

// turnOver is whether r's agent has said it has finished its turn.
func turnOver(r store.TabRecord) bool {
	if r.Kind == agentKind {
		return settled(r.Said)
	}
	return r.Claude != nil && r.Claude.TurnOver()
}

// wakeWaitsFor is what r, which p names and hasn't woken, waits for before it's
// given p, "" when it's working or that's a moment.
func (s *Server) wakeWaitsFor(r store.TabRecord, p work.Post) string {
	if c := doing(r); c != nil && !turnOver(r) {
		switch c.State {
		case claude.NeedsYou:
			return "it's waiting on the user, and gets it once they answer"
		case claude.Error, claude.Paused:
			return "it stopped part way through, and gets it with its next prompt"
		}
		return ""
	}
	switch {
	case s.stopHolds(r, p):
		return "it was asked to stop, and gets it once it may carry on"
	case s.wakeFactsOf(r.ID).Draft:
		return "the user has something typed in it, and it gets this once that's sent"
	case s.heldByWindow(r.ID):
		return "the user has it open, and it is once they leave it"
	}
	if r.Asleep {
		if _, gone := goneTree(r); gone {
			return "its worktree has gone, so only the user can open it again"
		}
	} else if t := s.tabs.Get(r.ID); t != nil && boxHeld(t) {
		return "its prompt box isn't open and empty, and it is once that's so"
	}
	return ""
}

// oneOr is one for a single thing, and more for any other number.
func oneOr(n int, one, more string) string {
	if n == 1 {
		return one
	}
	return more
}

// someOf is names in a sentence, the first few of many.
func someOf(names []string) string {
	if len(names) > saidMost {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:saidMost], ", "), len(names)-saidMost)
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}
