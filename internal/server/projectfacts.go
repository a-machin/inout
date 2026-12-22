package server

import (
	"slices"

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
// unsure when nothing is stored and the tabs are in more than one repo.
func guessRepo(stored string, tabs []repoTab) (repo string, unsure bool, seen []string) {
	count := map[string]int{}
	var order []string
	mainRepo := ""
	for _, t := range tabs {
		if !t.Git || t.Repo == "" {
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
	repo = mainRepo
	if repo == "" {
		for _, r := range order {
			if repo == "" || count[r] > count[repo] {
				repo = r
			}
		}
	}
	return repo, len(seen) >= 2, seen
}

// projectRepo is project p's repo as guessRepo works it out from its tabs in
// list (by Order), or the one kept from when it was last archived while
// neither A nor a tab gives one.
func projectRepo(p work.Project, list []*Tab) (repo string, unsure bool, seen []string) {
	main := mainIn(list, p.ID)
	var tabs []repoTab
	for _, tab := range list {
		if r := tab.Record; r.ProjectID == p.ID && r.InBar() {
			tabs = append(tabs, repoTab{Repo: r.Repo, Git: tab.RepoGit, Main: r.ID == main})
		}
	}
	repo, unsure, seen = guessRepo(p.Repo, tabs)
	if repo == "" {
		repo = p.LastRepo
	}
	return repo, unsure, seen
}
