package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/conversation"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/readers"
	"github.com/AaronMachin/inout/internal/repos"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/unseen"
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
	Home     string `json:"home,omitempty"`  // the repo it is the home of
	About    string `json:"about,omitempty"` // what it's about, from its settings
}

// projectStatus is what project-status gives: the project and its tabs in
// tree order. For the main agent of a repo's home, Repo is that repo and
// RepoProjects its other projects.
type projectStatus struct {
	// Misses is what a session said to be finished may still have left, ""
	// with none finished.
	Misses string      `json:"finishedMisses,omitempty"`
	ID     string      `json:"id"`
	Name   string      `json:"name"`
	Ticket string      `json:"ticket,omitempty"`
	Main   string      `json:"main,omitempty"`
	About  string      `json:"about,omitempty"`
	Tabs   []statusTab `json:"tabs"`

	Repo         string          `json:"repo,omitempty"`
	RepoProjects []projectStatus `json:"repoProjects,omitempty"`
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
	Stopped     string `json:"stopped,omitempty"`
	Background  int    `json:"background,omitempty"`
	IdleSeconds int    `json:"idleSeconds"`
	Now         string `json:"now,omitempty"`

	// For a Claude session that isn't a main agent (see leftovers): Finished is
	// that nothing is left to do in it, Left is what is, and Unsure what may be
	// and InOut can't tell. MemoryMB is what closing it frees. With something
	// left, only that is given.
	Finished bool     `json:"finished,omitempty"`
	Left     []string `json:"left,omitempty"`
	Unsure   []string `json:"unsure,omitempty"`
	MemoryMB int      `json:"memoryMB,omitempty"`
}

// projectCreateArgs is what project-create is sent: shape is "single" (one
// session in role) or "planned" (a main agent in the planner role). Prompt
// is the first session's first prompt; cwd defaults to the project's folder.
// Project, when set, is an existing project's id to carry on in rather than
// making one; then name may be empty. New says the work is separate even
// though project_create would take it for a duplicate (see sameWork). About is
// what the project is about, kept in its settings unless they have one.
type projectCreateArgs struct {
	Project string `json:"project"`
	New     bool   `json:"new"`
	Name    string `json:"name"`
	Ticket  string `json:"ticket"`
	Shape   string `json:"shape"`
	Role    string `json:"role"`
	Prompt  string `json:"prompt"`
	Cwd     string `json:"cwd"`
	About   string `json:"about"`
	Agent   string `json:"agent"` // what its sessions but the main agent run
	Model   string `json:"model"`
	by      string // the tab of the agent whose doing it is, "" for the user
}

// projectCreated is project-create's answer.
type projectCreated struct {
	Project string `json:"project"`
	Tab     string `json:"tab"`
	// Note is what the caller should know about the session made, "" for nothing.
	Note string `json:"note,omitempty"`
}

// setProjectAgent saves the agent and model project id's sessions run, "" for
// one that wasn't asked for. A model already there goes with its old agent.
func (s *Server) setProjectAgent(id, agentID, model string) error {
	if agentID == "" && model == "" {
		return nil
	}
	set, clear := map[string]any{}, []string{}
	if agentID != "" {
		set["agent"] = agentID
	}
	if model != "" {
		set["model"] = model
	} else {
		clear = append(clear, "model")
	}
	s.projectSetMu.Lock()
	defer s.projectSetMu.Unlock()
	if err := settings.ChangeProject(paths.ProjectSettings(id), set, clear); err != nil {
		return err
	}
	if s.readProjectSettings(id) {
		s.tellProjectSettings(s.windows())
	}
	return nil
}

// rolesWhy is err, from roles.List: a line for each file that isn't a role.
func rolesWhy(err error) string {
	many, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return setupfile.Said(err.Error())
	}
	var lines []string
	for _, one := range many.Unwrap() {
		file, _, _ := strings.Cut(one.Error(), ": ")
		why := roleWhy(strings.TrimSuffix(file, ".md"), one)
		if !strings.HasPrefix(why, file) {
			why = file + ": " + why
		}
		lines = append(lines, why)
	}
	return strings.Join(lines, "\n")
}

// createdNote is what project-create says beside the ids: what a's agent and
// model are for, and mainNote.
func (s *Server) createdNote(role roles.Role, project string, a projectCreateArgs) string {
	if a.Agent == "" && a.Model == "" {
		return mainNote(role)
	}
	c, err := s.chooseForAgent(agent.Pick{}, roles.Role{}, project)
	if err != nil {
		return "The project's agent can't be started: " + err.Error()
	}
	runs := setupfile.Said(c.Agent.Name())
	if c.Model != "" {
		runs += " on " + setupfile.Said(c.Model)
	}
	return "Sessions started in this project run " + runs + ", unless their role or start_session says otherwise. Its main agent always runs Claude."
}

