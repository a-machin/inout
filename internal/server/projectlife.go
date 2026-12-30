package server

import (
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	weekly "github.com/AaronMachin/inout/internal/improve/run"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// tabSeen is what noteActivity last saw of a tab: the project it was in
// and its agent's state ("" for a tab with none, or not known).
type tabSeen struct {
	project string
	state   claude.State
	own     bool // it's one of the project's own (projectsOwn)
}

// projectsOwn is whether r is a tab that belongs to its project and to no
// session: its forum, board or notes, or a shell or plugin's tab of its float.
func projectsOwn(r store.TabRecord) bool { return ownKind(r) || r.FloatShell || r.SpaceTab() }

// seenOf is r as noteActivity sees it. A tab's float has its tab's project.
func (s *Server) seenOf(r store.TabRecord) tabSeen {
	if r.FloatOf != "" {
		owner, _ := s.tabs.listedRecord(r.FloatOf)
		r.ProjectID = owner.ProjectID
	}
	ts := tabSeen{project: r.ProjectID, own: projectsOwn(r)}
	// What was said before a restart is no activity.
	if c := doing(r); c != nil && (r.Said == nil || !r.Said.Replayed) {
		ts.state = c.State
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
	seen := map[string]tabSeen{}
	for _, r := range s.tabs.allRecords() {
		seen[r.ID] = s.seenOf(r)
	}
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	if s.lastSeen == nil {
		s.lastSeen = map[string]tabSeen{}
	}
	for id, seen := range seen {
		s.lastSeen[id] = seen
	}
}

// noteActivity keeps each project's activity clock from what happens to
// its tabs. A tab opening, closing, moving between projects or its Claude
// changing state is activity in the project it was in and the one it is
// in, unless that project is archived. A session that starts working or
// needing A, or a tab opened in it, brings its archived project back,
// unless that tab is being closed with the project. The project's own tabs
// (projectsOwn) don't as they open: an archived project has none, so one was
// on its way as the project was archived, and what opened it closes it.
// Output isn't noted here, and a change to anything else (a title, say)
// isn't activity.
func (s *Server) noteActivity(e Event) {
	if e.Kind == EventOutput || s.work == nil {
		return
	}
	var now tabSeen
	here := false
	if e.Kind == EventRemoved {
		s.closingMu.Lock()
		delete(s.closing, e.Tab)
		s.closingMu.Unlock()
	} else {
		// One closed while it was coming back is on its way out, though its
		// program may start first.
		if r, ok := s.tabs.listedRecord(e.Tab); ok && !r.Closing {
			now, here = s.seenOf(r), true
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
		if project == "" {
			continue
		}
		// An archived project's clock stands still: closing its tabs
		// isn't activity. A project that has gone has no clock to keep.
		if p, ok := s.work.Get(project); ok && !p.Archived {
			_ = s.work.Touch(project, at)
		}
	}
	// One being closed with its project brings nothing back, whatever it
	// still does.
	if !here || now.project == "" || s.isClosing(e.Tab) {
		return
	}
	// A session starting work or needing A, or a tab opened in it, brings an
	// archived project back.
	opened := e.Kind == EventAdded && !seen && !now.own
	if opened || now.state == claude.Working || now.state == claude.NeedsYou {
		if err := s.bringBackProject(now.project); err != nil {
			log.Printf("server: can't bring back %s for tab %s: %v", now.project, e.Tab, err)
		}
		return
	}
	if was.project != now.project {
		// No tab can be moved into an archived project, but one may archive
		// itself as a move into it is made.
		s.bringBackKept(now.project)
	}
}

// restoreProject brings archived project id back into the windows' lists,
// active now. One that isn't archived is left as it is. It is refused while
// another project has its name. Every way of asking for a project back goes
// through here.
func (s *Server) restoreProject(id string) error { return s.restoreWith(id, s.work.RestoreAt) }

// bringBackProject is restoreProject for what a session does, with no one to
// refuse: a project whose name is in use comes back with a number after it,
// rather than hide a session that is waiting on A.
func (s *Server) bringBackProject(id string) error { return s.restoreWith(id, s.work.RestoreRenamed) }

func (s *Server) restoreWith(id string, restore func(id string, now time.Time) error) error {
	p, err := s.project(id)
	if err != nil {
		return err
	}
	if !p.Archived {
		return nil
	}
	if err := restore(id, s.now()); err != nil {
		return err
	}
	s.resendTabs()
	return nil
}

// bringBackKept brings back project id if it archived itself, its tabs
// kept. One archived by hand is left: its tabs are on their way out.
func (s *Server) bringBackKept(id string) {
	if s.work == nil {
		return
	}
	if p, ok := s.work.Get(id); !ok || !p.Archived || !p.TabsKept {
		return
	}
	if err := s.bringBackProject(id); err != nil {
		log.Printf("server: can't bring back %s: %v", id, err)
	}
}

// restoreMissed brings back each project that archived itself and has a
// session working or needing A as the server starts. All were done when it
// archived, so one woke as the last server stopped, too late to be noticed.
func (s *Server) restoreMissed() {
	for _, r := range s.tabs.allRecords() {
		if seen := s.seenOf(r); !r.Closing && seen.project != "" && (seen.state == claude.Working || seen.state == claude.NeedsYou) {
			s.bringBackKept(seen.project)
		}
	}
}

// isStanding is whether p is one of the standing projects InOut keeps: marked
// as one at a start, or named in the settings since, ignoring case and spaces
// at either end. The weekly runs' project is one without being in them, by its
// name or by the id the runs keep.
func (s *Server) isStanding(p work.Project) bool {
	name := strings.TrimSpace(p.Name)
	if p.Standing || strings.EqualFold(name, weekly.ProjectName) || strings.EqualFold(name, weekly.OldProjectName) {
		return true
	}
	for _, sp := range s.tabs.cfg().StandingProjects {
		if strings.EqualFold(strings.TrimSpace(sp.Name), strings.TrimSpace(p.Name)) {
			return true
		}
	}
	// It may have been renamed. Last, as it reads a file.
	return p.ID != "" && p.ID == weekly.Project()
}

// staysOpen is whether p never archives itself: a standing project, or a
// repo's home.
func (s *Server) staysOpen(p work.Project) bool { return p.Home != "" || s.isStanding(p) }

// projectRestoreCall is project-restore, for the harness and main agents: it
// brings archived project {project}, an id or a name, back.
func (s *Server) projectRestoreCall(caller string, raw json.RawMessage) (any, error) {
	r, err := s.mainCaller("project-restore", caller, "restore a project")
	if err != nil {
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
		return nil, errors.New("project_restore needs a project")
	}
	p, err := s.projectNamed(a.Project, true)
	if err != nil {
		return nil, err
	}
	if err := s.restoreProject(p.ID); err != nil {
		return nil, err
	}
	if p.Archived {
		s.logAct(r, loggedAct{Did: "restored", Project: p.ID})
	}
	return "restored " + p.ID, nil
}

// isHeldAside is whether tab id runs but its holder can't be spoken to.
func (ts *Tabs) isHeldAside(id string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	_, ok := ts.heldAside[id]
	return ok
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

// autoArchiveEvery is how often InOut looks for projects to archive.
const autoArchiveEvery = time.Minute

// runAutoArchive checks for finished, quiet projects every
// autoArchiveEvery until the server closes.
func (s *Server) runAutoArchive() {
	defer s.wg.Done()
	tick := time.NewTicker(autoArchiveEvery)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
			s.autoArchive(s.now())
		}
	}
}

// autoArchive archives every project that is finished and has been quiet
// for the archiveAfterHours setting at now, a project's own before the main
// one, and returns their ids. 0 hours is never. Finished means it
// isn't standing or a repo's home, every Claude session in it is done or idle and not flagged
// (by itself or a plugin, as for a decision it's blocked on), none
// is still starting, and no window is in it, lists it from its repo's main
// agent or shows any of its tabs (its forum included). Quiet means its last activity, and the last output of its
// tabs with no Claude running (shells and commands), are that long ago.
// Its tabs stay open, hidden with it. Activity recorded after the projects
// are read stops a project archiving.
func (s *Server) autoArchive(now time.Time) []string {
	if s.work == nil {
		return nil
	}
	busy := map[string]bool{}
	latest := map[string]time.Time{}
	// Every record, those still being brought back included, for what
	// their Claude is doing.
	records := s.tabs.allRecords()
	projectOf := map[string]string{}
	for _, r := range records {
		projectOf[r.ID] = r.ProjectID
	}
	for _, r := range records {
		if r.FloatOf != "" {
			r.ProjectID = projectOf[r.FloatOf] // a tab's float has none itself
		}
		if r.ProjectID == "" || r.Kind == "forum" || r.Closing {
			continue
		}
		switch c := doing(r); {
		case c != nil:
			// One with no state is idle: brought back after its program had
			// gone (forgetClaudeProcess), or never given a prompt. One that
			// had stopped part way still has its state (stillStopped).
			if c.State != claude.Done && c.State != "" || c.Look != "" || c.InChat() != "" {
				busy[r.ProjectID] = true
			}
		case r.Kind == "claude" && r.Resume == "":
			busy[r.ProjectID] = true
		}
	}
	for _, tab := range s.tabs.List() {
		r := tab.Record
		if r.FloatOf != "" {
			r.ProjectID = projectOf[r.FloatOf]
		}
		if r.ProjectID == "" || busy[r.ProjectID] {
			continue
		}
		if s.shownInWindow(r.ID) {
			busy[r.ProjectID] = true
			continue
		}
		// A shell's output, or a command's, is activity; a Claude's isn't,
		// nor a forum's. Another agent's is, as its output is all InOut knows
		// of it.
		quietKind := (r.Kind == "shell" || r.Kind == "command") && r.Claude == nil || r.Kind == agentKind
		if quietKind && tab.LastOutput.After(latest[r.ProjectID]) {
			latest[r.ProjectID] = tab.LastOutput
		}
	}
	// A session blocked on a decision is done, but waits on A.
	for tab := range s.calledFor() {
		busy[projectOf[tab]] = true
	}
	for _, c := range s.usersWindows() {
		busy[c.projectNow()] = true // A is in it, if with nothing open
		busy[c.viewingNow()] = true // from its repo's main agent
	}
	var archived []string
	for _, p := range s.work.List() {
		if p.Archived || busy[p.ID] || s.staysOpen(p) {
			continue
		}
		last := p.LastActive()
		if out := latest[p.ID]; out.After(last) {
			last = out
		}
		hours, unsure := s.ownOr(p.ID, "archiveAfterHours", s.tabs.cfg().ArchiveAfterHours)
		after := time.Duration(hours) * time.Hour
		if unsure || after <= 0 || now.Sub(last) < after {
			continue
		}
		if s.beforeArchive != nil {
			s.beforeArchive(p.ID)
		}
		// Only while Active is what was read: a session waking since then
		// has touched it, and its restore found nothing to restore.
		ok, err := s.work.ArchiveIfQuiet(p.ID, p.Active, now)
		if err != nil {
			log.Printf("server: can't archive quiet project %s: %v", p.ID, err)
			continue
		}
		if !ok {
			continue
		}
		log.Printf("server: archived %s, finished and quiet since %s", p.ID, last.Format(time.RFC3339))
		archived = append(archived, p.ID)
	}
	if len(archived) > 0 {
		s.resendTabs()
	}
	return archived
}
