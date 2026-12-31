package server

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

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
	nameMax, lowNameMax    = 40, 24
	// readWrongMax and readNowMax are the most of each that forum_read gives with
	// a corrected post, and readMost the most corrections of it.
	readWrongMax, readNowMax, readMost = 60, 140, 3
)

// offerFor is how long a correction a hook has fetched isn't given to another.
// Two tools that end together run two hooks, and both would tell of it before
// either has said so. It's far longer than a hook takes; after it, one whose
// hook never printed is offered again.
const offerFor = 3 * time.Second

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
// reopened too, which was has more of. pf.mu must be held.
func (pf *projectForum) wrote(tab string, was []string, p work.Post) bool {
	if p.From.Tab == "" || tab == "" {
		return false
	}
	m := pf.marks[tab]
	return p.From.Tab == tab || slices.Contains(was, p.From.Tab) || m != nil && slices.Contains(m.Was, p.From.Tab)
}

// hadIDs is the ids tab had before it was reopened, which its own project's
// forum keeps. No forum's mu may be held.
func (s *Server) hadIDs(tab string) []string {
	t := s.tabs.Get(tab)
	if t == nil || t.Record.ProjectID == "" {
		return nil
	}
	pf, err := s.forumFor(t.Record.ProjectID)
	if err != nil {
		return nil
	}
	pf.mu.Lock()
	defer pf.mu.Unlock()
	if m := pf.marks[tab]; m != nil {
		return slices.Clone(m.Was)
	}
	return nil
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
	if fixes := work.FixesOf(posts); fixes.Corrects(posts[i]) && !fixes.Stands(posts[i]) {
		first := posts[i]
		for fixes.Corrects(first) {
			first, _ = fixes.Post(first.Corrects)
		}
		now := fixes.Standing(first.ID)
		return post, fmt.Errorf("%s no longer holds, as %s took its place: correct that one", id, now[len(now)-1].ID)
	}
	was := s.hadIDs(post.From.Tab)
	pf.mu.Lock()
	own := pf.wrote(post.From.Tab, was, posts[i])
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
// is being given now in giving, that it hasn't had. One that no longer holds
// isn't told: the one that took its place is, once, with the words tab read.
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
	was := s.hadIDs(tab)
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
		where := ""
		if project != t.Record.ProjectID {
			where = project // its posts' ids mean others in the tab's own
		}
		pf.mu.Lock()
		notes := s.toTell(pf, fixes, tab, was, now, where)
		notes = notes[:min(len(notes), toldAtOnce-len(out))]
		pf.offer(tab, notes, s.now())
		pf.mu.Unlock()
		for _, n := range notes {
			n.Project = project
			out = append(out, n)
		}
		if len(out) == toldAtOnce {
			break
		}
	}
	return out
}

// offer notes that tab is being told of notes now. pf.mu must be held.
func (pf *projectForum) offer(tab string, notes []correctedNote, now time.Time) {
	for k, at := range pf.offered {
		if now.Sub(at) >= offerFor {
			delete(pf.offered, k)
		}
	}
	for _, n := range notes {
		if pf.offered == nil {
			pf.offered = map[[2]string]time.Time{}
		}
		pf.offered[[2]string{tab, n.IDs[len(n.IDs)-1]}] = now
	}
}

// toTell is correctedFor in one forum: was is the ids tab had before, and where
// the forum's project when it isn't the tab's own. pf.mu must be held.
func (s *Server) toTell(pf *projectForum, fixes work.Fixes, tab string, was []string, giving []work.Post, where string) []correctedNote {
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
		if saw[c.ID] || pf.saw(tab, c.ID) || pf.wrote(tab, was, c) {
			continue
		}
		had := func(id string) bool { return saw[id] || pf.saw(tab, id) }
		from := c.Corrects
		if !had(from) { // it may have read only a correction that c replaces
			i := slices.IndexFunc(fixes.Replaces(c), func(p work.Post) bool { return had(p.ID) })
			if i < 0 {
				continue
			}
			from = fixes.Replaces(c)[i].ID
		}
		saw[c.ID] = true
		read, ok := skipped[from]
		if !ok {
			old, _ := fixes.Post(from)
			read = skip{post: old.ID, words: c.Wrong}
			if read.words == "" {
				read.words = old.Headline()
			}
		}
		read.ids = append(slices.Clone(read.ids), c.ID)
		if !fixes.Stands(c) {
			skipped[c.ID] = read
			continue
		}
		if at, ok := pf.offered[[2]string{tab, c.ID}]; ok && s.now().Sub(at) < offerFor {
			continue
		}
		out = append(out, correctedNote{IDs: read.ids, Text: s.correctedText(c, read.post, read.words, where)})
	}
	return out
}

// correctedText tells a session that read words in post was that c puts it
// right. where is the forum's project when it isn't the session's own.
func (s *Server) correctedText(c work.Post, was, words, where string) string {
	in, read, by := "", "forum_read id "+c.ID, c.From.Name()
	if where != "" {
		in, read = " in the forum of "+work.ShortOf(where, lowNameMax), read+" project "+where
	}
	most := nowMax
	if where != "" {
		most -= len(where) + lowNameMax // the forum's name takes its place
	}
	now := work.ShortOf(c.Text, max(most, lowMax))
	if strings.HasSuffix(now, "…") {
		now += " (the rest: " + read + ")"
	}
	return s.spend.Text(spend.Corrected,
		fmt.Sprintf("%s by %s%s said \"%s\". Now (%s): %s", was, work.ShortOf(by, nameMax), in, strings.TrimSuffix(work.ShortOf(words, wasMax), "."), c.ID, now),
		fmt.Sprintf("%s by %s%s, now %s: %s", was, work.ShortOf(by, lowNameMax), in, c.ID, work.ShortOf(c.Headline(), lowMax)))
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
		standing := fixes.Standing(id)
		for _, c := range standing[max(len(standing)-readMost, 0):] {
			ids = append(ids, c.ID)
			words := ""
			if c.Wrong != "" {
				words = fmt.Sprintf(" (it was wrong on %q)", work.ShortOf(c.Wrong, readWrongMax))
			}
			out = append(out, c.ID+words+": "+work.ShortOf(c.Headline(), readNowMax))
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
	for _, p := range fixes.Replaces(c) {
		before = append(before, p.ID)
	}
	stands := fixes.Stands(c)
	var told work.Told
	for tab := range pf.marks {
		t := s.tabs.Get(tab)
		if t == nil || pf.wrote(tab, nil, c) || !slices.ContainsFunc(before, func(id string) bool { return pf.saw(tab, id) }) {
			continue
		}
		switch name := readerName(t.Record); {
		case pf.saw(tab, c.ID):
			told.Told = append(told.Told, name)
		case !stands: // they're told of the one that took its place
		case t.Record.Kind == agentKind:
			told.Never = append(told.Never, name)
		default:
			told.Waiting = append(told.Waiting, name)
		}
	}
	slices.Sort(told.Never)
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
	says := "a correction of " + c.Corrects
	names := func(who []string) string {
		more := ""
		if len(who) > whoMost {
			who, more = who[:whoMost], fmt.Sprintf(" and %d more", len(who)-whoMost)
		}
		return strings.Join(who, ", ") + more
	}
	who := slices.Concat(told.Told, told.Waiting)
	if len(who)+len(told.Never) == 0 {
		return says + ", which no open session had read"
	}
	if len(who) > 0 {
		says += ". Told with their next prompt or tool, as they had read it: " + names(who)
	}
	if len(told.Never) > 0 {
		says += ". Read it too, but their agent can't be told by InOut: " + names(told.Never)
	}
	return says
}
