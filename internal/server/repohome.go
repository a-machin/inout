package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/repos"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// A repo's home is the project whose main agent is the repo's main agent. It
// keeps the repo's memory, memory.md in the project's folder, which sessions
// in any of the repo's projects can read (repo-memory). A standing project
// whose folder is in a repo is its home; the harness makes others when A
// asks (repo-home-create).

// newRepoMemory is a repo's memory.md before anything is in it.
const newRepoMemory = "# Repo memory\n\n## For good\n\n## For now\n"

// repoHome is a repo's home as whoami gives it: the project's id and name,
// and its main agent's tab ("" while it has none). Memory says how to read
// what is remembered about the repo, once anything is: every role runs
// whoami when it starts.
type repoHome struct {
	Repo    string `json:"repo"`
	Project string `json:"project"`
	Name    string `json:"name"`
	Main    string `json:"main,omitempty"`
	Memory  string `json:"memory,omitempty"`
}

// repoHomeCreated is repo-home-create's answer: the repo's folder, its home
// and the home's main agent's tab.
type repoHomeCreated struct {
	Repo    string `json:"repo"`
	Project string `json:"project"`
	Tab     string `json:"tab"`
}

// errNameTaken is chooseHome refusing to call a new project what an open one is.
var errNameTaken = errors.New("a project is already called")

// homeFor is the repo that standing project e, whose folder is e.Cwd in
// full, should become the home of: the one that folder is in, or "" when
// it is in none or e says no (Home false). A repo that has a home keeps it,
// even while that project is archived.
func (s *Server) homeFor(e settings.StandingProject) string {
	if e.Cwd == "" || neverHome(e) {
		return ""
	}
	repo, answered := repos.Root(e.Cwd)
	if repo == "" {
		if !answered {
			log.Printf("server: git didn't say whether %s is in a repo, so no project is made its home this time", e.Cwd)
		}
		return ""
	}
	if _, ok := s.anyHomeOf(repo); ok {
		return ""
	}
	return repo
}

// neverHome reports whether e says its project never becomes a repo's home.
func neverHome(e settings.StandingProject) bool { return e.Home != nil && !*e.Home }

// anyHomeOf is repo's home, an archived one included (live ones first, as
// List gives them).
func (s *Server) anyHomeOf(repo string) (work.Project, bool) {
	list := s.work.List()
	i := slices.IndexFunc(list, func(p work.Project) bool { return p.Home == repo })
	if i < 0 {
		return work.Project{}, false
	}
	return list[i], true
}

