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
	"testing"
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
}

func newRepo(t *testing.T) repo {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := repo{t, filepath.Join(dir, "recipes"), filepath.Join(dir, "login")}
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
	f, err := Look(context.Background(), r.tree, run.Tree != "")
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
	r           repo
	files       map[string]string // in the worktree
	committed   map[string]string
	head        map[int]bool // the commits it's on
	own         map[int]bool // those of its own among them, with code in them
	main, batch map[int]bool
	mainFiles   map[string]string
	batchFiles  map[string]string
	n           int
	run         Run
	ranOn       map[string]string
	ranFailing  bool
	touched     bool // it has changed code at all
	steps       []string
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

// truth is the furthest stage that can be said of it.
func (h *history) truth() string {
	clean := maps.Equal(h.files, h.committed)
	switch {
	case !h.touched:
		return Plan
	case clean && len(h.own) > 0 && within(h.head, h.main):
		return In
	case clean && len(h.own) > 0 && within(h.head, h.batch):
		return Batch
	case h.ranOn == nil || !maps.Equal(h.ranOn, h.files):
		return Build
	case h.ranFailing || !clean:
		return Test
	}
	return Passed
}

func (h *history) step(rnd *rand.Rand) {
	r := h.r
	h.n++
	text := fmt.Sprint("version ", h.n)
	clean := maps.Equal(h.files, h.committed)
	do := []string{"edit", "edit", "edit again", "spec", "commit", "commit", "commit", "pass", "pass", "pass", "fail", "edit while testing",
		"amend", "merge main", "rebase", "to batch", "to batch", "to main", "others", "undo"}[rnd.IntN(20)]
	h.steps = append(h.steps, do)
	switch do {
	case "edit", "edit again", "spec":
		name := map[string]string{"edit": "login.go", "edit again": "login.go", "spec": "spec.md"}[do]
		if do == "edit again" { // to what it was at some time before
			text = fmt.Sprint("version ", rnd.IntN(h.n))
		}
		r.write(r.tree, name, text)
		h.files[name] = text
		h.touched = h.touched || name != "spec.md"
	case "undo":
		r.git(r.tree, "stash", "-q", "-u")
		h.files = maps.Clone(h.committed)
	case "commit":
		if clean {
			return
		}
		r.commit(r.tree, text)
		h.head[h.n] = true
		if h.files["login.go"] != h.committed["login.go"] {
			h.own[h.n] = true
		}
		h.committed = maps.Clone(h.files)
	case "amend":
		if len(h.own) == 0 || within(h.head, h.main) || within(h.head, h.batch) {
			return
		}
		r.git(r.tree, "add", "-A")
		r.git(r.tree, "commit", "-q", "--amend", "-m", text)
		h.head[h.n], h.own[h.n] = true, true
		h.committed = maps.Clone(h.files)
	case "pass", "fail":
		h.run = Run{Tree: r.treeNow(), At: int64(h.n), Tests: 3}
		h.ranOn, h.ranFailing = maps.Clone(h.files), do == "fail"
		if h.ranFailing {
			h.run.Failing = 1
		}
	case "edit while testing":
		before := r.treeNow()
		r.write(r.tree, "login.go", text)
		h.files["login.go"], h.touched = text, true
		if r.treeNow() == before {
			r.t.Error("an edit left the tree as it was")
		}
	case "others":
		name := fmt.Sprintf("others%d.go", h.n)
		r.write(r.main, name, text)
		r.commit(r.main, text)
		h.main[h.n], h.mainFiles[name] = true, text
	case "merge main", "rebase":
		if !clean {
			return
		}
		if within(h.main, h.head) {
			return
		}
		cmd := []string{"merge", "-q", "-m", text, "main"}
		if do == "rebase" {
			cmd = []string{"rebase", "-q", "main"}
		}
		if out, err := exec.Command("git", append([]string{"-C", r.tree}, cmd...)...).CombinedOutput(); err != nil {
			r.git(r.tree, cmd[0], "--abort") // the same file changed in both: it's left as it was
			_ = out
			return
		}
		ahead := !within(h.head, h.main)
		maps.Copy(h.head, h.main)
		if ahead {
			h.head[h.n] = true
		}
		for name, text := range h.mainFiles {
			if strings.HasPrefix(name, "others") {
				h.files[name] = text
			}
		}
		h.committed = maps.Clone(h.files)
	case "to batch", "to main":
		in, has := h.batch, h.batchFiles
		if do == "to main" {
			in, has = h.main, h.mainFiles
		} else {
			r.git(r.main, "switch", "-q", "batch-1")
			defer r.git(r.main, "switch", "-q", "main")
		}
		if within(h.head, in) {
			return
		}
		if _, err := exec.Command("git", "-C", r.main, "merge", "-q", "--no-ff", "-m", text, "login-page").CombinedOutput(); err != nil {
			r.git(r.main, "merge", "--abort")
			return
		}
		maps.Copy(in, h.head)
		in[h.n] = true
		maps.Copy(has, h.committed)
	}
}

// Ash's condition: no session is ever shown further on than it is. Too early is
// allowed, and counted.
func TestNeverFurtherThanTheEvidence(t *testing.T) {
	const histories, steps = 24, 20
	var early, all atomic.Int64
	seen := make(chan string, histories*steps)
	t.Run("histories", func(t *testing.T) {
		for i := range histories {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				t.Parallel()
				rnd := rand.New(rand.NewPCG(uint64(i), 3))
				start := map[string]string{"app.go": "start"}
				h := &history{r: newRepo(t), files: maps.Clone(start), committed: maps.Clone(start), head: map[int]bool{0: true}, own: map[int]bool{},
					main: map[int]bool{0: true}, batch: map[int]bool{0: true}, mainFiles: maps.Clone(start), batchFiles: maps.Clone(start)}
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

// BenchmarkLook is one look at this repo's own worktree, when it's run in one.
func BenchmarkLook(b *testing.B) {
	root := Worktree(".")
	if root == "" {
		b.Skip("not in a worktree")
	}
	for b.Loop() {
		if _, err := Look(context.Background(), root, true); err != nil {
			b.Fatal(err)
		}
	}
}
