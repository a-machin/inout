package server

// This file is what the home page asks the server for that the tabs
// message doesn't carry: a project's main agent's now line and its last
// forum posts, and a tab's pull request to open in the browser. Both read
// files, so each runs in its own goroutine, never on the client's reader
// or under the tab lock.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/work"
)

// homePosts is how many of a project's latest forum posts the home page shows.
const homePosts = 3

// projectDetails answers a project-details message: the project's main
// agent's now line and its last homePosts forum posts, or with m.Tab set,
// that tab's own last homePosts posts (the project's, for its forum tab).
func (c *client) projectDetails(m protocol.Message) {
	if _, err := c.srv.project(m.Project); err != nil {
		c.fail(m.ID, err.Error())
		return
	}
	reply := protocol.Message{Type: protocol.TypeProjectDetails, ID: m.ID, Project: m.Project, Tab: m.Tab}
	if m.Tab != "" {
		tab := c.srv.tabs.Get(m.Tab)
		if tab == nil || tab.Record.ProjectID != m.Project {
			c.fail(m.ID, "no such tab in "+m.Project)
			return
		}
		key, forum := tab.Record.Key, tab.Record.Kind == "forum"
		// The forum tab writes nothing itself: it gives everyone's posts.
		reply.Posts = c.srv.lastPosts(m.Project, func(p work.Post) bool {
			return forum || p.From.Tab == m.Tab || key != "" && p.From.Key == key
		})
		c.send(reply)
		return
	}
	if tab := c.srv.tabs.Get(c.srv.mainOf(m.Project)); tab != nil {
		session := tab.Record.ClaudeSession
		if cl := tab.Record.Claude; cl != nil && cl.ID != "" {
			session = cl.ID
		}
		reply.Text = sessionNow(session)
	}
	reply.Posts = c.srv.lastPosts(m.Project, func(work.Post) bool { return true })
	c.send(reply)
}

// lastPosts is the last homePosts posts in project's forum that keep
// says to, newest last. A forum that won't read has none.
func (s *Server) lastPosts(project string, keep func(work.Post) bool) []protocol.ForumPost {
	pf, err := s.forumFor(project)
	if err != nil {
		return nil
	}
	posts, _ := pf.forum.Read("", "")
	var out []protocol.ForumPost
	for i := len(posts) - 1; i >= 0 && len(out) < homePosts; i-- {
		if keep(posts[i]) {
			out = append([]protocol.ForumPost{forumPostInfo(posts[i])}, out...)
		}
	}
	return out
}

// forumAllCap is the most posts a forum-all reply has.
var forumAllCap = 2000

// allForumPosts is every post in the forum of every project that isn't
// archived, newest first (for the same time, the later post), at most
// forumAllCap. A forum that won't read has none.
func (s *Server) allForumPosts() []protocol.ProjectPost {
	var out []protocol.ProjectPost
	for _, p := range s.projects() {
		if p.Archived {
			continue
		}
		pf, err := s.forumFor(p.ID)
		if err != nil {
			continue
		}
		posts, _ := pf.forum.Read("", "")
		for _, post := range posts {
			out = append(out, protocol.ProjectPost{Project: p.ID, Post: forumPostInfo(post)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Post, out[j].Post
		if a.At != b.At {
			return a.At > b.At
		}
		return postNumber(a.ID) > postNumber(b.ID)
	})
	if len(out) > forumAllCap {
		out = out[:forumAllCap]
	}
	return out
}

// postNumber is the number in a post id ("p12" is 12), 0 for none.
func postNumber(id string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(id, "p"))
	return n
}

// forumPostInfo is p as a window shows it.
func forumPostInfo(p work.Post) protocol.ForumPost {
	return protocol.ForumPost{ID: p.ID, At: p.At, From: p.From.Name(), Kind: p.Kind, Text: p.Text}
}

// openPR answers an open-pr message: it finds tab m.Tab's pull request
// (see findPR) and opens it in the browser, saying which in the window's
// strip, or why there is none.
func (c *client) openPR(m protocol.Message) {
	tab := c.srv.tabs.Get(c.srv.lookTab(m.Tab))
	if tab == nil {
		c.fail(m.ID, "no such tab")
		return
	}
	rec := tab.Record
	notes := ""
	if rec.NoteID != "" {
		notes = filepath.Join(c.srv.tabs.repoOf(rec), ".nvim", "fterm", "notes", rec.NoteID+".claude.json")
	}
	url := findPR(notes, rec.Cwd)
	if url == "" {
		c.fail(m.ID, "No pull request found for "+claude.OneLine(rec.Name)+".")
		return
	}
	if err := openURL(url); err != nil {
		c.fail(m.ID, "Couldn't open "+url+": "+err.Error())
		return
	}
	c.send(protocol.Message{Type: protocol.TypeInfo, ID: m.ID, Tab: rec.ID, Text: "Opened " + url})
}

// findPR is a tab's pull request, as the floatterm's overview found it:
// the first link in its Claude notes (notes, "" for none) that looks like
// a pull request, else their first link. With no link there it is the
// pull request gh finds for the branch checked out in cwd, "" for none.
func findPR(notes, cwd string) string {
	if url := prInNotes(notes); url != "" {
		return url
	}
	return ghPR(cwd)
}

// prLink is a GitHub pull request's address, and prWord "PR" as a word in
// a link's title ("PR #231 cloud/console").
var (
	prLink = regexp.MustCompile(`^https?://github\.com/[^/]+/[^/]+/pull/\d+`)
	prWord = regexp.MustCompile(`(^|\W)PR(\W|$)`)
)

// prInNotes is the link to open from the Claude notes at path: the first
// of its prs and then links that looks like a pull request, else the
// first of them, "" when it has none or won't read.
func prInNotes(path string) string {
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	type link struct{ URL, Title string }
	var notes struct{ PRs, Links []link }
	if json.Unmarshal(data, &notes) != nil {
		return ""
	}
	var links []link
	for _, l := range append(notes.PRs, notes.Links...) {
		l.URL = strings.TrimRight(strings.TrimSpace(l.URL), ".,;:!?)]>'\"`")
		if strings.HasPrefix(l.URL, "http://") || strings.HasPrefix(l.URL, "https://") {
			links = append(links, l)
		}
	}
	for _, l := range links {
		if prLink.MatchString(l.URL) || prWord.MatchString(l.Title) {
			return l.URL
		}
	}
	if len(links) > 0 {
		return links[0].URL
	}
	return ""
}

// ghWait is how long findPR waits for gh.
const ghWait = 10 * time.Second

// ghPR is the address of the pull request gh finds for the branch checked
// out in dir, "" when there is none or gh can't say. Swapped by tests.
var ghPR = func(dir string) string {
	if dir == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), ghWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "pr", "view", "--json", "url", "--jq", ".url")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// openWait is how long openURL waits for the opener to hand the address on.
const openWait = 10 * time.Second

// openURL opens url in the browser. Swapped by tests.
var openURL = func(url string) error {
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return errors.New("not a web address")
	}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	// Some xdg-open setups wait for the browser to close: one still going
	// after openWait has opened it, and is stopped so nothing waits on it.
	ctx, cancel := context.WithTimeout(context.Background(), openWait)
	defer cancel()
	err := exec.CommandContext(ctx, opener, url).Run()
	if ctx.Err() != nil {
		return nil
	}
	return err
}
