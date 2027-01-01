package server

// This file keeps the harness tab: the Claude A talks to about everything,
// at the top of the top level, in the harness role, working in its own
// folder. When A comes back to it after it has sat idle for a while, its
// Claude is ended and a fresh one started in the same tab, which reads the
// memory the last one left.

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

// harnessPrompt is the first prompt of every Claude the harness tab starts, but
// for those started while token use is low: their role says to read it first too.
const harnessPrompt = "Read memory.md in this folder, then wait for the user."

// ensureHarness is the harness tab's id, opening it at the top of the top
// level when there isn't one. A harness brought back from tabs.json (or
// still being brought back) is the harness: no second one is opened. It
// gives "" when the harness couldn't be opened, which is logged, unless
// there's no Claude to open it on: then nothing is tried, and noHarness
// says so.
func (s *Server) ensureHarness() string {
	s.harnessOpen.Lock()
	defer s.harnessOpen.Unlock()
	return s.ensureHarnessLocked()
}

// ensureHarnessLocked is ensureHarness with s.harnessOpen held.
func (s *Server) ensureHarnessLocked() string {
	if id := s.tabs.harnessID(); id != "" {
		return id
	}
	if s.tabs.plainClaude() != nil {
		return ""
	}
	dir, err := s.harnessFolder()
	if err != nil {
		log.Printf("server: couldn't make the harness's folder: %v", err)
		return ""
	}
	role, err := roles.Load(paths.Roles(), roles.Harness)
	if err != nil {
		log.Printf("server: couldn't read the harness's role: %s", roleWhy(roles.Harness, err))
		return ""
	}
	name := role.Label
	if name == "" {
		name = "Harness"
	}
	rec, err := s.tabs.newRecord("claude", dir, name, "", nil)
	if err != nil {
		log.Printf("server: couldn't open the harness: %v", err)
		return ""
	}
	// Only here does a tab get the harness's role: it may read every tab.
	if err := startOnClaude(&rec, s.tabs.claudeChoice(role), role, nil, s.firstMessage(harnessPrompt)); err != nil {
		log.Printf("server: couldn't open the harness: %v", err)
		return ""
	}
	rec.Placed = placedBy("") // as the user's settings have it
	tab, err := s.tabs.add(rec, "", false)
	if err != nil {
		log.Printf("server: couldn't open the harness: %v", err)
		return ""
	}
	s.tabs.Move(tab.Record.ID, 0)
	s.harnessMu.Lock()
	s.harnessStarted = s.clock()
	s.harnessMu.Unlock()
	return tab.Record.ID
}

// openHarness is told window is opening the harness (its float) at now,
// and gives the harness tab's id. A harness that isn't open is opened. One
// idle for longer than harness.freshAfterMinutes has its Claude ended and a
// fresh one started in the same tab. A window that shows it now counts as
// A being with it, so it is never started fresh while it is in view, nor while
// it has something A typed and didn't send.
func (s *Server) openHarness(window string, now time.Time) string {
	s.harnessOpen.Lock()
	defer s.harnessOpen.Unlock()
	id := s.tabs.harnessID()
	tab := s.tabs.Get(id)
	if tab == nil {
		if id != "" {
			s.tabs.onScreen(id)
			return id // still being brought back
		}
		return s.ensureHarnessLocked()
	}
	if window != "" {
		s.tabs.SetLastUser(id, window)
	}
	idle := now.Sub(s.harnessIdleSince(tab.Record))
	fresh := time.Duration(s.tabs.cfg().Harness.FreshAfterMinutes) * time.Minute
	if !s.shownInWindow(id) && !harnessBusy(tab.Record) && !s.wakeFactsOf(id).Draft && idle >= fresh && s.tabs.plainClaude() == nil {
		if err := s.freshHarness(id); err != nil {
			log.Printf("server: couldn't start the harness fresh: %v", err)
		}
	}
	s.harnessMu.Lock()
	s.harnessShown = now // the window shows it from now
	s.harnessMu.Unlock()
	return id
}

// harnessIdleSince is when the harness was last active: its Claude's last
// change of state or turn, this server starting its Claude, or a window
// last showing it, whichever is later.
func (s *Server) harnessIdleSince(r store.TabRecord) time.Time {
	s.harnessMu.Lock()
	last := later(s.harnessStarted, s.harnessShown)
	s.harnessMu.Unlock()
	if c := r.Claude; c != nil {
		last = later(last, later(c.Since, c.Turn))
	}
	return last
}

