package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	// mixed is that some of the branch's own line of work was in what it merged
	// last, so a failure there may be the branch's own.
	mixed bool
}

// findBase is the commit that st's branch started from: where its own line of
// commits meets main's or a batch's, whichever is nearest. Going by the line,
// not by what a branch contains, a branch that has since been merged there
// still started where it left. One that has merged main or a batch in starts at
// what it merged last, unless its own work went there since the merge before.
// If it went there earlier the start still moves, and is mixed.
// main has nothing it started from: there it's the commit before the change.
func findBase(dir string, st gitState) start {
	line := func(ref string) []string {
		out, err := git(dir, "rev-list", "--first-parent", ref, "--")
		if err != nil {
			return nil
		}
		return strings.Fields(out)
	}
	own := line("HEAD")
	if st.branch == "main" {
		return before(st, own)
	}
	merged := map[string][]string{} // what each merge on it brought in
	merges, _ := git(dir, "rev-list", "--first-parent", "--merges", "--parents", "HEAD", "--")
	for _, l := range strings.Split(merges, "\n") {
		if c := strings.Fields(l); len(c) > 2 {
			merged[c[0]] = c[2:]
		}
	}
	refs, _ := git(dir, "for-each-ref", "--format=%(refname:short)", "refs/heads/main", "refs/heads/batch-*")
	var best start
	nearest, tip := -1, 0
	for _, ref := range strings.Fields(refs) {
		if ref == st.branch {
			continue
		}
		theirs := line("refs/heads/" + ref)
		at := map[string]int{}
		for i, c := range theirs {
			at[c] = i
		}
		d, i, mixed := meets(dir, own, merged, at)
		if d >= 0 && (nearest < 0 || d < nearest || d == nearest && i < tip) {
			best = start{name: ref, commit: theirs[i], away: away(theirs, i), mixed: mixed}
			nearest, tip = d, i
		}
	}
	if best.commit == "" { // a repo with no main
		return before(st, own)
	}
	return best
}

// meets is where own, a branch's line of commits, last met another's: how far
// down own, and where on the other line, whose commits are at. -1 is never.
// mixed is that what own had before then was partly there already.
func meets(dir string, own []string, merged map[string][]string, at map[string]int) (d, i int, mixed bool) {
	for d, c := range own {
		if i, ok := at[c]; ok {
			return d, i, false
		}
		for _, m := range merged[c] {
			i, ok := at[m]
			if !ok || d+1 >= len(own) {
				continue
			}
			// The first commit of its own, if it had one before this merge. When
			// that isn't in there, none of its work is.
			first := ""
			for _, c := range own[d+1:] {
				if _, theirs := at[c]; theirs {
					break
				}
				first = c
			}
			if first == "" {
				return d, i, false
			}
			if _, err := git(dir, "merge-base", "--is-ancestor", first, m); err != nil {
				return d, i, false
			}
			// It is. If it went there since the merge before, that merge is the
			// start. Otherwise this one is, with some of its work in it.
			shared, _ := git(dir, "merge-base", own[d+1], m)
			if _, theirs := at[shared]; theirs {
				return d, i, true
			}
		}
	}
	return -1, 0, false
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
