package server

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/unseen"
	"github.com/AaronMachin/inout/internal/work"
)

// A standing project is one A lists in settings so it always exists with a
// main agent: if A closes the agent, or it was never started, the next
// launch starts it again. Projects are matched by name, so one A already
// made by hand is used, not duplicated. An archived one is left alone. One
// whose folder is in a git repo is that repo's home (see repohome.go).

// standingRole is the role a standing project's main agent starts with
// when its entry names none, and repoRole the one it starts with instead
// when the project is a repo's home.
const (
	standingRole = "standing"
	repoRole     = "repo"
)

// ensureStanding makes sure each of list exists with a main agent. An entry
// that can't be used is logged and skipped; the others still run.
func (s *Server) ensureStanding(list []settings.StandingProject) {
	if s.work == nil {
		return
	}
	defer func() { // those just made too
		var names []string
		for _, e := range list {
			names = append(names, e.Name)
		}
		if err := s.work.SetStanding(names); err != nil {
			log.Printf("server: can't mark the standing projects: %v", err)
		}
	}()
	for _, e := range list {
		if err := s.ensureStandingOne(e); err != nil {
			log.Printf("server: standing project %q: %v", strings.TrimSpace(e.Name), err)
		}
	}
}

// ensureStandingOne makes sure standing project e exists with a main agent.
func (s *Server) ensureStandingOne(e settings.StandingProject) error {
	name := strings.TrimSpace(e.Name)
	if name == "" {
		return errors.New("it needs a name")
	}
	if e.Cwd != "" {
		e.Cwd = expandHome(e.Cwd)
		if !isFolder(e.Cwd) {
			return fmt.Errorf("no folder %s", e.Cwd)
		}
	}
	p, err := s.standingProject(name, e)
	if err != nil {
		return err
	}
	_, err = s.ensureMain(p, e)
	return err
}

// standingProject is the project of standing entry e, called name, made
// when there is none, and its repo's home when it should be.
func (s *Server) standingProject(name string, e settings.StandingProject) (work.Project, error) {
	s.homeMu.Lock()
	defer s.homeMu.Unlock()
	p, ok := s.work.FindByName(name)
	if ok && p.Archived {
		return p, errors.New("archived, skipped")
	}
	home := p.Home
	if home == "" || !isFolder(home) {
		// None yet, or its checkout has gone (the folder was renamed, say).
		if repo := s.homeFor(e); repo != "" {
			home = repo
		}
	}
	// The role is checked before anything is made, so a bad one never
	// leaves an empty project behind.
	if _, err := startableRole(mainRole(e.Role, home)); err != nil {
		return p, err
	}
	if !ok {
		var err error
		if p, err = s.newProject(name, "", time.Now()); err != nil {
			return p, err
		}
	}
	if home != "" {
		var err error
		if p, err = s.makeHome(p, home); err != nil {
			// It still gets its main agent, as any standing project does.
			log.Printf("server: standing project %q: %v", name, err)
		}
	}
	return p, nil
}

// standingEntry is the entry in A's settings for a project called name, its
// folder in full.
func (s *Server) standingEntry(name string) (settings.StandingProject, bool) {
	all := s.tabs.cfg().StandingProjects
	i := unseen.IndexAlike(len(all), func(i int) string { return all[i].Name }, name)
	if i < 0 {
		return settings.StandingProject{}, false
	}
	e := all[i]
	e.Cwd = expandHome(e.Cwd)
	return e, true
}

// isFolder reports whether path is a folder that's there.
func isFolder(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// ensureMain opens p's main agent from e when p has none, and gives its tab
// id ("" when it already had one). A tab still being restored counts as one
// (see Tabs.mainID), and the project's Main field is not trusted, as it may
// name a tab that has gone.
func (s *Server) ensureMain(p work.Project, e settings.StandingProject) (string, error) {
	s.mainMu.Lock()
	defer s.mainMu.Unlock()
	return s.ensureMainLocked(p, e, "")
}

// ensureMainLocked is ensureMain with s.mainMu held, as the doing of the agent
// in tab by, "" for none.
func (s *Server) ensureMainLocked(p work.Project, e settings.StandingProject, by string) (string, error) {
	if s.tabs.mainID(p.ID) != "" {
		return "", nil
	}
	if err := s.tabs.harnessNeeds(); err != nil {
		return "", err
	}
	role, err := startableRole(mainRole(e.Role, p.Home))
	if err != nil {
		return "", err
	}
	cwd := e.Cwd
	if cwd == "" {
		cwd = paths.ProjectDir(p.ID)
	}
	s.tidyRepoMemory(p)
	tab, err := s.openSession("", role, Opening{Cwd: cwd, Prompt: s.firstMessage(e.Prompt), Own: true, Key: "main", Title: p.Name,
		Project: p.ID, Root: true, Unowned: true, PlacedBy: by, ByUser: true})
	if err != nil {
		return "", err
	}
	if err := s.work.SetMain(p.ID, tab.Record.ID); err != nil {
		return "", err
	}
	return tab.Record.ID, nil
}

// tidyRepoMemory takes what is over out of the memory p's main agent is about
// to read, when p is a repo's home.
func (s *Server) tidyRepoMemory(p work.Project) {
	if p.Home == "" {
		return
	}
	if err := tidyMemoryIn(paths.ProjectDir(p.ID), s.clock(), s.projectOver); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("server: couldn't tidy the memory of %s: %v", p.Home, err)
	}
}

// mainRole is role, or when that is empty the role of the main agent of a
// project that is the home of repo home ("" for none).
func mainRole(role, home string) string {
	switch {
	case role != "":
		return role
	case home != "":
		return repoRole
	}
	return standingRole
}

// expandHome turns a leading "~" or "~/" into the home folder.
func expandHome(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return home + path[1:]
}
