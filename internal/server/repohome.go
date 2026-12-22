package server

import "github.com/AaronMachin/inout/internal/work"

// repoOfProject is project p's repo: the one it is the home of, else the one
// chosen for it or worked out from its tabs in list (see projectRepo).
func repoOfProject(p work.Project, list []*Tab) string {
	if p.Home != "" {
		return p.Home
	}
	repo, _, _ := projectRepo(p, list)
	return repo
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
