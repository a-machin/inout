// Package gitstate says whether what's in a folder's git checkout is committed.
package gitstate

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/perflog"
)

// wait is how long git may take. A test gives it less.
var wait = 30 * time.Second

// State is what git says of a checkout. Files is how many files have changes
// that aren't committed, new ones included, and Mid what it's in the middle of:
// "merge", "rebase", "cherry-pick" or "revert", "" for nothing. Repo is false
// for a folder in no checkout, a bare repo's included.
type State struct {
	Repo  bool
	Files int
	Mid   string
}

// Clean reports whether everything is committed.
func (s State) Clean() bool { return s.Repo && s.Files == 0 && s.Mid == "" }

// Of is the state of the checkout dir is in. In the checkout at home new files
// aren't counted: looking for them reads the whole home folder. An error is git
// not saying, so nothing is known.
func Of(ctx context.Context, dir, home string) (State, error) {
	root, gitDir, err := checkout(dir)
	if err != nil || root == "" {
		return State{}, err
	}
	untracked := "--untracked-files=all"
	if real, err := filepath.EvalSymlinks(home); err == nil && real == root {
		untracked = "--untracked-files=no"
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	defer perflog.Ran("git")()
	cmd := exec.CommandContext(ctx, "git", "-C", root, "--no-optional-locks", "status", "--porcelain", "-z", untracked,
		"--", ".", ":(exclude).nvim/fterm") // InOut's own notes
	// It never goes on to a repo above root.
	cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(root), "LC_ALL=C")
	cmd.WaitDelay = time.Second // a program git started may keep its output open
	out, err := cmd.Output()
	if err != nil {
		return State{}, err
	}
	return State{Repo: true, Files: files(string(out)), Mid: mid(gitDir)}, nil
}

// files is how many files git's status, NUL separated, lists.
func files(status string) int {
	n := 0
	fields := strings.Split(status, "\x00")
	for i := 0; i < len(fields); i++ {
		if len(fields[i]) < 4 {
			continue
		}
		n++
		if strings.ContainsAny(fields[i][:2], "RC") {
			i++ // the name it had follows
		}
	}
	return n
}

// checkout is the top of the checkout dir is in and its git folder, found
// without git, both "" when it's in none.
func checkout(dir string) (root, gitDir string, err error) {
	at, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", "", err
	}
	for {
		dotgit := filepath.Join(at, ".git")
		info, err := os.Stat(dotgit)
		switch {
		case err == nil && !info.IsDir():
			gitDir, err := linked(at, dotgit)
			return at, gitDir, err
		case err == nil && there(dotgit, "HEAD"): // else git doesn't take it for a repo
			return at, dotgit, nil
		case there(at, "HEAD") && there(at, "objects"):
			return "", "", nil // a bare repo, or inside a .git
		}
		up := filepath.Dir(at)
		if up == at {
			return "", "", nil
		}
		at = up
	}
}

// linked is the git folder that dotgit, a worktree's or a submodule's file in
// root, names.
func linked(root, dotgit string) (string, error) {
	data, err := os.ReadFile(dotgit)
	if err != nil {
		return "", err
	}
	path, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !ok {
		return "", errors.New(dotgit + " names no git folder")
	}
	if path = strings.TrimSpace(path); !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	return path, nil
}

// mid is what the checkout with git folder gitDir is in the middle of.
func mid(gitDir string) string {
	for _, m := range []struct{ file, what string }{
		{"rebase-merge", "rebase"}, {"rebase-apply", "rebase"}, // first, as a rebase that conflicts can have a CHERRY_PICK_HEAD too
		{"MERGE_HEAD", "merge"}, {"CHERRY_PICK_HEAD", "cherry-pick"}, {"REVERT_HEAD", "revert"},
	} {
		if there(gitDir, m.file) {
			return m.what
		}
	}
	return ""
}

func there(parts ...string) bool {
	_, err := os.Stat(filepath.Join(parts...))
	return err == nil
}
