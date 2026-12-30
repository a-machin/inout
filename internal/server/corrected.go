package server

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// A session corrects its own forum post with another (see work.Post.Corrects).
// Each session that read the first one is told once, by the hook that gives it
// posts, and nobody is woken for it. Who has read a post is in its forum's
// marks: what the hook gave a tab, and what forum_read showed it.

const (
	// toldAtOnce is the most corrections a session is told of at one hook. The
	// next hook has the rest.
	toldAtOnce = 3
	// wasMax and nowMax are the most characters of the old words and the new
	// that a session is told, and lowMax of the new on low token use: at four
	// characters a token they keep to what internal/spend's list says.
	wasMax, nowMax, lowMax = 120, 260, 120
	nameMax                = 40
)

// correctedNote is a correction to tell a session about.
type correctedNote struct {
	Project string   `json:"project"` // whose forum it's in, by id
	IDs     []string `json:"ids"`     // what it's then been told of
	Text    string   `json:"text,omitempty"`
}

// fixes is the forum's corrections.
func (pf *projectForum) fixes() (work.Fixes, error) {
	posts, err := pf.forum.Read("", "")
	return work.FixesOf(posts), err
}

// saw is whether tab has read post: it was given it, or shown it. pf.mu must be
// held.
func (pf *projectForum) saw(tab, post string) bool {
	m := pf.marks[tab]
	return m != nil && (slices.Contains(m.Delivered, post) || slices.Contains(m.Read, post))
}

// wrote is whether p is tab's own post, made under an id it had before it was
// reopened too. pf.mu must be held.
func (pf *projectForum) wrote(tab string, p work.Post) bool {
	if p.From.Tab == "" || tab == "" {
		return false
	}
	m := pf.marks[tab]
	return p.From.Tab == tab || m != nil && slices.Contains(m.Was, p.From.Tab)
}

// noteRead records that tab was shown the posts with ids. pf.mu must be held.
func (pf *projectForum) noteRead(tab string, ids []string) {
	changed := false
	for _, id := range ids {
		if !pf.saw(tab, id) {
			m := pf.marksOf(tab)
			m.Read = append(m.Read, id)
			changed = true
		}
	}
	if changed {
		pf.save()
	}
}

// correcting is post as a correction of the one called id in target's forum,
// which has to be its author's own.
func (s *Server) correcting(target work.Project, post work.Post, id, wrong string) (work.Post, error) {
	if id == "" {
		return post, errors.New("wrong is for a correction: give the post it was in as corrects")
	}
	pf, err := s.forumFor(target.ID)
	if err != nil {
		return post, err
	}
	posts, err := pf.forum.Read("", "")
	if err != nil {
		return post, err
	}
	i := slices.IndexFunc(posts, func(p work.Post) bool { return p.ID == id })
	if i < 0 {
		return post, errors.New("no post is called " + id)
	}
	pf.mu.Lock()
	own := pf.wrote(post.From.Tab, posts[i])
	pf.mu.Unlock()
	if !own {
		return post, fmt.Errorf("%s is by %s, and only its author can correct it: post a reply with replyTo instead", id, posts[i].From.Name())
	}
	if post, err = post.Correcting(posts[i], wrong); err != nil {
		return post, err
	}
	if s.work != nil {
		p, ok := s.work.Get(target.ID)
		post.UserSaw = ok && p.ForumSeen > i
	}
	return post, nil
}

// correctedFor is what tab is to be told: each correction of a post it read, or
// is being given now in giving, that it hasn't had. One that was taken back
// itself isn't told: the one that did so is, once, with the words tab read.
func (s *Server) correctedFor(tab string, giving []work.Post) []correctedNote {
	t := s.tabs.Get(tab)
	if t == nil {
		return nil
	}
	s.forumMu.Lock()
	forums := make(map[string]*projectForum, len(s.forums))
	for id, pf := range s.forums {
		forums[id] = pf
	}
	s.forumMu.Unlock()
	projects := make([]string, 0, len(forums))
	for id := range forums {
		projects = append(projects, id)
	}
	slices.Sort(projects)
	var out []correctedNote
	for _, project := range projects {
		pf := forums[project]
		var now []work.Post
		if project == t.Record.ProjectID {
			now = giving
		}
		pf.mu.Lock()
		marked := pf.marks[tab] != nil
		pf.mu.Unlock()
		if !marked && len(now) == 0 {
			continue // it has read nothing there, so its file isn't looked at
		}
		fixes, err := pf.fixes()
		if err != nil {
			log.Printf("server: can't read the forum of %s for its corrections: %v", project, err)
			continue
		}
		if !fixes.Any() {
			continue
		}
		pf.mu.Lock()
		notes := s.toTell(pf, fixes, tab, now)
		pf.mu.Unlock()
		for _, n := range notes {
			n.Project = project
			if out = append(out, n); len(out) == toldAtOnce {
				return out
			}
		}
	}
	return out
}