// mainNote says that a main agent started as role is on Claude, when the role
// asks for another agent.
func mainNote(role roles.Role) string {
	if role.Agent == "" || role.Agent == agent.Default {
		return ""
	}
	return fmt.Sprintf("The %s role asks for the agent %q, but a project's main agent always runs Claude, so this one does.", role.Name, setupfile.Said(role.Agent))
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
	s.callsBy["projects-list"] = func(caller string, pid int, _ json.RawMessage) (any, error) {
		// Any session may list projects, and a plugin's program; it only reads.
		if of, ok := s.pluginProgram(pid); ok {
			if err := notForPlugin(of, "projects-list"); err != nil { // it may have named no tab
				return nil, err
			}
		} else if _, err := s.callerRecord("projects-list", caller); err != nil {
			return nil, err
		}
		return s.projectsList(), nil
	}
	s.calls["project-status"] = s.projectStatusCall
	s.calls["project-set-repo"] = s.projectSetRepo
	s.calls["settings"] = func(caller string, raw json.RawMessage) (any, error) {
		return s.settingsCall(caller, raw, func(questionArgs) (string, error) { return askNobody, nil })
	}
	s.callsBy["project-create"] = s.projectCreate
	s.callsBy["move-tab"] = func(caller string, pid int, raw json.RawMessage) (any, error) {
		var a struct {
			ID      string `json:"id"`
			Project string `json:"project"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		// One that isn't there is moveTab's to refuse, once the caller may move any.
		from, err := s.callerRecord("move-tab", caller)
		if err != nil {
			return nil, err
		}
		r, _ := s.tabs.listedRecord(a.ID)
		if err := mayTouch("move-tab", from, r, s.mainOf); err != nil && !s.hasYes("move-tab", caller) {
			if a.ID == "" || errors.Is(err, errNotMain) {
				return nil, needsYes{error: errors.New("only the harness or a main agent can move a tab")}
			}
			return nil, fmt.Errorf("%s %w", s.calledTab(a.ID), err)
		}
		if a.ID != caller && family(tabRecords(s.tabs.Listed()), a.ID)[caller] {
			return nil, fmt.Errorf("%s has this session's own tab under it, which would move too", s.calledTab(a.ID))
		}
		said, err := s.moveTab(a.ID, a.Project, s.agentTab(from, pid))
		if err == nil {
			s.acted(caller, a.ID, "moved", "")
		}
		return said, err
	}
	s.calls["roles-list"] = func(caller string, _ json.RawMessage) (any, error) {
		// Any session may, as it may ask for a project or a session in one.
		if _, err := s.callerRecord("roles-list", caller); err != nil {
			return nil, err
		}
		list, err := roles.List(paths.Roles())
		out := rolesListed{Roles: []roleInfo{}}
		if err != nil {
			// A file that isn't a role is named with why, so the harness
			// doesn't take its name for free.
			out.Problems = rolesWhy(err)
		}
		for _, r := range list {
			out.Roles = append(out.Roles, roleInfo{Name: r.Name, Description: setupfile.Said(r.Description), About: setupfile.Said(r.Describe())})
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
		if err := noneHidden(a.Content); err != nil {
			return nil, err
		}
		r, err := roles.Write(paths.Roles(), a.Name, a.Content)
		if err != nil {
			return nil, err
		}
		return r.Path, nil
	}
	s.callsBy["project-grow"] = s.projectGrow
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
			return nil, errors.New("harness_history needs a query")
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		current := r.ClaudeSession
		if r.Claude != nil && r.Claude.ID != "" {
			current = r.Claude.ID
		}
		found := searchConversations(readers.Claude(home), paths.Harness(), query, current)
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
	if r.Role != roles.Harness && !s.hasYes(op, caller) {
		return r, needsYes{error: fmt.Errorf("only the harness can %s", what)}
	}
	return r, nil
}

// mainCaller is harnessCaller for an op main agents may use too.
func (s *Server) mainCaller(op, caller, what string) (store.TabRecord, error) {
	r, err := s.callerRecord(op, caller)
	if err == nil && !mainAgent(r, s.mainOf) && !s.hasYes(op, caller) {
		err = needsYes{error: fmt.Errorf("only the harness or a main agent can %s", what)}
	}
	return r, err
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

// projectNamed is the project with id or name named, the name in any case. An
// id is only ever that project. Of those with the name, one that is archived,
// or isn't, as archived says comes first, as an archived project and an open
// one can share it. Two it could be are refused, with their ids.
func (s *Server) projectNamed(named string, archived bool) (work.Project, error) {
	p, err := s.project(named)
	if s.work == nil || err == nil {
		return p, err
	}
	var wanted, other []work.Project
	for _, q := range s.work.List() {
		switch {
		case !work.SameName(q.Name, named):
		case q.Archived == archived:
			wanted = append(wanted, q)
		default:
			other = append(other, q)
		}
	}
	if len(wanted) == 0 {
		wanted = other
	}
	switch len(wanted) {
	case 0:
		return p, err
	case 1:
		return wanted[0], nil
	}
	var ids []string
	for _, q := range wanted {
		ids = append(ids, q.ID)
	}
	return work.Project{}, fmt.Errorf("%d projects are called %q, so give the id of one: %s", len(ids), named, strings.Join(ids, ", "))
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
		sum := projectSummary{ID: p.ID, Name: p.Name, Ticket: p.Ticket, Main: s.mainOf(p.ID), Archived: p.Archived, Home: p.Home}
		sum.About, _ = s.projectAbout(p.ID)
		for _, tab := range list {
			r := tab.Record
			if r.ProjectID != p.ID || !r.InBar() {
				continue
			}
			c := doing(r)
			if c == nil && r.Kind != "claude" && r.Kind != agentKind {
				continue
			}
			sum.Sessions++
			if c != nil && (c.State == claude.NeedsYou || c.State == claude.Error || c.InChat() != "") {
				sum.Waiting++
			}
		}
		out = append(out, sum)
	}
	return out
}

// projectStatusCall is project-status: the harness reads any project it
// names, a main agent its own, and the main agent of a repo's home that
// repo's projects too (see repoStatus).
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
	if p, err := s.project(r.ProjectID); err == nil && p.Home != "" && r.Role != roles.Harness && s.mainOf(p.ID) == r.ID {
		return s.repoStatus(p, a.Project, time.Now())
	}
	switch {
	case r.Role == roles.Harness:
		if a.Project == "" {
			return nil, errors.New("project_status needs a project")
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
	return s.withLeftovers(s.projectStatus(p, time.Now())), nil
}

// projectSetRepoAnswer is what project-set-repo gives: the project and the
// repo's folder now stored for it ("" when cleared).
type projectSetRepoAnswer struct {
	Project string `json:"project"`
	Repo    string `json:"repo"`
}

// projectSetRepo is project-set-repo: the harness sets any project's repo,
// a main agent its own. repo is "" to clear it, a full path to a folder in a
// git repo, or a name matching exactly one repo the server knows.
func (s *Server) projectSetRepo(caller string, raw json.RawMessage) (any, error) {
	var a struct {
		Project string `json:"project"`
		Repo    string `json:"repo"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	r, err := s.callerRecord("project-set-repo", caller)
	if err != nil {
		return nil, err
	}
	switch {
	case r.Role == roles.Harness:
		if a.Project == "" {
			return nil, errors.New("project_set_repo needs a project")
		}
	case r.ProjectID != "" && s.mainOf(r.ProjectID) == r.ID && (a.Project == "" || a.Project == r.ProjectID):
		a.Project = r.ProjectID
	case s.hasYes("project-set-repo", caller):
		a.Project = cmp.Or(a.Project, r.ProjectID)
	default:
		return nil, needsYes{error: errors.New("only the harness or this project's main agent can set its repo")}
	}
	p, err := s.project(a.Project)
	if err != nil {
		return nil, err
	}
	s.projectRecordMu.Lock()
	defer s.projectRecordMu.Unlock()
	c := settingslog.Change{Project: p.ID, By: cmp.Or(r.Name, "an agent"), Tab: caller, Move: settings.Move{Name: "repo"}}
	if p, err = s.project(p.ID); err != nil { // it may have changed while this waited
		return nil, err
	}
	was := p.Repo
	if strings.TrimSpace(a.Repo) == "" {
		was = cmp.Or(p.Repo, p.LastRepo) // clearing it forgets the one worked out from its tabs too
	}
	repo, err := s.setProjectRepo(p, a.Repo)
	if err != nil {
		return nil, err
	}
	if c.From, err = rawText(was); err == nil {
		if c.To, err = rawText(repo); err == nil {
			err = s.noteRecord(c)
		}
	}
	if err != nil {
		log.Printf("server: the repo of project %s: %v", p.ID, err)
	}
	return projectSetRepoAnswer{Project: p.ID, Repo: repo}, nil
}

// setProjectRepo stores repo, a name or a folder in it, as project p's, or
// with "" forgets the one stored, and tells the windows. It gives its root.
func (s *Server) setProjectRepo(p work.Project, repo string) (string, error) {
	if p.Home != "" {
		return "", fmt.Errorf("%q is the home of %s, so its repo stays that", p.Name, p.Home)
	}
	var err error
	if repo = strings.TrimSpace(repo); repo != "" {
		if repo, err = s.resolveRepo(repo); err != nil {
			return "", err
		}
	}
	if err := s.work.SetRepo(p.ID, repo); err != nil {
		return "", err
	}
	if repo == "" {
		s.forgetBoardRepo(p.ID)
	}
	s.resendTabs()
	return repo, nil
}

// resolveRepo is the git root of repo, the full path of a folder in it or a
// name matching exactly one repo the server knows (see repoNamed).
func (s *Server) resolveRepo(repo string) (string, error) {
	if !filepath.IsAbs(repo) {
		return s.repoNamed(repo)
	}
	root, answered := repos.Root(repo)
	switch {
	case root != "":
		return root, nil
	case answered:
		return "", fmt.Errorf("%s isn't in a git repo", repo)
	}
	return "", fmt.Errorf("git didn't say whether %s is in a repo, try again", repo)
}

// repoNamed is the one repo known to the server whose folder is called
// name: a git repo one of the tabs is in, one stored for a project, or one
// in repos.json. It is an error when none or more than one is called that,
// and the error lists the repos there are.
func (s *Server) repoNamed(name string) (string, error) {
	known := map[string]bool{}
	for _, tab := range s.tabs.List() {
		if tab.RepoGit && tab.Record.Repo != "" {
			known[tab.Record.Repo] = true
		}
	}
	for _, p := range s.work.List() {
		if p.Repo != "" {
			known[p.Repo] = true
		}
	}
	for _, root := range repos.Load(paths.ReposFile()).Roots() {
		known[root] = true
	}
	var match []string
	for root := range known {
		if filepath.Base(root) == name {
			match = append(match, root)
		}
	}
	if len(match) == 1 {
		return match[0], nil
	}
	all := slices.Sorted(maps.Keys(known))
	if len(match) == 0 {
		if len(all) == 0 {
			return "", fmt.Errorf("no repo called %q, and none is known: give the full path of a folder in it", name)
		}
		return "", fmt.Errorf("no repo called %q; the ones known are %s (or give the full path of a folder in it)", name, strings.Join(all, ", "))
	}
	slices.Sort(match)
	return "", fmt.Errorf("more than one repo is called %q (%s): give the full path of the one meant", name, strings.Join(match, ", "))
}

// projectStatus is project p's tabs at now in tree order.
func (s *Server) projectStatus(p work.Project, now time.Time) projectStatus {
	st := projectStatus{ID: p.ID, Name: p.Name, Ticket: p.Ticket, Main: s.mainOf(p.ID), Tabs: []statusTab{}}
	st.About, _ = s.projectAbout(p.ID)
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
		if c := doing(r); c != nil {
			t.State, t.Stopped, t.Background = string(c.State), c.Stopped, c.Background
			if c.ID != "" {
				session = c.ID
			}
		}
		t.Now = sessionNow(session)
		st.Tabs = append(st.Tabs, t)
	}
	return st
}

// withLeftovers is st with what is left to do in each of its sessions.
func (s *Server) withLeftovers(st projectStatus) projectStatus {
	ctx, cancel := context.WithTimeout(context.Background(), statusWait)
	defer cancel()
	var ids []string
	for _, t := range st.Tabs {
		ids = append(ids, t.ID)
	}
	left := s.leftovers(ctx, ids, false)
	for i := range st.Tabs {
		t := &st.Tabs[i]
		if l, ok := left[t.ID]; ok {
			t.Finished, t.Left = l.finished(), l.Holds
			if len(l.Holds) == 0 { // the rest is only of use for one that may be closed
				t.Unsure, t.MemoryMB = l.Unsure, int(l.Memory/1e6)
			}
			if t.Finished {
				st.Misses = finishedMisses
			}
		}
	}
	return st
}

// sessionNow is the now line of Claude session sessionID's record in the
// decisions plugin (see findRecord), or "" when it has none. A session can
// have a record in more than one repo folder: the first with a now line
// that can be read gives it.
func sessionNow(sessionID string) string {
	for _, path := range recordFiles(decisionsDir(), sessionID) {
		if rec, err := readRecord(path); err == nil && rec.Now != "" {
			return rec.Now
		}
	}
	return ""
}

// projectCreate is project-create: the harness or a main agent makes a project
// and starts its first session there (see makeProject), in the main agent's own
// repo when it gives no folder. Only the harness puts a new main agent above
// one a project has.
func (s *Server) projectCreate(caller string, pid int, raw json.RawMessage) (any, error) {
	var a projectCreateArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	r, err := s.mainCaller("project-create", caller, "make a project")
	if err != nil {
		return nil, err
	}
	if err := showsAll(a.Name); err != nil {
		return nil, err
	}
	// One at a time, or two asked for the same work at once are both made.
	s.createMu.Lock()
	defer s.createMu.Unlock()
	if err := s.createRefused(r, a); err != nil {
		return nil, err
	}
	noRepo := false
	if a.Project == "" && a.Cwd == "" && r.Role != roles.Harness {
		a.Cwd = s.ownRepo(r)
		noRepo = a.Cwd == ""
	}
	a.by = s.whoseDoing(caller, pid)
	made, err := s.makeProject(caller, a)
	if err != nil {
		if made.Project != "" { // it's there, though its session isn't
			s.logAct(r, loggedAct{Did: "made", Project: made.Project})
		}
		return nil, err
	}
	if noRepo {
		made.Note = strings.TrimSpace(made.Note + " It started in the project's own folder, not a repo, as InOut can't tell which repo yours is in. Its main agent can set one with project_set_repo.")
	}
	did := "made"
	if a.Project != "" {
		did = "carried on in"
	}
	s.logAct(r, loggedAct{Did: did, Project: made.Project})
	return made, nil
}

// createRefused is why the session in r can't make or carry on in the project a
// asks for, whoever allows it.
func (s *Server) createRefused(r store.TabRecord, a projectCreateArgs) error {
	if a.Project == "" && strings.TrimSpace(a.About) == "" && r.Role != roles.Harness {
		return errors.New("say what the project is about, in a sentence or two (about)")
	}
	if s.work != nil && a.Project == "" && !a.New {
		if p, ok := sameWork(claude.OneLine(a.Name), claude.OneLine(a.Ticket), s.work.List(), time.Now()); ok {
			return fmt.Errorf(`%s (%s) looks like the same work: pass project "%s" to carry on in it, or new: true to make a separate project`,
				p.Name, p.ID, p.ID)
		}
	}
	if a.Project != "" && r.Role != roles.Harness && s.tabs.mainID(a.Project) != "" {
		return fmt.Errorf("%s has a main agent already: give it the work with send_to_tab, or post it to its forum", a.Project)
	}
	return nil
}

// ownRepo is the repo tab r's project is in, for a project r makes, "" when
// it isn't known for sure. The home folder isn't taken for one (see keepRepo).
func (s *Server) ownRepo(r store.TabRecord) string {
	p, err := s.project(r.ProjectID)
	if err != nil {
		return ""
	}
	if p.Home != "" {
		return p.Home
	}
	repo, unsure, _ := projectRepo(p, s.tabs.Listed())
	if unsure || repo == homeFolder() || !isFolder(repo) {
		return ""
	}
	return repo
}

// showsAll is why name, a session's for something of the user's, can't be used: there's
// something in it that they couldn't see.
func showsAll(name string) error {
	if first := unseen.First(name); first != "" {
		return fmt.Errorf("the name has characters in it that don't show, which the user couldn't see. The first is %s: take them out", first)
	}
	return nil
}

// checkProject checks what a asks for before anything is made, tidying what it's
// about, and gives its name and its main agent's role.
func (s *Server) checkProject(a *projectCreateArgs) (string, roles.Role, error) {
	if s.work == nil {
		return "", roles.Role{}, errors.New("projects aren't loaded")
	}
	name := unseen.TypedLine(a.Name)
	if err := work.NameTooLong(name); err != nil {
		return "", roles.Role{}, err
	}
	roleName := a.Role
	switch {
	case name == "" && a.Project == "":
		return "", roles.Role{}, errors.New("a project needs a name")
	case a.Shape == "planned" && a.Role != "" && a.Role != plannerRole:
		return "", roles.Role{}, errors.New("a planned project's main agent is a planner")
	case a.Shape == "planned":
		roleName = plannerRole
	case a.Shape != "single":
		return "", roles.Role{}, errors.New(`shape is "single" or "planned"`)
	case a.Role == "":
		return "", roles.Role{}, errors.New("a single-session project needs a role")
	}
	role, err := startableRole(roleName)
	if err != nil {
		return "", roles.Role{}, err
	}
	if a.Cwd != "" {
		if fi, err := os.Stat(a.Cwd); err != nil || !fi.IsDir() {
			return "", roles.Role{}, fmt.Errorf("no folder %s", a.Cwd)
		}
	}
	a.About = strings.TrimSpace(strings.ReplaceAll(a.About, "\r\n", "\n"))
	if err := settings.CheckAbout(a.About); err != nil {
		return "", roles.Role{}, err
	}
	if _, err := saidPrompt(a.Prompt); err != nil {
		return "", roles.Role{}, err
	}
	if a.Agent != "" || a.Model != "" {
		if _, err := s.chooseForAgent(agent.Pick{Agent: a.Agent, Model: a.Model}, roles.Role{}, ""); err != nil {
			return "", roles.Role{}, err
		}
	}
	if err := s.tabs.plainClaude(); err != nil {
		return "", roles.Role{}, fmt.Errorf("%w, and a project's main agent runs on it, so nothing was made", err)
	}
	return name, role, nil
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
	name, role, err := s.checkProject(&a)
	if err != nil {
		return projectCreated{}, err
	}
	if a.Project != "" {
		return s.carryOnIn(opener, a, name, role)
	}
	p, err := s.newProject(name, claude.OneLine(a.Ticket), time.Now())
	if err != nil {
		return projectCreated{}, err
	}
	s.setAbout(p.ID, a.About)
	if err := s.setProjectAgent(p.ID, a.Agent, a.Model); err != nil {
		return projectCreated{Project: p.ID}, fmt.Errorf("made project %s but couldn't save its agent, so its session wasn't started: %w", p.ID, err)
	}
	cwd := a.Cwd
	if cwd == "" {
		cwd = paths.ProjectDir(p.ID)
	}
	tab, err := s.openSession(opener, role, Opening{Cwd: cwd, Prompt: a.Prompt, Key: "main", Title: name,
		Project: p.ID, Root: true, PlacedBy: a.by, ByUser: opener == ""})
	if err != nil {
		return projectCreated{Project: p.ID}, fmt.Errorf("made project %s but couldn't start its session: %w", p.ID, err)
	}
	if err := s.work.SetMain(p.ID, tab.Record.ID); err != nil {
		return projectCreated{}, err
	}
	s.keepRepo(p, a.Cwd)
	// A planned project's main agent has started, so its forum shows. A
	// one-session project is just its session: it has no forum tab until
	// something posts (the spec's "Main agents and workstreams", which is
	// more specific than the session tree's "a post or a main agent").
	if a.Shape == "planned" {
		s.openForumFor(p.ID)
	}
	return projectCreated{Project: p.ID, Tab: tab.Record.ID, Note: s.createdNote(role, p.ID, a)}, nil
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
	if s.tabs.isHeldAside(mainID) {
		return projectCreated{}, fmt.Errorf("%s's main agent can't be reached until InOut restarts", p.ID)
	}
	if mainID != "" && old == nil {
		return projectCreated{}, fmt.Errorf("%s's main agent is still coming back; try again shortly", p.ID)
	}
	if err := s.restoreProject(p.ID); err != nil {
		return projectCreated{}, err
	}
	s.setAbout(p.ID, a.About)
	if err := s.setProjectAgent(p.ID, a.Agent, a.Model); err != nil {
		return projectCreated{}, err
	}
	if name == "" {
		name = p.Name
	}
	o := Opening{Cwd: a.Cwd, Prompt: a.Prompt, Title: name, PlacedBy: a.by, ByUser: opener == ""}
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
	s.keepRepo(p, a.Cwd)
	if err := s.work.Touch(p.ID, s.now()); err != nil {
		log.Printf("server: can't mark %s active: %v", p.ID, err)
	}
	if a.Shape == "planned" {
		s.openForumFor(p.ID)
	}
	return projectCreated{Project: p.ID, Tab: tab.ID, Note: s.createdNote(role, p.ID, a)}, nil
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
func (s *Server) projectGrow(caller string, pid int, raw json.RawMessage) (any, error) {
	var a struct {
		Brief string `json:"brief"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(a.Brief) == "" {
		return nil, errors.New("project_grow needs a brief")
	}
	if _, err := saidPrompt(a.Brief); err != nil {
		return nil, err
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
		Title: p.Name, PlacedBy: s.whoseDoing(caller, pid)})
	if err != nil {
		return nil, err
	}
	s.openForumFor(p.ID) // its main agent, a planner, has started
	return planner.ID, nil
}

// setKey gives tab id key; a name made from its old key and title follows.
func (s *Server) setKey(id, key string) {
	change := func(rec *store.TabRecord) bool {
		if rec.Name == strings.TrimSpace(rec.Key+" "+rec.Title) {
			rec.Name = strings.TrimSpace(key + " " + rec.Title)
		}
		rec.Key = key
		return true
	}
	s.updateListed(id, change)
}

// updateListed changes the record of tab id, or of one still to be brought
// back.
func (s *Server) updateListed(id string, change func(*store.TabRecord) bool) {
	if !s.tabs.updateReturning(id, change) {
		s.tabs.update(id, change)
	}
}

// moveRefused is why tab id can't go to project, whoever asks.
func (s *Server) moveRefused(id, project string) error {
	r, listed := s.tabs.listedRecord(id) // one still coming back moves too
	switch {
	case id == "":
		return errors.New("no tab id given")
	case !listed || !r.InBar():
		return fmt.Errorf("no tab has the id %s", id)
	case r.Role == roles.Harness:
		return errors.New("the harness stays at the top level")
	case r.Kind == "forum":
		return errors.New("a forum tab stays with its project")
	case r.Kind == "board":
		return errors.New("a board tab stays with its project")
	case r.Kind == "notes":
		return errors.New("a notes tab stays where it is")
	case r.Server != "":
		return errors.New("a dev server's tab stays with its project")
	}
	if project != "" {
		p, err := s.project(project)
		if err != nil {
			return err
		}
		if p.Archived {
			return fmt.Errorf("project %s is archived, so no tab can be moved into it", project)
		}
	}
	return nil
}

// moveTab is move-tab: tab id and the tabs under it go to project ("" is
// the top level). A project's main agent moved to a project with none
// becomes its main agent; moved to one that has one it joins as an
// ordinary session under that main agent, its own sessions staying under
// it. Moved to the top level it is no one's main agent and loses key main.
// Project.Main follows on both sides. An archived target is refused, and a
// project left with no sessions is archived. by is the tab of the agent that
// asked, "" for the user.
func (s *Server) moveTab(id, project, by string) (any, error) {
	s.mainMu.Lock()
	defer s.mainMu.Unlock()
	if err := s.moveRefused(id, project); err != nil {
		return nil, err
	}
	// The main agents among the tabs moving, and the projects they leave.
	list := s.tabs.Listed()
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
	target := ""
	if project != "" && len(mains) > 0 {
		if target = mainIn(list, project); target == "" {
			// One that can't be reached comes back at the next start, as its
			// main agent still.
			if held := s.tabs.mainID(project); s.tabs.isHeldAside(held) {
				target = held
			}
		}
	}
	// The repo each was in, for one that is left empty.
	repos := map[string]string{}
	for pid := range left {
		if p, err := s.project(pid); err == nil {
			repos[pid], _, _ = projectRepo(p, list)
		}
	}
	moved := s.tabs.MoveToProject(id, project, by)
	if by == "" {
		from := map[string]string{}
		for _, t := range list {
			if slices.Contains(moved, t.Record.ID) {
				from[t.Record.ID] = t.Record.ProjectID
			}
		}
		s.sayMoved(from)
	}
	for _, m := range mains {
		if m.ProjectID != "" && mainIn(s.tabs.Listed(), m.ProjectID) == "" {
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
			if t, ok := s.tabs.listedRecord(target); ok {
				opener.Session = t.ClaudeSession
			}
			s.updateListed(m.ID, func(rec *store.TabRecord) bool {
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
	// A project the tabs left with no session goes to the archive, and what
	// is left of it (its forum, board and notes) closes. One with any of
	// those on screen, or with something half typed in one, is left to archive
	// itself once it has been quiet.
	archived := false
	for pid := range left {
		if p, err := s.project(pid); err != nil || p.Archived || s.staysOpen(p) || s.hasSessions(pid, nil) || s.onScreen(pid) || s.holdsDraft(pid) {
			continue
		}
		if _, err := s.archiveAndClose(pid, repos[pid], "", whyArchived, nil); err != nil {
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

// hasSessions is whether project has a tab of its own left, one still to be
// brought back or out of reach included: any but its forum, board and notes
// and a plugin's permanent one, which InOut opens itself. Those in but don't
// count.
func (s *Server) hasSessions(project string, but map[string]bool) bool {
	for _, r := range s.tabs.allRecords() {
		if r.ProjectID != project || but[r.ID] || r.Closing || r.Kind == "forum" || r.Kind == "board" || r.Kind == "notes" {
			continue
		}
		if r.InBar() || r.FloatShell {
			return true
		}
	}
	return false
}

// holdsDraft is whether a tab of project has something half typed.
func (s *Server) holdsDraft(project string) bool {
	return slices.ContainsFunc(s.tabs.List(), func(t *Tab) bool { return t.Record.ProjectID == project && t.Record.Draft })
}

// onScreen is whether a window shows a tab of project.
func (s *Server) onScreen(project string) bool {
	return slices.ContainsFunc(s.tabs.List(), func(t *Tab) bool {
		return t.Record.ProjectID == project && s.shownInWindow(t.Record.ID)
	})
}

// archiveProject archives project id and closes its tabs and its float's
// shells (the window asked A first about the running ones). Its folder
// stays, and so does the repo its tabs were in, for when it is restored
// without them.
func (s *Server) archiveProject(id string, from *client) error {
	p, err := s.project(id)
	if err != nil {
		return err
	}
	repo, _, _ := projectRepo(p, s.tabs.Listed())
	_, err = s.archiveAndClose(id, repo, "", whyArchived, from)
	return err
}

// projectClose is project-close: the harness or any main agent closes
// project {project}, an id or a name, which a project's main agent leaves out
// for its own. It refuses while any other tab in it is busy or can't be closed (see
// closeBlocked). Otherwise the project is archived and its tabs closed, the
// main agent's last.
func (s *Server) projectClose(caller string, raw json.RawMessage) (any, error) {
	var a struct {
		Project   string `json:"project"`
		Confirmed string `json:"confirmed"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	s.mainMu.Lock()
	defer s.mainMu.Unlock()
	r, err := s.mainCaller("project-close", caller, "close a project")
	if err != nil {
		return nil, err
	}
	named := a.Project
	if named == "" && r.Role != roles.Harness {
		named = r.ProjectID
	}
	if named == "" {
		return nil, errors.New("project_close needs a project")
	}
	p, err := s.projectNamed(named, false)
	if err != nil {
		return nil, err
	}
	id := p.ID
	if p.Archived {
		return nil, fmt.Errorf("%s is archived already", id)
	}
	confirmed := quoted(a.Confirmed)
	about, yes := s.saidYesTo("project-close", caller)
	if yes {
		confirmed = yesInWindow
	}
	if blocked := s.closeBlocked(id, r.ID, confirmed != ""); len(blocked) > 0 {
		return nil, fmt.Errorf("can't close %s yet: %s", id, strings.Join(blocked, ", "))
	}
	// As for closing one's tab, only a yes in the window will do.
	if using := s.devUsedOutside(s.tabs.allRecords(), id, r.ID, true); len(using) > 0 && (!yes || !reflect.DeepEqual(about, any(using))) {
		if yes {
			return nil, errChangedMeanwhile
		}
		return nil, needsYes{error: errors.New("its dev servers are in use")}
	}
	listed := s.tabs.Listed()
	repo, _, _ := projectRepo(p, listed)
	for _, t := range listed { // while their records are there
		if t.Record.ProjectID == id && t.Record.InBar() {
			s.acted(r.ID, t.Record.ID, "closed", confirmed)
		}
	}
	answers := len(s.tabsWhere(func(r store.TabRecord) bool { return r.ProjectID == id && s.answering(r) }))
	n, err := s.archiveAndClose(id, repo, r.ID, whyFinished, nil)
	if err != nil {
		return nil, err
	}
	s.logAct(r, loggedAct{Did: "archived", Project: id, Confirmed: confirmed})
	s.resendTabs()
	answer := fmt.Sprintf("closed %s: %d tabs", id, n)
	if answers > 0 {
		answer += fmt.Sprintf(" (%d of them once they've given their closing answers, in a minute at most)", answers)
	}
	if s.isStanding(p) {
		answer += " (a standing project, so it stays archived on the next launch)"
	}
	return answer, nil
}

// closeBlocked is why project can't be closed yet, in bar order: each tab
// whose Claude, or one in a float over it, is working, waiting on the user or
// only just started, or that has something half typed, and each the server can't close (its program is still
// starting, or it's out of reach). One still to be brought back can be
// closed. What caller's own Claude is doing doesn't count, nor, once the user
// has confirmed it, does something half typed.
func (s *Server) closeBlocked(project, caller string, confirmed bool) (why []string) {
	listed := map[string]bool{}
	// Listed first, so a tab that starts meanwhile is refused, not missed.
	for _, t := range s.tabs.Listed() {
		listed[t.Record.ID] = true
	}
	all := s.tabs.allRecords()
	slices.SortFunc(all, byOrder)
	calledFor := s.calledFor()
	floats := map[string][]store.TabRecord{}
	for _, r := range all {
		if r.FloatOf != "" {
			floats[r.FloatOf] = append(floats[r.FloatOf], r)
		}
	}
	for _, r := range all {
		if r.ProjectID != project || r.Closing || r.PanelOf != "" || r.FloatOf != "" {
			continue
		}
		name := tabTitle(r)
		switch {
		case listed[r.ID]:
		case s.tabs.isHeldAside(r.ID):
			why = append(why, name+" can't be reached, so it can't be closed")
			continue
		default:
			why = append(why, name+" is starting")
			continue
		}
		running := floats[r.ID]
		if r.ID != caller {
			running = append([]store.TabRecord{r}, running...)
		}
		if calledFor[r.ID] && r.ID != caller {
			why = append(why, name+waitingOnUser) // such as a decision it's blocked on
		}
		// A key that moves about InOut's own tabs marks them too.
		if !confirmed && !ownKind(r) && r.ID != caller && slices.ContainsFunc(running, func(c store.TabRecord) bool {
			t := s.tabs.Get(c.ID)
			return t != nil && halfTyped(t)
		}) {
			why = append(why, name+" "+errHeldDraft.Error()+" (ask the user, then pass confirmed, a short quote of what they said to allow it)")
		}
		if !confirmed && slices.ContainsFunc(running, func(c store.TabRecord) bool { return c.Kind == agentKind && c.Said == nil }) {
			why = append(why, name+" may be working, as InOut can't see what it's doing (ask the user, then pass confirmed, a short quote of what they said to allow it)")
		}
		for _, c := range running {
			if t := s.tabs.Get(c.ID); t != nil && c.Kind != "claude" && c.Kind != agentKind && c.Said != nil && ended(c.Said) && shellAtPrompt(c, t.Term) {
				continue // a command that failed, with the shell waiting for the next
			}
			if doing := sessionBusy(c); doing != "" && !slices.Contains(why, name+doing) {
				why = append(why, name+doing)
			}
		}
	}
	return why
}

const waitingOnUser = " is waiting on the user"

// sessionBusy is what r's agent is doing that closing its tab would cut
// short, to follow the tab's name, or "".
func sessionBusy(r store.TabRecord) string {
	var state claude.State
	if c := doing(r); c != nil {
		if state = c.State; state != claude.Working {
			state, _ = c.Shows()
		}
	}
	switch {
	case state == claude.Working:
		return " is working"
	case state == claude.NeedsYou:
		return waitingOnUser
	case state == claude.Error, state == claude.Paused:
		return " has stopped part way through"
	case r.Claude == nil && r.Kind == "claude" && r.Resume == "":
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

// archiveAndClose archives project id by hand and closes its tabs, those
// still to be brought back and its float's own included, and gives how many
// were in the bar. repo is the repo they were in. The main agent's closes
// last: once the others have gone, or after closeWait and any closing answers
// (closeSoon, which tells window from), or at once when the
// server stops. When it is asker, the tab that asked, it closes no sooner
// than answerWait from now. why is what the tab history says. The tabs are noted as closing before the
// archive, so nothing they still do brings the project back (see
// noteActivity).
func (s *Server) archiveAndClose(id, repo, asker, why string, from *client) (int, error) {
	p, err := s.project(id)
	if err != nil {
		return 0, err
	}
	if p.Repo == "" && repo != p.LastRepo {
		if err := s.work.SetLastRepo(id, repo); err != nil {
			return 0, err
		}
	}
	list := s.tabs.Listed()
	main, inBar := mainIn(list, id), 0
	var tabs, floats []string
	s.closingMu.Lock()
	for _, t := range list {
		r := t.Record
		if r.ProjectID != id || !r.InBar() && !r.FloatShell && !r.SpaceTab() {
			continue
		}
		if r.InBar() {
			inBar++
		}
		tabs = append(tabs, r.ID)
		s.closing[r.ID] = closingTab{main: r.ID == main, why: why}
	}
	for _, t := range list { // what's done in one meanwhile doesn't bring the project back either
		if r := t.Record; r.FloatOf != "" && slices.Contains(tabs, r.FloatOf) {
			floats = append(floats, r.ID)
			s.closing[r.ID] = closingTab{why: why}
		}
	}
	s.closingMu.Unlock()
	if err := s.work.ArchiveAt(id, s.now()); err != nil {
		s.closingMu.Lock()
		for _, tab := range append(floats, tabs...) {
			delete(s.closing, tab)
		}
		s.closingMu.Unlock()
		return 0, err
	}
	s.dropHeld(id, "")
	for _, t := range s.tabs.Listed() {
		// One of its own that opened after the list was taken: what opened it
		// may have looked before the archive.
		if r := t.Record; r.ProjectID == id && projectsOwn(r) && !slices.Contains(tabs, r.ID) {
			go s.tabs.CloseFor(r.ID, why)
		}
	}
	for _, id := range tabs {
		if id == asker && id != main {
			go func() { // once it has the answer
				select {
				case <-s.done:
				case <-time.After(answerWait):
				}
				s.tabs.CloseFor(id, why)
			}()
		} else if id != main {
			// Close writes to the holder, which a stuck tab may not read.
			go s.closeSoon(id, why, from, true, nil)
		}
	}
	if main == "" {
		return inBar, nil
	}
	go func() {
		start := time.Now()
		held := start // when one last waited for closing answers
		waiting := func() bool {
			if main == asker && time.Since(start) < answerWait {
				return true
			}
			left := slices.DeleteFunc(slices.Clone(tabs), func(id string) bool { return id == main || s.tabs.Get(id) == nil })
			if slices.ContainsFunc(left, s.closesAfter) {
				held = time.Now()
			}
			return len(left) > 0 && time.Since(held) < closeWait
		}
		for waiting() {
			select {
			case <-s.done:
				s.tabs.CloseFor(main, why)
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
		s.closeSoon(main, why, from, true, nil)
	}()
	return inBar, nil
}

// closingTab is a tab being closed with its project: whether it's the main
// agent's, and why, for the tab history.
type closingTab struct {
	main bool
	why  string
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
	mains := map[string]string{}
	s.closingMu.Lock()
	for id, c := range s.closing {
		if c.main {
			mains[id] = c.why
		}
	}
	s.closingMu.Unlock()
	s.holdMu.Lock()
	ask := map[string]*closingHold{}
	for id, h := range s.holds { // these wait no longer
		if h.sure {
			mains[id] = h.why
		} else {
			ask[id] = h
		}
	}
	s.holdMu.Unlock()
	for id, h := range ask {
		if _, why := s.wentOn(id, h); why == "" {
			mains[id] = h.why
		}
	}
	if len(mains) == 0 {
		return
	}
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		var wg sync.WaitGroup
		for id, why := range mains {
			wg.Add(1)
			go func() { defer wg.Done(); s.tabs.CloseFor(id, why) }()
		}
		wg.Wait()
	}()
	select {
	case <-closed:
	case <-time.After(time.Second):
	}
}

// searchConversations is the lines of A's prompts and the harness's replies
// in the conversations of sessions started in folder that have query (any
// case), each as "<date> A: <line>" or "<date> harness: <line>" with the date
// the conversation started: newest conversation first, leaving out session
// current, at most historyMatches lines.
func searchConversations(r conversation.Reader, folder, query, current string) []string {
	list, _, _ := r.List(conversation.Query{Cwd: folder})
	slices.SortFunc(list, func(a, b conversation.Source) int { return b.Modified.Compare(a.Modified) })
	query = strings.ToLower(query)
	var out []string
	for _, src := range list {
		if src.ID == current {
			continue
		}
		out = searchConversation(r, src.Path, query, out)
		if len(out) >= historyMatches {
			return out[:historyMatches]
		}
	}
	return out
}

// searchConversation adds to out the matching lines of one conversation (see
// searchConversations), query being in lower case.
func searchConversation(r conversation.Reader, path, query string, out []string) []string {
	date := ""
	// What can't be read has nothing to give.
	_, _ = r.Read(path, 0, conversation.Everything, func(e *conversation.Entry) bool {
		if date == "" && !e.Time.IsZero() {
			date = e.Time.Format(time.DateOnly)
		}
		who := map[conversation.Role]string{conversation.RoleUser: "A", conversation.RoleAgent: "harness"}[e.Role]
		if who == "" || e.Queued {
			return true
		}
		for _, l := range strings.Split(e.Words(), "\n") {
			if l = strings.TrimSpace(l); l != "" && strings.Contains(strings.ToLower(l), query) {
				out = append(out, date+" "+who+": "+cut(l, historyWidth))
			}
		}
		return len(out) < historyMatches
	})
	return out
}

// cut is s cut to at most n characters, with "..." when cut.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "..."
}
