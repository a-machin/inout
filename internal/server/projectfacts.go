package server

import (
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/AaronMachin/inout/internal/repos"
	"github.com/AaronMachin/inout/internal/work"
)

// repoTab is what one of a project's tabs says about its repo: the repo
// it is in, whether that is a git repo (a harness folder is not), and
// whether it is the project's main tab.
type repoTab struct {
	Repo string
	Git  bool
	Main bool
}

// guessRepo is a project's repo: the stored one when A chose it, else the
// main tab's when that is in git, else the git repo most tabs are in (a tie
// goes to the one that comes first in tabs), else "". seen is the sorted
// distinct git repos when there are two or more, else nil. The guess is
// unsure when it comes from tabs in more than one repo. home, the home folder,
// can be a repo of its own (for dotfiles), and then every folder outside other
// repos is in it: it only counts when it's the only one.
func guessRepo(stored, home string, tabs []repoTab) (repo string, unsure bool, seen []string) {
	other := slices.ContainsFunc(tabs, func(t repoTab) bool { return t.Git && t.Repo != "" && t.Repo != home })
	count := map[string]int{}
	var order []string
	mainRepo := ""
	for _, t := range tabs {
		if !t.Git || t.Repo == "" || other && t.Repo == home {
			continue
		}
		if count[t.Repo] == 0 {
			order = append(order, t.Repo)
		}
		count[t.Repo]++
		if t.Main && mainRepo == "" {
			mainRepo = t.Repo
		}
	}
	if len(order) >= 2 {
		seen = slices.Sorted(slices.Values(order))
	}
	if stored != "" {
		return stored, false, seen
	}
	if mainRepo != "" {
		return mainRepo, false, seen
	}
	for _, r := range order {
		if repo == "" || count[r] > count[repo] {
			repo = r
		}
	}
	return repo, len(seen) >= 2, seen
}

// projectRepo is project p's repo as guessRepo works it out from its sessions
// and shells in list (by Order), or the one kept from when it was last
// archived while neither A nor a tab gives one. Its forum, notes and board
// tabs start in the home folder, so they don't count.
func projectRepo(p work.Project, list []*Tab) (repo string, unsure bool, seen []string) {
	main := mainIn(list, p.ID)
	var tabs []repoTab
	for _, tab := range list {
		if r := tab.Record; r.ProjectID == p.ID && r.InBar() && !ownKind(r) {
			tabs = append(tabs, repoTab{Repo: r.Repo, Git: tab.RepoGit, Main: r.ID == main})
		}
	}
	repo, unsure, seen = guessRepo(p.Repo, homeFolder(), tabs)
	if repo == "" {
		repo = p.LastRepo
	}
	return repo, unsure, seen
}

// homeReal keeps each home folder's path with its links followed, as git
// gives a repo's.
var homeReal sync.Map

// homeFolder is the home folder as git names it, "" when there's none.
func homeFolder() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if real, ok := homeReal.Load(home); ok {
		return real.(string)
	}
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		return home
	}
	homeReal.Store(home, real)
	return real
}

// keepRepo stores the repo folder cwd is in as project p's, when it has none
// stored, so there's nothing to guess. The home folder isn't taken for one:
// every folder outside other repos is in it.
func (s *Server) keepRepo(p work.Project, cwd string) {
	if cwd == "" || p.Repo != "" || p.Home != "" {
		return
	}
	root, _ := repos.Root(cwd)
	if root == "" || root == homeFolder() {
		return
	}
	if err := s.work.SetRepo(p.ID, root); err != nil {
		log.Printf("server: can't keep %s's repo: %v", p.ID, err)
	}
}
