package main

import (
	"context"
	"encoding/json"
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

type failing = stage.Failing

// outcomes is what one run says of its tree.
type outcomes struct {
	packages     map[string]result
	ended, broke map[string]bool
	dir          string // the folder it ran in, "" for the top
	args         []string
	started      time.Time
	failed       bool // go's exit code said so
	stopped      bool // from outside, so what didn't end isn't known
	cut          bool // stopped or killed, so there's no line to give for it
}

// stillFailing adds what failed in this run to what was failing on the same
// tree and takes off what passed with the same flags. So a run of one test that
// passes doesn't hide another that failed, or the same one with -race. With
// add it only adds: the files changed as it ran.
func stillFailing(path, tree string, o outcomes, add bool, now time.Time) failing {
	var kept []failing
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &kept)
	}
	tests, broke := map[string]int64{}, map[string]int64{}
	if i := slices.IndexFunc(kept, func(f failing) bool { return f.Tree == tree }); i >= 0 {
		maps.Copy(tests, kept[i].Tests)
		maps.Copy(broke, kept[i].Broke)
		kept = slices.Delete(kept, i, i+1)
	}
	flags, picked := flagsOf(o.args)
	all := "run: " + o.dir + " " + strings.Join(o.args, " ")
	// One that failed in another run after this one started stays: this one may
	// have passed it before.
	clear := func(from map[string]int64, what string) {
		if from[what] < o.started.UnixNano() {
			delete(from, what)
		}
	}
	// One that failed on files git didn't name may be of these.
	if i := slices.IndexFunc(kept, func(f failing) bool { return f.Tree == "" }); i >= 0 && tree != "" {
		maps.Copy(tests, kept[i].Tests)
		maps.Copy(broke, kept[i].Broke)
		kept = slices.Delete(kept, i, i+1)
	}
	name := func(pkg, what string) string { return pkg + " " + what + "\t" + flags }
	if !add {
		for pkg, r := range o.packages {
			for _, t := range r.Pass {
				if !strings.Contains(picked, "/") { // else only part of it may have run
					clear(tests, name(pkg, t))
				}
			}
		}
		for pkg, passed := range o.ended {
			if passed {
				clear(broke, name(pkg, picked))
				if picked == "" {
					for b := range broke {
						if strings.HasPrefix(b, pkg+" ") && strings.HasSuffix(b, "\t"+flags) {
							clear(broke, b)
						}
					}
				}
			}
		}
		if !o.failed && !o.stopped {
			clear(broke, all)
		}
	}
	some := false
	for pkg, r := range o.packages {
		for t := range r.Fail {
			tests[name(pkg, t)], some = now.UnixNano(), true
		}
	}
	if !o.stopped {
		for pkg := range o.broke {
			broke[name(pkg, picked)], some = now.UnixNano(), true
		}
		if o.failed && !some {
			broke[all] = now.UnixNano()
		}
	}
	left := failing{Tree: tree, Tests: tests, Broke: broke}
	if len(tests)+len(broke) > 0 {
		kept = append([]failing{left}, kept...)
	}
	if b, err := json.Marshal(kept[:min(len(kept), treesKept)]); err == nil {
		put(path, string(b))
	}
	return left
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
		case name == "timeout", name == "v", name == "json", name == "failfast", name == "count" && value == "1":
		case takes:
			does = append(does, "-"+name+"="+value)
		default:
			does = append(does, a)
		}
	}
	if env := os.Getenv("GOFLAGS"); env != "" {
		does = append(does, "GOFLAGS="+env)
	}
	slices.Sort(does)
	return strings.Join(does, " "), strings.Join(picks, " ")
}

// lockWait is how long a run waits for another to have kept its failures.
const lockWait = 5 * time.Second

// lock has the failures in path to itself until the file it returns is closed.
func lock(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for until := time.Now().Add(lockWait); ; { // one that was suspended would hold it for ever
		if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			return f, nil
		}
		if time.Now().After(until) {
			f.Close()
			return nil, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// atOnce is what keeps each failure of the run o as it happens, as the run may
// be killed before it ends: a test, or with "" a package that broke.
func (r runner) atOnce(path func() string, tree string, o outcomes) func(pkg, test string) {
	stuck := false
	return func(pkg, test string) {
		o := o
		o.failed, o.stopped = true, r.toldToStop()
		if test != "" {
			o.packages = map[string]result{pkg: {Fail: map[string][]string{test: nil}}}
		} else if o.broke = map[string]bool{pkg: true}; o.stopped {
			return
		}
		at := path()
		if stuck || at == "" {
			return
		}
		held, err := lock(at)
		if stuck = err != nil; stuck {
			return // it's kept at the end
		}
		defer held.Close()
		stillFailing(at, tree, o, true, time.Now())
	}
}

// told keeps what o says and gives InOut what there is to say of it. before and
// after are the tree when the run started and when it ended, "" when git didn't
// say.
func (r runner) told(common, root, before, after string, o outcomes, line string, s *summary) {
	path := stage.FailingFile(common, root)
	if before == "" { // it can count against the files, and never for them
		s.Changed = true
		before = after
	}
	// One run at a time from here until InOut has it, so that a pass which
	// didn't know of a failure can't arrive after it.
	held, err := lock(path)
	if err == nil {
		defer held.Close()
	} else {
		s.Changed = true // so it's never said to have passed
	}
	for _, p := range o.packages {
		s.Ran += len(p.Pass) + len(p.Fail)
	}
	now := time.Now()
	left := stillFailing(path, before, o, before != after || o.cut || s.Changed, now)
	if before != after && after != "" { // which of the two failed isn't known
		stillFailing(path, after, o, true, now)
	}
	s.Changed = s.Changed || o.cut
	run := s.run(before, after, left, now)
	if before == "" {
		run = nil // InOut finds what failed in the file
	}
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
	if len(args) == 0 {
		return
	}
	// If InOut isn't there to be told, it finds what failed in the file.
	tell(os.Getenv("INOUT_SOCKET"), os.Getenv("INOUT_TAB_ID"), args)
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
	return &stage.Run{Tree: before, At: now.Unix(), Tests: s.Ran, Failing: left.Count(), Broke: len(left.Broke) > 0}
}
