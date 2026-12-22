package server

import (
	"log"
	"os"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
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
	for _, e := range list {
		name := strings.TrimSpace(e.Name)
		if name == "" {
			log.Printf("server: standing project %q: it needs a name", e.Name)
			continue
		}
		if e.Cwd != "" {
			e.Cwd = expandHome(e.Cwd)
			if fi, err := os.Stat(e.Cwd); err != nil || !fi.IsDir() {
				log.Printf("server: standing project %q: no folder %s", name, e.Cwd)
				continue
			}
		}
		p, ok := s.work.FindByName(name)
		if ok && p.Archived {
			log.Printf("server: standing project %q: archived, skipped", name)
			continue
		}
		home := p.Home
		if home == "" {
			home = s.homeFor(e.Cwd)
		}
		// The role is checked before anything is made, so a bad one never
		// leaves an empty project behind.
		if _, err := startableRole(mainRole(e.Role, home)); err != nil {
			log.Printf("server: standing project %q: %v", name, err)
			continue
		}
		if !ok {
			var err error
			if p, err = s.work.Create(name, "", time.Now()); err != nil {
				log.Printf("server: standing project %q: %v", name, err)
				continue
			}
		}
		if home != "" {
			var err error
			if p, err = s.makeHome(p, home); err != nil {
				// It still gets its main agent, as any standing project does.
				log.Printf("server: standing project %q: %v", name, err)
			}
		}
		if _, err := s.ensureMain(p, e); err != nil {
			log.Printf("server: standing project %q: %v", name, err)
		}
	}
}

// ensureMain opens p's main agent from e when p has none, and gives its tab
// id ("" when it already had one). A tab still being restored counts as one
// (see Tabs.mainID), and the project's Main field is not trusted, as it may
// name a tab that has gone.
func (s *Server) ensureMain(p work.Project, e settings.StandingProject) (string, error) {
	s.mainMu.Lock()
	defer s.mainMu.Unlock()
	if s.tabs.mainID(p.ID) != "" {
		return "", nil
	}
	role, err := startableRole(mainRole(e.Role, p.Home))
	if err != nil {
		return "", err
	}
	cwd := e.Cwd
	if cwd == "" {
		cwd = paths.ProjectDir(p.ID)
	}
	tab, err := s.openSession("", role, Opening{Cwd: cwd, Prompt: e.Prompt, Key: "main", Title: p.Name,
		Project: p.ID, Root: true, Unowned: true})
	if err != nil {
		return "", err
	}
	if err := s.work.SetMain(p.ID, tab.Record.ID); err != nil {
		return "", err
	}
	return tab.Record.ID, nil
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
