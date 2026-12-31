package decisions

import (
	"path/filepath"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// noFolder is the findFolder that no decision is in.
const noFolder = "-"

// findIn is the one store folder a linked decision is looked for in, as an id
// is only its own within a repository, and what to call that place. It is the
// asking project's repo; for a project with no repo, where that project's
// decision of the id is; and with neither said, the current tab's repo.
func findIn(w world, s showing) (folder, where string) {
	repo := s.repo
	if repo == "" && s.project != "" {
		for _, l := range w.every {
			if l.Decision.ID == s.find && l.Decision.Project == s.project {
				return filepath.Join(w.root, l.Repo), s.project
			}
		}
		return noFolder, s.project
	}
	if repo == "" {
		repo = w.tabs[s.tab].Project
	}
	if repo == "" {
		return noFolder, ""
	}
	// Only the folder's name is wanted, which the home folder is no part of.
	dir, err := store.Dir("/", repo)
	if err != nil {
		return noFolder, ""
	}
	key := filepath.Base(dir)
	where = store.RepoName(key)
	if s.repo != "" {
		where = filepath.Base(s.repo)
	}
	return filepath.Join(w.root, key), where
}