// harnessBusy is whether the harness's Claude is in the middle of
// something: working, waiting on A, or stopped part way, by an error or by A.
// None is idle, however long ago it started.
func harnessBusy(r store.TabRecord) bool {
	switch claudeState(r) {
	case claude.Working, claude.NeedsYou, claude.Error, claude.Paused:
		return true
	}
	return r.Claude != nil && (r.Claude.InChat() != "" || r.Claude.Pending != "")
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// harnessLeft is told the tabs a window has stopped showing, base being the
// one under them: a window showing the harness is A being with it, so the
// time it stopped is activity.
func (s *Server) harnessLeft(ids []string, base string) {
	id := s.tabs.harnessID()
	if id == "" {
		return
	}
	for _, v := range ids {
		if v == id || s.onTab(v, base) == id {
			s.harnessMu.Lock()
			s.harnessShown = s.clock()
			s.harnessMu.Unlock()
			return
		}
	}
}

// freshHarness ends the harness tab's Claude and starts a new session of
// the harness role in the same tab, in the harness's folder, with
// harnessPrompt. The role is read before the tab's lock is taken: reading
// it can mean asking claude for its plugins.
func (s *Server) freshHarness(id string) error {
	dir, err := s.harnessFolder()
	if err != nil {
		return err
	}
	role, err := roles.Load(paths.Roles(), roles.Harness)
	if err != nil {
		return err
	}
	// Made here, as finding a role's plugins can take seconds.
	var fresh store.TabRecord
	if old := s.tabs.Get(id); old != nil {
		fresh.Name, fresh.Renamed = old.Record.Name, old.Record.Renamed
	}
	if err := startOnClaude(&fresh, s.tabs.claudeChoice(role), role, nil, s.firstMessage(harnessPrompt)); err != nil {
		return err
	}
	err = s.tabs.Renew(id, func(r store.TabRecord) store.TabRecord {
		r.Kind, r.Role, r.Cwd = "claude", roles.Harness, dir
		r.Agent, r.ClaudeArgs = fresh.Agent, fresh.ClaudeArgs
		r.Modes = store.Modes{}
		r.ClaudeSession, r.Resume, r.Claude = fresh.ClaudeSession, "", nil
		r.Argv = fresh.Argv
		return r
	})
	if err != nil {
		return err
	}
	s.harnessMu.Lock()
	s.harnessStarted = s.clock()
	s.harnessMu.Unlock()
	return nil
}

// harnessFolder makes the harness's folder, with an empty memory.md when it
// has none, tidies the memory.md that is there, and gives its path.
func (s *Server) harnessFolder() (string, error) {
	dir := paths.Harness()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.OpenFile(filepath.Join(dir, "memory.md"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	switch {
	case errors.Is(err, os.ErrExist):
		if err := tidyMemoryIn(dir, s.clock(), s.projectOver); err != nil {
			log.Printf("server: couldn't tidy the harness's memory: %v", err)
		}
		return dir, nil
	case err != nil:
		return "", err
	}
	return dir, f.Close()
}

// startMain is the tab id of project's harness, which it starts when there is
// none: A has gone to its row or pressed its key. The last one is reopened as
// the tab history does it, in its conversation. One with no conversation to go
// back to is started afresh in the role and folder it had, and a project that
// never had one gets a standing project's, or a repo's when it's a repo's home.
// on is the tab the window is on.
func (s *Server) startMain(project, on string) (string, error) {
	return s.startMainFor(project, on, "")
}

// startMainFor is startMain as the doing of the agent in tab by, "" for the
// user.
func (s *Server) startMainFor(project, on, by string) (string, error) {
	s.mainMu.Lock()
	defer s.mainMu.Unlock()
	if id := s.tabs.mainID(project); id != "" {
		return id, nil
	}
	if s.work == nil {
		return "", errors.New("the projects couldn't be read")
	}
	p, ok := s.work.Get(project)
	switch {
	case !ok:
		return "", errors.New("that project has gone")
	case p.Archived:
		return "", fmt.Errorf("%s is archived: restore it first", p.Name)
	}
	e, _ := s.standingEntry(p.Name)
	if p.Home != "" && (e.Cwd == "" || !isFolder(e.Cwd)) {
		e.Cwd = p.Home // a repo's main agent is in the repo
	}
	for _, c := range s.tabs.ClosedTabs() {
		if c.Record.ProjectID != project || c.Record.Key != "main" {
			continue
		}
		if p.Home != "" && c.Record.Role != mainRole(e.Role, p.Home) {
			break // the project's own, from before it was the repo's home say: the repo's starts
		}
		// A repo's agent whose folder has gone would resume in A's home folder.
		if session := resumes(c.Record); session != "" && (p.Home == "" || isFolder(c.Record.Cwd)) {
			if tab := s.tabs.inSession(session); tab != nil {
				// Reopen would give that tab, which isn't the harness.
				return "", fmt.Errorf("its conversation is open in %s: close that first", claude.OneLine(tab.Record.Name))
			}
			s.tidyRepoMemory(p)
			got, err := s.tabs.reopen(c.Record.ID, 0, on, false, whereItWas, by)
			if err == nil {
				s.reopened(got)
				id := got.Tab.Record.ID
				if got.Existing {
					return "", fmt.Errorf("its conversation is open in %s: close that first", claude.OneLine(got.Tab.Record.Name))
				}
				return id, s.work.SetMain(project, id)
			}
			if errors.As(err, new(noClaude)) {
				return "", err // nor could a fresh one
			}
			log.Printf("server: couldn't reopen %s's harness, so it starts afresh: %v", p.Name, err)
		}
		if c.Record.Role != "" {
			e.Role = c.Record.Role
		}
		if isFolder(c.Record.Cwd) {
			e.Cwd = c.Record.Cwd
		}
		break
	}
	return s.ensureMainLocked(p, e, by)
}

// mainID is the id of project's main agent (the tab with the key "main"),
// whether listed, waiting to be brought back, or held aside, or "" when
// there is none.
func (ts *Tabs) mainID(project string) string {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	is := func(r store.TabRecord) bool {
		return r.ProjectID == project && r.Key == "main" && r.InBar()
	}
	for id, e := range ts.tabs {
		if is(e.tab.Record) {
			return id
		}
	}
	for _, m := range []map[string]store.TabRecord{ts.pending, ts.heldAside} {
		for id, r := range m {
			if is(r) {
				return id
			}
		}
	}
	return ""
}

// harnessID is the harness tab's id (listed, waiting to be brought back,
// or held aside), or "" when there is none.
func (ts *Tabs) harnessID() string {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	is := func(r store.TabRecord) bool { return r.Role == roles.Harness && r.InBar() }
	for id, e := range ts.tabs {
		if is(e.tab.Record) {
			return id
		}
	}
	for _, m := range []map[string]store.TabRecord{ts.pending, ts.heldAside} {
		for id, r := range m {
			if is(r) {
				return id
			}
		}
	}
	return ""
}
