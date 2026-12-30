package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/stage"
)

// treeWait is how long git may take over the tree of what's tested.
const treeWait = 3 * time.Second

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

// treesKept is how many trees a worktree's failures are kept for, the last ones
// tested, so that going back to files that failed finds it again.
const treesKept = 50

// failing is what runs in a worktree left failing on one tree: tests, and
// packages and runs that ended without a test failing.
type failing struct {
	Tree  string   `json:"tree"`
	Tests []string `json:"tests,omitempty"` // each with the flags it failed with
	Broke []string `json:"broke,omitempty"`
}

// outcomes is what one run says of its tree.
type outcomes struct {
	packages     map[string]result
	ended, broke map[string]bool
	args         []string
	failed       bool // go's exit code said so
	stopped      bool // from outside, so what didn't end isn't known
	cut          bool // stopped or killed, so there's no line to give for it
}

// failuresFile is where the failures of the worktree at root are kept.
func failuresFile(store, root string) string {
	return filepath.Join(store, "failing", fmt.Sprintf("%x.json", sha256.Sum256([]byte(root))))
}

// stillFailing adds what failed in this run to what was failing on the same
// tree and takes off what passed with the same flags. So a run of one test that
// passes doesn't hide another that failed, or the same one with -race. With
// add it only adds: the files changed as it ran.
func stillFailing(path, tree string, o outcomes, add bool) failing {
	var kept []failing
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &kept)
	}
	tests, broke := map[string]bool{}, map[string]bool{}
	if i := slices.IndexFunc(kept, func(f failing) bool { return f.Tree == tree }); i >= 0 {
		for _, t := range kept[i].Tests {
			tests[t] = true
		}
		for _, t := range kept[i].Broke {
			broke[t] = true
		}
		kept = slices.Delete(kept, i, i+1)
	}
	flags, picked := flagsOf(o.args)
	all := strings.Join(o.args, " ")
	name := func(pkg, what string) string { return pkg + " " + what + "\t" + flags }
	if !add {
		for pkg, r := range o.packages {
			for _, t := range r.Pass {
				if !strings.Contains(picked, "/") { // else only part of it may have run
					delete(tests, name(pkg, t))
				}
			}
		}
		for pkg, passed := range o.ended {
			if passed {
				delete(broke, name(pkg, picked))
				if picked == "" {
					maps.DeleteFunc(broke, func(b string, _ bool) bool {
						return strings.HasPrefix(b, pkg+" ") && strings.HasSuffix(b, "\t"+flags)
					})
				}
			}
		}
		if !o.failed && !o.stopped {
			delete(broke, "run: "+all)
		}
	}
	some := false
	for pkg, r := range o.packages {
		for t := range r.Fail {
			tests[name(pkg, t)], some = true, true
		}
	}
	if !o.stopped {
		for pkg := range o.broke {
			broke[name(pkg, picked)], some = true, true
		}
		if o.failed && !some {
			broke["run: "+all] = true
		}
	}
	now := failing{Tree: tree, Tests: slices.Sorted(maps.Keys(tests)), Broke: slices.Sorted(maps.Keys(broke))}
	if len(now.Tests)+len(now.Broke) > 0 {
		kept = append([]failing{now}, kept...)
	}
	if b, err := json.Marshal(kept[:min(len(kept), treesKept)]); err == nil {
		put(path, string(b))
	}
	return now
}

// count is how many tests are failing, one that fails with different flags once.
func (f failing) count() int {
	names := map[string]bool{}
	for _, t := range f.Tests {
		name, _, _ := strings.Cut(t, "\t")
		names[name] = true
	}
	return len(names)
}

// flagsOf is the flags in args that can change what a test does, such as -race,
// and those that pick tests. Whatever isn't known counts as one that can.
func flagsOf(args []string) (flags, picked string) {
	args = args[slices.Index(args, "test")+1:]
	var does, picks []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			if !strings.HasPrefix(a, ".") && !strings.Contains(a, "/") {
				does = append(does, a)
			}
			continue
		}
		name, value, has := strings.Cut(strings.TrimLeft(a, "-"), "=")
		name = strings.TrimPrefix(name, "test.")
		takes := slices.Contains([]string{"run", "skip", "count", "timeout", "parallel", "p"}, name)
		if takes && !has && i+1 < len(args) {
			i++
			value = args[i]
		}
		switch {
		case name == "run" || name == "skip":
			picks = append(picks, name+"="+value)
		case takes, name == "v", name == "json", name == "failfast":
		default:
			does = append(does, a)
		}
	}
	slices.Sort(does)
	return strings.Join(does, " "), strings.Join(picks, " ")
}

// told keeps what o says and gives InOut what there is to say of it. before and
// after are the tree when the run started and when it ended.
func (r runner) told(store, root, before, after string, o outcomes, line string, s *summary) {
	path := failuresFile(store, root)
	if before == "" || after == "" || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		s.Changed = true
		o.tell(line, nil)
		return
	}
	// One run at a time from here until InOut has it, so that a pass which
	// didn't know of a failure can't arrive after it.
	if lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		defer lock.Close()
		syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
	}
	for _, p := range o.packages {
		s.Ran += len(p.Pass) + len(p.Fail)
	}
	left := stillFailing(path, before, o, before != after)
	if before != after { // which of the two failed isn't known
		stillFailing(path, after, o, true)
	}
	run := s.run(before, after, left, time.Now())
	if run != nil {
		run.Root = root
	}
	o.tell(line, run)
}

// tell gives InOut the line and the run. One that was cut off leaves the line of
// the run before it as it is.
func (o outcomes) tell(line string, run *stage.Run) {
	args := map[string]any{}
	if !o.cut {
		args["text"] = line
	}
	if run != nil {
		args["run"] = run
	}
	if len(args) > 0 {
		tell(os.Getenv("INOUT_SOCKET"), os.Getenv("INOUT_TAB_ID"), args)
	}
}

// run is what InOut is told of this run beside its failures. It's nil when that
// says nothing of the files: nothing is failing, and either they changed as it
// ran, no test did (go had the answers, or none was picked), or scripts/test
// has more of the run to come.
func (s *summary) run(before, after string, left failing, now time.Time) *stage.Run {
	s.Changed = s.Changed || before != after || s.Tree != "" && s.Tree != before
	s.Tree = before
	if len(left.Tests)+len(left.Broke) == 0 && (s.Changed || s.Ran == 0 || os.Getenv("INOUT_TEST_MORE") != "") {
		return nil
	}
	return &stage.Run{Tree: before, At: now.Unix(), Tests: s.Ran, Failing: left.count(), Broke: len(left.Broke) > 0}
}