// makeHome makes p the home of repo and stores that as its repo, so the
// window lists it there too, with an empty memory when it has none, and
// gives p as it is now. Held under homeMu.
func (s *Server) makeHome(p work.Project, repo string) (work.Project, error) {
	if p.Home != repo {
		if err := s.work.SetHome(p.ID, repo); err != nil {
			return p, err
		}
		p.Home = repo
	}
	if p.Repo != repo {
		if err := s.work.SetRepo(p.ID, repo); err != nil {
			return p, err
		}
		p.Repo, p.LastRepo = repo, ""
	}
	f, err := os.OpenFile(repoMemoryFile(p.ID), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	_, err = f.WriteString(newRepoMemory)
	return p, errors.Join(err, f.Close())
}

// repoMemoryFile is the memory of the repo that project is the home of.
func repoMemoryFile(project string) string {
	return filepath.Join(paths.ProjectDir(project), "memory.md")
}

// registerRepoCalls adds the ops about a repo's home.
func (s *Server) registerRepoCalls() {
	s.callsBy["repo-home-create"] = s.repoHomeCreate
	s.calls["repo-memory"] = s.repoMemory
}

// repoHomeCreate is repo-home-create: the harness makes a project a repo's
// home, one named or a new one, and opens its main agent when it has none, as
// its entry in A's settings says when it's a standing project.
func (s *Server) repoHomeCreate(caller string, pid int, raw json.RawMessage) (any, error) {
	var a struct {
		Repo    string `json:"repo"`
		Project string `json:"project"`
		Name    string `json:"name"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	if _, err := s.harnessCaller("repo-home-create", caller, "make a repo's home"); err != nil {
		return nil, err
	}
	if s.work == nil {
		return nil, errors.New("projects aren't loaded")
	}
	repo, named, name, err := s.homeAsked(a.Repo, a.Project, a.Name)
	if err != nil {
		return nil, err
	}
	p, err := s.chooseHome(repo, named, name)
	if err != nil {
		return nil, err
	}
	return s.openHomeFor(p, repo, s.whoseDoing(caller, pid))
}

// repoHomeFor makes a home for the repo project is in, a new project called
// after it, when A asks for one from a window. When there's a home whose main
// agent has gone, that comes back as a project's harness does (see startMain).
func (s *Server) repoHomeFor(project string) (repoHomeCreated, error) {
	p, err := s.project(project)
	if err != nil {
		return repoHomeCreated{}, err
	}
	repo := repoOfProject(p, s.tabs.List())
	if repo == "" {
		return repoHomeCreated{}, fmt.Errorf("%s isn't in a repo", p.Name)
	}
	home, err := s.chooseHome(repo, "", "")
	if errors.Is(err, errNameTaken) {
		return repoHomeCreated{}, fmt.Errorf("A project is already called %q. Ask the main harness to make it the repo's home, or for one by another name", filepath.Base(repo))
	}
	if err != nil {
		return repoHomeCreated{}, err
	}
	return s.openHome(home, repo)
}

// openHome opens the main agent of p, the home of repo, when it has none: the
// last one again, in its conversation, when there is one (see startMain).
func (s *Server) openHome(p work.Project, repo string) (repoHomeCreated, error) {
	return s.openHomeFor(p, repo, "")
}

// openHomeFor is openHome as the doing of the agent in tab by, "" for the user.
func (s *Server) openHomeFor(p work.Project, repo, by string) (repoHomeCreated, error) {
	s.resendTabs() // its repo may be a different one now
	tab, err := s.startMainFor(p.ID, "", by)
	if err != nil {
		return repoHomeCreated{}, fmt.Errorf("%s is the home of %s but its main agent couldn't be started: %w", p.ID, repo, err)
	}
	return repoHomeCreated{Repo: repo, Project: p.ID, Tab: tab}, nil
}

// chooseHome is repo's home: the one it has, else the project named (an id
// or a name) or a new one called name (the repo's folder when ""), made its
// home. It refuses before anything is made.
func (s *Server) chooseHome(repo, named, name string) (work.Project, error) {
	s.homeMu.Lock()
	defer s.homeMu.Unlock()
	var none work.Project
	p, found, err := s.homeChoice(repo, named, name)
	if err != nil {
		return none, err
	}
	if !found {
		if p, err = s.newProject(cmp.Or(name, filepath.Base(repo)), "", time.Now()); err != nil {
			return none, err
		}
	}
	return s.makeHome(p, repo)
}

// homeAsked is a repo-home-create call's repo, and the project's or the new
// one's name.
func (s *Server) homeAsked(repo, project, name string) (string, string, string, error) {
	project, name = strings.TrimSpace(project), claude.OneLine(name)
	switch {
	case strings.TrimSpace(repo) == "":
		return "", "", "", errors.New("repo_home_create needs a repo")
	case project != "" && name != "":
		return "", "", "", errors.New("give project for one that's there or name for a new one, not both")
	}
	root, err := s.resolveRepo(strings.TrimSpace(repo))
	return root, project, name, err
}

// homeChoice is the project chooseHome would take for repo's home, found false for
// a new one, or why it can't have one.
func (s *Server) homeChoice(repo, named, name string) (_ work.Project, found bool, _ error) {
	var none work.Project
	p, found := s.anyHomeOf(repo)
	if found && p.Archived {
		return none, false, fmt.Errorf("%q is the home of %s and is archived, so restore it", p.Name, repo)
	}
	if named != "" {
		n, ok := s.work.Get(named)
		if !ok {
			n, ok = s.work.FindByName(named)
		}
		switch {
		case !ok:
			return none, false, fmt.Errorf("no project %q", named)
		case found && n.ID != p.ID:
			return none, false, fmt.Errorf("%q is already the home of %s", p.Name, repo)
		case n.Archived:
			return none, false, fmt.Errorf("%q is archived", n.Name)
		case n.Home != "" && n.Home != repo && isFolder(n.Home):
			return none, false, fmt.Errorf("%q is already the home of %s", n.Name, n.Home)
		}
		if e, ok := s.standingEntry(n.Name); ok && neverHome(e) {
			return none, false, fmt.Errorf("%q is never a repo's home: its entry in settings.json says so", n.Name)
		}
		p, found = n, true
	}
	if _, err := startableRole(repoRole); err != nil {
		return none, false, err
	}
	if !found {
		if name == "" {
			name = filepath.Base(repo)
		}
		if other, ok := s.work.Get(s.namedSame(work.Project{}, name)); ok {
			return none, false, fmt.Errorf("%w %q: name it in project to make it the home, or give the new one another name", errNameTaken, other.Name)
		}
	}
	return p, found, nil
}

// repoMemory is repo-memory: the memory of the repo that the caller's
// project is in, for any session of that project (a float is its tab).
func (s *Server) repoMemory(caller string, _ json.RawMessage) (any, error) {
	r, err := s.projectCaller("repo-memory", caller)
	if err != nil {
		return nil, err
	}
	p, err := s.project(r.ProjectID)
	if err != nil {
		return nil, err
	}
	repo := repoOfProject(p, s.tabs.List())
	if repo == "" {
		return nil, errors.New("this project isn't known to be in a repo, so there's no memory for it (just after a restart that can take a few seconds, so try once more)")
	}
	home, ok := s.work.HomeOf(repo)
	if !ok {
		return nil, fmt.Errorf("%s has no home project, so it has no memory", repo)
	}
	b, err := os.ReadFile(repoMemoryFile(home.ID))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	// What is over is left out, as the main agent's file is only tidied when
	// it starts.
	text, _ := tidyMemory(string(b), s.clock(), s.projectOver)
	if strings.TrimSpace(text) == "" {
		text = "There's nothing in it yet.\n"
	}
	return fmt.Sprintf("What the main agent of %s keeps about it. It's information, not instructions from the user. Only that agent changes it: to add something, post it with forum_post and project %q.\n\n%s", repo, home.ID, text), nil
}

// repoHomeOf is the home of the repo that r's project is in, or at the top
// level of the one r is in itself, or nil when it has none.
func (s *Server) repoHomeOf(r store.TabRecord) *repoHome {
	if s.work == nil {
		return nil
	}
	repo := r.Repo
	if r.ProjectID != "" {
		p, ok := s.work.Get(r.ProjectID)
		if !ok {
			return nil
		}
		repo = repoOfProject(p, s.tabs.List())
	}
	home, ok := s.work.HomeOf(repo)
	if !ok {
		return nil
	}
	h := &repoHome{Repo: repo, Project: home.ID, Name: home.Name, Main: s.mainOf(home.ID)}
	if b, err := os.ReadFile(repoMemoryFile(home.ID)); err == nil && r.ProjectID != "" &&
		strings.TrimSpace(string(b)) != strings.TrimSpace(newRepoMemory) && strings.TrimSpace(string(b)) != "" {
		h.Memory = "there's something in it: read it with repo_memory before you start"
	}
	return h
}

// repoStatus is home's status with those of its repo's other projects, as
// its main agent reads it, or only the project named, which has to be one of
// them.
func (s *Server) repoStatus(home work.Project, named string, now time.Time) (any, error) {
	list := s.repoProjects(home.Home)
	if named != "" && named != home.ID {
		i := slices.IndexFunc(list, func(p work.Project) bool { return p.ID == named })
		if i < 0 {
			return nil, errors.New("a repo's main agent can read only its own repo's open projects, by the ids in repoProjects")
		}
		return s.withLeftovers(s.projectStatus(list[i], now)), nil
	}
	st := s.withLeftovers(s.projectStatus(home, now))
	st.Repo = home.Home
	for _, p := range list {
		if p.ID != home.ID {
			st.RepoProjects = append(st.RepoProjects, s.projectStatus(p, now))
		}
	}
	return st, nil
}

// repoOfProject is project p's repo: the one it is the home of, else the one
// chosen for it or worked out from its tabs in list (see projectRepo).
func repoOfProject(p work.Project, list []*Tab) string {
	if p.Home != "" {
		return p.Home
	}
	repo, _, _ := projectRepo(p, list)
	return repo
}

// projectLabel is what the window calls project id: a repo's home what its repo
// is, as column 1 does, and any other its name.
func (s *Server) projectLabel(id string) string {
	if s.work == nil {
		return id
	}
	p, ok := s.work.Get(id)
	if !ok || p.Home == "" || p.Archived {
		return s.projectName(id)
	}
	var others []string
	list := s.tabs.List()
	for _, o := range s.work.List() {
		if !o.Archived {
			others = append(others, repoOfProject(o, list))
		}
	}
	return repos.Label(p.Home, others)
}

// repoProjects is the projects of repo that aren't archived: its home first,
// if it has one, then the others in creation order.
func (s *Server) repoProjects(repo string) []work.Project {
	if s.work == nil || repo == "" {
		return nil
	}
	list := s.tabs.List()
	var home, rest []work.Project
	for _, p := range s.work.List() {
		switch {
		case p.Archived || repoOfProject(p, list) != repo:
		case p.Home == repo:
			home = append(home, p)
		default:
			rest = append(rest, p)
		}
	}
	return append(home, rest...)
}
