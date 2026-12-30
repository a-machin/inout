package stage

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Failing is what runs of scripts/test in a worktree left failing on one tree:
// tests, and packages and runs that ended without a test failing.
type Failing struct {
	// Tree is "" when git didn't say what was tested: it could be any.
	Tree string `json:"tree"`
	// Each is with the flags it failed with, and when that was known (unix
	// nanoseconds).
	Tests map[string]int64 `json:"tests,omitempty"`
	Broke map[string]int64 `json:"broke,omitempty"`
}

// Count is how many tests are failing, one that fails with different flags once.
func (f Failing) Count() int {
	names := map[string]bool{}
	for t := range f.Tests {
		name, _, _ := strings.Cut(t, "\t")
		names[name] = true
	}
	return len(names)
}

// FailingFile is where scripts/testkeep keeps the failures of the worktree at
// root, in a repo whose git folder is common.
func FailingFile(common, root string) string {
	return filepath.Join(common, "inout-tests", "failing", fmt.Sprintf("%x.json", sha256.Sum256([]byte(root))))
}

// StillFailing is r, or when tests are failing on tree in the linked worktree at
// root, a run that says so. InOut may not have been told of them, as when it was
// restarting, and r would then be the pass before. With a failure on files git
// didn't name it's no run at all, as these may be the files or may not.
func StillFailing(root, tree string, r Run) (Run, error) {
	data, err := os.ReadFile(filepath.Join(root, ".git"))
	if err != nil {
		return Run{}, err
	}
	gitDir := strings.TrimSpace(strings.TrimPrefix(string(data), "gitdir:"))
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(root, gitDir)
	}
	data, err = os.ReadFile(FailingFile(filepath.Dir(filepath.Dir(gitDir)), root))
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	var kept []Failing
	if err == nil {
		err = json.Unmarshal(data, &kept)
	}
	if err != nil {
		return Run{}, err
	}
	for _, f := range kept {
		if len(f.Tests)+len(f.Broke) == 0 {
			continue
		}
		if f.Tree == "" {
			r = Run{}
		}
		if f.Tree != tree {
			continue
		}
		r = Run{Tree: tree, Failing: f.Count(), Broke: len(f.Broke) > 0}
		for _, at := range []map[string]int64{f.Tests, f.Broke} {
			for _, ns := range at {
				r.At = max(r.At, ns/1e9)
			}
		}
		return r, nil
	}
	return r, nil
}
