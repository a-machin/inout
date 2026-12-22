package server

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// The planner's role: a planned project's main agent.
const plannerRole = "planner"

// projectSummary is one project as projects-list gives it: Sessions is how
// many of its tabs run Claude, Waiting how many of those need A.
type projectSummary struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Ticket   string `json:"ticket,omitempty"`
	Main     string `json:"main,omitempty"`
	Sessions int    `json:"sessions"`
	Waiting  int    `json:"waiting"`
	Archived bool   `json:"archived,omitempty"`
}

// projectStatus is what project-status gives: the project and its tabs in
// tree order.
type projectStatus struct {
	ID     string      `json:"id"`
	Name   string      `json:"name"`
	Ticket string      `json:"ticket,omitempty"`
	Main   string      `json:"main,omitempty"`
	Tabs   []statusTab `json:"tabs"`
}

// statusTab is one tab in project-status. Depth is how far under the
// project's root it sits; State is its Claude's, or empty for a tab with
// no Claude; Now is its decisions session record's now line.
type statusTab struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Depth       int    `json:"depth"`
	Parent      string `json:"parent,omitempty"`
	Key         string `json:"key,omitempty"`
	Title       string `json:"title,omitempty"`
	Role        string `json:"role,omitempty"`
	State       string `json:"state"`
	IdleSeconds int    `json:"idleSeconds"`
	Now         string `json:"now,omitempty"`
}

// projectCreateArgs is what project-create is sent: shape is "single" (one
// session in role) or "planned" (a main agent in the planner role). Prompt
// is the first session's first prompt; cwd defaults to the project's folder.
// Project, when set, is an existing project's id to carry on in rather than
// making one; then name may be empty. New says the work is separate even
// though project_create would take it for a duplicate (see sameWork).
type projectCreateArgs struct {
	Project string `json:"project"`
	New     bool   `json:"new"`
	Name    string `json:"name"`
	Ticket  string `json:"ticket"`
	Shape   string `json:"shape"`
	Role    string `json:"role"`
	Prompt  string `json:"prompt"`
	Cwd     string `json:"cwd"`
}

// projectCreated is project-create's answer.
type projectCreated struct {
	Project string `json:"project"`
	Tab     string `json:"tab"`
}

// roleInfo is one role as roles-list gives it.
type roleInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	About       string `json:"about"` // Describe's line
}

// rolesListed is roles-list's answer: every role that reads, and what's
// wrong with each file in the roles folder that doesn't.
type rolesListed struct {
	Roles    []roleInfo `json:"roles"`
	Problems string     `json:"problems,omitempty"`
}

// historyMatches is the most lines harness-history gives, and historyWidth
// the most characters of each.
const (
	historyMatches = 30
	historyWidth   = 300
)

