// Package stage says how far along a session's work is, from what git and its
// last test run show and nothing else. It never says further than that. It uses
// only the standard library, as scripts/testkeep builds with it.
package stage

import (
	"fmt"
	"strings"
)

// The stages, as a session's row says them.
const (
	Plan   = "plan"
	Build  = "build"
	Test   = "test"
	Passed = "passed"
	Batch  = "batch"
	In     = "in"
)

// Run is a run of tests that has ended: the tree of the files it ran on, when
// it ended (unix seconds), how many tests ran, and how many are failing on that
// tree, in it or in a run before it.
type Run struct {
	Tree    string `json:"tree"`
	At      int64  `json:"at"`
	Tests   int    `json:"tests"`
	Failing int    `json:"failing,omitempty"`
	// Broke is that a package didn't build there, or stopped outside a test.
	Broke bool `json:"broke,omitempty"`
	// Root is the top of the checkout it ran in.
	Root string `json:"root,omitempty"`
}

// Facts is what git says of a worktree.
type Facts struct {
	Branch string // "HEAD" when it's on none
	Files  int    // how many have changes that aren't committed, new ones too
	Mid    bool   // part way through a merge, a rebase or the like
	Made   bool   // it has commits made in this worktree that aren't merged, or its last work was
	Docs   bool   // every file changed since its work was last merged is a .md one
	Tree   string // of the files as they are now, "" when it wasn't needed
	In     string // the branch everything committed is in: main, else a batch, else ""
}

// Stage is how far along the work is, why in a few words, and when the tests it
// goes by ended, 0 when it doesn't go by any. The zero Stage is none at all.
type Stage struct {
	Name, Why string
	At        int64
}

// Of is the stage f and the last run of tests show.
func Of(f Facts, r Run) Stage {
	left := ""
	switch {
	case f.Mid:
		left = "a merge or rebase isn't finished"
	case f.Files > 0:
		left = count(f.Files, "file") + " not committed"
	}
	switch {
	case f.Branch == "" || trunk(f.Branch) || isBatch(f.Branch):
		return Stage{}
	case !f.Made && f.Files == 0:
		return Stage{Name: Plan, Why: "no file changed yet"}
	case f.Docs:
		return Stage{Name: Plan, Why: "only .md files changed so far"}
	case left == "" && isBatch(f.In):
		return Stage{Name: Batch, Why: "its last commit is in " + f.In}
	case left == "" && f.In != "":
		return Stage{Name: In, Why: "its last commit is in " + f.In}
	}
	ran := r.Tree != "" && r.Tree == f.Tree
	switch {
	case ran && r.Failing > 0:
		return Stage{Name: Test, Why: count(r.Failing, "test") + " failing", At: r.At}
	case ran && r.Broke:
		return Stage{Name: Test, Why: "a test run broke before it finished", At: r.At}
	case ran && r.Tests > 0 && left != "":
		return Stage{Name: Test, Why: passed(r.Tests) + ", " + left, At: r.At}
	case ran && r.Tests > 0:
		return Stage{Name: Passed, Why: passed(r.Tests) + " on what's committed", At: r.At}
	}
	why := "everything is committed"
	if left != "" {
		why = left
	}
	if r.Tree != "" {
		return Stage{Name: Build, Why: why + ", changed since its last tests"}
	}
	return Stage{Name: Build, Why: why + ", no test run seen"}
}

func passed(n int) string {
	if n == 1 {
		return "the 1 test it ran passed"
	}
	return fmt.Sprintf("the %d tests it ran passed", n)
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func trunk(branch string) bool { return branch == "main" || branch == "master" }

// isBatch is whether branch gathers finished work: batch-6 or batch-13b, not
// a piece of work named after one.
func isBatch(branch string) bool {
	n, ok := strings.CutPrefix(branch, "batch-")
	digits := strings.TrimLeft(n, "0123456789")
	return ok && digits != n && (digits == "" || len(digits) == 1 && digits[0] >= 'a' && digits[0] <= 'z')
}
