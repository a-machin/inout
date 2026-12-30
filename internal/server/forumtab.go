package server

import (
	"errors"
	"log"
	"os"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/theme"
)

// A project's forum tab is where A reads the project's forum and posts to
// it: a tab of kind "forum" running `inout forum <project id>`, pinned first
// in its project's bar. There is at most one per project. The server opens
// it on the project's first post and as a planned project's main agent
// starts; A closing it is allowed, and the window's forum key opens it
// again. Its posts come from A (see forumPoster).

// forumTabName is a forum tab's name in the bar.
const forumTabName = "Forum"

// errNoForumAtTop is the window's forum key at the top level.
var errNoForumAtTop = errors.New("The top level has no forum")

// forumArgv is the program a forum tab of project runs: this build's
// `inout forum <project>`, which is INOUT_BIN when set.
func forumArgv(project string) []string {
	return []string{inoutBin(), "forum", project}
}

// inoutBin is this build's program, which is INOUT_BIN when set, for the
// forum and board tabs to run.
func inoutBin() string {
	bin := os.Getenv("INOUT_BIN")
	if bin == "" {
		var err error
		if bin, err = os.Executable(); err != nil {
			bin = "inout"
		}
	}
	return bin
}

// asForum is rec, a forum tab's record, running this build's forum program
// with the theme's colours in its environment, as a plugin panel gets
// them. Restore uses it too, so a forum tab comes back as the forum.
func asForum(rec store.TabRecord) store.TabRecord {
	rec.Kind = "forum"
	rec.Argv = forumArgv(rec.ProjectID)
	rec.Env = theme.Env(theme.Current())
	rec.Name, rec.Renamed = forumTabName, true
	rec.MovesItself = true
	return rec
}

// OpenForum starts project's forum tab, in the project's folder, at its
// root with no parent, opened by nobody, so no session may type into or
// close it. The caller makes sure there isn't one already (forumOf).
func (ts *Tabs) OpenForum(project string) (*Tab, error) {
	rec := asForum(store.TabRecord{ID: newID(), ProjectID: project, Cwd: usableDir(paths.ProjectDir(project))})
	return ts.add(rec, "", false)
}

// forumOf is the id of project's forum tab, open or waiting to be brought
// back, or "" when it has none.
func (ts *Tabs) forumOf(project string) string {
	return ts.tabOfKind("forum", project)
}

// tabOfKind is the id of project's tab of kind (a forum or board tab), open
// or waiting to be brought back, or "" when it has none.
func (ts *Tabs) tabOfKind(kind, project string) string {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for id, e := range ts.tabs {
		if r := e.tab.Record; r.Kind == kind && r.ProjectID == project && !e.hungUp {
			return id
		}
	}
	for id, r := range ts.pending {
		if r.Kind == kind && r.ProjectID == project {
			return id
		}
	}
	return ""
}

// ensureForumTab is the id of project's forum tab, opened when it has none.
// Asks for one project are taken one at a time, so two never open two.
func (s *Server) ensureForumTab(project string) (string, error) {
	if project == "" {
		return "", errNoForumAtTop
	}
	s.forumTabMu.Lock()
	defer s.forumTabMu.Unlock()
	if id := s.tabs.forumOf(project); id != "" {
		return id, nil
	}
	tab, err := s.tabs.OpenForum(project)
	if err != nil {
		return "", err
	}
	if s.tabs.inArchived(project) {
		s.tabs.Close(tab.Record.ID) // archived while it started, so nothing else closes it
		return "", errArchivedMeanwhile
	}
	return tab.Record.ID, nil
}

// openForumFor opens project's forum tab when it has none, for the server's
// own reasons (a first post, a main agent starting). One that can't be
// opened is logged and noted, so the project's next post tries again
// (forumTabFailedFor).
func (s *Server) openForumFor(project string) {
	_, err := s.ensureForumTab(project)
	s.forumTabMu.Lock()
	defer s.forumTabMu.Unlock()
	if err != nil {
		log.Printf("server: can't open the forum tab of project %s, so its next post tries again: %v", project, err)
		s.forumTabFailed[project] = true
		return
	}
	delete(s.forumTabFailed, project)
}

// forumTabFailedFor is whether openForumFor couldn't open project's forum
// tab when it last tried.
func (s *Server) forumTabFailedFor(project string) bool {
	s.forumTabMu.Lock()
	defer s.forumTabMu.Unlock()
	return s.forumTabFailed[project]
}

// forumGoTo is a post the user went to in the window, and when.
type forumGoTo struct {
	post string
	at   time.Time
}

// forumAtFor is how long its forum's tab has to take it.
const forumAtFor = 30 * time.Second

// forumAt has project's forum tab open post when it next asks.
func (s *Server) forumAt(project, post string) {
	s.forumTabMu.Lock()
	defer s.forumTabMu.Unlock()
	s.forumGoTo[project] = forumGoTo{post, s.clock()}
}

// takeForumAt is the post project's forum tab is to open, "" for none. It's
// given once.
func (s *Server) takeForumAt(project string) string {
	s.forumTabMu.Lock()
	defer s.forumTabMu.Unlock()
	to := s.forumGoTo[project]
	delete(s.forumGoTo, project)
	if s.clock().Sub(to.at) > forumAtFor {
		return ""
	}
	return to.post
}

// goToForum moves window c to the forum tab of the project m names, opening
// it when it isn't open, or only opens it with m's Stay. The top level and an
// archived project have none.
func (c *client) goToForum(m protocol.Message) {
	if m.Project == "" {
		c.fail(m.ID, errNoForumAtTop.Error())
		return
	}
	p, err := c.srv.project(m.Project)
	switch {
	case err != nil:
		c.fail(m.ID, err.Error())
		return
	case p.Archived:
		c.fail(m.ID, p.Name+" is archived, so its forum can't be opened")
		return
	}
	tab, err := c.srv.ensureForumTab(m.Project)
	if err != nil {
		c.fail(m.ID, "The forum couldn't be opened: "+err.Error())
		return
	}
	// Going to the forum counts as having seen its posts. A window that stays
	// where it is says so itself once it shows it.
	if !m.Stay {
		if err := c.srv.markForumSeen(m.Project); err != nil {
			log.Printf("server: can't mark the forum of %q seen: %v", m.Project, err)
		}
	}
	c.goToOrStay(m, tab)
}
