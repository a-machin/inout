package repo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/paths"
)

// Started is a run StartRun made.
type Started struct {
	ID   string // the ISO week, such as 2026-W52, then 2026-W52-2 and on
	Base string // the commit it starts from: main's files, with no history
	Tree string // the folder to edit, holding a copy of every tracked file
}

func runRef(id string) string  { return "refs/heads/run/" + id }
func baseRef(id string) string { return "refs/improve/base/" + id }

// StartRun commits any hand edits, then makes a run for now's week: a branch
// run/<id> of the files as they are, checked out in its own folder, where
// changes can be proposed without touching the real files. It makes the
// run's folder but not its run.json. A run whose folder or branch is there
// already has the id, so the next gets a number after it.
func (r *Repo) StartRun(ctx context.Context, now time.Time) (Started, error) {
	unlock, err := r.lock(ctx)
	if err != nil {
		return Started{}, err
	}
	defer unlock()
	if _, err := r.commit(ctx); err != nil {
		return Started{}, err
	}
	main, err := r.tip(ctx, mainRef)
	if err != nil {
		return Started{}, err
	}
	// What main has from before InOut hid values stays out of the run's files.
	files, err := r.view(ctx, main)
	if err != nil {
		return Started{}, err
	}
	key, err := r.hideKey()
	if err != nil {
		return Started{}, err
	}
	if err := os.MkdirAll(filepath.Join(paths.Improvements(), "runs"), 0o700); err != nil {
		return Started{}, err
	}
	year, week := now.ISOWeek()
	first := fmt.Sprintf("%d-W%02d", year, week)
	id := first
	for n := 2; ; n++ {
		at, err := r.tip(ctx, runRef(id))
		if err != nil {
			return Started{}, err
		}
		if at == "" {
			err := os.Mkdir(paths.ImprovementRun(id), 0o700)
			if err == nil {
				break
			}
			if !errors.Is(err, os.ErrExist) {
				return Started{}, err
			}
		}
		id = fmt.Sprintf("%s-%d", first, n)
	}
	s := Started{ID: id, Tree: filepath.Join(paths.ImprovementRun(id), "tree")}
	// And with no commit before this one, git log in its folder shows none of
	// main's, which may have one too.
	s.Base, err = r.commitTree(ctx, files.tree+"^{tree}", "", "The files run "+id+" started from\n\n"+keyID(key))
	if err == nil {
		_, err = r.git(ctx, "update-ref", baseRef(id), s.Base)
	}
	if err != nil {
		return Started{}, errors.Join(err, os.Remove(paths.ImprovementRun(id)))
	}
	if _, err := r.git(ctx, "worktree", "add", "--quiet", "-b", "run/"+id, s.Tree, s.Base); err != nil {
		return Started{}, err
	}
	// Over the home folder git status leaves untracked files out. In a run's
	// folder they are what the session has added.
	if _, err := runGit(ctx, command{}, s.Tree, "config", "--worktree", "status.showUntrackedFiles", "normal"); err != nil {
		return Started{}, err
	}
	return s, nil
}

// ends are the commits a run's changes lie between.
func (r *Repo) ends(ctx context.Context, id string) (base, head string, err error) {
	if !improve.ValidID(id) {
		return "", "", fmt.Errorf("%q isn't a run id such as 2026-W52", id)
	}
	if _, err := os.Stat(r.dir); errors.Is(err, os.ErrNotExist) {
		return "", "", fmt.Errorf("there is no run %s", id)
	}
	if base, err = r.tip(ctx, baseRef(id)); err != nil {
		return "", "", err
	}
	if head, err = r.tip(ctx, runRef(id)); err != nil {
		return "", "", err
	}
	if base == "" || head == "" {
		return "", "", fmt.Errorf("there is no run %s", id)
	}
	return base, head, nil
}
