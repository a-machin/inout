package server

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// inoutFrom is who InOut's own forum posts come from.
var inoutFrom = work.From{Key: "InOut"}

// wakeLine is the most characters of a post's first line a wake prompt
// carries, "..." included.
const wakeLine = 100

// projectForum is one project's forum as the server holds it: the forum,
// opened once so its lock covers every post to the project, and which posts
// each tab has been given (delivered) or woken for, kept in delivered.json
// in the project's folder so a restart gives no post twice.
type projectForum struct {
	forum *work.Forum
	path  string // delivered.json

	mu    sync.Mutex // guards marks; held while a post's sessions are woken
	marks map[string]*tabMarks
}

// tabMarks is the posts one tab has been given, by id.
type tabMarks struct {
	Delivered []string `json:"delivered,omitempty"`
	Woken     []string `json:"woken,omitempty"`
}

// forumFor is project's forum, opened the first time it is asked for.
func (s *Server) forumFor(project string) (*projectForum, error) {
	if project == "" {
		return nil, fmt.Errorf("no project given")
	}
	s.forumMu.Lock()
	defer s.forumMu.Unlock()
	if pf := s.forums[project]; pf != nil {
		return pf, nil
	}
	dir := paths.ProjectDir(project)
	f, err := work.OpenForum(dir)
	if err != nil {
		return nil, err
	}
	pf := &projectForum{forum: f, path: filepath.Join(dir, "delivered.json"), marks: map[string]*tabMarks{}}
	data, err := os.ReadFile(pf.path)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &pf.marks); err != nil {
			log.Printf("server: %s can't be read, so posts may be given again: %v", pf.path, err)
			pf.marks = map[string]*tabMarks{}
		}
	case !os.IsNotExist(err):
		return nil, err
	}
	s.forums[project] = pf
	return pf, nil
}

// postToForum appends p to project's forum and then wakes each stopped
// session it names (see wake). It returns the post as written, with its id.
func (s *Server) postToForum(project string, p work.Post) (work.Post, error) {
	pf, err := s.forumFor(project)
	if err != nil {
		return work.Post{}, err
	}
	posted, err := pf.forum.Post(p, s.clock())
	if err != nil {
		return work.Post{}, err
	}
	s.wake(project, posted)
	return posted, nil
}

// wake types a prompt into each session in project that p names and that
// mayWake allows, and posts "woke <key>" for each. A session it doesn't
// wake gets p through the hook (pendingPosts).
func (s *Server) wake(project string, p work.Post) {
	pf, err := s.forumFor(project)
	if err != nil {
		log.Printf("server: can't wake anyone for %s in %s: %v", p.ID, project, err)
		return
	}
	records := projectRecords(s.tabs.List(), project)
	pf.mu.Lock()
	defer pf.mu.Unlock()
	for _, r := range records {
		if r.Key == "" || !work.Names(p.Affects, r.Key, newestOnWorkstream(records, r.Key)) {
			continue
		}
		// A session the hook has already given p counts as woken for it.
		given := pf.has(r.ID, p.ID, true) || pf.has(r.ID, p.ID, false)
		if mayWake(r, p, project, s.shownInWindow(r.ID), given) != nil {
			continue
		}
		if !s.typeInto(r.ID, wakeText(p), true) {
			continue
		}
		pf.mark(r.ID, p.ID, true)
		if _, err := pf.forum.Post(work.Post{From: inoutFrom, Kind: "note", Text: "woke " + r.Key}, s.clock()); err != nil {
			log.Printf("server: woke %s for %s but couldn't say so in the forum: %v", r.Key, p.ID, err)
		}
	}
}

// pendingPosts is the posts in tab's project that name it, or all, and
// haven't been given to it yet, oldest first. They are marked as given.
// Its own posts are never its to be given.
func (s *Server) pendingPosts(tab string) []work.Post {
	t := s.tabs.Get(tab)
	if t == nil || t.Record.ProjectID == "" {
		return nil
	}
	rec := t.Record
	pf, err := s.forumFor(rec.ProjectID)
	if err != nil {
		log.Printf("server: can't read the forum for tab %s: %v", tab, err)
		return nil
	}
	posts, err := pf.forum.Read("", "")
	if err != nil {
		log.Printf("server: can't read the forum for tab %s: %v", tab, err)
		return nil
	}
	newest := newestOnWorkstream(projectRecords(s.tabs.List(), rec.ProjectID), rec.Key)
	pf.mu.Lock()
	defer pf.mu.Unlock()
	var out []work.Post
	for _, p := range posts {
		if p.From.Tab == tab || pf.has(tab, p.ID, false) {
			continue
		}
		if slices.Contains(p.Affects, "all") || (rec.Key != "" && work.Names(p.Affects, rec.Key, newest)) {
			out = append(out, p)
		}
	}
	if len(out) > 0 {
		m := pf.marksOf(tab)
		for _, p := range out {
			m.Delivered = append(m.Delivered, p.ID)
		}
		pf.save()
	}
	return out
}