// registerHarnessCalls adds the ops only the harness (and, for some, a
// project's main agent or its one session) may use.
func (s *Server) registerHarnessCalls() {
	s.calls["projects-list"] = func(caller string, _ json.RawMessage) (any, error) {
		// Any session may list projects; it only reads.
		if _, err := s.callerRecord("projects-list", caller); err != nil {
			return nil, err
		}
		return s.projectsList(), nil
	}
	s.calls["project-status"] = s.projectStatusCall
	s.calls["project-create"] = s.projectCreate
	s.calls["move-tab"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			ID      string `json:"id"`
			Project string `json:"project"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if _, err := s.harnessCaller("move-tab", caller, "move a tab"); err != nil {
			return nil, err
		}
		return s.moveTab(a.ID, a.Project)
	}
	s.calls["roles-list"] = func(caller string, _ json.RawMessage) (any, error) {
		if _, err := s.harnessCaller("roles-list", caller, "list roles"); err != nil {
			return nil, err
		}
		list, err := roles.List(paths.Roles())
		out := rolesListed{Roles: []roleInfo{}}
		if err != nil {
			// A file that isn't a role is named with why, so the harness
			// doesn't take its name for free.
			out.Problems = err.Error()
		}
		for _, r := range list {
			out.Roles = append(out.Roles, roleInfo{Name: r.Name, Description: r.Description, About: r.Describe()})
		}
		return out, nil
	}
	s.calls["role-write"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Name    string `json:"name"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if _, err := s.harnessCaller("role-write", caller, "write a role"); err != nil {
			return nil, err
		}
		r, err := roles.Write(paths.Roles(), a.Name, a.Content)
		if err != nil {
			return nil, err
		}
		return r.Path, nil
	}
	s.calls["project-grow"] = s.projectGrow
	s.calls["project-restore"] = s.projectRestoreCall
	s.calls["project-close"] = s.projectClose
	s.calls["harness-history"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Query string `json:"query"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		r, err := s.harnessCaller("harness-history", caller, "search its history")
		if err != nil {
			return nil, err
		}
		query := strings.TrimSpace(a.Query)
		if query == "" {
			return nil, errors.New("harness-history needs a query")
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		current := r.ClaudeSession
		if r.Claude != nil && r.Claude.ID != "" {
			current = r.Claude.ID
		}
		found := searchTranscripts(claudeTranscripts(home, paths.Harness()), query, current)
		if len(found) == 0 {
			return fmt.Sprintf("Nothing in the harness's earlier conversations has %q.", query), nil
		}
		return strings.Join(found, "\n"), nil
	}
}

// harnessCaller is the record of tab caller, which op has to come from,
// when it is the harness (a float over it isn't); what says what op does.
func (s *Server) harnessCaller(op, caller, what string) (store.TabRecord, error) {
	r, err := s.callerRecord(op, caller)
	if err != nil {
		return r, err
	}
	if r.Role != roles.Harness {
		return r, fmt.Errorf("only the harness can %s", what)
	}
	return r, nil
}

// project is the project with id from the store.
func (s *Server) project(id string) (work.Project, error) {
	if s.work == nil {
		return work.Project{}, errors.New("projects aren't loaded")
	}
	p, ok := s.work.Get(id)
	if !ok {
		return work.Project{}, fmt.Errorf("no project %q", id)
	}
	return p, nil
}

// projectsList is every project with its main agent as it is now (mainOf)
// and its Claude sessions, waiting ones counted.
func (s *Server) projectsList() []projectSummary {
	out := []projectSummary{}
	if s.work == nil {
		return out
	}
	list := s.tabs.List()
	for _, p := range s.work.List() {
		sum := projectSummary{ID: p.ID, Name: p.Name, Ticket: p.Ticket, Main: s.mainOf(p.ID), Archived: p.Archived}
		for _, tab := range list {
			r := tab.Record
			if r.ProjectID != p.ID || !r.InBar() || (r.Kind != "claude" && r.Claude == nil) {
				continue
			}
			sum.Sessions++
			if r.Claude != nil && r.Claude.State == claude.NeedsYou {
				sum.Waiting++
			}
		}
		out = append(out, sum)
	}
	return out
}

// projectStatusCall is project-status: the harness reads any project it
// names, a main agent its own.
func (s *Server) projectStatusCall(caller string, raw json.RawMessage) (any, error) {
	var a struct {
		Project string `json:"project"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	r, err := s.callerRecord("project-status", caller)
	if err != nil {
		return nil, err
	}
	switch {
	case r.Role == roles.Harness:
		if a.Project == "" {
			return nil, errors.New("project-status needs a project")
		}
	case r.ProjectID != "" && s.mainOf(r.ProjectID) == r.ID && (a.Project == "" || a.Project == r.ProjectID):
		a.Project = r.ProjectID
	default:
		return nil, errors.New("only the harness or this project's main agent can read its status")
	}
	p, err := s.project(a.Project)
	if err != nil {
		return nil, err
	}
	return s.projectStatus(p, time.Now()), nil
}

// projectStatus is project p's tabs at now in tree order.
func (s *Server) projectStatus(p work.Project, now time.Time) projectStatus {
	st := projectStatus{ID: p.ID, Name: p.Name, Ticket: p.Ticket, Main: s.mainOf(p.ID), Tabs: []statusTab{}}
	byID := map[string]*Tab{}
	var records []store.TabRecord
	for _, tab := range s.tabs.List() {
		byID[tab.Record.ID] = tab
		records = append(records, tab.Record)
	}
	order := treeOrder(records, p.ID)
	depth := treeDepths(order)
	for _, r := range order {
		t := statusTab{ID: r.ID, Name: r.Name, Depth: depth[r.ID], Parent: r.Parent, Key: r.Key, Title: r.Title, Role: r.Role,
			IdleSeconds: int(max(now.Sub(byID[r.ID].LastOutput), 0) / time.Second)}
		session := r.ClaudeSession
		if c := r.Claude; c != nil {
			t.State = string(c.State)
			if c.ID != "" {
				session = c.ID
			}
		}
		t.Now = sessionNow(session)
		st.Tabs = append(st.Tabs, t)
	}
	return st
}

// sessionNow is the now line of Claude session sessionID's record in the
// decisions plugin (~/.claude/decisions/<repo dir>/session-<id>.json), or
// "" when it has none. The one place that knows where the plugin keeps it.
func sessionNow(sessionID string) string {
	if sessionID == "" || strings.ContainsAny(sessionID, `/\*?[`) {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	files, _ := filepath.Glob(filepath.Join(home, ".claude", "decisions", "*", "session-"+sessionID+".json"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var rec struct {
			Now struct {
				Text string `json:"text"`
			} `json:"now"`
		}
		if json.Unmarshal(data, &rec) == nil && rec.Now.Text != "" {
			return claude.OneLine(rec.Now.Text)
		}
	}
	return ""
}

// projectCreate is project-create: the harness makes a project and starts
// its first session there (see makeProject).
func (s *Server) projectCreate(caller string, raw json.RawMessage) (any, error) {
	var a projectCreateArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	if _, err := s.harnessCaller("project-create", caller, "make a project"); err != nil {
		return nil, err
	}
	if s.work != nil && a.Project == "" && !a.New {
		if p, ok := sameWork(claude.OneLine(a.Name), claude.OneLine(a.Ticket), s.work.List(), time.Now()); ok {
			return nil, fmt.Errorf(`%s (%s) looks like the same work: pass project "%s" to carry on in it, or new: true to make a separate project`,
				p.Name, p.ID, p.ID)
		}
	}
	return s.makeProject(caller, a)
}

// makeProject makes the project a asks for and starts its first session
// there, at its root with key main, as the project's main agent, opened
// by tab opener ("" when A makes it from a window: then no tab opened it).
// Everything is checked before the project is made. With a.Project it
// carries on in that project instead (see carryOnIn).
func (s *Server) makeProject(opener string, a projectCreateArgs) (projectCreated, error) {
	if s.work == nil {
		return projectCreated{}, errors.New("projects aren't loaded")
	}
	name := claude.OneLine(a.Name)
	roleName := a.Role
	switch {
	case name == "" && a.Project == "":
		return projectCreated{}, errors.New("a project needs a name")
	case a.Shape == "planned" && a.Role != "" && a.Role != plannerRole:
		return projectCreated{}, errors.New("a planned project's main agent is a planner")
	case a.Shape == "planned":
		roleName = plannerRole
	case a.Shape != "single":
		return projectCreated{}, errors.New(`shape is "single" or "planned"`)
	case a.Role == "":
		return projectCreated{}, errors.New("a single-session project needs a role")
	}
	role, err := startableRole(roleName)
	if err != nil {
		return projectCreated{}, err
	}
	if a.Cwd != "" {
		if fi, err := os.Stat(a.Cwd); err != nil || !fi.IsDir() {
			return projectCreated{}, fmt.Errorf("no folder %s", a.Cwd)
		}
	}
	if a.Project != "" {
		return s.carryOnIn(opener, a, name, role)
	}
	p, err := s.work.Create(name, claude.OneLine(a.Ticket), time.Now())
	if err != nil {
		return projectCreated{}, err
	}
	cwd := a.Cwd
	if cwd == "" {
		cwd = paths.ProjectDir(p.ID)
	}
	tab, err := s.openSession(opener, role, Opening{Cwd: cwd, Prompt: a.Prompt, Key: "main", Title: name,
		Project: p.ID, Root: true})
	if err != nil {
		return projectCreated{}, fmt.Errorf("made project %s but couldn't start its session: %w", p.ID, err)
	}
	if err := s.work.SetMain(p.ID, tab.Record.ID); err != nil {
		return projectCreated{}, err
	}
	// A planned project's main agent has started, so its forum shows. A
	// one-session project is just its session: it has no forum tab until
	// something posts (the spec's "Main agents and workstreams", which is
	// more specific than the session tree's "a post or a main agent").
	if a.Shape == "planned" {
		s.openForumFor(p.ID)
	}
	return projectCreated{Project: p.ID, Tab: tab.Record.ID}, nil
}

// carryOnIn is makeProject for an existing project a.Project, already
// checked but for the project itself: it comes back if archived, and its
// new main agent, titled name or else the project's name, starts there as
// for a new project when none is open, or above the one that is (see
// putMainAbove). Its name and ticket stay as they are.
func (s *Server) carryOnIn(opener string, a projectCreateArgs, name string, role roles.Role) (projectCreated, error) {
	s.mainMu.Lock()
	defer s.mainMu.Unlock()
	p, err := s.project(a.Project)
	if err != nil {
		return projectCreated{}, err
	}
	// A main agent still being restored counts (Tabs.mainID), but can't be
	// put under the new one until it is back.
	mainID := s.tabs.mainID(p.ID)
	old := s.tabs.Get(mainID)
	if mainID != "" && old == nil {
		return projectCreated{}, fmt.Errorf("%s's main agent is still coming back; try again shortly", p.ID)
	}
	if err := s.restoreProject(p.ID); err != nil {
		return projectCreated{}, err
	}
	if name == "" {
		name = p.Name
	}
	o := Opening{Cwd: a.Cwd, Prompt: a.Prompt, Title: name}
	if o.Cwd == "" {
		o.Cwd = paths.ProjectDir(p.ID)
	}
	var tab store.TabRecord
	if old != nil {
		if tab, err = s.putMainAbove(opener, p, old.Record, role, o); err != nil {
			return projectCreated{}, err
		}
	} else {
		o.Key, o.Project, o.Root = "main", p.ID, true
		t, err := s.openSession(opener, role, o)
		if err != nil {
			return projectCreated{}, err
		}
		tab = t.Record
		if err := s.work.SetMain(p.ID, tab.ID); err != nil {
			return projectCreated{}, err
		}
	}
	if err := s.work.Touch(p.ID, s.now()); err != nil {
		log.Printf("server: can't mark %s active: %v", p.ID, err)
	}
	if a.Shape == "planned" {
		s.openForumFor(p.ID)
	}
	return projectCreated{Project: p.ID, Tab: tab.ID}, nil
}

// putMainAbove opens project p's new main agent as role, as o says, above
// old, its main agent until now, which becomes the new one's child, opened
// by it, with key 0 (no key when another tab in p already has 0). The new
// main agent has key main, sits at p's root, and no session opened it, so
// the one under it can't type into or close it. The caller holds mainMu.
func (s *Server) putMainAbove(caller string, p work.Project, old store.TabRecord, role roles.Role, o Opening) (store.TabRecord, error) {
	key := "0"
	for _, r := range s.tabs.allRecords() { // tabs still being restored too
		if r.ProjectID == p.ID && r.ID != old.ID && r.Key == "0" {
			key = ""
			break
		}
	}
	// The old main agent gives up key main first, so the project never has
	// two.
	s.setKey(old.ID, key)
	o.Key, o.Project, o.Root, o.Unowned = "main", p.ID, true, true
	tab, err := s.openSession(caller, role, o)
	if err != nil {
		s.setKey(old.ID, old.Key)
		return store.TabRecord{}, err
	}
	main := tab.Record
	s.tabs.update(old.ID, func(rec *store.TabRecord) bool {
		rec.Parent = main.ID
		rec.OpenedBy = &store.Opener{Tab: main.ID, Session: main.ClaudeSession}
		return true
	})
	if err := s.work.SetMain(p.ID, main.ID); err != nil {
		return store.TabRecord{}, err
	}
	return main, nil
}

// projectGrow is project-grow: the session of a one-session project (its
// main agent, in any role but the planner's) asks, once A has said yes, for
// a planner above it. The planner becomes the main agent with key main and
// the brief as its first prompt, in the project's folder; the session
// becomes its child with key 0, opened by it.
func (s *Server) projectGrow(caller string, raw json.RawMessage) (any, error) {
	var a struct {
		Brief string `json:"brief"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(a.Brief) == "" {
		return nil, errors.New("project-grow needs a brief")
	}
	if _, err := s.callerRecord("project-grow", caller); err != nil {
		return nil, err
	}
	role, err := startableRole(plannerRole)
	if err != nil {
		return nil, err
	}
	s.mainMu.Lock()
	defer s.mainMu.Unlock()
	r, err := s.callerRecord("project-grow", caller)
	if err != nil {
		return nil, err
	}
	if r.ProjectID == "" || r.Role == plannerRole || s.mainOf(r.ProjectID) != r.ID {
		return nil, errors.New("only a one-session project's session can grow it")
	}
	p, err := s.project(r.ProjectID)
	if err != nil {
		return nil, err
	}
	planner, err := s.putMainAbove(caller, p, r, role, Opening{Cwd: paths.ProjectDir(p.ID), Prompt: a.Brief,
		Title: p.Name})
	if err != nil {
		return nil, err
	}
	s.openForumFor(p.ID) // its main agent, a planner, has started
	return planner.ID, nil
}

// setKey gives tab id key; a name made from its old key and title follows.
func (s *Server) setKey(id, key string) {
	s.tabs.update(id, func(rec *store.TabRecord) bool {
		if rec.Name == strings.TrimSpace(rec.Key+" "+rec.Title) {
			rec.Name = strings.TrimSpace(key + " " + rec.Title)
		}
		rec.Key = key
		return true
	})
}

// moveTab is move-tab: tab id and the tabs under it go to project ("" is
// the top level). A project's main agent moved to a project with none
// becomes its main agent; moved to one that has one it joins as an
// ordinary session under that main agent, its own sessions staying under
// it. Moved to the top level it is no one's main agent and loses key main.
// Project.Main follows on both sides. A target that is archived comes
// back first, and a project left with no tabs is archived.
func (s *Server) moveTab(id, project string) (any, error) {
	s.mainMu.Lock()
	defer s.mainMu.Unlock()
	tab := s.tabs.Get(id)
	switch {
	case id == "":
		return nil, errors.New("no tab id given")
	case tab == nil || !tab.Record.InBar():
		return nil, fmt.Errorf("no tab has the id %s", id)
	case tab.Record.Role == roles.Harness:
		return nil, errors.New("the harness stays at the top level")
	case tab.Record.Kind == "forum":
		return nil, errors.New("a forum tab stays with its project")
	}
	if project != "" {
		if _, err := s.project(project); err != nil {
			return nil, err
		}
	}
	// The main agents among the tabs moving, and the projects they leave.
	list := s.tabs.List()
	moving := family(tabRecords(list), id)
	var mains []store.TabRecord
	left := map[string]bool{}
	for _, t := range list {
		r := t.Record
		if !moving[r.ID] || r.ProjectID == project {
			continue
		}
		if r.ProjectID != "" {
			left[r.ProjectID] = true
		}
		if r.Key == "main" {
			mains = append(mains, r)
		}
	}
	if project != "" && len(mains) > 1 {
		return nil, errors.New("those tabs hold more than one main agent")
	}
	if project != "" {
		if err := s.restoreProject(project); err != nil {
			return nil, err
		}
	}
	target := ""
	if project != "" && len(mains) > 0 {
		target = s.mainOf(project)
	}
	moved := s.tabs.MoveToProject(id, project)
	for _, m := range mains {
		if m.ProjectID != "" && s.mainOf(m.ProjectID) == "" {
			if err := s.work.SetMain(m.ProjectID, ""); err != nil {
				log.Printf("server: clearing project %s's main agent: %v", m.ProjectID, err)
			}
		}
		switch {
		case project == "":
			s.setKey(m.ID, "")
		case target != "":
			// It joins as an ordinary session under the project's main
			// agent, which becomes the one that opened it.
			s.setKey(m.ID, "")
			opener := &store.Opener{Tab: target}
			if t := s.tabs.Get(target); t != nil {
				opener.Session = t.Record.ClaudeSession
			}
			s.tabs.update(m.ID, func(rec *store.TabRecord) bool {
				rec.Parent = target
				rec.OpenedBy = opener
				return true
			})
		default:
			if err := s.work.SetMain(project, m.ID); err != nil {
				return nil, err
			}
		}
	}
	// A project the tabs left with no tab but its forum goes to the archive.
	archived := false
	for pid := range left {
		if p, err := s.project(pid); err != nil || p.Archived || s.isStanding(p) || s.hasSessions(pid) {
			continue
		}
		if err := s.work.ArchiveAt(pid, s.now()); err != nil {
			log.Printf("server: archiving project %s: %v", pid, err)
			continue
		}
		archived = true
	}
	if archived {
		s.resendTabs()
	}
	return fmt.Sprintf("moved %d tabs", len(moved)), nil
}

// hasSessions is whether project has a tab in the bar other than its
// forum tab.
func (s *Server) hasSessions(project string) bool {
	for _, t := range s.tabs.List() {
		if r := t.Record; r.ProjectID == project && r.InBar() && r.Kind != "forum" {
			return true
		}
	}
	return false
}

// archiveProject archives project id and closes its tabs (the window
// asked A first about the running ones). Its folder stays.
func (s *Server) archiveProject(id string) error {
	if _, err := s.project(id); err != nil {
		return err
	}
	var tabs []string
	for _, t := range s.tabs.List() {
		if r := t.Record; r.ProjectID == id && r.InBar() {
			tabs = append(tabs, r.ID)
		}
	}
	return s.archiveAndClose(tabs, s.mainOf(id), "", func() error { return s.work.Archive(id) })
}

// errCloseRefused is project-close from a tab that may not close the
// project.
var errCloseRefused = errors.New("only the harness or the project's main agent can close a project")

// projectClose is project-close: the harness closes project {project}, or
// a project's main agent its own (project left out or its own id). It
// refuses while any other tab in it is busy or can't be closed (see
// closeBlocked). Otherwise the project is archived and its tabs closed, the main agent's
// last.
func (s *Server) projectClose(caller string, raw json.RawMessage) (any, error) {
	var a struct {
		Project string `json:"project"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	s.mainMu.Lock()
	defer s.mainMu.Unlock()
	r, err := s.callerRecord("project-close", caller)
	if err != nil {
		return nil, err
	}
	id := a.Project
	switch {
	case r.Role == roles.Harness:
		if id == "" {
			return nil, errors.New("project-close needs a project")
		}
	case r.ProjectID == "" || s.mainOf(r.ProjectID) != r.ID || id != "" && id != r.ProjectID:
		return nil, errCloseRefused
	default:
		id = r.ProjectID
	}
	p, err := s.project(id)
	if err != nil {
		return nil, err
	}
	tabs, blocked := s.closeBlocked(id, r.ID)
	if len(blocked) > 0 {
		return nil, fmt.Errorf("can't close %s yet: %s", id, strings.Join(blocked, ", "))
	}
	err = s.archiveAndClose(tabs, s.mainOf(id), r.ID, func() error { return s.work.ArchiveAt(id, s.now()) })
	if err != nil {
		return nil, err
	}
	s.resendTabs()
	answer := fmt.Sprintf("closed %s: %d tabs", id, len(tabs))
	if s.isStanding(p) {
		answer += " (a standing project, so it stays archived on the next launch)"
	}
	return answer, nil
}

// closeBlocked is the ids of project's tabs in the bar, and why it can't
// be closed yet, in bar order: each tab whose Claude, or one in a float
// over it, is working, waiting on A or only just started, and each the
// server has no hold of (still being brought back, or out of reach). What
// caller's own Claude is doing doesn't count.
func (s *Server) closeBlocked(project, caller string) (tabs, why []string) {
	listed := map[string]bool{}
	floats := map[string][]store.TabRecord{}
	// Listed first, so a tab brought back meanwhile is refused, not missed.
	for _, t := range s.tabs.List() {
		listed[t.Record.ID] = true
		if owner := t.Record.FloatOf; owner != "" {
			floats[owner] = append(floats[owner], t.Record)
		}
	}
	all := s.tabs.allRecords()
	slices.SortFunc(all, byOrder)
	for _, r := range all {
		if r.ProjectID != project || !r.InBar() {
			continue
		}
		name := cmp.Or(r.Name, r.ID)
		switch {
		case listed[r.ID]:
			tabs = append(tabs, r.ID)
		case s.tabs.isHeldAside(r.ID):
			why = append(why, name+" can't be reached, so it can't be closed")
			continue
		default:
			why = append(why, name+" is still being brought back")
			continue
		}
		running := floats[r.ID]
		if r.ID != caller {
			running = append([]store.TabRecord{r}, running...)
		}
		for _, c := range running {
			if doing := claudeBusy(c); doing != "" && !slices.Contains(why, name+doing) {
				why = append(why, name+doing)
			}
		}
	}
	return tabs, why
}

// claudeBusy is what r's Claude is doing that closing its tab would cut
// short, to follow the tab's name, or "".
func claudeBusy(r store.TabRecord) string {
	var state claude.State
	if r.Claude != nil {
		state = r.Claude.State
	}
	switch {
	case state == claude.Working:
		return " is working"
	case state == claude.NeedsYou:
		return " is waiting on A"
	case state == "" && r.Kind == "claude" && r.Resume == "":
		return " is starting"
	}
	return ""
}

// closeWait is how long closing a project waits for its other tabs to go
// before closing its main agent's anyway; answerWait holds back closing
// the tab that asked, so its answer reaches it first.
const (
	closeWait  = 5 * time.Second
	answerWait = 500 * time.Millisecond
)

// archiveAndClose archives a project with archive and closes its tabs,
// its main agent main's last: once the others have gone, or after
// closeWait, or at once when the server stops. When main is asker, the
// tab that asked, it closes no sooner than answerWait from now. The tabs
// are noted as closing before the archive, so nothing they still do
// brings the project back (see noteActivity).
func (s *Server) archiveAndClose(tabs []string, main, asker string, archive func() error) error {
	s.closingMu.Lock()
	for _, id := range tabs {
		s.closing[id] = id == main
	}
	s.closingMu.Unlock()
	if err := archive(); err != nil {
		s.closingMu.Lock()
		for _, id := range tabs {
			delete(s.closing, id)
		}
		s.closingMu.Unlock()
		return err
	}
	for _, id := range tabs {
		if id != main {
			// Close writes to the holder, which a stuck tab may not read.
			go s.tabs.Close(id)
		}
	}
	if !slices.Contains(tabs, main) {
		return nil
	}
	go func() {
		start := time.Now()
		waiting := func() bool {
			since := time.Since(start)
			if main == asker && since < answerWait {
				return true
			}
			return since < closeWait && slices.ContainsFunc(tabs, func(id string) bool { return id != main && s.tabs.Get(id) != nil })
		}
		for waiting() {
			select {
			case <-s.done:
				s.tabs.Close(main)
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
		s.tabs.Close(main)
	}()
	return nil
}

// isClosing is whether tab id is being closed with its project.
func (s *Server) isClosing(id string) bool {
	s.closingMu.Lock()
	defer s.closingMu.Unlock()
	_, ok := s.closing[id]
	return ok
}

// closeMains closes the main agents still waiting for their projects'
// other tabs to go. A server about to let go of its tabs calls it, as
// after that they can't be closed. It waits a second at most, as Close
// writes to the holder, which a stuck tab may not read.
func (s *Server) closeMains() {
	var mains []string
	s.closingMu.Lock()
	for id, main := range s.closing {
		if main {
			mains = append(mains, id)
		}
	}
	s.closingMu.Unlock()
	if len(mains) == 0 {
		return
	}
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		var wg sync.WaitGroup
		for _, id := range mains {
			wg.Add(1)
			go func() { defer wg.Done(); s.tabs.Close(id) }()
		}
		wg.Wait()
	}()
	select {
	case <-closed:
	case <-time.After(time.Second):
	}
}

// claudeTranscripts is the folder Claude Code keeps the transcripts of
// sessions started in folder in: ~/.claude/projects/ then folder's path with
// every character that isn't a letter or digit as "-".
func claudeTranscripts(home, folder string) string {
	enc := []rune(folder)
	for i, c := range enc {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			enc[i] = '-'
		}
	}
	return filepath.Join(home, ".claude", "projects", string(enc))
}

// searchTranscripts is the lines of A's prompts and Claude's replies in the
// transcripts in dir that have query (any case), each as "<date> A: <line>"
// or "<date> harness: <line>" with the date the conversation started:
// newest conversation first, leaving out session current, at most
// historyMatches lines.
func searchTranscripts(dir, query, current string) []string {
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	type transcript struct {
		path string
		mod  time.Time
	}
	var list []transcript
	for _, f := range files {
		if strings.TrimSuffix(filepath.Base(f), ".jsonl") == current {
			continue
		}
		if fi, err := os.Stat(f); err == nil {
			list = append(list, transcript{f, fi.ModTime()})
		}
	}
	slices.SortFunc(list, func(a, b transcript) int { return b.mod.Compare(a.mod) })
	query = strings.ToLower(query)
	var out []string
	for _, t := range list {
		out = searchTranscript(t.path, query, out)
		if len(out) >= historyMatches {
			return out[:historyMatches]
		}
	}
	return out
}

// searchTranscript adds to out the matching lines of one transcript (see
// searchTranscripts), query being in lower case.
func searchTranscript(path, query string, out []string) []string {
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	rd := bufio.NewReader(f)
	date := ""
	for len(out) < historyMatches {
		line, err := rd.ReadBytes('\n')
		if len(line) > 0 {
			var e struct {
				Type      string `json:"type"`
				Timestamp string `json:"timestamp"`
				Message   struct {
					Content json.RawMessage `json:"content"`
				} `json:"message"`
			}
			if json.Unmarshal(line, &e) == nil {
				if date == "" && len(e.Timestamp) >= 10 {
					date = e.Timestamp[:10]
				}
				who := map[string]string{"user": "A", "assistant": "harness"}[e.Type]
				if who != "" {
					for _, l := range strings.Split(messageText(e.Message.Content), "\n") {
						if l = strings.TrimSpace(l); l != "" && strings.Contains(strings.ToLower(l), query) {
							out = append(out, date+" "+who+": "+cut(l, historyWidth))
						}
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	return out
}

// messageText is a transcript message's text: the content when it is a
// string, else its text blocks (not thinking, tool calls or tool results).
func messageText(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// cut is s cut to at most n characters, with "..." when cut.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "..."
}
