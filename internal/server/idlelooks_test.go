package server

import (
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// A look at a tab finds its .git once, for its branch and its worktree both.
func TestALookFindsGitOnce(t *testing.T) {
	setup(t)
	repo := gitRepo(t, "oven")
	tree := filepath.Join(filepath.Dir(repo), filepath.Base(repo)+"-kiln")
	gitIn(t, repo, "worktree", "add", "-q", tree, "-b", "kiln-fix")
	var looks, finds atomic.Int64
	factsPlace = func(cwd string) gitPlace {
		if cwd == tree {
			looks.Add(1)
		}
		return gitPlaceOf(cwd)
	}
	gitDirOf = func(cwd string) (string, string) {
		if cwd == tree {
			finds.Add(1)
		}
		return findGitDir(cwd)
	}
	t.Cleanup(func() { factsPlace, gitDirOf = gitPlaceOf, findGitDir })
	ts := newTabs(t)
	id := mustNew(t, ts, "shell", tree, "")
	eventually(t, busy, "the tab to know its branch and worktree", func() bool {
		ts.refreshFacts(id, true)
		tab := ts.Get(id)
		w := tab.Record.Worktree
		return tab.Branch == "kiln-fix" && w != nil && w.Dir == tree && w.Branch == "kiln-fix"
	})
	ts.refreshFacts(id, true)
	// A look that runs by itself may be part way, so they're compared until it isn't.
	for range 100 {
		if finds.Load() == looks.Load() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if looks.Load() == 0 || finds.Load() != looks.Load() {
		t.Errorf("its .git was looked for %d times in %d looks, want one each", finds.Load(), looks.Load())
	}
}
