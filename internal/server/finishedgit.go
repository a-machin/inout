package server

// This file is what finished.go asks git: whether the folders a session worked
// in have work of its own that isn't committed or isn't merged. It only reads.

import (
	"bytes"
	"context"
	"errors"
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
	mains    []string // those of mainRefs it has, one for each commit they are at
	branch   string
	why      string // what git couldn't say, "" when it said it all
}

// spot is a checkout a session worked in, or may have.
type spot struct {
	linked   bool            // it's a worktree of its own, not the repo's first, which sessions share
	home     bool            // it was there last, or its tab is
	files    []string        // those it changed with its edit tools
	branches map[string]bool // those it saw checked out there
}

// leftInFolders is what the folders a session worked in say is left: cwd,
// where it has been, and where it changed files. known has those looked at
// already.
func leftInFolders(ctx context.Context, cwd string, d deeds, known map[string]folderState) (holds, unsure []string) {
	home, _ := os.UserHomeDir()
	realHome := home
	if real, err := filepath.EvalSymlinks(home); err == nil {
		realHome = real
	}
	spots, lost := map[string]*spot{}, map[string]string{} // lost has branches by a folder that has gone
	add := func(dir string) *spot {
		root, linked := checkout(dir)
		if root == "" {
			return &spot{branches: map[string]bool{}}
		}
		if spots[root] == nil {
			spots[root] = &spot{linked: linked, branches: map[string]bool{}}
		}
		return spots[root]
	}
	for _, dir := range []string{cwd, d.cwd} {
		if _, err := os.Stat(dir); err == nil {
			add(dir).home = true
		}
	}
	for p := range d.sat {
		if p.branch == "" || p.branch == "HEAD" || p.branch == "main" || p.branch == "master" {
			add(p.cwd)
			continue
		}
		if _, err := os.Stat(p.cwd); err != nil {
			lost[p.branch] = filepath.Base(p.cwd)
		} else {
			add(p.cwd).branches[p.branch] = true
		}
	}
	for dir := range d.went {
		add(dir)
	}
	for f := range d.edited {
		dir, name := filepath.Split(f)
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			f = filepath.Join(real, name)
		}
		s := add(dir)
		s.files = append(s.files, f)
	}
	// Git isn't run in a home folder that's a repo: it can take seconds there.
	if s := spots[realHome]; s != nil {
		delete(spots, realHome)
		if tracksAny(realHome, s.files) {
			unsure = append(unsure, "it changed files that git keeps in the home folder, where InOut doesn't look")
		}
	}
	roots := slices.Sorted(maps.Keys(spots))
	if len(roots) > mostFolders {
		roots = roots[:mostFolders]
		unsure = append(unsure, fmt.Sprintf("it worked in more than %d folders", mostFolders))
	}
	if len(roots) == 0 {
		for _, name := range lost {
			unsure = append(unsure, "a folder it worked in has gone: "+name)
		}
	}
	maybe := func(why string) {
		if !slices.Contains(unsure, why) { // two worktrees of a repo have the same branches
			unsure = append(unsure, why)
		}
	}
	for _, root := range roots {
		at, name := spots[root], filepath.Base(root)
		own := at.linked && (at.home || len(at.files) > 0)
		st, ok := known[root]
		if !ok {
			st = lookAt(ctx, root)
			known[root] = st
		}
		if st.why != "" {
			maybe(st.why + " in " + name)
			continue
		}
		its, others := 0, 0
		for _, c := range st.changed {
			switch {
			case own, slices.ContainsFunc(at.files, func(f string) bool {
				return f == c || strings.HasSuffix(c, "/") && strings.HasPrefix(f, c)
			}):
				its++
			case changedDuring(c, d):
				others++
			}
		}
		if its > 0 {
			holds = append(holds, counted(its, "file")+" not committed in "+name)
		} else if others > 0 {
			maybe("there are uncommitted changes in " + name + " that may be its own")
		}
		// Any other branch may be somebody else's, so only what was committed
		// while it was going counts, and it's never sure.
		branches := maps.Clone(at.branches)
		if st.unmerged > 0 && (own || len(at.files) > 0) {
			holds = append(holds, counted(st.unmerged, "commit")+" on "+st.branch+" not in the main branch")
		} else if st.unmerged > 0 {
			branches[st.branch] = true
		}
		for b := range lost {
			branches[b] = true
		}
		for b := range d.made {
			branches[b] = true
		}
		if st.unmerged == 0 || len(at.files) > 0 || own {
			delete(branches, st.branch) // said above
		}
		for _, b := range slices.Sorted(maps.Keys(branches)) {
			ref := "refs/heads/" + b
			if b == st.branch {
				ref = "HEAD"
			} else if _, err := gitSays(ctx, root, "rev-parse", "--verify", "--quiet", ref); err != nil {
				if no := (*exec.ExitError)(nil); !errors.As(err, &no) || no.ExitCode() != 1 {
					maybe("git couldn't say what is merged in " + name)
				}
				continue // deleted, or of another repo
			}
			n, err := commitsOn(ctx, root, ref, st.mains, "--since="+d.first.Format(time.RFC3339), "--until="+d.last.Add(time.Minute).Format(time.RFC3339))
			if n > 0 && ref != "HEAD" && squashed(ctx, root, ref, st.mains) { // lookAt asked that of HEAD
				n = 0
			}
			if err != nil {
				maybe("git couldn't say what is merged in " + name)
			} else if n > 0 {
				maybe(counted(n, "commit") + " on " + b + ", made while it was going, not in the main branch")
			}
		}
		if d.stashed {
			out, err := gitSays(ctx, root, "stash", "list", "--format=%ct")
			if err != nil {
				maybe("git couldn't say what is stashed in " + name)
			}
			for _, line := range strings.Fields(out) {
				if n, err := strconv.ParseInt(line, 10, 64); err != nil || during(time.Unix(n, 0), d) {
					maybe("a git stash in " + name + " may be its own")
				}
			}
		}
	}
	return holds, unsure
}

