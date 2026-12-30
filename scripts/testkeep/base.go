package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// gitState is what a run was of.
type gitState struct {
	common string // the git folder all of the repo's worktrees share, "" outside a repo
	root   string
	commit string
	branch string // "HEAD" when it's on none
	clean  bool
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func readState(dir string) gitState {
	out, err := git(dir, "rev-parse", "--path-format=absolute", "--git-common-dir", "--show-toplevel", "HEAD")
	parts := strings.Split(out, "\n")
	if err != nil || len(parts) != 3 {
		return gitState{}
	}
	st := gitState{common: parts[0], root: parts[1], commit: parts[2]}
	st.branch, _ = git(dir, "rev-parse", "--abbrev-ref", "HEAD")
	changed, err := git(dir, "status", "--porcelain")
	st.clean = err == nil && changed == ""
	return st
}

// start is the commit a branch started from.
type start struct {
	name   string // the branch it started from
	commit string
	// away is how many commits before it each commit of that branch is. Those
	// after it aren't there: they may have this change in them.
	away map[string]int
	// itself is a change made on that branch, with none of its own.
	itself bool
	// mixed is that some of the branch's own work is in there already, so a
	// failure there may be the branch's own.
	mixed bool
	// others is that the branch has others' work that isn't in there, so what
	// passes there may have been broken by that.
	others bool
}

// findBase is the commit that st's branch started from: the last one of main or
// a batch that its own line of commits has or has merged, whichever is nearest.
// Going by the line, not by what a branch contains, a branch that has since been
// merged there still started where it left. main has nothing it started from:
// there it's the commit before the change.
func findBase(dir string, st gitState) start {
	list := func(args ...string) []string {
		out, err := git(dir, append(append([]string{"rev-list"}, args...), "--")...)
		if err != nil {
			return nil
		}
		return strings.Fields(out)
	}
	// Of the commit that was tested: the branch may have moved since.
	own := list("--first-parent", st.commit)
	if st.branch == "main" {
		return before(st, own)
	}
	merged := map[string][]string{} // what each merge on it brought in
	merges, _ := git(dir, "rev-list", "--first-parent", "--merges", "--parents", st.commit, "--")
	for _, l := range strings.Split(merges, "\n") {
		if c := strings.Fields(l); len(c) > 2 {
			merged[c[0]] = c[2:]
		}
	}
	refs, _ := git(dir, "for-each-ref", "--format=%(refname:short)", "refs/heads/main", "refs/heads/batch-*")
	var best start
	nearest, tip := -1, 0
	shared := map[string]bool{} // on main's line or a batch's
	for _, ref := range strings.Fields(refs) {
		if ref == st.branch {
			continue
		}
		theirs := list("--first-parent", "refs/heads/"+ref)
		at := map[string]int{}
		for i, c := range theirs {
			at[c], shared[c] = i, true
		}
		d, i := meets(own, merged, at)
		if d >= 0 && (nearest < 0 || d < nearest || d == nearest && i < tip) {
			best = start{name: ref, commit: theirs[i], away: away(theirs, i)}
			nearest, tip = d, i
		}
	}
	if best.commit == "" { // a repo with no main
		return before(st, own)
	}

	// Its own work is what's on its line and no other's. What it had before it
	// was moved onto a batch by a fast-forward or a rebase is only in the reflog.
	mine := own
	if st.branch != "HEAD" {
		log, _ := git(dir, "reflog", "show", "--format=%H", "refs/heads/"+st.branch, "--")
		mine = append(slices.Clone(own), strings.Fields(log)...)
	}
	there := map[string]bool{}
	for _, c := range list(best.commit) {
		there[c] = true
	}
	best.mixed = slices.ContainsFunc(mine, func(c string) bool { return there[c] && !shared[c] })
	ownLine := map[string]bool{}
	for _, c := range own {
		ownLine[c] = !shared[c]
	}
	best.others = slices.ContainsFunc(list(st.commit, "^"+best.commit), func(c string) bool { return !ownLine[c] })
	return best
}

// meets is where own, a branch's line of commits, last met another's, itself or
// by merging it: how far down own, and where on the other line, whose commits
// are at. -1 is never.
func meets(own []string, merged map[string][]string, at map[string]int) (d, i int) {
	for d, c := range own {
		for _, m := range append([]string{c}, merged[c]...) {
			if i, ok := at[m]; ok {
				return d, i
			}
		}
	}
	return -1, 0
}

// before is the commit before the change, on own, the line of commits it's on.
func before(st gitState, own []string) start {
	if len(own) == 0 {
		return start{}
	}
	at := 0
	if st.clean && len(own) > 1 {
		at = 1
	}
	return start{name: st.branch, commit: own[at], away: away(own, at), itself: true}
}

// away is how far each commit of line is before the one at i.
func away(line []string, i int) map[string]int {
	m := make(map[string]int, len(line))
	for j, c := range line[i:] {
		m[c] = j
	}
	return m
}

// where says which commit is n before b's, for the end of "on".
func (b start) where(n int) string {
	from := "this branch started"
	if b.itself {
		from = "this change"
	}
	switch {
	case n > 0:
		return fmt.Sprintf("%s, %s before %s", b.name, count(n, "commit"), from)
	case b.itself:
		return b.name + " before " + from
	}
	return b.name + " where " + from
}

// without says what a run on b leaves out, for the end of where.
func (b start) without() string {
	if b.mixed {
		return ", which has some of this branch's earlier work, or of one it was cut from, in it"
	}
	return ", without your change"
}

// baseTree is where the repo's worktree for -base goes.
func baseTree(common string) string {
	sum := sha256.Sum256([]byte(common))
	return filepath.Join(os.TempDir(), fmt.Sprintf("inout-base-%x", sum[:6]))
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
