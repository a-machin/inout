package server

import (
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// tabSeen is what noteActivity last saw of a tab: the project it was in
// and its Claude's state ("" for a tab with no Claude).
type tabSeen struct {
	project string
	state   claude.State
}

func seenOf(r store.TabRecord) tabSeen {
	ts := tabSeen{project: r.ProjectID}
	if r.Claude != nil {
		ts.state = r.Claude.State
	}
	return ts
}

// now is the server's clock, read under s.mu so a test may change it with
// setClock while the events are read.
func (s *Server) now() time.Time {
	s.mu.Lock()
	clock := s.clock
	s.mu.Unlock()
	return clock()
}

// setClock has the server's clock be f from now on.
func (s *Server) setClock(f func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock = f
}

// seedSeen takes every tab there now, and every one Start has still to
// bring back, as already seen, so the tabs a start brings back aren't
// counted as activity, nor as sessions waking.
func (s *Server) seedSeen() {
	records := s.tabs.allRecords()
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	if s.lastSeen == nil {
		s.lastSeen = map[string]tabSeen{}
	}
	for _, r := range records {
		s.lastSeen[r.ID] = seenOf(r)
	}
}

// noteActivity keeps each project's activity clock from what happens to
// its tabs. A tab opening, closing, moving between projects or its Claude
// changing state is activity in the project it was in and the one it is
// in. A session that starts working or needing A brings its archived
// project back. Output isn't noted here, and a change to anything else (a
// title, say) isn't activity.
func (s *Server) noteActivity(e Event) {
	if e.Kind == EventOutput || s.work == nil {
		return
	}
	var now tabSeen
	here := false
	if e.Kind != EventRemoved {
		if tab := s.tabs.Get(e.Tab); tab != nil {
			now, here = seenOf(tab.Record), true
		}
	}
	s.seenMu.Lock()
	was, seen := s.lastSeen[e.Tab]
	if here {
		if s.lastSeen == nil {
			s.lastSeen = map[string]tabSeen{}
		}
		s.lastSeen[e.Tab] = now
	} else {
		delete(s.lastSeen, e.Tab)
	}
	s.seenMu.Unlock()
	if seen == here && was == now {
		return
	}
	at := s.now()
	for _, project := range []string{was.project, now.project} {
		if project != "" {
			// A project that has gone has no clock to keep.
			_ = s.work.Touch(project, at)
		}
	}
	if here && now.project != "" && (now.state == claude.Working || now.state == claude.NeedsYou) {
		if err := s.restoreProject(now.project); err != nil {
			log.Printf("server: can't bring back %s for tab %s: %v", now.project, e.Tab, err)
		}
	}
}

// restoreProject brings archived project id back into the windows' lists,
// active now. One that isn't archived is left as it is.
func (s *Server) restoreProject(id string) error {
	p, err := s.project(id)
	if err != nil {
		return err
	}
	if !p.Archived {
		return nil
	}
	if err := s.work.RestoreAt(id, s.now()); err != nil {
		return err
	}
	s.resendTabs()
	return nil
}

// isStanding is whether p is one of the standing projects InOut keeps,
// known by name, ignoring case and spaces at either end.
func (s *Server) isStanding(p work.Project) bool {
	for _, sp := range s.tabs.cfg().StandingProjects {
		if strings.EqualFold(strings.TrimSpace(sp.Name), strings.TrimSpace(p.Name)) {
			return true
		}
	}
	return false
}

// projectRestoreCall is the harness's project-restore: it brings archived
// project {project} back.
func (s *Server) projectRestoreCall(caller string, raw json.RawMessage) (any, error) {
	if _, err := s.harnessCaller("project-restore", caller, "restore a project"); err != nil {
		return nil, err
	}
	var a struct {
		Project string `json:"project"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	if a.Project == "" {
		return nil, errors.New("project-restore needs a project")
	}
	if err := s.restoreProject(a.Project); err != nil {
		return nil, err
	}
	return "restored " + a.Project, nil
}

// allRecords is the record of every tab: those listed, those Start hasn't
// reached yet and those held aside.
func (ts *Tabs) allRecords() []store.TabRecord {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	var out []store.TabRecord
	for _, e := range ts.tabs {
		out = append(out, e.tab.Record)
	}
	for _, m := range []map[string]store.TabRecord{ts.pending, ts.heldAside} {
		for _, r := range m {
			out = append(out, r)
		}
	}
	return out
}