// tracksAny reports whether git keeps any of files in the checkout at root,
// from its index, without running git. It says so too when it can't tell.
func tracksAny(root string, files []string) bool {
	if len(files) == 0 {
		return false
	}
	index, err := os.ReadFile(filepath.Join(root, ".git", "index"))
	if err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	if len(index) < 8 || index[7] > 3 {
		return true // from version 4 the paths aren't written in full
	}
	return slices.ContainsFunc(files, func(f string) bool {
		rel, err := filepath.Rel(root, f)
		return err == nil && bytes.Contains(index, []byte(rel+"\x00"))
	})
}

// during reports whether at is while the session d is of was going.
func during(at time.Time, d deeds) bool {
	return d.first.IsZero() || !at.Before(d.first.Add(-time.Second)) && !at.After(d.last.Add(time.Minute))
}

// changedDuring reports whether path, which has changes, may have been
// changed by the session d is of: it was last written while that was going,
// or it's gone and nothing says when.
func changedDuring(path string, d deeds) bool {
	info, err := os.Lstat(strings.TrimSuffix(path, "/"))
	return err != nil || during(info.ModTime(), d)
}

// checkout is the top folder of the checkout dir is in, and whether that is a
// worktree of its own and not the repo's first, which sessions share. "" is
// outside git. A folder that has gone goes by the nearest one over it. It runs
// nothing.
func checkout(dir string) (root string, linked bool) {
	if !filepath.IsAbs(dir) {
		return "", false
	}
	for {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			dir = real
			break
		}
		if up := filepath.Dir(dir); up != dir {
			dir = up
			continue
		}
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

// lookAt asks git about the checkout at root.
func lookAt(ctx context.Context, root string) (st folderState) {
	out, err := gitSays(ctx, root, "status", "--porcelain", "-z", "--untracked-files=normal")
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
	refs, err := gitSays(ctx, root, append([]string{"for-each-ref", "--format=%(objectname) %(refname)"}, mainRefs...)...)
	if err != nil || strings.TrimSpace(refs) == "" {
		return folderState{why: "there's no main branch to tell what is merged"}
	}
	seen := map[string]bool{}
	for line := range strings.Lines(refs) {
		if at, ref, ok := strings.Cut(strings.TrimSpace(line), " "); ok && !seen[at] {
			seen[at], st.mains = true, append(st.mains, ref)
		}
	}
	if st.unmerged, err = commitsOn(ctx, root, "HEAD", st.mains); err != nil {
		return folderState{why: "git couldn't say what is merged"}
	}
	if st.unmerged > 0 && squashed(ctx, root, "HEAD", st.mains) {
		st.unmerged = 0
	}
	st.branch = branchOf(root)
	return st
}

// commitsOn is how many commits of ref are in none of mains, of those that
// only asks for.
func commitsOn(ctx context.Context, root, ref string, mains []string, only ...string) (int, error) {
	args := append(append([]string{"rev-list", "--count"}, only...), ref, "--not")
	out, err := gitSays(ctx, root, append(args, mains...)...)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

// squashed reports whether one of mains has every file as the branch ref left
// it, which is how it looks once the branch was squashed into one commit.
func squashed(ctx context.Context, root, ref string, mains []string) bool {
	for _, in := range mains {
		names, err := gitSays(ctx, root, "diff", "--no-ext-diff", "--no-renames", "--name-only", "-z", in+"..."+ref)
		if err != nil {
			continue // they share no history
		}
		files := strings.FieldsFunc(names, func(r rune) bool { return r == 0 })
		if len(files) > 500 {
			continue
		}
		if len(files) == 0 {
			return true
		}
		if _, err := gitSays(ctx, root, append([]string{"--literal-pathspecs", "diff", "--no-ext-diff", "--quiet", in, ref, "--"}, files...)...); err == nil {
			return true
		}
	}
	return false
}

// gitSays runs git in root without writing anything there, or starting the
// watcher a repo can ask for.
func gitSays(ctx context.Context, root string, args ...string) (string, error) {
	return gitSaysIn(ctx, gitWait, root, args...)
}

// gitSaysIn is gitSays for a command that may take as long as most.
func gitSaysIn(ctx context.Context, most time.Duration, root string, args ...string) (string, error) {
	defer perflog.Ran("git")()
	ctx, cancel := context.WithTimeout(ctx, most)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root, "--no-optional-locks", "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Env = gitEnv()
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	return string(out), err
}
