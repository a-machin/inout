package stage

import (
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		os.Setenv("GIT_"+who+"_NAME", "Sam")
		os.Setenv("GIT_"+who+"_EMAIL", "sam@example.com")
	}
	os.Exit(m.Run())
}

func TestOf(t *testing.T) {
	built := Facts{Branch: "login-page", Made: true, Tree: "a"}
	with := func(f func(*Facts)) Facts { out := built; f(&out); return out }
	pass, fail := Run{Tree: "a", At: 9, Tests: 12}, Run{Tree: "a", At: 9, Tests: 12, Failing: 2}
	for _, c := range []struct {
		name string
		f    Facts
		r    Run
		want Stage
	}{
		{"on main", with(func(f *Facts) { f.Branch = "main" }), pass, Stage{}},
		{"on a batch", with(func(f *Facts) { f.Branch = "batch-2" }), pass, Stage{}},
		{"nothing yet", Facts{Branch: "login-page", Tree: "a"}, pass, Stage{Plan, "no file changed yet", 0}},
		{"a spec", with(func(f *Facts) { f.Docs = true }), pass, Stage{Plan, "only .md files changed so far", 0}},
		{"an edit", Facts{Branch: "login-page", Files: 1}, Run{}, Stage{Build, "1 file not committed, no test run seen", 0}},
		{"committed", built, Run{}, Stage{Build, "everything is committed, no test run seen", 0}},
		{"tested before the edit", with(func(f *Facts) { f.Tree, f.Files = "b", 3 }), pass, Stage{Build, "3 files not committed, changed since its last tests", 0}},
		{"failing", built, fail, Stage{Test, "2 tests failing", 9}},
		{"it doesn't build", built, Run{Tree: "a", At: 9, Tests: 12, Broke: true}, Stage{Test, "a test run broke before it finished", 9}},
		{"on work named after a batch", with(func(f *Facts) { f.Branch = "batch-6-settings" }), Run{}, Stage{Build, "everything is committed, no test run seen", 0}},
		{"passed, not committed", with(func(f *Facts) { f.Files = 2 }), pass, Stage{Test, "the 12 tests it ran passed, 2 files not committed", 9}},
		{"passed in a merge", with(func(f *Facts) { f.Mid = true }), pass, Stage{Test, "the 12 tests it ran passed, a merge or rebase isn't finished", 9}},
		{"passed", built, Run{Tree: "a", At: 9, Tests: 1}, Stage{Passed, "the 1 test it ran passed on what's committed", 9}},
		{"no test ran", built, Run{Tree: "a", At: 9}, Stage{Build, "everything is committed, changed since its last tests", 0}},
		{"in a batch", with(func(f *Facts) { f.In = "batch-2" }), pass, Stage{Batch, "its last commit is in batch-2", 0}},
		{"in main", with(func(f *Facts) { f.In = "main" }), fail, Stage{In, "its last commit is in main", 0}},
		{"in main, then an edit", with(func(f *Facts) { f.In, f.Files, f.Tree = "main", 1, "" }), pass, Stage{Build, "1 file not committed, changed since its last tests", 0}},
	} {
		if got := Of(c.f, c.r); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// repo is a made-up repo with a session's worktree of it.
type repo struct {
	t          *testing.T
	main, tree string
	looker     *Looker // kept from look to look, as InOut's is
}

func newRepo(t *testing.T) repo {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := repo{t, filepath.Join(dir, "recipes"), filepath.Join(dir, "login"), &Looker{}}
	if err := os.Mkdir(r.main, 0o700); err != nil {
		t.Fatal(err)
	}
	r.git(r.main, "init", "-q", "-b", "main")
	r.write(r.main, "app.go", "start")
	r.commit(r.main, "the start")
	r.git(r.main, "branch", "batch-1")
	r.git(r.main, "worktree", "add", "-q", r.tree, "-b", "login-page")
	return r
}

func (r repo) git(dir string, args ...string) string {
	r.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r repo) write(dir, name, text string) {
	r.t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r repo) commit(dir, what string) {
	r.t.Helper()
	r.git(dir, "add", "-A")
	r.git(dir, "commit", "-q", "-m", what)
}

func (r repo) treeNow() string {
	r.t.Helper()
	tree, err := Tree(context.Background(), r.tree)
	if err != nil {
		r.t.Fatal(err)
	}
	return tree
}

func (r repo) stage(run Run) Stage {
	r.t.Helper()
	f, err := r.looker.Look(context.Background(), r.tree, time.Time{}, run.Tree != "")
	if err != nil {
		r.t.Fatal(err)
	}
	return Of(f, run)
}

func (r repo) want(name string, run Run, why string) {
	r.t.Helper()
	if got := r.stage(run); got.Name != name {
		r.t.Errorf("%s: %+v, want %s", why, got, name)
	}
}

// One session from its first look to main, and back a step each time it should.
func TestAWholePieceOfWork(t *testing.T) {
	r := newRepo(t)
	r.want(Plan, Run{}, "a new worktree")
	r.write(r.tree, "docs/spec.md", "spec")
	r.commit(r.tree, "the spec")
	r.want(Plan, Run{}, "a spec")
	r.write(r.tree, "login.go", "one")
	r.want(Build, Run{}, "a new file")
	run := Run{Tree: r.treeNow(), At: 1, Tests: 3}
	r.want(Test, run, "passed, not committed")
	r.commit(r.tree, "login")
	r.want(Passed, run, "what was tested is committed")
	r.want(Test, Run{Tree: run.Tree, At: 2, Tests: 3, Failing: 1}, "a run that failed since")
	r.write(r.tree, "login.go", "two")
	r.want(Build, run, "an edit since")
	r.write(r.tree, "login.go", "one")
	r.want(Passed, run, "the edit undone")

	r.git(r.main, "switch", "-q", "batch-1")
	r.git(r.main, "merge", "-q", "--no-ff", "-m", "login", "login-page")
	r.want(Batch, run, "merged into a batch")
	r.write(r.tree, "login.go", "three")
	r.commit(r.tree, "more")
	r.want(Build, run, "a commit since")
	r.git(r.main, "switch", "-q", "main")
	r.git(r.main, "merge", "-q", "--no-ff", "-m", "login", "login-page")
	r.want(In, run, "merged into main")
	r.git(r.tree, "switch", "-q", "-c", "next-page")
	r.write(r.tree, "next.go", "one")
	r.want(Build, run, "the next piece")
}

// What came with a merge, or was there when the worktree was made, isn't the
// session's own.
func TestOthersWorkIsNotIts(t *testing.T) {
	r := newRepo(t)
	r.git(r.main, "switch", "-q", "-c", "map-page")
	r.write(r.main, "map.go", "map")
	r.commit(r.main, "map")
	r.git(r.main, "switch", "-q", "main")
	r.git(r.tree, "merge", "-q", "--ff-only", "map-page")
	r.want(Plan, Run{Tree: r.treeNow(), Tests: 1}, "another branch taken in whole")
	r.git(r.main, "merge", "-q", "--ff-only", "map-page")
	r.want(Plan, Run{}, "which is then merged")

	// Its own is on a branch it has left, and isn't in main.
	r.write(r.tree, "login.go", "one")
	r.commit(r.tree, "login")
	r.git(r.tree, "switch", "-q", "-c", "next-page", "main")
	r.want(Plan, Run{}, "a new branch from main")
}

func TestItsCommitsOnAnotherBase(t *testing.T) {
	r := newRepo(t)
	r.write(r.tree, "login.go", "one")
	r.commit(r.tree, "login")
	run := Run{Tree: r.treeNow(), Tests: 1}
	r.write(r.main, "map.go", "map")
	r.commit(r.main, "map")
	r.git(r.tree, "rebase", "-q", "main")
	r.want(Build, run, "rebased onto files it hasn't been tested with")
	r.git(r.main, "merge", "-q", "--ff-only", "login-page")
	r.want(In, run, "merged")
}

// The next piece in the same worktree starts at the start, and so does another
// session in one that was used before.
func TestTheNextPieceStartsAgain(t *testing.T) {
	r := newRepo(t)
	r.write(r.tree, "login.go", "one")
	r.commit(r.tree, "login")
	run := Run{Tree: r.treeNow(), Tests: 1}
	r.git(r.tree, "switch", "-q", "-c", "stacked")
	r.want(Plan, run, "a branch on top of the last, with nothing done on it")
	r.write(r.main, "map.go", "map")
	r.commit(r.main, "map")
	r.git(r.tree, "rebase", "-q", "main")
	r.want(Plan, run, "which is then rebased")
	r.write(r.tree, "docs/stacked.md", "spec")
	r.commit(r.tree, "a spec")
	r.want(Plan, run, "and has a spec committed")
	r.git(r.tree, "switch", "-q", "login-page")
	r.want(Passed, run, "back on the last")
	r.write(r.main, "list.go", "list")
	r.commit(r.main, "list")
	r.git(r.tree, "rebase", "-q", "main", "stacked")
	r.want(Plan, run, "taken to the one on top by a rebase")
	r.git(r.tree, "switch", "-q", "login-page")
	r.git(r.main, "merge", "-q", "--no-ff", "-m", "login", "login-page")
	r.want(In, run, "merged")
	f, err := r.looker.Look(context.Background(), r.tree, time.Now().Add(time.Minute), true)
	if got := Of(f, run); err != nil || got.Name != Plan {
		t.Errorf("a session that began since: %+v, %v", got, err)
	}
	r.write(r.tree, "docs/next.md", "spec")
	r.want(Plan, run, "a spec for the next piece")
	r.commit(r.tree, "the next spec")
	r.want(Plan, run, "which is committed")
	r.git(r.main, "merge", "-q", "--no-ff", "-m", "the spec", "login-page")
	r.want(In, run, "and merged")
	r.git(r.tree, "switch", "-q", "-C", "login-page", "main")
	r.want(Plan, run, "the same branch made again")
	r.git(r.tree, "switch", "-q", "-c", "next-page", "main")
	r.want(Plan, run, "a new branch")
	r.git(r.tree, "tag", "main") // which makes the branch's short name heads/main
	r.git(r.main, "switch", "-q", "--detach")
	r.git(r.tree, "switch", "-q", "main")
	r.want("", run, "on main itself")
}

// A stacked branch on another base has the other branch's commits put there too.
func TestAnothersCommitsOnAnotherBase(t *testing.T) {
	r := newRepo(t)
	r.git(r.main, "switch", "-q", "-c", "map-page")
	r.write(r.main, "map.go", "map")
	r.commit(r.main, "map")
	r.git(r.main, "switch", "-q", "main")
	r.write(r.main, "list.go", "list")
	r.commit(r.main, "list")
	r.git(r.tree, "reset", "-q", "--hard", "map-page")
	r.write(r.tree, "docs/spec.md", "spec")
	r.commit(r.tree, "the spec")
	r.git(r.tree, "rebase", "-q", "main")
	r.want(Plan, Run{}, "only the spec is its own")
}

func TestPartWayThroughAMerge(t *testing.T) {
	r := newRepo(t)
	r.write(r.tree, "login.go", "one")
	r.commit(r.tree, "login")
	r.write(r.main, "map.go", "map")
	r.commit(r.main, "map")
	r.git(r.tree, "merge", "-q", "--no-commit", "--no-ff", "main")
	r.want(Test, Run{Tree: r.treeNow(), Tests: 1}, "tests passed before the merge was committed")
}

// The tree of files that aren't committed is the one they have once they are,
// and working it out leaves the repo as it was.
func TestTree(t *testing.T) {
	r := newRepo(t)
	r.write(r.tree, "old.go", "old")
	r.write(r.tree, "gone.go", "gone")
	r.commit(r.tree, "more")
	if err := os.Remove(filepath.Join(r.tree, "gone.go")); err != nil {
		t.Fatal(err)
	}
	r.write(r.tree, ".gitignore", "*.log\n.nvim\n")
	r.write(r.tree, "a b/é.go", "new")
	r.write(r.tree, "app.go", "changed")
	r.write(r.tree, "run.log", "ignored")
	r.write(r.tree, ".nvim/fterm/notes.md", "InOut's own")
	r.git(r.tree, "rm", "-q", "old.go")
	r.write(r.tree, "old.go/now a folder.go", "x")
	r.git(r.tree, "add", "app.go")
	before, objects := r.git(r.tree, "status", "--porcelain"), r.git(r.tree, "count-objects")
	got := r.treeNow()
	if after := r.git(r.tree, "status", "--porcelain"); after != before {
		t.Errorf("what's staged went from\n%s\nto\n%s", before, after)
	}
	if after := r.git(r.tree, "count-objects"); after != objects {
		t.Errorf("the repo went from %s to %s", objects, after)
	}
	r.git(r.tree, "add", "-A")
	r.git(r.tree, "commit", "-q", "-m", "all of it")
	if want := r.git(r.tree, "rev-parse", "HEAD^{tree}"); got != want || r.treeNow() != want {
		t.Errorf("%s before the commit and %s after, want %s", got, r.treeNow(), want)
	}
}

func TestWorktree(t *testing.T) {
	r := newRepo(t)
	r.write(r.tree, "in/here.go", "")
	for dir, want := range map[string]string{
		r.main: "", r.tree: r.tree, filepath.Join(r.tree, "in"): r.tree, filepath.Dir(r.main): "", "": "", "/no/such": "",
	} {
		if got := Worktree(dir); got != want {
			t.Errorf("%q: %q, want %q", dir, got, want)
		}
	}
}

// history is a made-up session, and what's true of it, kept without asking git.
type history struct {
	r                    repo
	at                   place // what the worktree is on
	places               []place
	files                map[string]string // in the worktree
	main, batch          map[int]bool      // the commits they have
	mainFiles, batchFile map[string]string
	n                    int
	run                  Run
	ranOn                map[string]string
	ranFailing           bool
	steps                []string
}

// place is a branch: its commits, those the session made on it that it still has, each
// with whether it changed code, and its files.
type place struct {
	branch string
	has    map[int]bool
	own    map[int]bool
	last   int
	worked bool // the session made a commit on this very branch
	files  map[string]string
}

func (p place) copied() place {
	p.has, p.own, p.files = maps.Clone(p.has), maps.Clone(p.own), maps.Clone(p.files)
	return p
}

var rank = map[string]int{Plan: 0, Build: 1, Test: 2, Passed: 3, Batch: 4, In: 5}

func within(a, b map[int]bool) bool {
	for id := range a {
		if !b[id] {
			return false
		}
	}
	return true
}

// codeDiffers is whether anything but .md files differs between a and b.
func codeDiffers(a, b map[string]string) bool {
	for _, m := range []map[string]string{a, b} {
		for name := range m {
			if !strings.HasSuffix(name, ".md") && a[name] != b[name] {
				return true
			}
		}
	}
	return false
}

// truth is the furthest stage that can be said of it.
func (h *history) truth() string {
	clean := maps.Equal(h.files, h.at.files)
	going := codeDiffers(h.files, h.at.files)
	anyCode, waiting := false, false
	if h.at.worked {
		for id, code := range h.at.own {
			anyCode = anyCode || code
			if !h.main[id] && !h.batch[id] {
				waiting = true
				going = going || code
			}
		}
	}
	switch {
	case going:
	case !clean || waiting || !anyCode:
		return Plan
	case within(h.at.has, h.main):
		return In
	case within(h.at.has, h.batch):
		return Batch
	}
	switch {
	case h.ranOn == nil || !maps.Equal(h.ranOn, h.files):
		return Build
	case h.ranFailing || !clean:
		return Test
	}
	return Passed
}

func (h *history) tries(dir string, args ...string) bool {
	return exec.Command("git", append([]string{"-C", dir}, args...)...).Run() == nil
}

func (h *history) step(rnd *rand.Rand) {
	r := h.r
	h.n++
	text := fmt.Sprint("version ", h.n)
	clean := maps.Equal(h.files, h.at.files)
	all := []string{"edit", "edit", "edit again", "spec", "spec", "commit", "commit", "commit", "commit", "pass", "pass", "pass", "pass", "fail",
		"amend", "merge main", "rebase", "to batch", "to batch", "to main", "others", "undo", "new branch", "new branch on top", "another branch", "take another's"}
	do := all[rnd.IntN(len(all))]
	h.steps = append(h.steps, do)
	switch do {
	case "edit", "edit again", "spec":
		name := map[string]string{"edit": "login.go", "edit again": "login.go", "spec": "spec.md"}[do]
		if do == "edit again" { // to what it was at some time before
			text = fmt.Sprint("version ", rnd.IntN(h.n))
		}
		r.write(r.tree, name, text)
		h.files[name] = text
	case "undo":
		if !clean {
			r.git(r.tree, "stash", "-q", "-u")
			h.files = maps.Clone(h.at.files)
		}
	case "commit":
		if clean {
			return
		}
		r.commit(r.tree, text)
		h.at.has[h.n], h.at.own[h.n] = true, codeDiffers(h.files, h.at.files)
		h.at.last, h.at.worked, h.at.files = h.n, true, maps.Clone(h.files)
	case "amend":
		code, own := h.at.own[h.at.last]
		if !own || h.main[h.at.last] || h.batch[h.at.last] {
			return
		}
		r.git(r.tree, "add", "-A")
		if !h.tries(r.tree, "commit", "-q", "--amend", "-m", text) {
			r.git(r.tree, "reset", "-q") // it would have left nothing in it
			return
		}
		delete(h.at.has, h.at.last)
		delete(h.at.own, h.at.last)
		h.at.has[h.n], h.at.own[h.n] = true, code || codeDiffers(h.files, h.at.files)
		h.at.last, h.at.worked, h.at.files = h.n, true, maps.Clone(h.files)
	case "pass", "fail":
		h.run = Run{Tree: r.treeNow(), At: int64(h.n), Tests: 3}
		h.ranOn, h.ranFailing = maps.Clone(h.files), do == "fail"
		if h.ranFailing {
			h.run.Failing = 1
		}
	case "others":
		name := fmt.Sprintf("others%d.go", h.n)
		r.write(r.main, name, text)
		r.commit(r.main, text)
		h.main[h.n], h.mainFiles[name] = true, text
	case "take another's": // a branch of someone else's that isn't merged
		if !clean {
			return
		}
		name, branch := fmt.Sprintf("others%d.go", h.n), fmt.Sprint("others-", h.n)
		r.git(r.main, "switch", "-q", "-c", branch, h.at.branch)
		r.write(r.main, name, text)
		r.commit(r.main, text)
		r.git(r.main, "switch", "-q", "main")
		r.git(r.tree, "merge", "-q", "--ff-only", branch)
		h.at.has[h.n], h.at.last, h.at.files[name], h.files[name] = true, h.n, text, text
	case "new branch", "new branch on top":
		if !clean {
			return
		}
		h.places = append(h.places, h.at.copied())
		name, from := fmt.Sprint("piece-", h.n), "HEAD"
		if do == "new branch" {
			from = "main"
			h.at = place{has: maps.Clone(h.main), files: maps.Clone(h.mainFiles)}
		}
		r.git(r.tree, "switch", "-q", "-c", name, from)
		h.at.own = map[int]bool{} // what was made on the branch below is that one's
		h.at.branch, h.at.worked, h.files = name, false, maps.Clone(h.at.files)
	case "another branch":
		if !clean || len(h.places) == 0 {
			return
		}
		i := rnd.IntN(len(h.places))
		to := h.places[i].copied()
		h.places[i] = h.at.copied()
		r.git(r.tree, "switch", "-q", to.branch)
		h.at, h.files = to, maps.Clone(to.files)
	case "merge main", "rebase":
		if !clean || within(h.main, h.at.has) {
			return
		}
		cmd := []string{"merge", "-q", "-m", text, "main"}
		if do == "rebase" {
			cmd = []string{"rebase", "-q", "main"}
		}
		if !h.tries(r.tree, cmd...) {
			r.git(r.tree, cmd[0], "--abort") // the same file changed in both: it's left as it was
			return
		}
		// What it has now is what git says: only whose commits they are matters.
		has, own := maps.Clone(h.main), map[int]bool{}
		for id := range h.at.has {
			new := id
			if !h.main[id] && do == "rebase" { // the same again, as another commit
				new = id + 1000*h.n
			}
			has[new] = true
			if code, ok := h.at.own[id]; ok {
				own[new] = code
			}
		}
		if do == "merge main" && !within(h.at.has, h.main) {
			has[h.n] = true
		}
		h.at.has, h.at.own, h.at.last = has, own, h.n
		h.at.files = map[string]string{}
		for _, name := range strings.Fields(r.git(r.tree, "ls-files")) {
			b, err := os.ReadFile(filepath.Join(r.tree, name))
			if err != nil {
				r.t.Fatal(err)
			}
			h.at.files[name] = string(b)
		}
		h.files = maps.Clone(h.at.files)
	case "to batch", "to main":
		in, has := h.batch, h.batchFile
		if do == "to main" {
			in, has = h.main, h.mainFiles
		} else {
			r.git(r.main, "switch", "-q", "batch-1")
			defer r.git(r.main, "switch", "-q", "main")
		}
		if within(h.at.has, in) {
			return
		}
		if !h.tries(r.main, "merge", "-q", "--no-ff", "-m", text, h.at.branch) {
			r.git(r.main, "merge", "--abort")
			return
		}
		maps.Copy(in, h.at.has)
		in[h.n] = true
		clear(has)
		for _, name := range strings.Fields(r.git(r.main, "ls-files")) {
			b, err := os.ReadFile(filepath.Join(r.main, name))
			if err != nil {
				r.t.Fatal(err)
			}
			has[name] = string(b)
		}
	}
}

// The user's condition: no session is ever shown further on than it is. Too early is
// allowed, and counted.
func TestNeverFurtherThanTheEvidence(t *testing.T) {
	const histories, steps = 40, 30
	var early, all atomic.Int64
	seen := make(chan string, histories*steps)
	t.Run("histories", func(t *testing.T) {
		for i := range histories {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				t.Parallel()
				rnd := rand.New(rand.NewPCG(uint64(i), 3))
				start := map[string]string{"app.go": "start"}
				h := &history{r: newRepo(t), files: maps.Clone(start), main: map[int]bool{0: true}, batch: map[int]bool{0: true},
					mainFiles: maps.Clone(start), batchFile: maps.Clone(start),
					at: place{branch: "login-page", has: map[int]bool{0: true}, own: map[int]bool{}, files: maps.Clone(start)}}
				for range steps {
					h.step(rnd)
					got, truth := h.r.stage(h.run), h.truth()
					all.Add(1)
					seen <- got.Name
					switch {
					case rank[got.Name] > rank[truth]:
						t.Fatalf("shown %+v, and it's only %s, after %s", got, truth, strings.Join(h.steps, ", "))
					case rank[got.Name] < rank[truth]:
						early.Add(1)
					}
				}
			})
		}
	})
	close(seen)
	times := map[string]int{}
	for s := range seen {
		times[s]++
	}
	t.Logf("0 of %d shown too far on, %d too early. Shown: %v", all.Load(), early.Load(), times)
	for _, s := range slices.Collect(maps.Keys(rank)) {
		if times[s] == 0 {
			t.Errorf("no history got to %s, so this says nothing of it", s)
		}
	}
}

// BenchmarkLook is one look at the worktree it's run in, with a changed file or
// without, and the processor time git takes for it.
func BenchmarkLook(b *testing.B) {
	here, err := os.Getwd()
	if err != nil {
		b.Fatal(err)
	}
	root := Worktree(here)
	if root == "" {
		b.Skip("not in a worktree")
	}
	var looker Looker
	used := func() time.Duration {
		var r syscall.Rusage
		if err := syscall.Getrusage(syscall.RUSAGE_CHILDREN, &r); err != nil {
			b.Fatal(err)
		}
		return time.Duration(r.Utime.Nano() + r.Stime.Nano())
	}
	for name, do := range map[string]func() error{
		"Look": func() error { _, err := looker.Look(context.Background(), root, time.Time{}, true); return err },
		"Tree": func() error { _, err := Tree(context.Background(), root); return err },
	} {
		b.Run(name, func(b *testing.B) {
			before := used()
			for b.Loop() {
				if err := do(); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64((used()-before).Milliseconds())/float64(b.N), "cpu-ms/op")
		})
	}
}
