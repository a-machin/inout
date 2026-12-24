package server

// This file is what finished.go asks git: whether the folders a session worked
// in have work of its own that isn't committed or isn't merged. It only reads.

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/perflog"
)

// gitWait is how long one git command may take.
const gitWait = 4 * time.Second

// mainRefs are what a branch's work can be merged into.
var mainRefs = []string{"refs/remotes/origin/HEAD", "refs/heads/main", "refs/heads/master", "refs/remotes/origin/main", "refs/remotes/origin/master"}

// folderState is a checkout as git has it.
type folderState struct {
	changed  []string // the files changed and not committed, in full. A new folder is one, with a / at its end
	unmerged int      // the commits in none of mainRefs
	branch   string
	why      string // what git couldn't say, "" when it said it all
}

// leftInFolders is what the folders a session worked in say is left: cwd,
// where it last was, and where it changed files. known has those looked at
// already.
func leftInFolders(ctx context.Context, cwd string, d deeds, known map[string]folderState) (holds, unsure []string) {
	files := map[string][]string{} // those it changed, by checkout
	linked := map[string]bool{}    // whether it's a worktree of its own
	add := func(dir string) string {
		root, own := checkout(dir)
		if root != "" {
			files[root], linked[root] = files[root], own
		}
		return root
	}
	add(cwd)
	if d.cwd != "" {
		add(d.cwd)
	}
	for f := range d.edited {
		dir, name := filepath.Split(f)
		if root := add(dir); root != "" {
			if real, err := filepath.EvalSymlinks(dir); err == nil {
				f = filepath.Join(real, name)
			}
			files[root] = append(files[root], f)
		}
	}
	roots := slices.Sorted(maps.Keys(files))
	if len(roots) > mostFolders {
		roots = roots[:mostFolders]
		unsure = append(unsure, fmt.Sprintf("it changed files in more than %d folders", mostFolders))
	}
	home, _ := os.UserHomeDir()
	for _, root := range roots {
		own, name := linked[root], filepath.Base(root)
		if !own && root == home && len(files[root]) == 0 {
			continue // everything on the computer is in it
		}
		st, ok := known[root]
		if !ok {
			var only []string
			if root == home {
				only = files[root]
			}
			st = lookAt(ctx, root, only)
			if root != home {
				known[root] = st
			}
		}
		if st.why != "" {
			unsure = append(unsure, st.why+" in "+name)
			continue
		}
		its, maybe := 0, 0
		for _, c := range st.changed {
			switch {
			case own, slices.ContainsFunc(files[root], func(f string) bool {
				return f == c || strings.HasSuffix(c, "/") && strings.HasPrefix(f, c)
			}):
				its++
			case changedDuring(c, d):
				maybe++
			}
		}
		if its > 0 {
			holds = append(holds, counted(its, "file")+" not committed in "+name)
		} else if maybe > 0 {
			unsure = append(unsure, "there are uncommitted changes in "+name+" that may be its own")
		}
		// A checkout it changed nothing in is on somebody else's branch.
		if st.unmerged > 0 && (own || len(files[root]) > 0) {
			holds = append(holds, counted(st.unmerged, "commit")+" on "+st.branch+" not in the main branch")
		}
	}
	return holds, unsure
}

// changedDuring reports whether path, which has changes, may have been
// changed by the session d is of: it was last written while that was going,
// or it's gone and nothing says when.
func changedDuring(path string, d deeds) bool {
	info, err := os.Lstat(strings.TrimSuffix(path, "/"))
	if err != nil || d.first.IsZero() {
		return true
	}
	at := info.ModTime()
	return !at.Before(d.first.Add(-time.Second)) && !at.After(d.last.Add(time.Minute))
}

// checkout is the top folder of the checkout dir is in, and whether that is a
// worktree of its own and not the repo's first, which sessions share. "" outside git or for a folder that
// has gone. It runs nothing.
func checkout(dir string) (root string, linked bool) {
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false
	}
	for {
		if info, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir, !info.IsDir()
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", false
		}
		dir = up
	}
}

// lookAt asks git about the checkout at root, about only those files when any
// are given.
func lookAt(ctx context.Context, root string, only []string) (st folderState) {
	args := []string{"status", "--porcelain", "-z"}
	if len(only) > 0 {
		args = append(append(args, "--"), only...)
	}
	out, err := gitSays(ctx, root, args...)
	if err != nil {
		return folderState{why: "git couldn't say what has changed"}
	}
	list := strings.Split(out, "\x00")
	for i := 0; i < len(list); i++ {
		if len(list[i]) < 4 {
			continue
		}
		how, path := list[i][:2], list[i][3:]
		full := filepath.Join(root, path)
		if strings.HasSuffix(path, "/") {
			full += "/"
		}
		st.changed = append(st.changed, full)
		if strings.ContainsAny(how, "RC") {
			i++ // the name it had
		}
	}
	refs, err := gitSays(ctx, root, append([]string{"for-each-ref", "--format=%(refname)"}, mainRefs...)...)
	if err != nil || strings.TrimSpace(refs) == "" {
		return folderState{why: "there's no main branch to tell what is merged"}
	}
	n, err := gitSays(ctx, root, append([]string{"rev-list", "--count", "HEAD", "--not"}, strings.Fields(refs)...)...)
	if err == nil {
		st.unmerged, err = strconv.Atoi(strings.TrimSpace(n))
	}
	if err != nil {
		return folderState{why: "git couldn't say what is merged"}
	}
	st.branch = branchOf(root)
	return st
}

// gitSays runs git in root without writing anything there, or starting the
// watcher a repo can ask for.
func gitSays(ctx context.Context, root string, args ...string) (string, error) {
	defer perflog.Ran("git")()
	ctx, cancel := context.WithTimeout(ctx, gitWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root, "--no-optional-locks", "-c", "core.fsmonitor=false"}, args...)...)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	return string(out), err
}