// has is whether tab was woken for post (woken) or given it at all. pf.mu
// must be held.
func (pf *projectForum) has(tab, post string, woken bool) bool {
	m := pf.marks[tab]
	if m == nil {
		return false
	}
	if woken {
		return slices.Contains(m.Woken, post)
	}
	return slices.Contains(m.Delivered, post)
}

// mark records that tab was given post, and woken for it when woken: the
// prompt that woke it says where to read the post, so the hook needn't give
// it again. pf.mu must be held.
func (pf *projectForum) mark(tab, post string, woken bool) {
	m := pf.marksOf(tab)
	if !slices.Contains(m.Delivered, post) {
		m.Delivered = append(m.Delivered, post)
	}
	if woken && !slices.Contains(m.Woken, post) {
		m.Woken = append(m.Woken, post)
	}
	pf.save()
}

// marksOf is tab's marks, made if it has none. pf.mu must be held.
func (pf *projectForum) marksOf(tab string) *tabMarks {
	m := pf.marks[tab]
	if m == nil {
		m = &tabMarks{}
		pf.marks[tab] = m
	}
	return m
}

// save writes the marks to delivered.json. pf.mu must be held. A save that
// fails is logged: the marks still hold until the server restarts.
func (pf *projectForum) save() {
	data, err := json.Marshal(pf.marks)
	if err == nil {
		err = store.WriteFile(pf.path, data)
	}
	if err != nil {
		log.Printf("server: can't save %s: %v", pf.path, err)
	}
}

// wakeText is the prompt typed into a session to wake it for p: who wrote
// it, its kind and first line, and how to read the rest.
func wakeText(p work.Post) string {
	from := strings.TrimSpace(p.From.Key + " " + p.From.Title)
	if from == "" {
		from = "someone"
	}
	first, _, _ := strings.Cut(strings.TrimSpace(p.Text), "\n")
	first = strings.TrimRight(strings.TrimSpace(first), ".")
	end := "."
	if r := []rune(first); len(r) > wakeLine {
		first, end = strings.TrimSpace(string(r[:wakeLine-3])), "..."
	} else if strings.HasSuffix(first, "?") || strings.HasSuffix(first, "!") {
		end = ""
	}
	return fmt.Sprintf("New forum post for you from %s, %s: %s%s Read it with forum_read %s and carry on.", from, p.Kind, first, end, p.ID)
}

// projectRecords is the records of the tabs in project.
func projectRecords(tabs []*Tab, project string) []store.TabRecord {
	var out []store.TabRecord
	for _, tab := range tabs {
		if tab.Record.ProjectID == project {
			out = append(out, tab.Record)
		}
	}
	return out
}

// newestOnWorkstream is whether key, a session such as "1B2", is the newest
// open session on its workstream ("1B") among records: no other has the
// same workstream and a higher number. A key that isn't a session is
// never newest.
func newestOnWorkstream(records []store.TabRecord, key string) bool {
	ws, n, ok := splitSession(key)
	if !ok {
		return false
	}
	for _, r := range records {
		if ows, on, ok := splitSession(r.Key); ok && ows == ws && on > n {
			return false
		}
	}
	return true
}

// splitSession splits a session key such as "1B2" into its workstream
// ("1B") and number (2). ok is false for a key not ending in digits after
// a workstream that ends in a letter.
func splitSession(key string) (string, int, bool) {
	i := len(key)
	for i > 0 && key[i-1] >= '0' && key[i-1] <= '9' {
		i--
	}
	if i == 0 || i == len(key) {
		return "", 0, false
	}
	n, err := strconv.Atoi(key[i:])
	if err != nil {
		return "", 0, false
	}
	return key[:i], n, true
}

// shownInWindow is whether any window shows tab id, or a float over it.
func (s *Server) shownInWindow(id string) bool {
	for _, c := range s.windows() {
		c.mu.Lock()
		shown := make([]string, 0, len(c.views))
		for v := range c.views {
			shown = append(shown, v)
		}
		c.mu.Unlock()
		for _, v := range shown {
			if s.lookTab(v) == id {
				return true
			}
		}
	}
	return false
}