// toTell is correctedFor in one forum. pf.mu must be held.
func (s *Server) toTell(pf *projectForum, fixes work.Fixes, tab string, giving []work.Post) []correctedNote {
	saw := map[string]bool{}
	for _, p := range giving {
		saw[p.ID] = true
	}
	// skipped is, for a correction that was taken back before tab had it, what
	// tab read instead, and the corrections passed over since.
	type skip struct {
		post, words string
		ids         []string
	}
	skipped := map[string]skip{}
	var out []correctedNote
	for _, c := range fixes.All() {
		if saw[c.ID] || pf.saw(tab, c.ID) || pf.wrote(tab, c) || !saw[c.Corrects] && !pf.saw(tab, c.Corrects) {
			continue
		}
		saw[c.ID] = true
		was, ok := skipped[c.Corrects]
		if !ok {
			old, _ := fixes.Post(c.Corrects)
			was = skip{post: old.ID, words: c.Wrong}
			if was.words == "" {
				was.words = old.Headline()
			}
		}
		was.ids = append(slices.Clone(was.ids), c.ID)
		if fixes.TakenBack(c.ID) {
			skipped[c.ID] = was
			continue
		}
		out = append(out, correctedNote{IDs: was.ids, Text: s.correctedText(c, was.post, was.words)})
	}
	return out
}

// correctedText tells a session that read words in post was that c puts it
// right.
func (s *Server) correctedText(c work.Post, was, words string) string {
	now := work.ShortOf(c.Text, nowMax)
	if strings.HasSuffix(now, "…") {
		now += " (the rest: forum_read id " + c.ID + ")"
	}
	return s.spend.Text(spend.Corrected,
		fmt.Sprintf("%s by %s said %q. Now (%s): %s", was, work.ShortOf(c.From.Name(), nameMax), work.ShortOf(words, wasMax), c.ID, now),
		fmt.Sprintf("%s, by %s: %s", was, c.ID, work.ShortOf(c.Headline(), lowMax)))
}

// markTold records that tab was told n.
func (s *Server) markTold(tab string, n correctedNote) {
	s.forumMu.Lock()
	pf := s.forums[n.Project]
	s.forumMu.Unlock()
	if pf == nil {
		return
	}
	pf.mu.Lock()
	defer pf.mu.Unlock()
	pf.noteRead(tab, n.IDs)
}

// readBy is posts as forum-read answers them, each corrected one saying so, and
// notes that caller has read them and those corrections. A float's Claude isn't
// its tab's, so nothing is noted for it.
func (s *Server) readBy(caller string, pf *projectForum, fixes work.Fixes, posts []any) []any {
	var ids []string
	says := func(id string) (out []string) {
		ids = append(ids, id)
		for _, c := range fixes.Standing(id) {
			ids = append(ids, c.ID)
			words := ""
			if c.Wrong != "" {
				words = fmt.Sprintf(" (it was wrong on %q)", c.Wrong)
			}
			out = append(out, c.ID+words+": "+c.Headline())
		}
		return out
	}
	for i, p := range posts {
		switch p := p.(type) {
		case work.Post:
			if c := says(p.ID); c != nil {
				posts[i] = correctedPost{p, c}
			}
		case shortPost:
			p.Corrected = says(p.ID)
			posts[i] = p
		}
	}
	if r, err := s.callerRecord("forum-read", caller); err == nil && !r.InFloat() {
		pf.mu.Lock()
		pf.noteRead(caller, ids)
		pf.mu.Unlock()
	}
	return posts
}

// toldOf is, for each correction in the forum, the open sessions that read what
// it corrects: told of it, or not yet.
func (s *Server) toldOf(pf *projectForum) map[string]work.Told {
	fixes, err := pf.fixes()
	if err != nil || !fixes.Any() {
		return nil
	}
	pf.mu.Lock()
	defer pf.mu.Unlock()
	out := map[string]work.Told{}
	for _, c := range fixes.All() {
		out[c.ID] = s.readersOf(pf, fixes, c)
	}
	return out
}

// readersOf is toldOf for one correction. Someone who read a post it corrects
// through another correction counts too. pf.mu must be held.
func (s *Server) readersOf(pf *projectForum, fixes work.Fixes, c work.Post) work.Told {
	var before []string
	for p := c; fixes.Corrects(p); {
		p, _ = fixes.Post(p.Corrects)
		before = append(before, p.ID)
	}
	var told work.Told
	for tab := range pf.marks {
		t := s.tabs.Get(tab)
		if t == nil || pf.wrote(tab, c) || !slices.ContainsFunc(before, func(id string) bool { return pf.saw(tab, id) }) {
			continue
		}
		if name := readerName(t.Record); pf.saw(tab, c.ID) {
			told.Told = append(told.Told, name)
		} else {
			told.Waiting = append(told.Waiting, name)
		}
	}
	slices.Sort(told.Told)
	slices.Sort(told.Waiting)
	return told
}

// readerName is what the forum calls a session that read a post.
func readerName(r store.TabRecord) string {
	name := sessionName(r)
	if t := sessionTitle(r); t != "" && t != name && !strings.HasPrefix(t, name+" ") {
		name += " " + t
	} else if strings.HasPrefix(t, name+" ") {
		name = t
	}
	return name
}

// whoIsTold says to the author of the correction c who had read what it
// corrects.
func (s *Server) whoIsTold(project string, c work.Post) string {
	pf, err := s.forumFor(project)
	if err != nil {
		return "a correction of " + c.Corrects
	}
	told := s.toldOf(pf)[c.ID]
	who := slices.Concat(told.Told, told.Waiting)
	if len(who) == 0 {
		return "a correction of " + c.Corrects + ", which no open session had read"
	}
	more := ""
	if len(who) > whoMost {
		who, more = who[:whoMost], fmt.Sprintf(" and %d more", len(who)-whoMost)
	}
	return "a correction of " + c.Corrects + ". Told with their next prompt, as they had read it: " + strings.Join(who, ", ") + more
}
