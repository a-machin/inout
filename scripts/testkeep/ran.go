package main

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/stage"
)

// treeWait is how long git may take over the tree of what's tested.
const treeWait = 10 * time.Second

// treeOf is the tree of the files in the checkout at root, "" when git doesn't
// say: then InOut isn't told what this run was of.
func treeOf(root string) string {
	ctx, cancel := context.WithTimeout(context.Background(), treeWait)
	defer cancel()
	tree, err := stage.Tree(ctx, root)
	if err != nil {
		return ""
	}
	return tree
}

// failing is what a session's runs left failing on one tree.
type failing struct {
	Tree  string   `json:"tree"`
	Tests []string `json:"tests,omitempty"`
}

// stillFailing adds what failed in this run to what its session had failing on
// the same tree, takes off what passed, and is how many are left. So a run of
// one test that passes doesn't hide another that failed.
func stillFailing(dir, tree string, this record, args []string, failed bool) int {
	name := strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			return c
		}
		return '-'
	}, this.Session)
	path := filepath.Join(dir, "failing", name+".json")
	var was failing
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &was)
	}
	left := map[string]bool{}
	if was.Tree == tree {
		for _, t := range was.Tests {
			left[t] = true
		}
	}
	// One part of a test passing doesn't say the rest of it does.
	if !partOnly(args) {
		for pkg, r := range this.Packages {
			for _, t := range r.Pass {
				delete(left, pkg+" "+t)
			}
		}
	}
	broke := "run: " + strings.Join(args, " ")
	delete(left, broke)
	failures := this.failures()
	for _, f := range failures {
		left[f.pkg+" "+f.test] = true
	}
	if failed && len(failures) == 0 { // it didn't build, or stopped outside a test
		left[broke] = true
	}
	now := failing{Tree: tree, Tests: slices.Sorted(maps.Keys(left))}
	if b, err := json.Marshal(now); err == nil && os.MkdirAll(filepath.Dir(path), 0o700) == nil {
		put(path, string(b))
	}
	return len(left)
}

// partOnly is whether args pick parts of tests, as -run TestX/a does.
func partOnly(args []string) bool {
	for i, a := range args {
		name, value, has := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !strings.HasPrefix(a, "-") || !slices.Contains([]string{"run", "skip", "test.run", "test.skip"}, name) {
			continue
		}
		if !has && i+1 < len(args) {
			value = args[i+1]
		}
		if strings.Contains(value, "/") {
			return true
		}
	}
	return false
}

// ran is what InOut is told of this run beside its failures, nil for nothing:
// when the files changed while it ran, when no test did (go had the answers
// already, or none was picked) and none is failing, and when it passed but
// scripts/test has more of the run to come.
func (s *summary) ran(before, after string, failing int, now time.Time) *stage.Run {
	if s.Changed = s.Changed || before == "" || before != after || s.Tree != "" && s.Tree != before; s.Changed {
		return nil
	}
	s.Tree, s.Failing = before, max(s.Failing, failing)
	if s.Failing == 0 && (s.Ran == 0 || os.Getenv("INOUT_TEST_MORE") != "") {
		return nil
	}
	return &stage.Run{Tree: before, At: now.Unix(), Tests: s.Ran, Failing: s.Failing}
}
